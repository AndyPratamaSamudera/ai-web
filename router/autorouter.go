package router

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"ai-web/adapter"
	"ai-web/db"
)

// textHints maps a capability to keywords that suggest it in the user's message.
// Indonesian keywords are kept alongside English ones so detection works in both languages.
var textHints = map[string][]string{
	"vision": {"image", "photo", "picture", "look", "analyze image", "gambar", "foto", "lihat", "analisis gambar", "gambarnya"},
	"audio":  {"audio", "voice", "recording", "transcript", "transcribe", "song", "music", "podcast", "rekaman", "suara", "transkrip", "lagu", "musik"},
	"video":  {"video", "movie", "clip", "footage", "youtube", "film", "klip", "rekaman video"},
	"code":   {"kode", "code", "program", "script", "debug", "function", "error", "bug", "compile", "golang", "python", "rust", "javascript", "sql"},
}

func mimeToCapability(mime string) string {
	mime = strings.ToLower(mime)
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "vision"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	default:
		return "document"
	}
}

func DetectCapability(messages []adapter.ChatMessage) (capability string, reason string) {
	// 1. Check file attachments on the last user message
	for i := len(messages) - 1; i >= 0; i-- {
		m := messages[i]
		if len(m.Files) > 0 {
			for _, f := range m.Files {
				cap := mimeToCapability(f.Mime)
				return cap, fmt.Sprintf("Detected %s from file attachments (%d file(s))", cap, len(m.Files))
			}
		}
	}

	// 2. Analyze keywords in the last user message
	var lastUserText string
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			lastUserText = strings.ToLower(messages[i].Content)
			break
		}
	}

	if lastUserText != "" {
		for cap, words := range textHints {
			for _, w := range words {
				if strings.Contains(lastUserText, w) {
					return cap, fmt.Sprintf("Detected %s from text analysis", cap)
				}
			}
		}
	}

	return "text", "General text"
}

// ResolveCandidates returns every usable model of the account (Base URL +
// API key) ordered by how well it fits: preferredID first, then models
// supporting the capability, then text models, then the rest. Models that
// recently failed (rate limit, outage) are moved to the back, so callers can
// walk the list and fall back to the next model when one fails.
func ResolveCandidates(ctx context.Context, database *db.DB, userID, capability, preferredID string) ([]db.Model, error) {
	models, err := database.UsableModels(ctx, userID)
	if err != nil {
		return nil, err
	}
	return RankCandidates(models, capability, preferredID, time.Now()), nil
}

// HasCapability reports whether a model lists the capability (case-insensitive).
func HasCapability(m db.Model, capability string) bool {
	for _, c := range m.Capabilities {
		if strings.EqualFold(c, capability) {
			return true
		}
	}
	return false
}

// WithCapability keeps only the models that have the capability, in order.
func WithCapability(models []db.Model, capability string) []db.Model {
	var out []db.Model
	for _, m := range models {
		if HasCapability(m, capability) {
			out = append(out, m)
		}
	}
	return out
}

// PreferFirst moves the model with the given ID to the front, if present.
func PreferFirst(models []db.Model, id string) []db.Model {
	for i := range models {
		if models[i].ID == id {
			out := make([]db.Model, 0, len(models))
			out = append(out, models[i])
			out = append(out, models[:i]...)
			return append(out, models[i+1:]...)
		}
	}
	return models
}

// RankCandidates orders models (already sorted by priority) for fallback.
func RankCandidates(models []db.Model, capability, preferredID string, now time.Time) []db.Model {
	rank := func(m db.Model) int {
		switch {
		case preferredID != "" && m.ID == preferredID:
			return 0
		case HasCapability(m, capability):
			return 1
		case HasCapability(m, "text"):
			return 2
		default:
			return 3
		}
	}
	out := make([]db.Model, len(models))
	copy(out, models)
	sort.SliceStable(out, func(i, j int) bool {
		ci, cj := InCooldown(Key(out[i]), now), InCooldown(Key(out[j]), now)
		if ci != cj {
			return !ci // healthy models first
		}
		return rank(out[i]) < rank(out[j])
	})
	return out
}

// ===== Cooldown for failing models =====

// Key names a model in the cooldown list: model IDs are only unique within
// an account, and one account's rate limit says nothing about another's keys.
func Key(m db.Model) string { return m.UserID + "/" + m.ID }

var (
	cooldownMu    sync.Mutex
	cooldownUntil = map[string]time.Time{}
)

// MarkFailed puts a model in cooldown so the next requests try other models
// first instead of waiting on a provider that is rate limited or down.
func MarkFailed(key string, d time.Duration) {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	cooldownUntil[key] = time.Now().Add(d)
}

// MarkHealthy clears a model's cooldown after a successful reply.
func MarkHealthy(key string) {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	delete(cooldownUntil, key)
}

func InCooldown(key string, now time.Time) bool {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	until, ok := cooldownUntil[key]
	if !ok {
		return false
	}
	if now.After(until) {
		delete(cooldownUntil, key)
		return false
	}
	return true
}
