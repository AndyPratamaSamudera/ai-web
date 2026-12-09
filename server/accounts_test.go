package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ai-web/auth"
	"ai-web/config"
)

func TestCheckBaseURL(t *testing.T) {
	s := &Server{cfg: &config.Config{}}
	s.ownerID.Store("admin")
	owner := withUser(httptest.NewRequest("GET", "/", nil), "admin")
	other := withUser(httptest.NewRequest("GET", "/", nil), "budi")

	for _, u := range []string{"http://localhost:11434", "http://100.97.96.118:8000", "http://192.168.1.5/v1"} {
		if msg := s.checkBaseURL(owner, u); msg != "" {
			t.Errorf("owner refused %s: %s", u, msg)
		}
		if s.checkBaseURL(other, u) == "" {
			t.Errorf("account allowed %s", u)
		}
	}
	for _, u := range []string{"http://ollama:11434", "https://x.internal/v1", "ftp://api.openai.com", "file:///etc/passwd", "http://[::1]:8080", "http://169.254.169.254/"} {
		if s.checkBaseURL(other, u) == "" {
			t.Errorf("account allowed %s", u)
		}
	}
	for _, u := range []string{"https://api.openai.com/v1", "https://generativelanguage.googleapis.com", "https://openrouter.ai/api/v1", "http://8.8.8.8:80"} {
		if msg := s.checkBaseURL(other, u); msg != "" {
			t.Errorf("account refused %s: %s", u, msg)
		}
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(3, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if !l.allow("ip") {
			t.Fatalf("attempt %d refused", i+1)
		}
	}
	if l.allow("ip") {
		t.Fatal("4th attempt allowed")
	}
	if !l.allow("other") {
		t.Fatal("another IP refused")
	}
	now = now.Add(61 * time.Second)
	if !l.allow("ip") {
		t.Fatal("refused after the window")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/login", nil)
	r.RemoteAddr = "203.0.113.9:5555"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := clientIP(r); got != "203.0.113.9" {
		t.Errorf("direct caller picked its own IP: %s", got)
	}
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7")
	if got := clientIP(r); got != "198.51.100.7" {
		t.Errorf("behind proxy: %s", got)
	}
}

func withUser(r *http.Request, user string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), authCtxKey, &auth.AuthContext{UserID: user}))
}
