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
	"strconv"
	"strings"
)

// Format "local": a self-hosted RAG / agent server exposing
//
//	POST /api/v1/chat/stream  (SSE: event "token" -> {"content": "..."})
//	POST /api/v1/chat/rag     (JSON: {"answer": "..."})
//
// The Base URL may be the server root (http://host:8000) or either endpoint.
// Request options are passed as query parameters on the Base URL, e.g.
//
//	http://100.97.96.118:8000?mode=general&reply_language=en&agent_id=...
//
// Supported options: mode, reply_language, agent_id, top_k, source_id, language.
// The API key is optional; when set it is sent as a Bearer token.

const localStreamPath = "/api/v1/chat/stream"

// Messages before the current question that are folded into the prompt, since
// the endpoint takes a single message rather than a message list.
const (
	localMaxHistory     = 10
	localMaxHistoryRune = 2000
)

type localChatRequest struct {
	Message       string  `json:"message"`
	Mode          *string `json:"mode,omitempty"`
	ReplyLanguage *string `json:"reply_language,omitempty"`
	AgentID       *string `json:"agent_id,omitempty"`
	TopK          *int    `json:"top_k,omitempty"`
	SourceID      *string `json:"source_id,omitempty"`
	Language      *string `json:"language,omitempty"`
	ImageBase64   *string `json:"image_base64,omitempty"`
	ImageName     *string `json:"image_name,omitempty"`
}

func localEndpoint(baseURL string) (string, url.Values, error) {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", nil, fmt.Errorf("invalid local base URL: %q", baseURL)
	}
	opts := u.Query()
	u.RawQuery = ""
	u.Fragment = ""

	path := strings.TrimRight(u.Path, "/")
	path = strings.TrimSuffix(path, "/rag")
	path = strings.TrimSuffix(path, "/stream")
	path = strings.TrimSuffix(path, "/api/v1/chat")
	u.Path = path + localStreamPath
	return u.String(), opts, nil
}

func optString(v url.Values, key string) *string {
	s := strings.TrimSpace(v.Get(key))
	if s == "" {
		return nil
	}
	return &s
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// buildLocalMessage turns the chat history into the single prompt the endpoint
// expects: the latest user message, prefixed by recent turns as context.
func buildLocalMessage(system string, msgs []ChatMessage) (string, *FileAttachment) {
	last := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			last = i
			break
		}
	}
	if last < 0 {
		return "", nil
	}

	var image *FileAttachment
	for i := range msgs[last].Files {
		f := &msgs[last].Files[i]
		if strings.HasPrefix(f.Mime, "image/") && f.Data != "" {
			image = f
			break
		}
	}

	question := msgs[last].Content
	history := msgs[:last]
	if len(history) > localMaxHistory {
		history = history[len(history)-localMaxHistory:]
	}

	var b strings.Builder
	if strings.TrimSpace(system) != "" {
		b.WriteString("Instructions: ")
		b.WriteString(strings.TrimSpace(system))
		b.WriteString("\n\n")
	}
	wroteHistory := false
	for _, m := range history {
		text := strings.TrimSpace(m.Content)
		if text == "" || (m.Role != "user" && m.Role != "assistant") {
			continue
		}
		if !wroteHistory {
			b.WriteString("Conversation so far:\n")
			wroteHistory = true
		}
		role := "User"
		if m.Role == "assistant" {
			role = "Assistant"
		}
		fmt.Fprintf(&b, "%s: %s\n", role, truncateRunes(text, localMaxHistoryRune))
	}
	if b.Len() == 0 {
		return question, image
	}
	b.WriteString("\nCurrent question: ")
	b.WriteString(question)
	return b.String(), image
}

func streamLocal(ctx context.Context, p StreamParams) error {
	endpoint, opts, err := localEndpoint(p.BaseURL)
	if err != nil {
		return err
	}

	message, image := buildLocalMessage(p.System, p.Messages)
	if strings.TrimSpace(message) == "" {
		return errors.New("no user message to send")
	}

	reqBody := localChatRequest{
		Message:       message,
		Mode:          optString(opts, "mode"),
		ReplyLanguage: optString(opts, "reply_language"),
		AgentID:       optString(opts, "agent_id"),
		SourceID:      optString(opts, "source_id"),
		Language:      optString(opts, "language"),
	}
	if s := optString(opts, "top_k"); s != nil {
		if n, err := strconv.Atoi(*s); err == nil {
			reqBody.TopK = &n
		}
	}
	if image != nil {
		data := image.Data
		reqBody.ImageBase64 = &data
		name := image.Name
		if name == "" {
			name = "image"
		}
		reqBody.ImageName = &name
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
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "ai-web/1.0")
	if key := strings.TrimSpace(p.ApiKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}

	res, err := sharedClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()

	if res.StatusCode >= 400 {
		errBytes, _ := io.ReadAll(res.Body)
		return errors.New(parseProviderError(res.StatusCode, errBytes))
	}

	var streamErr error
	err = parseSSEStream(res.Body, func(event, data string) {
		switch event {
		case "token":
			var t struct {
				Content string `json:"content"`
			}
			if json.Unmarshal([]byte(data), &t) == nil && t.Content != "" {
				p.OnDelta(t.Content)
			}
		case "error":
			var e struct {
				Error   string `json:"error"`
				Message string `json:"message"`
				Detail  string `json:"detail"`
			}
			_ = json.Unmarshal([]byte(data), &e)
			msg := e.Error
			if msg == "" {
				msg = e.Message
			}
			if msg == "" {
				msg = e.Detail
			}
			if msg == "" {
				msg = truncateRunes(data, 200)
			}
			streamErr = errors.New("local AI error: " + msg)
		}
	})
	if streamErr != nil {
		return streamErr
	}
	return err
}
