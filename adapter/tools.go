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
	"time"
)

// Tool calling goes through each provider's OpenAI-compatible endpoint, so the
// request and the reply keep the OpenAI shape end to end (tools, tool_calls,
// tool messages, and provider extras such as Gemini's thought signatures):
//
//	openai     <base>/chat/completions
//	google     <base without /models>/openai/chat/completions
//	anthropic  <base>/v1/chat/completions
//	local      <server root>/v1/chat/completions   (knowledge-engine, Ollama behind it)

// ToolsEndpoint returns the OpenAI-compatible chat completions URL for a model.
func ToolsEndpoint(format, baseURL string) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "openai":
		if strings.HasSuffix(base, "/chat/completions") {
			return base, nil
		}
		return base + "/chat/completions", nil
	case "google":
		if i := strings.Index(base, "/openai"); i >= 0 {
			return base[:i] + "/openai/chat/completions", nil
		}
		base = strings.TrimSuffix(base, "/models")
		return base + "/openai/chat/completions", nil
	case "anthropic":
		base = strings.TrimSuffix(base, "/v1/messages")
		base = strings.TrimSuffix(base, "/v1")
		return base + "/v1/chat/completions", nil
	case "local":
		u, err := url.Parse(base)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return "", fmt.Errorf("invalid local base URL: %q", baseURL)
		}
		return u.Scheme + "://" + u.Host + "/v1/chat/completions", nil
	}
	return "", fmt.Errorf("unknown model format: %s", format)
}

// LocalToolModel is the model a "local" server is asked for: the base URL's
// tool_model option, else "auto" (the server's default tool model). The
// model's own Provider Model Name names an agent on the RAG side, not an
// Ollama model, so it is not used here.
func LocalToolModel(baseURL string) string {
	if u, err := url.Parse(strings.TrimSpace(baseURL)); err == nil {
		if m := strings.TrimSpace(u.Query().Get("tool_model")); m != "" {
			return m
		}
	}
	return "auto"
}

// CompletionParams is one OpenAI-format request sent to one model.
type CompletionParams struct {
	Format  string
	BaseURL string
	ApiKey  string
	Model   string
	// Body is the caller's request; model and stream are overwritten.
	Body map[string]json.RawMessage
}

// ProviderError is a failed provider reply, kept with its HTTP status so the
// caller can tell rate limits from other failures.
type ProviderError struct {
	Status int
	Msg    string
}

func (e *ProviderError) Error() string { return e.Msg }

// Complete sends a non-streaming OpenAI-format chat completion and returns
// the provider's JSON reply unchanged.
func Complete(ctx context.Context, p CompletionParams) ([]byte, error) {
	endpoint, err := ToolsEndpoint(p.Format, p.BaseURL)
	if err != nil {
		return nil, err
	}
	body := make(map[string]json.RawMessage, len(p.Body)+2)
	for k, v := range p.Body {
		body[k] = v
	}
	model := p.Model
	if strings.EqualFold(p.Format, "local") {
		model = LocalToolModel(p.BaseURL)
	}
	body["model"], _ = json.Marshal(model)
	body["stream"] = json.RawMessage("false")
	delete(body, "stream_options")
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "ai-web/1.0")
	if p.ApiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.ApiKey)
		if strings.EqualFold(p.Format, "anthropic") {
			req.Header.Set("x-api-key", p.ApiKey)
		}
	}

	res, err := sharedClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		return nil, &ProviderError{Status: res.StatusCode, Msg: parseProviderError(res.StatusCode, data)}
	}
	var check struct {
		Choices []json.RawMessage `json:"choices"`
	}
	if json.Unmarshal(data, &check) != nil || len(check.Choices) == 0 {
		return nil, &ProviderError{Status: http.StatusBadGateway, Msg: "provider returned no choices"}
	}
	return data, nil
}

// TestTools asks a model to call a trivial tool and reports whether it did.
func TestTools(ctx context.Context, format, baseURL, apiKey, model string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	body := map[string]json.RawMessage{
		"messages": json.RawMessage(`[{"role":"user","content":"What is the weather in Jakarta? Use the get_weather tool."}]`),
		"tools": json.RawMessage(`[{"type":"function","function":{"name":"get_weather","description":"Get the current weather for a city",` +
			`"parameters":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}}}]`),
	}
	data, err := Complete(ctx, CompletionParams{Format: format, BaseURL: baseURL, ApiKey: apiKey, Model: model, Body: body})
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", errors.New("timeout: no tool-call reply within 60 seconds")
		}
		return "", err
	}
	var r struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &r); err != nil || len(r.Choices) == 0 || len(r.Choices[0].Message.ToolCalls) == 0 {
		return "", errors.New("the model answered without calling the tool")
	}
	fn := r.Choices[0].Message.ToolCalls[0].Function
	return fmt.Sprintf("%s(%s)", fn.Name, fn.Arguments), nil
}
