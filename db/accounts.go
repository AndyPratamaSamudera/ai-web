package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// ===== Sign-up waiting for verification =====

// Registration is a sign-up that has not entered its email code yet.
type Registration struct {
	ID           int64
	Email        string
	Name         string
	PasswordHash string
	OTPHash      string
	OTPExpiresAt time.Time
	OTPAttempts  int
	SentAt       time.Time
}

// ErrEmailTaken: a verified account already has this email address.
var ErrEmailTaken = errors.New("email already registered")

// EmailRegistered reports whether a verified account has this email.
func (d *DB) EmailRegistered(ctx context.Context, email string) (bool, error) {
	var ok bool
	err := d.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE email = $1)", email).Scan(&ok)
	return ok, err
}

// GetRegistration finds the pending sign-up for an email; nil if none.
func (d *DB) GetRegistration(ctx context.Context, email string) (*Registration, error) {
	var r Registration
	err := d.Pool.QueryRow(ctx, `
    SELECT id, email, name, password_hash, otp_hash, otp_expires_at, otp_attempts, sent_at
      FROM user_registrations WHERE email = $1`, email).
		Scan(&r.ID, &r.Email, &r.Name, &r.PasswordHash, &r.OTPHash, &r.OTPExpiresAt, &r.OTPAttempts, &r.SentAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// SaveRegistration stores a sign-up (or replaces the pending one for the same
// email) with a fresh code.
func (d *DB) SaveRegistration(ctx context.Context, email, name, passwordHash, otpHash string, expires time.Time, ip string) error {
	_, err := d.Pool.Exec(ctx, `
    INSERT INTO user_registrations (email, name, password_hash, otp_hash, otp_expires_at, ip_address)
    VALUES ($1, $2, $3, $4, $5, $6)
    ON CONFLICT (email) DO UPDATE SET
      name = EXCLUDED.name, password_hash = EXCLUDED.password_hash,
      otp_hash = EXCLUDED.otp_hash, otp_expires_at = EXCLUDED.otp_expires_at,
      otp_attempts = 0, ip_address = EXCLUDED.ip_address, sent_at = now()`,
		email, name, passwordHash, otpHash, expires, ip)
	return err
}

// NewRegistrationCode replaces the code of a pending sign-up (resend).
func (d *DB) NewRegistrationCode(ctx context.Context, id int64, otpHash string, expires time.Time) error {
	_, err := d.Pool.Exec(ctx, `
    UPDATE user_registrations SET otp_hash = $2, otp_expires_at = $3, otp_attempts = 0, sent_at = now()
     WHERE id = $1`, id, otpHash, expires)
	return err
}

// RegistrationAttempt counts one wrong code.
func (d *DB) RegistrationAttempt(ctx context.Context, id int64) error {
	_, err := d.Pool.Exec(ctx, "UPDATE user_registrations SET otp_attempts = otp_attempts + 1 WHERE id = $1", id)
	return err
}

// RecentRegistrationsFromIP counts sign-ups started from ip in the last day.
func (d *DB) RecentRegistrationsFromIP(ctx context.Context, ip string) (int, error) {
	var n int
	err := d.Pool.QueryRow(ctx, `
    SELECT COUNT(*)::int FROM user_registrations
     WHERE ip_address = $1 AND created_at > now() - interval '1 day'`, ip).Scan(&n)
	return n, err
}

// CompleteRegistration turns a verified sign-up into an account with the
// given ID and deletes the pending row, in one transaction.
func (d *DB) CompleteRegistration(ctx context.Context, reg *Registration, userID string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	ct, err := tx.Exec(ctx, `
    INSERT INTO users (id, email, name, password_hash, email_verified_at, created_at)
    VALUES ($1, $2, $3, $4, now(), now())
    ON CONFLICT DO NOTHING`, userID, reg.Email, reg.Name, reg.PasswordHash)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrEmailTaken
	}
	if _, err := tx.Exec(ctx, "DELETE FROM user_registrations WHERE id = $1", reg.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ===== Password reset =====

type PasswordReset struct {
	UserID       string
	OTPHash      string
	OTPExpiresAt time.Time
	OTPAttempts  int
	SentAt       time.Time
}

func (d *DB) GetPasswordReset(ctx context.Context, userID string) (*PasswordReset, error) {
	var p PasswordReset
	err := d.Pool.QueryRow(ctx, `
    SELECT user_id, otp_hash, otp_expires_at, otp_attempts, sent_at FROM password_resets WHERE user_id = $1`, userID).
		Scan(&p.UserID, &p.OTPHash, &p.OTPExpiresAt, &p.OTPAttempts, &p.SentAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// SavePasswordReset opens (or replaces) the account's reset request.
func (d *DB) SavePasswordReset(ctx context.Context, userID, otpHash string, expires time.Time, ip string) error {
	_, err := d.Pool.Exec(ctx, `
    INSERT INTO password_resets (user_id, otp_hash, otp_expires_at, ip_address)
    VALUES ($1, $2, $3, $4)
    ON CONFLICT (user_id) DO UPDATE SET
      otp_hash = EXCLUDED.otp_hash, otp_expires_at = EXCLUDED.otp_expires_at,
      otp_attempts = 0, ip_address = EXCLUDED.ip_address, sent_at = now()`,
		userID, otpHash, expires, ip)
	return err
}

func (d *DB) PasswordResetAttempt(ctx context.Context, userID string) error {
	_, err := d.Pool.Exec(ctx, "UPDATE password_resets SET otp_attempts = otp_attempts + 1 WHERE user_id = $1", userID)
	return err
}

// CompletePasswordReset sets the new password, closes the request and signs
// the account out everywhere, in one transaction.
func (d *DB) CompletePasswordReset(ctx context.Context, userID, passwordHash string) error {
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx,
		"UPDATE users SET password_hash = $2, email_verified_at = COALESCE(email_verified_at, now()) WHERE id = $1",
		userID, passwordHash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM password_resets WHERE user_id = $1", userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ===== Owner and housekeeping =====

// SetOwnerProfile sets the owner's display name and email from .env (empty: unchanged).
func (d *DB) SetOwnerProfile(ctx context.Context, id, name, email string) error {
	_, err := d.Pool.Exec(ctx, `
    UPDATE users SET name = COALESCE(NULLIF($2, ''), name), email = COALESCE(NULLIF($3, ''), email)
     WHERE id = $1`, id, name, email)
	return err
}

// PruneAuthRequests deletes sign-ups and reset requests whose code expired
// more than a day ago.
func (d *DB) PruneAuthRequests(ctx context.Context) (registrations int64, err error) {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM user_registrations WHERE otp_expires_at < now() - interval '1 day'")
	if err != nil {
		return 0, err
	}
	_, err = d.Pool.Exec(ctx, "DELETE FROM password_resets WHERE otp_expires_at < now() - interval '1 day'")
	return ct.RowsAffected(), err
}
