package adapter

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestLocalEndpoint(t *testing.T) {
	cases := map[string]string{
		"http://h:8000":                    "http://h:8000/api/v1/chat/stream",
		"http://h:8000/":                   "http://h:8000/api/v1/chat/stream",
		"http://h:8000/api/v1/chat/rag":    "http://h:8000/api/v1/chat/stream",
		"http://h:8000/api/v1/chat/stream": "http://h:8000/api/v1/chat/stream",
		"http://h:8000/x?mode=general":     "http://h:8000/x/api/v1/chat/stream",
	}
	for in, want := range cases {
		got, _, err := localEndpoint(in)
		if err != nil || got != want {
			t.Errorf("localEndpoint(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	_, opts, _ := localEndpoint("http://h:8000?mode=general&reply_language=en")
	if opts.Get("mode") != "general" || opts.Get("reply_language") != "en" {
		t.Errorf("options not parsed: %v", opts)
	}
}

func TestBuildLocalMessage(t *testing.T) {
	msg, _ := buildLocalMessage("", []ChatMessage{{Role: "user", Content: "hi"}})
	if msg != "hi" {
		t.Errorf("single message = %q", msg)
	}
	msg, _ = buildLocalMessage("", []ChatMessage{
		{Role: "user", Content: "my name is Budi"},
		{Role: "assistant", Content: "Hello Budi"},
		{Role: "user", Content: "what is my name?"},
	})
	if !strings.Contains(msg, "User: my name is Budi") || !strings.HasSuffix(msg, "Current question: what is my name?") {
		t.Errorf("history message = %q", msg)
	}
}

// LOCAL_AI_URL=http://host:8000 go test ./adapter -run TestLocalLive -v
func TestLocalLive(t *testing.T) {
	base := os.Getenv("LOCAL_AI_URL")
	if base == "" {
		t.Skip("LOCAL_AI_URL not set")
	}
	var out strings.Builder
	err := StreamChat(context.Background(), StreamParams{
		Format:  "local",
		BaseURL: base,
		Messages: []ChatMessage{
			{Role: "user", Content: "My name is Budi."},
			{Role: "assistant", Content: "Nice to meet you, Budi."},
			{Role: "user", Content: "What is my name? Answer in one word."},
		},
		OnDelta: func(s string) { out.WriteString(s) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("reply: %s", out.String())
	sample, err := TestModel(context.Background(), "local", base, "", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("test sample: %s", sample)
}
