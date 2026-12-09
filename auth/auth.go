package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"ai-web/db"
	"golang.org/x/crypto/scrypt"
)

const CookieName = "aihub_session"

type AuthContext struct {
	UserID     string
	IsApiKey   bool
	ApiKeyName string
}

// NormalizeLogin lowercases and trims what is typed at sign-in or sign-up
// (an email address, or the owner's username).
func NormalizeLogin(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

var emailRe = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$`)

// ValidEmail reports whether a normalized email address looks deliverable.
func ValidEmail(email string) bool {
	return len(email) <= 254 && emailRe.MatchString(email) && !strings.Contains(email, "..")
}

// CheckNewAccount says what is wrong with an email and password chosen at
// sign-up, or "" when both are fine. The email must be normalized.
func CheckNewAccount(email, password string) string {
	switch {
	case !ValidEmail(email):
		return "Enter a valid email address"
	case len(password) < 8:
		return "Password: at least 8 characters"
	case len(password) > 200:
		return "Password: at most 200 characters"
	case strings.EqualFold(password, email):
		return "Password must not be the same as the email address"
	}
	return ""
}

// NewUserID is the internal ID of an account made at sign-up. It never
// contains "@", so it cannot be mistaken for an email address at sign-in.
func NewUserID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "u_" + hex.EncodeToString(b)
}

func HashPassword(plain string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := scrypt.Key([]byte(plain), salt, 16384, 8, 1, 64)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("scrypt$%s$%s", hex.EncodeToString(salt), hex.EncodeToString(key)), nil
}

func VerifyPassword(plain, stored string) bool {
	if stored == "" {
		return false
	}
	parts := strings.Split(stored, "$")
	if len(parts) != 3 || parts[0] != "scrypt" {
		return false
	}
	salt, err := hex.DecodeString(parts[1])
	if err != nil {
		return false
	}
	expected, err := hex.DecodeString(parts[2])
	if err != nil {
		return false
	}
	actual, err := scrypt.Key([]byte(plain), salt, 16384, 8, 1, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(expected, actual) == 1
}

func EnsureOwner(ctx context.Context, database *db.DB, username, password string) error {
	if password == "" {
		return errors.New("AUTH_PASSWORD is not set in .env")
	}

	u, err := database.GetUser(ctx, username)
	if err != nil {
		return fmt.Errorf("failed to check user: %w", err)
	}

	if u == nil {
		hash, err := HashPassword(password)
		if err != nil {
			return err
		}
		if err := database.UpsertUser(ctx, username, hash); err != nil {
			return fmt.Errorf("failed to create owner user: %w", err)
		}
		return nil
	}

	// Update the hash if the password in .env has changed
	if !VerifyPassword(password, u.PasswordHash) {
		hash, err := HashPassword(password)
		if err != nil {
			return err
		}
		if err := database.UpsertUser(ctx, username, hash); err != nil {
			return fmt.Errorf("failed to update password: %w", err)
		}
		_ = database.DeleteUserSessions(ctx, username)
	}

	return nil
}

func CreateSession(ctx context.Context, database *db.DB, userID string, ttlHours int) (string, time.Time, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", time.Time{}, err
	}
	token := hex.EncodeToString(bytes)
	expiresAt := time.Now().Add(time.Duration(ttlHours) * time.Hour)

	if err := database.CreateSession(ctx, token, userID, expiresAt); err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

func HashApiKey(rawKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawKey)))
	return hex.EncodeToString(sum[:])
}

// CreateApiKey makes an API key that acts for the account userID.
func CreateApiKey(ctx context.Context, database *db.DB, userID, name string) (*db.ApiKey, string, error) {
	idBytes := make([]byte, 8)
	_, _ = rand.Read(idBytes)
	id := "key_" + hex.EncodeToString(idBytes)

	secBytes := make([]byte, 24)
	_, _ = rand.Read(secBytes)
	rawKey := "aih_" + hex.EncodeToString(secBytes)

	keyHash := HashApiKey(rawKey)
	keyPrefix := rawKey[:10] + "..."

	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		cleanName = "API Key"
	}
	if len(cleanName) > 120 {
		cleanName = cleanName[:120]
	}

	k, err := database.CreateApiKey(ctx, userID, id, cleanName, keyHash, keyPrefix)
	if err != nil {
		return nil, "", err
	}
	return k, rawKey, nil
}

func ExtractApiKey(r *http.Request) string {
	if k := r.Header.Get("Api-Key"); k != "" {
		return strings.TrimSpace(k)
	}
	if k := r.Header.Get("X-Api-Key"); k != "" {
		return strings.TrimSpace(k)
	}
	authHdr := r.Header.Get("Authorization")
	if authHdr != "" {
		parts := strings.Fields(authHdr)
		if len(parts) == 2 && (strings.EqualFold(parts[0], "Bearer") || strings.EqualFold(parts[0], "ApiKey")) {
			return strings.TrimSpace(parts[1])
		}
	}
	return ""
}

func ExtractSessionToken(r *http.Request) string {
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie == nil {
		return ""
	}
	return cookie.Value
}

func Authenticate(ctx context.Context, database *db.DB, r *http.Request, ttlHours int) (*AuthContext, error) {
	if rawKey := ExtractApiKey(r); rawKey != "" {
		hash := HashApiKey(rawKey)
		k, err := database.VerifyApiKey(ctx, hash)
		if err != nil {
			return nil, err
		}
		if k != nil {
			return &AuthContext{
				UserID:     k.UserID,
				IsApiKey:   true,
				ApiKeyName: k.Name,
			}, nil
		}
	}

	if token := ExtractSessionToken(r); token != "" {
		sess, err := database.GetSession(ctx, token, ttlHours)
		if err != nil {
			return nil, err
		}
		if sess != nil {
			return &AuthContext{
				UserID:   sess.UserID,
				IsApiKey: false,
			}, nil
		}
	}

	return nil, nil
}

func SetSessionCookie(w http.ResponseWriter, token string, maxAgeSeconds int, secure bool) {
	cookie := &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAgeSeconds,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	}
	http.SetCookie(w, cookie)
}

func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	SetSessionCookie(w, "", -1, secure)
}
