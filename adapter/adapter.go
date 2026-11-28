package adapter

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type FileAttachment struct {
	Name string `json:"name,omitempty"`
	Mime string `json:"mime"`
	Data string `json:"data"` // base64
}

type ChatMessage struct {
	Role    string           `json:"role"`
	Content string           `json:"content"`
	Files   []FileAttachment `json:"files,omitempty"`
}

type StreamParams struct {
	Format      string
	BaseURL     string
	ApiKey      string
	Model       string
	Messages    []ChatMessage
	System      string
	Temperature *float64
	OnDelta     func(text string)
}

var sharedClient = &http.Client{
	Timeout: 0, // Managed by context
	Transport: &http.Transport{
		MaxIdleConns:        50,
		MaxIdleConnsPerHost: 20,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression: false,
	},
}

func StreamChat(ctx context.Context, p StreamParams) error {
	format := strings.ToLower(strings.TrimSpace(p.Format))
	switch format {
	case "openai":
		return streamOpenAI(ctx, p)
	case "google":
		return streamGoogle(ctx, p)
	case "anthropic":
		return streamAnthropic(ctx, p)
	case "local":
		return streamLocal(ctx, p)
	default:
		return fmt.Errorf("unknown model format: %s", format)
	}
}

// RequiresKey reports whether a format needs an API key. Self-hosted "local"
// servers usually run without one.
func RequiresKey(format string) bool {
	return strings.ToLower(strings.TrimSpace(format)) != "local"
}

// ValidFormat reports whether format is a supported API format.
func ValidFormat(format string) bool {
	switch format {
	case "openai", "google", "anthropic", "local":
		return true
	}
	return false
}

func TestModel(ctx context.Context, format, baseURL, apiKey, model string) (string, error) {
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var firstText strings.Builder
	firstReceived := make(chan struct{})
	var once bool

	testModel := model
	if testModel == "" {
		if strings.ToLower(format) == "google" {
			testModel = "gemini-3.5-flash"
		} else {
			testModel = "gpt-4o-mini"
		}
	}

	errCh := make(chan error, 1)
	go func() {
		err := StreamChat(testCtx, StreamParams{
			Format:  format,
			BaseURL: baseURL,
			ApiKey:  apiKey,
			Model:   testModel,
			Messages: []ChatMessage{
				{Role: "user", Content: "Reply with only the word: OK"},
			},
			OnDelta: func(text string) {
				if !once && strings.TrimSpace(text) != "" {
					once = true
					firstText.WriteString(text)
					close(firstReceived)
				}
			},
		})
		errCh <- err
	}()

	select {
	case <-firstReceived:
		return strings.TrimSpace(firstText.String()), nil
	case err := <-errCh:
		if err != nil {
			return "", err
		}
		sample := strings.TrimSpace(firstText.String())
		if sample == "" {
			sample = "OK"
		}
		return sample, nil
	case <-testCtx.Done():
		return "", errors.New("timeout: provider did not respond within 10 seconds")
	}
}

func parseSSEStream(reader io.Reader, onEvent func(event, data string)) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)

	var currentEvent string
	var currentData strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			// Blank line triggers event dispatch
			if currentData.Len() > 0 {
				onEvent(currentEvent, currentData.String())
				currentEvent = ""
				currentData.Reset()
			}
			continue
		}

		if strings.HasPrefix(line, ":") {
			continue // comment
		}

		if strings.HasPrefix(line, "event:") {
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataVal := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if currentData.Len() > 0 {
				currentData.WriteString("\n")
			}
			currentData.WriteString(dataVal)
		}
	}

	if currentData.Len() > 0 {
		onEvent(currentEvent, currentData.String())
	}

	return scanner.Err()
}

func parseProviderError(statusCode int, body []byte) string {
	raw := strings.TrimSpace(string(body))
	var j struct {
		Error any `json:"error"`
		Msg   any `json:"message"`
	}

	detail := ""
	if err := json.Unmarshal(body, &j); err == nil {
		if j.Error != nil {
			switch v := j.Error.(type) {
			case string:
				detail = v
			case map[string]any:
				if m, ok := v["message"].(string); ok {
					detail = m
				}
			}
		} else if j.Msg != nil {
			if m, ok := j.Msg.(string); ok {
				detail = m
			}
		}
	}

	if detail == "" {
		if len(raw) > 200 {
			detail = raw[:200]
		} else {
			detail = raw
		}
	}

	var hint string
	switch statusCode {
	case 429:
		hint = "Provider quota/rate limit reached."
	case 401, 403:
		hint = "API key rejected by provider."
	case 404:
		hint = "Model not found at provider."
	default:
		if statusCode >= 500 {
			hint = "Provider is having issues."
		}
	}

	if hint != "" {
		return fmt.Sprintf("%s %s (HTTP %d)", hint, detail, statusCode)
	}
	return fmt.Sprintf("%s (HTTP %d)", detail, statusCode)
}
