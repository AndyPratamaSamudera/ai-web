package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteCompletionAsStream(t *testing.T) {
	reply := []byte(`{"id":"c1","created":5,"model":"m","usage":{"total_tokens":9},"choices":[{"index":0,"finish_reason":"tool_calls",` +
		`"message":{"role":"assistant","content":"thinking out loud","tool_calls":[` +
		`{"id":"a","type":"function","function":{"name":"run_shell","arguments":"{\"cmd\":\"ls\"}"},"extra_content":{"google":{"thought_signature":"s"}}}]}}]}`)
	rec := httptest.NewRecorder()
	writeCompletionAsStream(context.Background(), rec, reply, true)

	var content, finish string
	var calls []map[string]any
	var usage bool
	done := false
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		if data == "[DONE]" {
			done = true
			continue
		}
		var c struct {
			Choices []struct {
				Delta struct {
					Content   string           `json:"content"`
					ToolCalls []map[string]any `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			t.Fatalf("bad chunk %q: %v", data, err)
		}
		if len(c.Usage) > 0 {
			usage = true
		}
		for _, ch := range c.Choices {
			content += ch.Delta.Content
			calls = append(calls, ch.Delta.ToolCalls...)
			if ch.FinishReason != nil {
				finish = *ch.FinishReason
			}
		}
	}
	if !done || !usage || content != "thinking out loud" || finish != "tool_calls" {
		t.Fatalf("done=%v usage=%v content=%q finish=%q", done, usage, content, finish)
	}
	if len(calls) != 1 || calls[0]["index"] != float64(0) || calls[0]["extra_content"] == nil {
		t.Fatalf("tool calls: %+v", calls)
	}
}

func TestTextOf(t *testing.T) {
	if got := textOf(json.RawMessage(`"hi"`)); got != "hi" {
		t.Error(got)
	}
	if got := textOf(json.RawMessage(`[{"type":"text","text":"a"},{"type":"image_url"},{"type":"text","text":"b"}]`)); got != "ab" {
		t.Error(got)
	}
}
