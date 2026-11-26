package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

type openAIMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type openAIContentPart struct {
	Type     string          `json:"type"`
	Text     string          `json:"text,omitempty"`
	ImageURL *openAIImageURL `json:"image_url,omitempty"`
}

type openAIImageURL struct {
	URL string `json:"url"`
}

type openAIChatRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	Stream      bool            `json:"stream"`
	Temperature *float64        `json:"temperature,omitempty"`
}

type openAIChatChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
}

func streamOpenAI(ctx context.Context, p StreamParams) error {
	endpoint := strings.TrimRight(p.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	var msgs []openAIMessage
	if p.System != "" {
		msgs = append(msgs, openAIMessage{Role: "system", Content: p.System})
	}

	for _, m := range p.Messages {
		var hasImage bool
		var parts []openAIContentPart

		if len(m.Files) > 0 {
			for _, f := range m.Files {
				if strings.HasPrefix(f.Mime, "image/") && f.Data != "" {
					hasImage = true
					break
				}
			}
		}

		if hasImage && m.Role == "user" {
			parts = append(parts, openAIContentPart{Type: "text", Text: m.Content})
			for _, f := range m.Files {
				if strings.HasPrefix(f.Mime, "image/") && f.Data != "" {
					dataURL := fmt.Sprintf("data:%s;base64,%s", f.Mime, f.Data)
					parts = append(parts, openAIContentPart{
						Type:     "image_url",
						ImageURL: &openAIImageURL{URL: dataURL},
					})
				}
			}
			msgs = append(msgs, openAIMessage{Role: m.Role, Content: parts})
		} else {
			msgs = append(msgs, openAIMessage{Role: m.Role, Content: m.Content})
		}
	}

	reqBody := openAIChatRequest{
		Model:       p.Model,
		Messages:    msgs,
		Stream:      true,
		Temperature: p.Temperature,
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
	req.Header.Set("Authorization", "Bearer "+p.ApiKey)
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
		if data == "[DONE]" {
			return
		}
		var chunk openAIChatChunk
		if err := json.Unmarshal([]byte(data), &chunk); err == nil {
			if len(chunk.Choices) > 0 {
				delta := chunk.Choices[0].Delta.Content
				if delta != "" {
					p.OnDelta(delta)
				}
			}
		}
	})
}
