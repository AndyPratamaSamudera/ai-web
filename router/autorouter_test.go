package router

import (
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
	MarkFailed("a", time.Minute)
	defer MarkHealthy("a")
	got = ids(RankCandidates(models, "text", "d", now))
	want = []string{"d", "b", "c", "a"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}

	// Cooldown expires.
	if InCooldown("a", now.Add(2*time.Minute)) {
		t.Fatal("cooldown should have expired")
	}
}
