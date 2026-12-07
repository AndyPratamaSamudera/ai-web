package adapter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToolsEndpoint(t *testing.T) {
	cases := []struct{ format, base, want string }{
		{"openai", "https://api.groq.com/openai/v1", "https://api.groq.com/openai/v1/chat/completions"},
		{"openai", "https://x/v1/chat/completions", "https://x/v1/chat/completions"},
		{"google", "https://generativelanguage.googleapis.com/v1beta/models", "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"},
		{"google", "https://generativelanguage.googleapis.com/v1beta/openai/", "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"},
		{"anthropic", "https://api.anthropic.com", "https://api.anthropic.com/v1/chat/completions"},
		{"anthropic", "https://api.anthropic.com/v1/messages", "https://api.anthropic.com/v1/chat/completions"},
		{"local", "http://100.97.96.118:8000?mode=general", "http://100.97.96.118:8000/v1/chat/completions"},
		{"local", "http://h:8000/api/v1/chat/stream", "http://h:8000/v1/chat/completions"},
	}
	for _, c := range cases {
		got, err := ToolsEndpoint(c.format, c.base)
		if err != nil || got != c.want {
			t.Errorf("%s %s: got %q, %v; want %q", c.format, c.base, got, err, c.want)
		}
	}
	if _, err := ToolsEndpoint("nope", "http://x"); err == nil {
		t.Error("unknown format should fail")
	}
}

func TestLocalToolModel(t *testing.T) {
	if m := LocalToolModel("http://h:8000?mode=general"); m != "auto" {
		t.Errorf("got %q", m)
	}
	if m := LocalToolModel("http://h:8000?tool_model=qwen2.5:3b"); m != "qwen2.5:3b" {
		t.Errorf("got %q", m)
	}
}

func TestCompletePassesToolsThrough(t *testing.T) {
	var got map[string]json.RawMessage
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		w.Write([]byte(`{"id":"x","choices":[{"index":0,"finish_reason":"tool_calls","message":{"role":"assistant","content":null,` +
			`"tool_calls":[{"id":"c1","type":"function","function":{"name":"f","arguments":"{}"},"extra_content":{"google":{"thought_signature":"sig"}}}]}}]}`))
	}))
	defer srv.Close()

	body := map[string]json.RawMessage{
		"model":          json.RawMessage(`"auto"`),
		"stream":         json.RawMessage(`true`),
		"stream_options": json.RawMessage(`{"include_usage":true}`),
		"messages":       json.RawMessage(`[{"role":"user","content":"hi"}]`),
		"tools":          json.RawMessage(`[{"type":"function","function":{"name":"f"}}]`),
	}
	data, err := Complete(context.Background(), CompletionParams{Format: "openai", BaseURL: srv.URL, ApiKey: "k", Model: "gpt-oss-120b", Body: body})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer k" || string(got["model"]) != `"gpt-oss-120b"` || string(got["stream"]) != "false" {
		t.Fatalf("auth=%q model=%s stream=%s", auth, got["model"], got["stream"])
	}
	if _, ok := got["stream_options"]; ok {
		t.Error("stream_options must be dropped for a non-streaming call")
	}
	if !strings.Contains(string(got["tools"]), `"name":"f"`) {
		t.Errorf("tools not passed: %s", got["tools"])
	}
	if !strings.Contains(string(data), "thought_signature") {
		t.Error("provider extras must reach the caller unchanged")
	}
	if string(body["model"]) != `"auto"` {
		t.Error("the caller's body must not be modified")
	}
}

func TestCompleteErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "limited") {
			w.WriteHeader(http.StatusTooManyRequests)
			w.Write([]byte(`{"error":{"message":"slow down"}}`))
			return
		}
		w.Write([]byte(`{"choices":[]}`))
	}))
	defer srv.Close()
	body := map[string]json.RawMessage{"messages": json.RawMessage(`[]`)}

	_, err := Complete(context.Background(), CompletionParams{Format: "openai", BaseURL: srv.URL + "/limited", Body: body})
	pe, ok := err.(*ProviderError)
	if !ok || pe.Status != 429 || !strings.Contains(pe.Msg, "HTTP 429") {
		t.Fatalf("got %v", err)
	}
	if _, err := Complete(context.Background(), CompletionParams{Format: "openai", BaseURL: srv.URL, Body: body}); err == nil {
		t.Fatal("a reply without choices must fail so the next model is tried")
	}
}
