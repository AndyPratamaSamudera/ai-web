package auth

import (
	"strings"
	"testing"
)

func TestCheckNewAccount(t *testing.T) {
	ok := [][2]string{{"andy@example.com", "correct horse"}, {"a.b+tag@mail.co.id", "12345678"}}
	for _, c := range ok {
		if msg := CheckNewAccount(c[0], c[1]); msg != "" {
			t.Errorf("%q/%q refused: %s", c[0], c[1], msg)
		}
	}
	bad := [][2]string{
		{"andy", "12345678"},                     // not an email
		{"andy@localhost", "12345678"},           // no dot in the domain
		{"andy@@example.com", "12345678"},        // two @
		{"an dy@example.com", "12345678"},        // space
		{"andy..x@example.com", "12345678"},      // double dot
		{"Andy@Example.com", "12345678"},         // not normalized
		{"andy@example.com", "short"},            // short password
		{"andy@example.com", "ANDY@example.com"}, // password is the email
	}
	for _, c := range bad {
		if CheckNewAccount(c[0], c[1]) == "" {
			t.Errorf("%q/%q accepted", c[0], c[1])
		}
	}
	if NormalizeLogin("  Andy@Example.COM ") != "andy@example.com" {
		t.Error("NormalizeLogin")
	}
	if id := NewUserID(); !strings.HasPrefix(id, "u_") || strings.Contains(id, "@") || len(id) != 18 {
		t.Errorf("NewUserID = %q", id)
	}
}
