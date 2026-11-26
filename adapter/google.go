package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inline_data,omitempty"`
}

type geminiInlineData struct {
	MimeType string `json:"mime_type"`
	Data     string `json:"data"` // base64
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

type geminiRequest struct {
	Contents          []geminiContent   `json:"contents"`
	SystemInstruction *geminiContent    `json:"system_instruction,omitempty"`
	GenerationConfig  *geminiGenConfig  `json:"generationConfig,omitempty"`
}

type geminiGenConfig struct {
	Temperature *float64 `json:"temperature,omitempty"`
}

type geminiChunk struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
}

func streamGoogle(ctx context.Context, p StreamParams) error {
	cleanBase := strings.TrimRight(p.BaseURL, "/")
	endpoint := fmt.Sprintf("%s/%s:streamGenerateContent?alt=sse&key=%s",
		cleanBase,
		url.PathEscape(p.Model),
		url.QueryEscape(p.ApiKey),
	)

	var contents []geminiContent
	for _, m := range p.Messages {
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}

		var parts []geminiPart
		if m.Content != "" {
			parts = append(parts, geminiPart{Text: m.Content})
		}

		if m.Role == "user" && len(m.Files) > 0 {
			for _, f := range m.Files {
				if f.Mime != "" && f.Data != "" {
					parts = append(parts, geminiPart{
						InlineData: &geminiInlineData{
							MimeType: f.Mime,
							Data:     f.Data,
						},
					})
				}
			}
		}

		if len(parts) > 0 {
			contents = append(contents, geminiContent{
				Role:  role,
				Parts: parts,
			})
		}
	}

	reqBody := geminiRequest{
		Contents: contents,
	}

	if p.System != "" {
		reqBody.SystemInstruction = &geminiContent{
			Parts: []geminiPart{{Text: p.System}},
		}
	}

	if p.Temperature != nil {
		reqBody.GenerationConfig = &geminiGenConfig{
			Temperature: p.Temperature,
		}
	}

	bodyBytes, err := json.Marshal(reqBody)
	if err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", p.ApiKey)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "ai-web/1.0")

	res, err := sharedClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode >= 400 {
		errBytes, _ := io.ReadAll(res.Body)
		return errors.New(parseProviderError(res.StatusCode, errBytes))
	}

	return parseSSEStream(res.Body, func(event, data string) {
		var chunk geminiChunk
		if err := json.Unmarshal([]byte(data), &chunk); err == nil {
			if len(chunk.Candidates) > 0 {
				for _, part := range chunk.Candidates[0].Content.Parts {
					if part.Text != "" {
						p.OnDelta(part.Text)
					}
				}
			}
		}
	})
}
