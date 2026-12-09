package router

import (
	"strings"
	"testing"
	"time"

	"ai-web/db"
)

func ids(ms []db.Model) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

func TestRankCandidatesFallbackOrder(t *testing.T) {
	models := []db.Model{
		{ID: "a", Capabilities: []string{"text"}},
		{ID: "b", Capabilities: []string{"vision", "text"}},
		{ID: "c", Capabilities: []string{"embedding"}},
		{ID: "d", Capabilities: []string{"text"}},
	}
	now := time.Now()
	got := ids(RankCandidates(models, "vision", "", now))
	want := []string{"b", "a", "d", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// Preferred model goes first; a rate-limited model goes last.
	MarkFailed(Key(models[0]), time.Minute)
	defer MarkHealthy(Key(models[0]))
	got = ids(RankCandidates(models, "text", "d", now))
	want = []string{"d", "b", "c", "a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// Cooldown expires.
	if InCooldown(Key(models[0]), now.Add(2*time.Minute)) {
		t.Fatal("cooldown should have expired")
	}
}

func TestWithCapabilityAndPreferFirst(t *testing.T) {
	ms := []db.Model{
		{ID: "gemini", Capabilities: []string{"text", "tools"}},
		{ID: "local", Capabilities: []string{"text"}},
		{ID: "groq", Capabilities: []string{"text", "Tools"}},
	}
	join := func(m []db.Model) string { return strings.Join(ids(m), ",") }
	if got := join(WithCapability(ms, "tools")); got != "gemini,groq" {
		t.Errorf("WithCapability: %s", got)
	}
	if got := join(PreferFirst(ms, "groq")); got != "groq,gemini,local" {
		t.Errorf("PreferFirst: %s", got)
	}
	if got := join(PreferFirst(ms, "missing")); got != "gemini,local,groq" {
		t.Errorf("PreferFirst missing: %s", got)
	}
	if join(ms) != "gemini,local,groq" {
		t.Error("input must not change")
	}
}
