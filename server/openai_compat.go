package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"ai-web/adapter"
	"ai-web/db"
	"ai-web/router"
)

// OpenAI-compatible API (for Fleet, aider, opencode, ...):
//
//	POST /v1/chat/completions   tools supported; "auto" routes and falls back
//	GET  /v1/models
//
// With tools, only models that have the "tools" capability are tried. Each
// provider is called without streaming; when the client asks for a stream the
// finished reply is sent as SSE chunks. Since nothing reaches the client before
// a model succeeds, any failure can still fall back to the next model.

func openAIError(w http.ResponseWriter, status int, kind, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"message": msg, "type": kind}})
}

func (s *Server) handleOpenAIModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		openAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	models, err := s.database.ListModels(r.Context(), userOf(r))
	if err != nil {
		openAIError(w, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	data := []map[string]any{{"id": "auto", "object": "model", "owned_by": "ai-web"}}
	for _, m := range models {
		data = append(data, map[string]any{
			"id": m.ID, "object": "model", "owned_by": m.Vendor, "name": m.Name, "capabilities": m.Capabilities,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

// textOf returns the plain text of an OpenAI message content (string or parts).
func textOf(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	}
	return ""
}

func hasNonEmpty(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t != "" && t != "null" && t != "[]"
}

func (s *Server) handleOpenAIChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		openAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "method not allowed")
		return
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&body); err != nil {
		openAIError(w, http.StatusBadRequest, "invalid_request_error", "body must be a JSON object")
		return
	}
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(body["messages"], &messages); err != nil || len(messages) == 0 {
		openAIError(w, http.StatusBadRequest, "invalid_request_error", "messages is required")
		return
	}
	var modelID string
	_ = json.Unmarshal(body["model"], &modelID)
	var stream bool
	_ = json.Unmarshal(body["stream"], &stream)
	var toolChoice string
	_ = json.Unmarshal(body["tool_choice"], &toolChoice)
	wantsTools := hasNonEmpty(body["tools"]) && toolChoice != "none"

	// Pick the capability: tools when tools are offered, else what the text asks for.
	capability, reason := "tools", "Request offers tools"
	if !wantsTools {
		var chat []adapter.ChatMessage
		for _, m := range messages {
			chat = append(chat, adapter.ChatMessage{Role: m.Role, Content: textOf(m.Content)})
		}
		capability, reason = router.DetectCapability(chat)
	}

	modelID = strings.TrimSpace(modelID)
	autoRouted := modelID == "" || strings.EqualFold(modelID, "auto") || strings.EqualFold(modelID, "default")
	if autoRouted {
		modelID = ""
	} else {
		m, err := s.database.GetModel(r.Context(), userOf(r), modelID)
		if err != nil || m == nil {
			openAIError(w, http.StatusNotFound, "invalid_request_error", fmt.Sprintf("model '%s' not found", modelID))
			return
		}
		modelID = m.ID
	}
	candidates, err := router.ResolveCandidates(r.Context(), s.database, userOf(r), capability, modelID)
	if err != nil {
		openAIError(w, http.StatusInternalServerError, "server_error", err.Error())
		return
	}
	if !autoRouted {
		// A named model is tried first even when it is in cooldown, and even
		// without the Tools capability since the caller asked for it.
		candidates = router.PreferFirst(candidates, modelID)
	}
	if wantsTools {
		named := candidates
		candidates = router.WithCapability(candidates, "tools")
		if !autoRouted && len(named) > 0 && named[0].ID == modelID && !router.HasCapability(named[0], "tools") {
			candidates = append([]db.Model{named[0]}, candidates...)
		}
	}
	if len(candidates) == 0 {
		msg := "no active model with a Base URL and API key"
		if wantsTools {
			msg = "no active model has the Tools capability: tick Tools on a model in the Models menu"
		}
		openAIError(w, http.StatusNotFound, "invalid_request_error", msg)
		return
	}

	var (
		reply    []byte
		chosen   *db.Model
		failures []string
		limited  = true // every failure was a rate limit or quota
	)
	for i := range candidates {
		m := &candidates[i]
		apiModel := m.ID
		if m.ApiModel != nil && *m.ApiModel != "" {
			apiModel = *m.ApiModel
		}
		data, err := adapter.Complete(s.providerCtx(r), adapter.CompletionParams{
			Format: m.ApiFormat, BaseURL: m.BaseURL, ApiKey: m.ApiKey, Model: apiModel, Body: body,
		})
		if err == nil {
			router.MarkHealthy(router.Key(*m))
			reply, chosen = data, m
			break
		}
		if r.Context().Err() != nil {
			return // client went away
		}
		cooldown := cooldownFor(err)
		var pe *adapter.ProviderError
		if !errors.As(err, &pe) || cooldown != rateLimitCooldown {
			limited = false
		}
		router.MarkFailed(router.Key(*m), cooldown)
		failures = append(failures, fmt.Sprintf("%s: %v", m.Name, err))
		log.Printf("v1 chat: model %s failed (%v)", m.Name, err)
	}
	if chosen == nil {
		status, kind := http.StatusBadGateway, "server_error"
		if limited {
			status, kind = http.StatusTooManyRequests, "rate_limit_error"
			w.Header().Set("Retry-After", "120")
		}
		openAIError(w, status, kind, "all models failed: "+strings.Join(failures, " | "))
		return
	}

	w.Header().Set("X-AiWeb-Model", chosen.ID)
	w.Header().Set("X-AiWeb-Route", fmt.Sprintf("%s; %s; fallbacks=%d", capability, reason, len(failures)))
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(reply)
		return
	}
	var includeUsage bool
	var so struct {
		IncludeUsage bool `json:"include_usage"`
	}
	if json.Unmarshal(body["stream_options"], &so) == nil {
		includeUsage = so.IncludeUsage
	}
	writeCompletionAsStream(r.Context(), w, reply, includeUsage)
}

// writeCompletionAsStream sends a finished chat.completion as OpenAI SSE chunks.
func writeCompletionAsStream(ctx context.Context, w http.ResponseWriter, reply []byte, includeUsage bool) {
	var c struct {
		ID      string          `json:"id"`
		Created int64           `json:"created"`
		Model   string          `json:"model"`
		Usage   json.RawMessage `json:"usage"`
		Choices []struct {
			Index        int    `json:"index"`
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          *string          `json:"content"`
				ReasoningContent string           `json:"reasoning_content"`
				ToolCalls        []map[string]any `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	_ = json.Unmarshal(reply, &c)
	if c.ID == "" {
		c.ID = fmt.Sprintf("chatcmpl-aiweb-%d", time.Now().UnixNano())
	}
	if c.Created == 0 {
		c.Created = time.Now().Unix()
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	chunk := func(index int, delta map[string]any, finish any) map[string]any {
		return map[string]any{
			"id": c.ID, "object": "chat.completion.chunk", "created": c.Created, "model": c.Model,
			"choices": []map[string]any{{"index": index, "delta": delta, "finish_reason": finish}},
		}
	}
	for _, ch := range c.Choices {
		if ctx.Err() != nil {
			return
		}
		send(chunk(ch.Index, map[string]any{"role": "assistant", "content": ""}, nil))
		if ch.Message.ReasoningContent != "" {
			send(chunk(ch.Index, map[string]any{"reasoning_content": ch.Message.ReasoningContent}, nil))
		}
		if ch.Message.Content != nil && *ch.Message.Content != "" {
			send(chunk(ch.Index, map[string]any{"content": *ch.Message.Content}, nil))
		}
		if len(ch.Message.ToolCalls) > 0 {
			for i, tc := range ch.Message.ToolCalls {
				tc["index"] = i
			}
			send(chunk(ch.Index, map[string]any{"tool_calls": ch.Message.ToolCalls}, nil))
		}
		finish := ch.FinishReason
		if finish == "" {
			finish = "stop"
		}
		send(chunk(ch.Index, map[string]any{}, finish))
	}
	if includeUsage && hasNonEmpty(c.Usage) {
		send(map[string]any{
			"id": c.ID, "object": "chat.completion.chunk", "created": c.Created, "model": c.Model,
			"choices": []any{}, "usage": c.Usage,
		})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}
