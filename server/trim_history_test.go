package server

import (
	"testing"

	"ai-web/adapter"
)

func TestTrimHistory(t *testing.T) {
	h := []adapter.ChatMessage{
		{Role: "user", Content: "u1"}, {Role: "assistant", Content: "a1"},
		{Role: "user", Content: "u2"}, {Role: "assistant", Content: "a2"},
		{Role: "user", Content: "u3"}, {Role: "assistant", Content: "a3"},
	}
	if got := trimHistory(h, 10); len(got) != 6 {
		t.Fatalf("short history must be untouched, got %d", len(got))
	}
	got := trimHistory(h, 3) // last 3 = a2,u3,a3 -> drop leading assistant
	if len(got) != 2 || got[0].Content != "u3" {
		t.Fatalf("unexpected trim: %+v", got)
	}
	if got := trimHistory(h, 0); len(got) != 0 {
		t.Fatalf("limit 0 must drop history, got %d", len(got))
	}
}
