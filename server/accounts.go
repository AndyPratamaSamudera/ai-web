package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"ai-web/auth"
	"ai-web/db"
	"ai-web/mailer"
)

// Sign-up works like Kanban's: the sign-up waits in user_registrations until
// its 6-digit email code is entered, and only then becomes an account in
// users. Bots that never verify stay out of users and expire on their own.
//
//	POST /api/register         {name, email, password} -> a code is emailed
//	POST /api/register/resend  {email}
//	POST /api/register/verify  {email, code}           -> account made, signed in
//	POST /api/password/forgot  {email}                 -> a code is emailed
//	POST /api/password/reset   {email, code, password} -> new password, signed in

const (
	maxCodeAttempts     = 5
	resendAfter         = 60 * time.Second
	maxSignupsPerIPADay = 5
)

// authRequest decodes a small JSON body of a public auth endpoint after the
// method and the per-IP limit are checked. It writes the error itself.
func (s *Server) authRequest(w http.ResponseWriter, r *http.Request, into any) bool {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return false
	}
	if !s.authLimit.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts. Try again in a few minutes."})
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid data format"})
		return false
	}
	return true
}

func fail(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request, userID string) error {
	token, _, err := auth.CreateSession(r.Context(), s.database, userID, s.cfg.SessionTTLHours)
	if err != nil {
		return err
	}
	auth.SetSessionCookie(w, token, s.cfg.SessionTTLHours*3600, s.cfg.CookieSecure)
	return nil
}

func (s *Server) sendCode(ctx context.Context, to, name, code, purpose string) error {
	subject := "AI Web " + purpose + " code"
	return s.mail.Send(ctx, to, subject, mailer.CodeEmail(name, code, purpose, s.cfg.OTPExpiryMinutes))
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !s.authRequest(w, r, &req) {
		return
	}
	if !s.cfg.AllowRegistration {
		fail(w, http.StatusForbidden, "Sign-up is closed on this server")
		return
	}
	if !s.mail.Configured() {
		fail(w, http.StatusServiceUnavailable, "Sign-up is not available yet: this server cannot send email")
		return
	}
	name, email := auth.CleanName(req.Name), auth.NormalizeLogin(req.Email)
	if msg := auth.CheckNewAccount(name, email, req.Password); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	ctx := r.Context()
	if taken, err := s.database.EmailRegistered(ctx, email); err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start sign-up")
		return
	} else if taken {
		fail(w, http.StatusConflict, "An account with this email already exists. Sign in instead.")
		return
	}
	pending, err := s.database.GetRegistration(ctx, email)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start sign-up")
		return
	}
	if pending != nil && time.Since(pending.SentAt) < resendAfter {
		fail(w, http.StatusTooManyRequests, "A code was just sent to this email. Wait a minute before asking again.")
		return
	}
	ip := clientIP(r)
	if pending == nil {
		if n, err := s.database.RecentRegistrationsFromIP(ctx, ip); err == nil && n >= maxSignupsPerIPADay {
			fail(w, http.StatusTooManyRequests, "Too many sign-ups from your network today. Try again tomorrow.")
			return
		}
	}

	passHash, err := auth.HashPassword(req.Password)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start sign-up")
		return
	}
	code := auth.NewOTP()
	codeHash, err := auth.HashPassword(code)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start sign-up")
		return
	}
	expires := time.Now().Add(time.Duration(s.cfg.OTPExpiryMinutes) * time.Minute)
	if err := s.database.SaveRegistration(ctx, email, name, passHash, codeHash, expires, ip); err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start sign-up")
		return
	}
	if err := s.sendCode(ctx, email, name, code, "verification"); err != nil {
		log.Printf("auth: sending the sign-up code failed: %v", err)
		fail(w, http.StatusBadGateway, "Could not send the verification email. Try again in a minute.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "email": email, "expires_in_minutes": s.cfg.OTPExpiryMinutes})
}

func (s *Server) handleRegisterResend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !s.authRequest(w, r, &req) {
		return
	}
	ctx := r.Context()
	reg, err := s.database.GetRegistration(ctx, auth.NormalizeLogin(req.Email))
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to send a new code")
		return
	}
	if reg == nil {
		fail(w, http.StatusNotFound, "No sign-up is waiting for this email. Sign up again.")
		return
	}
	if wait := resendAfter - time.Since(reg.SentAt); wait > 0 {
		fail(w, http.StatusTooManyRequests, fmt.Sprintf("Wait %d seconds before asking for a new code.", int(wait.Seconds())+1))
		return
	}
	code := auth.NewOTP()
	codeHash, err := auth.HashPassword(code)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to send a new code")
		return
	}
	expires := time.Now().Add(time.Duration(s.cfg.OTPExpiryMinutes) * time.Minute)
	if err := s.database.NewRegistrationCode(ctx, reg.ID, codeHash, expires); err != nil {
		fail(w, http.StatusInternalServerError, "Failed to send a new code")
		return
	}
	if err := s.sendCode(ctx, reg.Email, reg.Name, code, "verification"); err != nil {
		log.Printf("auth: resending the sign-up code failed: %v", err)
		fail(w, http.StatusBadGateway, "Could not send the verification email. Try again in a minute.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "expires_in_minutes": s.cfg.OTPExpiryMinutes})
}

// checkCode compares a typed code with a stored hash; it returns the message
// to show when the code cannot be accepted.
func checkCode(code, hash string, expires time.Time, attempts int) (msg string, wrong bool) {
	switch {
	case time.Now().After(expires):
		return "This code has expired. Ask for a new one.", false
	case attempts >= maxCodeAttempts:
		return "Too many wrong codes. Ask for a new one.", false
	case len(code) != 6 || !auth.VerifyPassword(code, hash):
		return "Wrong code", true
	}
	return "", false
}

func (s *Server) handleRegisterVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Code  string `json:"code"`
	}
	if !s.authRequest(w, r, &req) {
		return
	}
	ctx := r.Context()
	reg, err := s.database.GetRegistration(ctx, auth.NormalizeLogin(req.Email))
	if err != nil {
		fail(w, http.StatusInternalServerError, "Verification failed")
		return
	}
	if reg == nil {
		fail(w, http.StatusNotFound, "No sign-up is waiting for this email. Sign up again.")
		return
	}
	if msg, wrong := checkCode(req.Code, reg.OTPHash, reg.OTPExpiresAt, reg.OTPAttempts); msg != "" {
		if wrong {
			_ = s.database.RegistrationAttempt(ctx, reg.ID)
		}
		fail(w, http.StatusBadRequest, msg)
		return
	}

	id := auth.NewUserID()
	if err := s.database.CompleteRegistration(ctx, reg, id); err != nil {
		if errors.Is(err, db.ErrEmailTaken) {
			fail(w, http.StatusConflict, "An account with this email already exists. Sign in instead.")
			return
		}
		fail(w, http.StatusInternalServerError, "Verification failed")
		return
	}
	log.Printf("auth: new account %s", id)
	if reg.Email == s.cfg.AuthEmail {
		if _, err := s.ClaimOwner(ctx); err != nil {
			log.Printf("auth: owner %s: %v", reg.Email, err)
		}
	}
	if err := s.signIn(w, r, id); err != nil {
		fail(w, http.StatusInternalServerError, "Your account is ready, but signing in failed. Sign in with your email.")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ok": true, "user": id})
}

// handlePasswordForgot answers the same whether or not the email has an
// account, so it cannot be used to find out who is registered.
func (s *Server) handlePasswordForgot(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if !s.authRequest(w, r, &req) {
		return
	}
	if !s.mail.Configured() {
		fail(w, http.StatusServiceUnavailable, "Password reset is not available: this server cannot send email")
		return
	}
	email := auth.NormalizeLogin(req.Email)
	if !auth.ValidEmail(email) {
		fail(w, http.StatusBadRequest, "Enter a valid email address")
		return
	}
	done := map[string]any{"ok": true, "expires_in_minutes": s.cfg.OTPExpiryMinutes}

	ctx := r.Context()
	u, err := s.database.GetUserByLogin(ctx, email)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start the reset")
		return
	}
	if u == nil {
		writeJSON(w, http.StatusOK, done)
		return
	}
	if cur, err := s.database.GetPasswordReset(ctx, u.ID); err == nil && cur != nil && time.Since(cur.SentAt) < resendAfter {
		writeJSON(w, http.StatusOK, done) // a code was just sent; do not flood the inbox
		return
	}
	code := auth.NewOTP()
	codeHash, err := auth.HashPassword(code)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start the reset")
		return
	}
	expires := time.Now().Add(time.Duration(s.cfg.OTPExpiryMinutes) * time.Minute)
	if err := s.database.SavePasswordReset(ctx, u.ID, codeHash, expires, clientIP(r)); err != nil {
		fail(w, http.StatusInternalServerError, "Failed to start the reset")
		return
	}
	name := ""
	if u.Name != nil {
		name = *u.Name
	}
	if err := s.sendCode(ctx, email, name, code, "password reset"); err != nil {
		log.Printf("auth: sending the reset code failed: %v", err)
		fail(w, http.StatusBadGateway, "Could not send the email. Try again in a minute.")
		return
	}
	writeJSON(w, http.StatusOK, done)
}

func (s *Server) handlePasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if !s.authRequest(w, r, &req) {
		return
	}
	email := auth.NormalizeLogin(req.Email)
	if msg := auth.CheckPassword(req.Password, email); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	ctx := r.Context()
	const noCode = "Wrong or expired code. Ask for a new one."
	u, err := s.database.GetUserByLogin(ctx, email)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Reset failed")
		return
	}
	if u == nil || !auth.ValidEmail(email) {
		fail(w, http.StatusBadRequest, noCode)
		return
	}
	pr, err := s.database.GetPasswordReset(ctx, u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Reset failed")
		return
	}
	if pr == nil {
		fail(w, http.StatusBadRequest, noCode)
		return
	}
	if msg, wrong := checkCode(req.Code, pr.OTPHash, pr.OTPExpiresAt, pr.OTPAttempts); msg != "" {
		if wrong {
			_ = s.database.PasswordResetAttempt(ctx, u.ID)
		}
		fail(w, http.StatusBadRequest, msg)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		fail(w, http.StatusInternalServerError, "Reset failed")
		return
	}
	if err := s.database.CompletePasswordReset(ctx, u.ID, hash); err != nil {
		fail(w, http.StatusInternalServerError, "Reset failed")
		return
	}
	log.Printf("auth: password reset for %s", u.ID)
	if err := s.signIn(w, r, u.ID); err != nil {
		fail(w, http.StatusInternalServerError, "Password changed. Sign in with your new password.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// pruneAuthRequests drops sign-ups and reset requests a day after their code
// expired, so user_registrations only ever holds recent, unverified sign-ups.
func (s *Server) pruneAuthRequests() {
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if n, err := s.database.PruneAuthRequests(ctx); err != nil {
			log.Printf("auth: pruning old sign-ups: %v", err)
		} else if n > 0 {
			log.Printf("auth: removed %d unverified sign-ups", n)
		}
		cancel()
		time.Sleep(time.Hour)
	}
}
