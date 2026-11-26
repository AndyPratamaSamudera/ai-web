package adapter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type anthropicSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"` // base64
}

type anthropicContentBlock struct {
	Type   string           `json:"type"`
	Text   string           `json:"text,omitempty"`
	Source *anthropicSource `json:"source,omitempty"`
}

type anthropicMessage struct {
	Role    string                  `json:"role"`
	Content []anthropicContentBlock `json:"content"`
}

type anthropicRequest struct {
	Model       string             `json:"model"`
	MaxTokens   int                `json:"max_tokens"`
	Messages    []anthropicMessage `json:"messages"`
	System      string             `json:"system,omitempty"`
	Stream      bool               `json:"stream"`
	Temperature *float64           `json:"temperature,omitempty"`
}

type anthropicDeltaEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

func streamAnthropic(ctx context.Context, p StreamParams) error {
	cleanBase := strings.TrimRight(p.BaseURL, "/")
	cleanBase = strings.TrimSuffix(cleanBase, "/v1/messages")
	endpoint := cleanBase + "/v1/messages"

	var msgs []anthropicMessage
	for _, m := range p.Messages {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}

		var blocks []anthropicContentBlock
		if m.Content != "" {
			blocks = append(blocks, anthropicContentBlock{
				Type: "text",
				Text: m.Content,
			})
		}

		if m.Role == "user" && len(m.Files) > 0 {
			for _, f := range m.Files {
				if strings.HasPrefix(f.Mime, "image/") && f.Data != "" {
					blocks = append(blocks, anthropicContentBlock{
						Type: "image",
						Source: &anthropicSource{
							Type:      "base64",
							MediaType: f.Mime,
							Data:      f.Data,
						},
					})
				}
			}
		}

		if len(blocks) > 0 {
			msgs = append(msgs, anthropicMessage{
				Role:    m.Role,
				Content: blocks,
			})
		}
	}

	reqBody := anthropicRequest{
		Model:       p.Model,
		MaxTokens:   4096,
		Messages:    msgs,
		System:      p.System,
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
	req.Header.Set("x-api-key", p.ApiKey)
	req.Header.Set("anthropic-version", "2023-06-01")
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
		if event == "message_stop" {
			return
		}
		if event == "content_block_delta" {
			var deltaEv anthropicDeltaEvent
			if err := json.Unmarshal([]byte(data), &deltaEv); err == nil {
				if deltaEv.Delta.Text != "" {
					p.OnDelta(deltaEv.Delta.Text)
				}
			}
		}
	})
}
