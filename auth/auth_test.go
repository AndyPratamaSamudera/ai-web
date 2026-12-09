package auth

import "testing"

func TestCheckNewAccount(t *testing.T) {
	ok := [][2]string{{"andy", "correct horse"}, {"a.b-c_9", "12345678"}}
	for _, c := range ok {
		if msg := CheckNewAccount(c[0], c[1]); msg != "" {
			t.Errorf("%q/%q refused: %s", c[0], c[1], msg)
		}
	}
	bad := [][2]string{
		{"ab", "12345678"},             // too short
		{"Andy", "12345678"},           // not normalized
		{"-andy", "12345678"},          // starts with a dash
		{"an dy", "12345678"},          // space
		{"andy", "short"},              // short password
		{"andypratama", "AndyPratama"}, // password is the username
	}
	for _, c := range bad {
		if CheckNewAccount(c[0], c[1]) == "" {
			t.Errorf("%q/%q accepted", c[0], c[1])
		}
	}
	if NormalizeUsername("  Andy ") != "andy" {
		t.Error("NormalizeUsername")
	}
}
