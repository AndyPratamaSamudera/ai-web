package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ai-web/adapter"
	"ai-web/auth"
	"ai-web/config"
	"ai-web/db"
	"ai-web/mailer"
	"ai-web/router"
)

type Server struct {
	cfg           *config.Config
	database      *db.DB
	staticFS      fs.FS
	reloadClients map[chan struct{}]bool
	reloadMu      sync.Mutex
	authLimit     *limiter
	mail          *mailer.Mailer
	ownerID       atomic.Value // string: the account whose email is AUTH_EMAIL; "" until it signs up
}

func New(cfg *config.Config, database *db.DB, staticFS fs.FS) *Server {
	s := &Server{
		cfg:           cfg,
		database:      database,
		staticFS:      staticFS,
		reloadClients: make(map[chan struct{}]bool),
		authLimit:     newLimiter(10, 10*time.Minute),
		mail: &mailer.Mailer{
			URL:    cfg.EmailAPIURL,
			Sender: cfg.EmailSender, SenderPassword: cfg.EmailSenderPassword,
			HTTP: &http.Client{Timeout: 25 * time.Second},
		},
	}
	s.startDevWatcher()
	go s.pruneAuthRequests()
	return s
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// API routes
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/register", s.handleRegister)
	mux.HandleFunc("/api/register/resend", s.handleRegisterResend)
	mux.HandleFunc("/api/register/verify", s.handleRegisterVerify)
	mux.HandleFunc("/api/password/forgot", s.handlePasswordForgot)
	mux.HandleFunc("/api/password/reset", s.handlePasswordReset)
	mux.HandleFunc("/api/auth-config", s.handleAuthConfig)
	mux.HandleFunc("/api/logout", s.handleLogout)
	mux.HandleFunc("/api/me", s.withAuth(s.handleMe))
	mux.HandleFunc("/api/health", s.withAuth(s.handleHealth))

	mux.HandleFunc("/api/models/test", s.withAuth(s.handleModelTest))
	mux.HandleFunc("/api/models", s.withAuth(s.handleModels))
	mux.HandleFunc("/api/models/", s.withAuth(s.handleModelItem))

	mux.HandleFunc("/api/chats", s.withAuth(s.handleChats))
	mux.HandleFunc("/api/chats/", s.withAuth(s.handleChatRouting))

	mux.HandleFunc("/api/api-keys", s.withAuth(s.handleApiKeys))
	mux.HandleFunc("/api/api-keys/", s.withAuth(s.handleApiKeyItem))

	mux.HandleFunc("/api/chat", s.withAuth(s.handleChatStream))

	// OpenAI-compatible API with tool calling (Fleet, aider, opencode, ...)
	mux.HandleFunc("/v1/chat/completions", s.withAuth(s.handleOpenAIChat))
	mux.HandleFunc("/v1/models", s.withAuth(s.handleOpenAIModels))

	// Dev Live Reload SSE
	mux.HandleFunc("/api/dev/events", s.handleDevEvents)

	// Static & Pages
	mux.HandleFunc("/", s.handleStatic)

	return mux
}

// ===== Auth Middleware =====

type contextKey string

const authCtxKey contextKey = "authCtx"

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authCtx, err := auth.Authenticate(r.Context(), s.database, r, s.cfg.SessionTTLHours)
		if err != nil || authCtx == nil {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"error": "Not logged in",
				"code":  "UNAUTHORIZED",
			})
			return
		}

		ctx := context.WithValue(r.Context(), authCtxKey, authCtx)
		next(w, r.WithContext(ctx))
	}
}

func getAuthCtx(r *http.Request) *auth.AuthContext {
	if v, ok := r.Context().Value(authCtxKey).(*auth.AuthContext); ok {
		return v
	}
	return nil
}

// userOf is the account the request acts for (signed in, or by API key).
func userOf(r *http.Request) string { return getAuthCtx(r).UserID }

// owner is the owner account's ID, "" while there is none.
func (s *Server) owner() string {
	id, _ := s.ownerID.Load().(string)
	return id
}

func (s *Server) isOwner(r *http.Request) bool {
	id := s.owner()
	return id != "" && userOf(r) == id
}

// ClaimOwner makes the account whose email is AUTH_EMAIL the owner, and moves
// the single-user data from before accounts to it. ok is false while that
// account does not exist; it is called again when it signs up.
func (s *Server) ClaimOwner(ctx context.Context) (ok bool, err error) {
	if s.cfg.AuthEmail == "" {
		return false, nil
	}
	u, err := s.database.GetUserByLogin(ctx, s.cfg.AuthEmail)
	if err != nil || u == nil {
		return false, err
	}
	s.ownerID.Store(u.ID)
	adopted, err := s.database.AdoptLegacyAccounts(ctx, u.ID)
	for _, old := range adopted {
		log.Printf("auth: moved the models, chats and API keys of %q to the owner", old)
	}
	return true, err
}

// providerCtx is the context to call AI providers with: other accounts may
// only reach public addresses, so their Base URL cannot reach this server's
// own network. The owner may use local models (Ollama, the local AI box).
func (s *Server) providerCtx(r *http.Request) context.Context {
	if s.isOwner(r) {
		return r.Context()
	}
	return adapter.PublicOnly(r.Context())
}

// checkBaseURL refuses, for accounts other than the owner, a Base URL that is
// not http(s) or names a local host. Hostnames resolving to private addresses
// are refused later, when the model is called.
func (s *Server) checkBaseURL(r *http.Request, raw string) string {
	if s.isOwner(r) {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "Base URL must start with http:// or https://"
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); (ip != nil && !adapter.IsPublicIP(ip)) || host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || !strings.Contains(host, ".") && ip == nil {
		return "Base URL must be a public address; local and private network addresses are only allowed for the server owner"
	}
	return ""
}

// ===== Handlers: Auth =====

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}

	var req struct {
		Email    string `json:"email"`    // an email address, or the owner's username
		Username string `json:"username"` // older clients
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid data format"})
		return
	}

	if !s.authLimit.allow(clientIP(r)) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "Too many attempts. Try again in a few minutes."})
		return
	}

	login := auth.NormalizeLogin(req.Email)
	if login == "" {
		login = auth.NormalizeLogin(req.Username) // older clients
	}
	if !strings.Contains(login, "@") {
		login = "" // every account signs in with its email
	}
	u, err := s.database.GetUserByLogin(r.Context(), login)
	if err != nil || u == nil || !auth.VerifyPassword(req.Password, u.PasswordHash) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Invalid email or password"})
		return
	}

	token, _, err := auth.CreateSession(r.Context(), s.database, u.ID, s.cfg.SessionTTLHours)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Failed to create session"})
		return
	}

	auth.SetSessionCookie(w, token, s.cfg.SessionTTLHours*3600, s.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "user": u.ID})
}

// handleAuthConfig tells the sign-in page whether it may offer sign-up and
// "Forgot password": both need email to be set up.
func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"registration":  s.cfg.AllowRegistration && s.mail.Configured(),
		"passwordReset": s.mail.Configured(),
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}

	if token := auth.ExtractSessionToken(r); token != "" {
		_ = s.database.DestroySession(r.Context(), token)
	}

	auth.ClearSessionCookie(w, s.cfg.CookieSecure)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	authCtx := getAuthCtx(r)
	display, email := authCtx.UserID, "" // shown in the sidebar: the name, else the email
	if u, err := s.database.GetUser(r.Context(), authCtx.UserID); err == nil && u != nil {
		if u.Email != nil {
			display, email = *u.Email, *u.Email
		}
		if u.Name != nil && *u.Name != "" {
			display = *u.Name
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":      authCtx.UserID,
		"display":   display,
		"email":     email,
		"owner":     s.owner() != "" && authCtx.UserID == s.owner(),
		"apiKey":    authCtx.ApiKeyName,
		"publicUrl": s.cfg.PublicURL,
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	mCount, err := s.database.Health(r.Context(), userOf(r))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	cleanURL := s.cfg.DatabaseURL
	if atIdx := strings.Index(cleanURL, "@"); atIdx != -1 {
		if colIdx := strings.Index(cleanURL, "://"); colIdx != -1 {
			cleanURL = cleanURL[:colIdx+3] + "***:***" + cleanURL[atIdx:]
		}
	}

	database := map[string]any{"connected": true, "models": mCount}
	if s.isOwner(r) {
		database["url"] = cleanURL
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "database": database})
}

// ===== Handlers: Models =====

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		models, err := s.database.ListModels(r.Context(), userOf(r))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if models == nil {
			models = []db.Model{}
		}
		writeJSON(w, http.StatusOK, models)

	case http.MethodPost:
		var req struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			Vendor       string   `json:"vendor"`
			Capabilities []string `json:"capabilities"`
			Priority     int      `json:"priority"`
			Description  string   `json:"description"`
			Color        string   `json:"color"`
			ApiFormat    string   `json:"api_format"`
			ApiKey       string   `json:"api_key"`
			BaseURL      string   `json:"base_url"`
			ApiModel     *string  `json:"api_model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid payload format"})
			return
		}

		id := strings.ToLower(strings.TrimSpace(req.ID))
		name := strings.TrimSpace(req.Name)
		baseURL := strings.TrimSpace(req.BaseURL)
		apiKey := strings.TrimSpace(req.ApiKey)

		apiFormat := strings.ToLower(strings.TrimSpace(req.ApiFormat))
		if !adapter.ValidFormat(apiFormat) {
			apiFormat = "openai"
		}

		if id == "" || name == "" || baseURL == "" || (apiKey == "" && adapter.RequiresKey(apiFormat)) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id, name, base_url, and api_key are required"})
			return
		}
		if id == "auto" || strings.ToLower(name) == "auto" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The name or ID 'auto' is reserved for Auto-Routing"})
			return
		}
		if msg := s.checkBaseURL(r, baseURL); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}

		caps := req.Capabilities
		if len(caps) == 0 {
			caps = []string{"text"}
		}

		color := req.Color
		if color == "" {
			color = "#6366f1"
		}

		vendor := strings.TrimSpace(req.Vendor)
		if vendor == "" {
			vendor = "Custom"
		}

		prio := req.Priority
		if prio <= 0 {
			prio = 10
		}

		m := &db.Model{
			UserID:       userOf(r),
			ID:           id,
			Name:         name,
			Vendor:       vendor,
			Capabilities: caps,
			Priority:     prio,
			Description:  strings.TrimSpace(req.Description),
			Color:        color,
			ApiFormat:    apiFormat,
			ApiKey:       apiKey,
			BaseURL:      baseURL,
			ApiModel:     req.ApiModel,
		}

		if err := s.database.CreateModel(r.Context(), m); err != nil {
			if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "23505") {
				writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("Model ID '%s' already exists", id)})
				return
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		m.HasKey = apiKey != ""
		writeJSON(w, http.StatusCreated, m)

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleModelTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}

	var req struct {
		ID        string `json:"id"`
		ApiFormat string `json:"api_format"`
		BaseURL   string `json:"base_url"`
		ApiKey    string `json:"api_key"`
		ApiModel  string `json:"api_model"`
		Tools     bool   `json:"tools"` // also check that the model can call tools
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Invalid payload format"})
		return
	}

	apiKey := strings.TrimSpace(req.ApiKey)
	baseURL := strings.TrimSpace(req.BaseURL)
	apiFormat := strings.TrimSpace(req.ApiFormat)
	apiModel := strings.TrimSpace(req.ApiModel)

	if apiKey == "" && req.ID != "" {
		if cur, _ := s.database.GetModel(r.Context(), userOf(r), req.ID); cur != nil {
			apiKey = cur.ApiKey
			if baseURL == "" {
				baseURL = cur.BaseURL
			}
			if apiFormat == "" {
				apiFormat = cur.ApiFormat
			}
			if apiModel == "" && cur.ApiModel != nil {
				apiModel = *cur.ApiModel
			}
		}
	}

	// Like the chat path: an empty Provider Model Name means the Model ID.
	if apiModel == "" {
		apiModel = strings.TrimSpace(req.ID)
	}

	if baseURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "Base URL (endpoint) is required"})
		return
	}
	if apiFormat == "" {
		apiFormat = "openai"
	}
	if apiKey == "" && adapter.RequiresKey(apiFormat) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "API key is required"})
		return
	}
	if msg := s.checkBaseURL(r, baseURL); msg != "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": msg})
		return
	}

	sample, err := adapter.TestModel(s.providerCtx(r), apiFormat, baseURL, apiKey, apiModel)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	if !req.Tools {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sample": sample})
		return
	}
	call, err := adapter.TestTools(s.providerCtx(r), apiFormat, baseURL, apiKey, apiModel)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "sample": sample, "error": "Tool calling failed: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sample": sample, "toolCall": call})
}

func (s *Server) handleModelItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/models/")
	id = strings.TrimSpace(id)
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid model ID"})
		return
	}

	switch r.Method {
	case http.MethodPatch:
		var req struct {
			ID           string   `json:"id"`
			Name         string   `json:"name"`
			Vendor       string   `json:"vendor"`
			Capabilities []string `json:"capabilities"`
			Priority     int      `json:"priority"`
			Description  string   `json:"description"`
			Color        string   `json:"color"`
			ApiFormat    string   `json:"api_format"`
			ApiKey       *string  `json:"api_key"`
			BaseURL      string   `json:"base_url"`
			ApiModel     *string  `json:"api_model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid payload format"})
			return
		}

		current, err := s.database.GetModel(r.Context(), userOf(r), id)
		if err != nil || current == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Model not found"})
			return
		}

		newID := current.ID
		if req.ID != "" {
			newID = strings.ToLower(strings.TrimSpace(req.ID))
		}
		if newID == "auto" || strings.ToLower(req.Name) == "auto" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "The name or ID 'auto' is reserved for Auto-Routing"})
			return
		}

		apiKey := current.ApiKey
		if req.ApiKey != nil && strings.TrimSpace(*req.ApiKey) != "" {
			apiKey = strings.TrimSpace(*req.ApiKey)
		}

		name := current.Name
		if req.Name != "" {
			name = strings.TrimSpace(req.Name)
		}

		baseURL := current.BaseURL
		if req.BaseURL != "" {
			baseURL = strings.TrimSpace(req.BaseURL)
		}

		apiFormat := current.ApiFormat
		if req.ApiFormat != "" {
			apiFormat = strings.ToLower(strings.TrimSpace(req.ApiFormat))
			if !adapter.ValidFormat(apiFormat) {
				apiFormat = "openai"
			}
		}

		caps := current.Capabilities
		if len(req.Capabilities) > 0 {
			caps = req.Capabilities
		}

		vendor := current.Vendor
		if req.Vendor != "" {
			vendor = strings.TrimSpace(req.Vendor)
		}

		prio := current.Priority
		if req.Priority > 0 {
			prio = req.Priority
		}

		color := current.Color
		if req.Color != "" {
			color = req.Color
		}

		desc := current.Description
		if req.Description != "" {
			desc = strings.TrimSpace(req.Description)
		}

		apiModel := current.ApiModel
		if req.ApiModel != nil {
			apiModel = req.ApiModel
		}

		if msg := s.checkBaseURL(r, baseURL); msg != "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}

		updatedModel := &db.Model{
			UserID:       userOf(r),
			ID:           newID,
			Name:         name,
			Vendor:       vendor,
			Capabilities: caps,
			Priority:     prio,
			Description:  desc,
			Color:        color,
			ApiFormat:    apiFormat,
			ApiKey:       apiKey,
			BaseURL:      baseURL,
			ApiModel:     apiModel,
		}

		if err := s.database.UpdateModel(r.Context(), current.ID, updatedModel); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		updatedModel.HasKey = apiKey != ""
		writeJSON(w, http.StatusOK, updatedModel)

	case http.MethodDelete:
		if err := s.database.DeleteModel(r.Context(), userOf(r), id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Model not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

// ===== Handlers: Chats & Messages =====

func (s *Server) handleChats(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		chats, err := s.database.ListChats(r.Context(), userOf(r))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if chats == nil {
			chats = []db.Chat{}
		}
		writeJSON(w, http.StatusOK, chats)

	case http.MethodPost:
		var req struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		id := req.ID
		if id == "" {
			id = fmt.Sprintf("%d-%d", time.Now().UnixNano(), time.Now().Nanosecond()%1000)
		}
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = "New conversation"
		}
		if len(title) > 200 {
			title = title[:200]
		}

		chat, err := s.database.UpsertChat(r.Context(), userOf(r), id, title)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusCreated, chat)

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleChatRouting(w http.ResponseWriter, r *http.Request) {
	pathRest := strings.TrimPrefix(r.URL.Path, "/api/chats/")
	parts := strings.Split(pathRest, "/")
	chatID := parts[0]
	if chatID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid chat ID"})
		return
	}

	// /api/chats/:id/messages
	if len(parts) >= 2 && parts[1] == "messages" {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}

		bodyBytes, err := io.ReadAll(r.Body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Failed to read request body"})
			return
		}

		type msgItem struct {
			Role  string          `json:"role"`
			Text  string          `json:"text"`
			Model *string         `json:"model"`
			Files json.RawMessage `json:"files"`
		}

		var payload struct {
			Title    string          `json:"title"`
			Messages []msgItem       `json:"messages"`
			Role     string          `json:"role"`
			Text     string          `json:"text"`
			Model    *string         `json:"model"`
			Files    json.RawMessage `json:"files"`
		}
		_ = json.Unmarshal(bodyBytes, &payload)

		chatTitle := payload.Title
		if chatTitle == "" {
			chatTitle = "New conversation"
		}
		_, _ = s.database.UpsertChat(r.Context(), userOf(r), chatID, chatTitle)

		var items []msgItem
		if len(payload.Messages) > 0 {
			items = payload.Messages
		} else if payload.Role != "" {
			items = append(items, msgItem{
				Role:  payload.Role,
				Text:  payload.Text,
				Model: payload.Model,
				Files: payload.Files,
			})
		}

		var inserted []db.Message
		for _, item := range items {
			if item.Role != "user" && item.Role != "assistant" {
				continue
			}
			m, err := s.database.CreateMessage(r.Context(), userOf(r), chatID, item.Role, item.Text, item.Model, item.Files)
			if err == nil && m != nil {
				inserted = append(inserted, *m)
			}
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"inserted": len(inserted),
			"messages": inserted,
		})
		return
	}

	// /api/chats/:id
	switch r.Method {
	case http.MethodGet:
		detail, err := s.database.GetChatDetail(r.Context(), userOf(r), chatID)
		if err != nil || detail == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Chat not found"})
			return
		}
		writeJSON(w, http.StatusOK, detail)

	case http.MethodPatch:
		var req struct {
			Title string `json:"title"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		title := strings.TrimSpace(req.Title)
		if title == "" {
			title = "New conversation"
		}
		if len(title) > 200 {
			title = title[:200]
		}
		c, err := s.database.UpdateChatTitle(r.Context(), userOf(r), chatID, title)
		if err != nil || c == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Chat not found"})
			return
		}
		writeJSON(w, http.StatusOK, c)

	case http.MethodDelete:
		if err := s.database.DeleteChat(r.Context(), userOf(r), chatID); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "Chat not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

// ===== Handlers: API Keys =====

func (s *Server) handleApiKeys(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		keys, err := s.database.ListApiKeys(r.Context(), userOf(r))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		if keys == nil {
			keys = []db.ApiKey{}
		}
		writeJSON(w, http.StatusOK, keys)

	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		k, rawKey, err := auth.CreateApiKey(r.Context(), s.database, userOf(r), req.Name)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"id":         k.ID,
			"name":       k.Name,
			"raw_key":    rawKey,
			"key_prefix": k.KeyPrefix,
			"created_at": k.CreatedAt,
		})

	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
	}
}

func (s *Server) handleApiKeyItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/api-keys/")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid API key ID"})
		return
	}

	if r.Method == http.MethodDelete {
		if err := s.database.DeleteApiKey(r.Context(), userOf(r), id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "API key not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}

	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
}

// ===== Handlers: Chat Stream (SSE) =====

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
		return
	}

	var req struct {
		Model          string                `json:"model"`
		System         string                `json:"system"`
		Messages       []adapter.ChatMessage `json:"messages"`
		Temperature    *float64              `json:"temperature"`
		ConversationID string                `json:"conversationId"`
		ConversationId string                `json:"conversation_id"`
		// Store=false: answer without saving a conversation (callers that keep
		// their own history, e.g. Fleet using ai-web as a model provider).
		Store *bool `json:"store"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid chat data format"})
		return
	}

	// ----- Conversation persistence (for curl / bots) -----
	// - conversationId given    -> load its history, append the new messages, save the reply.
	// - API key, no id given    -> start a new conversation and return its id.
	// - Web UI session, no id   -> stateless (the web UI stores messages itself).
	convID := strings.TrimSpace(req.ConversationID)
	if convID == "" {
		convID = strings.TrimSpace(req.ConversationId)
	}
	authCtx := getAuthCtx(r)
	persist := convID != "" || (authCtx != nil && authCtx.IsApiKey)
	if req.Store != nil && !*req.Store {
		persist = false
	}

	var newMessages []adapter.ChatMessage
	convTitle := ""
	if persist {
		if len(convID) > 100 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "conversationId is too long (max 100 characters)"})
			return
		}
		if len(req.Messages) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "messages must not be empty"})
			return
		}
		if convID == "" {
			convID = newChatID()
		}

		newMessages = req.Messages
		var history []adapter.ChatMessage
		if detail, err := s.database.GetChatDetail(r.Context(), userOf(r), convID); err == nil && detail != nil {
			convTitle = detail.Title
			for _, m := range detail.Messages {
				if (m.Role == "user" || m.Role == "assistant") && strings.TrimSpace(m.Text) != "" {
					history = append(history, adapter.ChatMessage{Role: m.Role, Content: m.Text})
				}
			}
		}
		if convTitle == "" {
			convTitle = titleFromMessages(newMessages)
		}
		history = trimHistory(history, s.cfg.HistoryLimit)
		req.Messages = append(history, newMessages...)
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Streaming is not supported by this server"})
		return
	}

	// Build an ordered candidate list. If the first model fails before it
	// streams anything (rate limit, quota, outage), the next one answers.
	capability, reason := router.DetectCapability(req.Messages)
	modelID := strings.TrimSpace(req.Model)
	autoRouted := modelID == "" || strings.EqualFold(modelID, "auto")
	if autoRouted {
		modelID = ""
	} else {
		m, err := s.database.GetModel(r.Context(), userOf(r), modelID)
		if err != nil || m == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": fmt.Sprintf("Model '%s' not found", modelID)})
			return
		}
		if m.BaseURL == "" || (!m.HasKey && adapter.RequiresKey(m.ApiFormat)) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
				"error": fmt.Sprintf("Model '%s' has no Base URL or API key", m.Name),
			})
			return
		}
		modelID = m.ID // the request may name the model by display name
	}
	candidates, err := router.ResolveCandidates(r.Context(), s.database, userOf(r), capability, modelID)
	if err != nil || len(candidates) == 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "No active model with a Base URL and API key in the database",
			"hint":  "Add a model from the Models menu before starting a chat.",
		})
		return
	}
	if !autoRouted && candidates[0].ID != modelID {
		// The requested model is in cooldown; still try it first since it was asked for.
		for i := range candidates {
			if candidates[i].ID == modelID {
				picked := candidates[i]
				candidates = append(candidates[:i:i], candidates[i+1:]...)
				candidates = append([]db.Model{picked}, candidates...)
				break
			}
		}
	}

	// Setup SSE headers (unbuffered, zero delay)
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	if persist {
		w.Header().Set("X-Conversation-Id", convID)
	}

	// Send an initial comment so the connection is responsive immediately
	fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	sendSSE := func(event string, data any) {
		b, _ := json.Marshal(data)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(b))
		flusher.Flush()
	}

	if persist {
		sendSSE("conversation", map[string]string{"conversationId": convID})
	}

	var (
		fullContent     strings.Builder
		chosenModel     *db.Model
		targetModelName string
		failures        []string
	)
	for i := range candidates {
		m := &candidates[i]
		apiModel := m.ID
		if m.ApiModel != nil && *m.ApiModel != "" {
			apiModel = *m.ApiModel
		}
		if autoRouted || i > 0 {
			sendSSE("route", map[string]any{
				"capability": capability,
				"reason":     reason,
				"modelId":    m.ID,
				"modelName":  m.Name,
				"fallback":   i > 0,
			})
		}

		streamed := false
		err := adapter.StreamChat(s.providerCtx(r), adapter.StreamParams{
			Format:      m.ApiFormat,
			BaseURL:     m.BaseURL,
			ApiKey:      m.ApiKey,
			Model:       apiModel,
			Messages:    req.Messages,
			System:      req.System,
			Temperature: req.Temperature,
			OnDelta: func(chunk string) {
				streamed = true
				fullContent.WriteString(chunk)
				sendSSE("delta", map[string]string{"text": chunk})
			},
		})
		if err == nil && strings.TrimSpace(fullContent.String()) == "" {
			err = fmt.Errorf("empty reply")
		}
		if err == nil {
			router.MarkHealthy(router.Key(*m))
			chosenModel, targetModelName = m, apiModel
			break
		}
		if r.Context().Err() != nil {
			return // client went away
		}
		failures = append(failures, fmt.Sprintf("%s: %v", m.Name, err))
		router.MarkFailed(router.Key(*m), cooldownFor(err))
		log.Printf("chat: model %s failed (%v)", m.Name, err)
		if streamed {
			// Part of the answer already reached the client; switching models
			// now would produce a garbled reply, so stop here.
			sendSSE("error", map[string]string{"error": err.Error()})
			return
		}
	}
	if chosenModel == nil {
		sendSSE("error", map[string]string{"error": "All models failed: " + strings.Join(failures, " | ")})
		return
	}

	doneData := map[string]any{
		"text":       fullContent.String(),
		"model":      targetModelName,
		"modelName":  chosenModel.Name,
		"autoRouted": autoRouted,
		"fallbacks":  len(failures),
	}
	if autoRouted {
		doneData["reason"] = reason
	}
	if persist {
		if err := s.saveConversationTurn(userOf(r), convID, convTitle, newMessages, fullContent.String(), chosenModel.Name); err != nil {
			doneData["saveError"] = err.Error()
		}
		doneData["conversationId"] = convID
	}
	sendSSE("done", doneData)
}

const rateLimitCooldown = 2 * time.Minute

// cooldownFor decides how long a failed model is skipped: longer for rate
// limits / quota, shorter for other errors.
func cooldownFor(err error) time.Duration {
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "http 429"), strings.Contains(msg, "rate limit"),
		strings.Contains(msg, "quota"), strings.Contains(msg, "resource_exhausted"):
		return rateLimitCooldown
	case strings.Contains(msg, "http 401"), strings.Contains(msg, "http 403"), strings.Contains(msg, "http 404"):
		return 10 * time.Minute
	default:
		return 30 * time.Second
	}
}

// saveConversationTurn stores the new user message(s) and the assistant reply.
// It uses its own context so the turn is still saved if the client disconnects
// right after the stream ends.
func (s *Server) saveConversationTurn(userID, convID, title string, userMsgs []adapter.ChatMessage, reply, modelName string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if _, err := s.database.UpsertChat(ctx, userID, convID, title); err != nil {
		return fmt.Errorf("failed to save conversation: %w", err)
	}
	for _, m := range userMsgs {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if _, err := s.database.CreateMessage(ctx, userID, convID, m.Role, m.Content, nil, nil); err != nil {
			return fmt.Errorf("failed to save message: %w", err)
		}
	}
	model := modelName
	if _, err := s.database.CreateMessage(ctx, userID, convID, "assistant", reply, &model, nil); err != nil {
		return fmt.Errorf("failed to save reply: %w", err)
	}
	return nil
}

// trimHistory keeps only the last 'limit' messages, dropping a leading
// assistant message so the context still starts with a user turn.
func trimHistory(history []adapter.ChatMessage, limit int) []adapter.ChatMessage {
	if len(history) <= limit {
		return history
	}
	history = history[len(history)-limit:]
	for len(history) > 0 && history[0].Role != "user" {
		history = history[1:]
	}
	return history
}

func newChatID() string {
	now := time.Now()
	return fmt.Sprintf("%d-%d", now.UnixNano(), now.Nanosecond()%1000)
}

func titleFromMessages(msgs []adapter.ChatMessage) string {
	for _, m := range msgs {
		if m.Role == "user" {
			t := strings.Join(strings.Fields(m.Content), " ")
			if t == "" {
				continue
			}
			if r := []rune(t); len(r) > 60 {
				t = string(r[:60]) + "…"
			}
			return t
		}
	}
	return "API conversation"
}

// ===== Static File Handling =====

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	reqPath := path.Clean(r.URL.Path)

	authCtx, _ := auth.Authenticate(r.Context(), s.database, r, s.cfg.SessionTTLHours)
	isLoggedIn := authCtx != nil

	// Redirect logic
	if reqPath == "/login.html" && isLoggedIn {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	isPublic := reqPath == "/login.html" ||
		reqPath == "/welcome.html" ||
		strings.HasPrefix(reqPath, "/css/login.css") ||
		strings.HasPrefix(reqPath, "/css/brand.css") ||
		strings.HasPrefix(reqPath, "/css/welcome.css") ||
		strings.HasPrefix(reqPath, "/js/login.js") ||
		strings.HasPrefix(reqPath, "/js/orb.js") ||
		strings.HasPrefix(reqPath, "/img/") ||
		strings.HasPrefix(reqPath, "/favicon.ico")

	if !isPublic && !isLoggedIn {
		// Visitors who are not signed in see the landing page at "/";
		// every other private path still goes to the sign-in page.
		if reqPath != "/" {
			http.Redirect(w, r, "/login.html", http.StatusFound)
			return
		}
		reqPath = "/welcome.html"
	}

	if reqPath == "/" {
		reqPath = "/index.html"
	}

	filePath := strings.TrimPrefix(reqPath, "/")

	// Dev mode: serve straight from disk without caching when the static folder exists
	if s.cfg.StaticDir != "" {
		localPath := filepath.Join(s.cfg.StaticDir, filePath)
		if fi, err := os.Stat(localPath); err == nil && !fi.IsDir() {
			w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
			w.Header().Set("Pragma", "no-cache")
			w.Header().Set("Expires", "0")
			http.ServeFile(w, r, localPath)
			return
		}
	}

	// Fallback to embedded filesystem
	if s.staticFS != nil {
		data, err := fs.ReadFile(s.staticFS, path.Join("static", filePath))
		if err == nil {
			ext := path.Ext(filePath)
			switch ext {
			case ".html":
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
			case ".css":
				w.Header().Set("Content-Type", "text/css; charset=utf-8")
			case ".js":
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			case ".svg":
				w.Header().Set("Content-Type", "image/svg+xml")
			case ".json":
				w.Header().Set("Content-Type", "application/json")
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}

	http.NotFound(w, r)
}

// ===== Dev Mode Live Reload =====

func (s *Server) handleDevEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming not supported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	fmt.Fprintf(w, ": connected\n\n")
	flusher.Flush()

	clientCh := make(chan struct{}, 1)
	s.reloadMu.Lock()
	s.reloadClients[clientCh] = true
	s.reloadMu.Unlock()

	defer func() {
		s.reloadMu.Lock()
		delete(s.reloadClients, clientCh)
		s.reloadMu.Unlock()
	}()

	notify := r.Context().Done()
	for {
		select {
		case <-notify:
			return
		case <-clientCh:
			fmt.Fprintf(w, "data: reload\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) startDevWatcher() {
	if s.cfg.StaticDir == "" {
		return
	}

	fmt.Printf("[dev] Dev mode enabled — watching static files in: %s\n", s.cfg.StaticDir)
	go func() {
		lastMod := make(map[string]time.Time)
		_ = filepath.Walk(s.cfg.StaticDir, func(p string, info os.FileInfo, err error) error {
			if err == nil && !info.IsDir() {
				lastMod[p] = info.ModTime()
			}
			return nil
		})

		ticker := time.NewTicker(300 * time.Millisecond)
		defer ticker.Stop()

		for range ticker.C {
			changed := false
			_ = filepath.Walk(s.cfg.StaticDir, func(p string, info os.FileInfo, err error) error {
				if err == nil && !info.IsDir() {
					prev, ok := lastMod[p]
					if !ok || info.ModTime().After(prev) {
						lastMod[p] = info.ModTime()
						changed = true
					}
				}
				return nil
			})

			if changed {
				fmt.Println("[dev] Static file change detected → sending reload signal to browser")
				s.reloadMu.Lock()
				for ch := range s.reloadClients {
					select {
					case ch <- struct{}{}:
					default:
					}
				}
				s.reloadMu.Unlock()
			}
		}
	}()
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}
