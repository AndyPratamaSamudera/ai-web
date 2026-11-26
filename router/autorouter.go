package router

import (
	"context"
	"fmt"
	"strings"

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

func ResolveAutoModel(ctx context.Context, database *db.DB, capability string) (*db.Model, error) {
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
       AND (m.api_key IS NOT NULL AND m.api_key <> '')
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

	if len(models) == 0 {
		return nil, nil
	}

	// 1. A model that supports the specific capability
	for _, m := range models {
		for _, c := range m.Capabilities {
			if strings.EqualFold(c, capability) {
				return &m, nil
			}
		}
	}

	// 2. Fallback: a model that supports text
	for _, m := range models {
		for _, c := range m.Capabilities {
			if strings.EqualFold(c, "text") {
				return &m, nil
			}
		}
	}

	// 3. Fallback: the first model
	return &models[0], nil
}
