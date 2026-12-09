package auth

import (
	"strings"
	"testing"
)

func TestCheckNewAccount(t *testing.T) {
	ok := [][2]string{{"andy@example.com", "correct horse"}, {"a.b+tag@mail.co.id", "12345678"}}
	for _, c := range ok {
		if msg := CheckNewAccount("Andy Pratama Samudera", c[0], c[1]); msg != "" {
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
		if CheckNewAccount("Andy", c[0], c[1]) == "" {
			t.Errorf("%q/%q accepted", c[0], c[1])
		}
	}
	if CheckNewAccount("A", "andy@example.com", "12345678") == "" || CheckNewAccount(strings.Repeat("x", 61), "andy@example.com", "12345678") == "" {
		t.Error("bad name accepted")
	}
	if CleanName("  Andy   Pratama ") != "Andy Pratama" {
		t.Error("CleanName")
	}
	for i := 0; i < 50; i++ {
		if c := NewOTP(); len(c) != 6 || strings.Trim(c, "0123456789") != "" {
			t.Fatalf("NewOTP = %q", c)
		}
	}
	if NormalizeLogin("  Andy@Example.COM ") != "andy@example.com" {
		t.Error("NormalizeLogin")
	}
	if id := NewUserID(); !strings.HasPrefix(id, "u_") || strings.Contains(id, "@") || len(id) != 18 {
		t.Errorf("NewUserID = %q", id)
	}
}
