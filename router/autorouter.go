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

// ResolveAutoModel returns the best usable model for a capability.
func ResolveAutoModel(ctx context.Context, database *db.DB, capability string) (*db.Model, error) {
	models, err := ResolveCandidates(ctx, database, capability, "")
	if err != nil || len(models) == 0 {
		return nil, err
	}
	return &models[0], nil
}

// ResolveCandidates returns every usable model (Base URL + API key) ordered
// by how well it fits: preferredID first, then models supporting the
// capability, then text models, then the rest. Models that recently failed
// (rate limit, outage) are moved to the back, so callers can walk the list
// and fall back to the next model when one fails.
func ResolveCandidates(ctx context.Context, database *db.DB, capability, preferredID string) ([]db.Model, error) {
	models, err := loadUsableModels(ctx, database)
	if err != nil {
		return nil, err
	}
	return RankCandidates(models, capability, preferredID, time.Now()), nil
}

func loadUsableModels(ctx context.Context, database *db.DB) ([]db.Model, error) {
	query := `
    SELECT m.id, m.name, m.vendor, m.capabilities, m.priority,
           COALESCE(m.description, ''), COALESCE(m.color, '#6b7280'),
           COALESCE(m.api_format, 'openai'), COALESCE(m.base_url, ''),
           COALESCE(m.api_key, ''), m.api_model,
           (m.api_key IS NOT NULL AND m.api_key <> '') AS has_key,
           p.name AS provider_name, m.created_at
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     WHERE (m.base_url IS NOT NULL AND m.base_url <> '')
       AND ((m.api_key IS NOT NULL AND m.api_key <> '') OR m.api_format = 'local')
     ORDER BY m.priority ASC, array_length(m.capabilities, 1) ASC
	`
	rows, err := database.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []db.Model
	for rows.Next() {
		var m db.Model
		err := rows.Scan(
			&m.ID, &m.Name, &m.Vendor, &m.Capabilities, &m.Priority,
			&m.Description, &m.Color, &m.ApiFormat, &m.BaseURL,
			&m.ApiKey, &m.ApiModel, &m.HasKey, &m.ProviderName, &m.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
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
		ci, cj := InCooldown(out[i].ID, now), InCooldown(out[j].ID, now)
		if ci != cj {
			return !ci // healthy models first
		}
		return rank(out[i]) < rank(out[j])
	})
	return out
}

// ===== Cooldown for failing models =====

var (
	cooldownMu    sync.Mutex
	cooldownUntil = map[string]time.Time{}
)

// MarkFailed puts a model in cooldown so the next requests try other models
// first instead of waiting on a provider that is rate limited or down.
func MarkFailed(modelID string, d time.Duration) {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	cooldownUntil[modelID] = time.Now().Add(d)
}

// MarkHealthy clears a model's cooldown after a successful reply.
func MarkHealthy(modelID string) {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	delete(cooldownUntil, modelID)
}

func InCooldown(modelID string, now time.Time) bool {
	cooldownMu.Lock()
	defer cooldownMu.Unlock()
	until, ok := cooldownUntil[modelID]
	if !ok {
		return false
	}
	if now.After(until) {
		delete(cooldownUntil, modelID)
		return false
	}
	return true
}
