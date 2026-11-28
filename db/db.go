package db

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DB struct {
	Pool *pgxpool.Pool
}

type Model struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	Vendor         string    `json:"vendor"`
	Capabilities   []string  `json:"capabilities"`
	Priority       int       `json:"priority"`
	Description    string    `json:"description"`
	Color          string    `json:"color"`
	ProviderID     *string   `json:"provider_id,omitempty"`
	ApiModel       *string   `json:"api_model,omitempty"`
	ApiFormat      string    `json:"api_format"`
	ApiKey         string    `json:"api_key,omitempty"`
	HasKey         bool      `json:"has_key"`
	BaseURL        string    `json:"base_url"`
	ProviderName   *string   `json:"provider_name,omitempty"`
	ProviderFormat *string   `json:"provider_format,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

type Chat struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	MessageCount int       `json:"message_count"`
}

type Message struct {
	ID        int64           `json:"id"`
	ChatID    string          `json:"chat_id"`
	Role      string          `json:"role"`
	Text      string          `json:"text"`
	Model     *string         `json:"model,omitempty"`
	Files     json.RawMessage `json:"files"`
	CreatedAt time.Time       `json:"created_at"`
}

type ChatDetail struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  []Message `json:"messages"`
}

type User struct {
	ID           string    `json:"id"`
	PasswordHash string    `json:"password_hash"`
	CreatedAt    time.Time `json:"created_at"`
}

type Session struct {
	Token     string    `json:"token"`
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

type ApiKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

func Connect(ctx context.Context, databaseURL string) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}

	cfg.MaxConns = 15
	cfg.MinConns = 2
	cfg.MaxConnIdleTime = 30 * time.Second
	cfg.MaxConnLifetime = 30 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create database pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	db := &DB{Pool: pool}
	if err := db.InitSchema(ctx); err != nil {
		return nil, fmt.Errorf("failed to initialize schema: %w", err)
	}

	return db, nil
}

func (d *DB) Close() {
	if d.Pool != nil {
		d.Pool.Close()
	}
}

func (d *DB) InitSchema(ctx context.Context) error {
	schema := `
    CREATE TABLE IF NOT EXISTS models (
      id           VARCHAR(64) PRIMARY KEY,
      name         VARCHAR(120) NOT NULL,
      vendor       VARCHAR(80)  NOT NULL,
      capabilities TEXT[]       NOT NULL,
      priority     INT          NOT NULL DEFAULT 10,
      description  TEXT,
      color        VARCHAR(9),
      created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
      provider_id  VARCHAR(64),
      api_model    VARCHAR(160),
      api_format   VARCHAR(20) DEFAULT 'openai'
           CHECK (api_format IN ('openai', 'google', 'anthropic', 'local')),
      api_key      TEXT,
      base_url     VARCHAR(255)
    );

    CREATE TABLE IF NOT EXISTS providers (
      id          VARCHAR(64) PRIMARY KEY,
      name        VARCHAR(120) NOT NULL,
      format      VARCHAR(20)  NOT NULL DEFAULT 'openai'
                  CHECK (format IN ('openai', 'google', 'anthropic', 'local')),
      base_url    VARCHAR(255) NOT NULL,
      api_key_env VARCHAR(80),
      notes       TEXT,
      created_at  TIMESTAMPTZ  NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS chats (
      id         VARCHAR(64) PRIMARY KEY,
      title      TEXT        NOT NULL,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS messages (
      id         BIGSERIAL PRIMARY KEY,
      chat_id    VARCHAR(64) NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
      role       VARCHAR(16) NOT NULL CHECK (role IN ('user', 'assistant')),
      text       TEXT        NOT NULL DEFAULT '',
      model      VARCHAR(120),
      files      JSONB       NOT NULL DEFAULT '[]'::jsonb,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS users (
      id            VARCHAR(64) PRIMARY KEY,
      password_hash TEXT         NOT NULL,
      created_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS sessions (
      token       VARCHAR(128) PRIMARY KEY,
      user_id     VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
      expires_at  TIMESTAMPTZ  NOT NULL
    );

    CREATE TABLE IF NOT EXISTS api_keys (
      id           VARCHAR(64) PRIMARY KEY,
      name         VARCHAR(120) NOT NULL,
      key_hash     VARCHAR(64)  NOT NULL UNIQUE,
      key_prefix   VARCHAR(16)  NOT NULL,
      created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
      last_used_at TIMESTAMPTZ
    );

    CREATE INDEX IF NOT EXISTS idx_messages_chat ON messages (chat_id, id);
    CREATE INDEX IF NOT EXISTS idx_chats_updated ON chats (updated_at DESC);
    CREATE INDEX IF NOT EXISTS idx_sessions_expiry ON sessions (expires_at);
    CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys (key_hash);
	`
	if _, err := d.Pool.Exec(ctx, schema); err != nil {
		return err
	}

	// Migrate models columns from older schema versions
	migrations := []string{
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS api_endpoint VARCHAR(255)",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS api_key_env VARCHAR(80)",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS api_model VARCHAR(160)",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS provider_id VARCHAR(64)",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS api_format VARCHAR(20) DEFAULT 'openai'",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS api_key TEXT",
		"ALTER TABLE models ADD COLUMN IF NOT EXISTS base_url VARCHAR(255)",
		// Allow the "local" format on databases created before it existed.
		"ALTER TABLE models DROP CONSTRAINT IF EXISTS models_api_format_check",
		"ALTER TABLE models ADD CONSTRAINT models_api_format_check CHECK (api_format IN ('openai', 'google', 'anthropic', 'local'))",
		"ALTER TABLE providers DROP CONSTRAINT IF EXISTS providers_format_check",
		"ALTER TABLE providers ADD CONSTRAINT providers_format_check CHECK (format IN ('openai', 'google', 'anthropic', 'local'))",
	}
	for _, m := range migrations {
		_, _ = d.Pool.Exec(ctx, m)
	}

	return nil
}

// ===== Models =====

func (d *DB) ListModels(ctx context.Context) ([]Model, error) {
	query := `
    SELECT m.id, m.name, m.vendor, m.capabilities, m.priority,
           COALESCE(m.description, ''), COALESCE(m.color, '#6b7280'),
           COALESCE(m.api_format, 'openai'), COALESCE(m.base_url, ''),
           m.api_model,
           (m.api_key IS NOT NULL AND m.api_key <> '') AS has_key,
           p.name AS provider_name, p.format AS provider_format,
           m.created_at
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     ORDER BY m.priority ASC, m.name ASC
	`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var models []Model
	for rows.Next() {
		var m Model
		err := rows.Scan(
			&m.ID, &m.Name, &m.Vendor, &m.Capabilities, &m.Priority,
			&m.Description, &m.Color, &m.ApiFormat, &m.BaseURL,
			&m.ApiModel, &m.HasKey, &m.ProviderName, &m.ProviderFormat,
			&m.CreatedAt,
		)
		if err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, nil
}

func (d *DB) GetModel(ctx context.Context, id string) (*Model, error) {
	query := `
    SELECT m.id, m.name, m.vendor, m.capabilities, m.priority,
           COALESCE(m.description, ''), COALESCE(m.color, '#6b7280'),
           COALESCE(m.api_format, 'openai'), COALESCE(m.base_url, ''),
           COALESCE(m.api_key, ''), m.api_model,
           (m.api_key IS NOT NULL AND m.api_key <> '') AS has_key,
           p.name AS provider_name, m.created_at
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     WHERE LOWER(m.id) = LOWER($1) OR LOWER(m.name) = LOWER($1)
     ORDER BY (LOWER(m.id) = LOWER($1)) DESC
     LIMIT 1
	`
	var m Model
	err := d.Pool.QueryRow(ctx, query, strings.TrimSpace(id)).Scan(
		&m.ID, &m.Name, &m.Vendor, &m.Capabilities, &m.Priority,
		&m.Description, &m.Color, &m.ApiFormat, &m.BaseURL,
		&m.ApiKey, &m.ApiModel, &m.HasKey, &m.ProviderName, &m.CreatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (d *DB) CreateModel(ctx context.Context, m *Model) error {
	query := `
    INSERT INTO models (id, name, vendor, capabilities, priority, description, color,
                        api_format, api_key, base_url, api_model)
    VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
    RETURNING created_at
	`
	return d.Pool.QueryRow(ctx, query,
		m.ID, m.Name, m.Vendor, m.Capabilities, m.Priority, m.Description, m.Color,
		m.ApiFormat, m.ApiKey, m.BaseURL, m.ApiModel,
	).Scan(&m.CreatedAt)
}

func (d *DB) UpdateModel(ctx context.Context, oldID string, m *Model) error {
	query := `
    UPDATE models
       SET id = $2, name = $3, vendor = $4, capabilities = $5, priority = $6,
           description = $7, color = $8, api_format = $9, api_key = $10,
           base_url = $11, api_model = $12, provider_id = NULL
     WHERE id = $1
	`
	ct, err := d.Pool.Exec(ctx, query,
		oldID, m.ID, m.Name, m.Vendor, m.Capabilities, m.Priority,
		m.Description, m.Color, m.ApiFormat, m.ApiKey, m.BaseURL, m.ApiModel,
	)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (d *DB) DeleteModel(ctx context.Context, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM models WHERE id = $1", id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ===== Chats & Messages =====

func (d *DB) ListChats(ctx context.Context) ([]Chat, error) {
	query := `
    SELECT c.id, c.title, c.created_at, c.updated_at,
           COUNT(m.id)::int AS message_count
      FROM chats c
      LEFT JOIN messages m ON m.chat_id = c.id
     GROUP BY c.id
     ORDER BY c.updated_at DESC
	`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []Chat
	for rows.Next() {
		var c Chat
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.MessageCount); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, nil
}

func (d *DB) GetChatDetail(ctx context.Context, chatID string) (*ChatDetail, error) {
	var detail ChatDetail
	queryChat := `SELECT id, title, created_at, updated_at FROM chats WHERE id = $1`
	err := d.Pool.QueryRow(ctx, queryChat, chatID).Scan(
		&detail.ID, &detail.Title, &detail.CreatedAt, &detail.UpdatedAt,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	queryMsgs := `
    SELECT id, role, text, model, files, created_at
      FROM messages
     WHERE chat_id = $1
     ORDER BY id ASC
	`
	rows, err := d.Pool.Query(ctx, queryMsgs, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	detail.Messages = make([]Message, 0)
	for rows.Next() {
		var m Message
		m.ChatID = chatID
		if err := rows.Scan(&m.ID, &m.Role, &m.Text, &m.Model, &m.Files, &m.CreatedAt); err != nil {
			return nil, err
		}
		detail.Messages = append(detail.Messages, m)
	}
	return &detail, nil
}

func (d *DB) UpsertChat(ctx context.Context, id, title string) (*Chat, error) {
	query := `
    INSERT INTO chats (id, title)
    VALUES ($1, $2)
    ON CONFLICT (id) DO UPDATE
      SET title = EXCLUDED.title, updated_at = now()
    RETURNING id, title, created_at, updated_at
	`
	var c Chat
	err := d.Pool.QueryRow(ctx, query, id, title).Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) UpdateChatTitle(ctx context.Context, id, title string) (*Chat, error) {
	query := `
    UPDATE chats
       SET title = $2, updated_at = now()
     WHERE id = $1
    RETURNING id, title, created_at, updated_at
	`
	var c Chat
	err := d.Pool.QueryRow(ctx, query, id, title).Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

func (d *DB) DeleteChat(ctx context.Context, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM chats WHERE id = $1", id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (d *DB) CreateMessage(ctx context.Context, chatID, role, text string, model *string, files json.RawMessage) (*Message, error) {
	if len(files) == 0 {
		files = json.RawMessage("[]")
	}
	query := `
    INSERT INTO messages (chat_id, role, text, model, files)
    VALUES ($1, $2, $3, $4, $5)
    RETURNING id, chat_id, role, text, model, files, created_at
	`
	var m Message
	err := d.Pool.QueryRow(ctx, query, chatID, role, text, model, files).Scan(
		&m.ID, &m.ChatID, &m.Role, &m.Text, &m.Model, &m.Files, &m.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ===== Users & Sessions =====

func (d *DB) GetUser(ctx context.Context, username string) (*User, error) {
	var u User
	err := d.Pool.QueryRow(ctx, "SELECT id, password_hash, created_at FROM users WHERE id = $1", username).
		Scan(&u.ID, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

func (d *DB) UpsertUser(ctx context.Context, username, passwordHash string) error {
	query := `
    INSERT INTO users (id, password_hash, created_at)
    VALUES ($1, $2, now())
    ON CONFLICT (id) DO UPDATE SET password_hash = EXCLUDED.password_hash
	`
	_, err := d.Pool.Exec(ctx, query, username, passwordHash)
	return err
}

func (d *DB) DeleteUserSessions(ctx context.Context, username string) error {
	_, err := d.Pool.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", username)
	return err
}

func (d *DB) CreateSession(ctx context.Context, token, userID string, expiresAt time.Time) error {
	query := `INSERT INTO sessions (token, user_id, expires_at) VALUES ($1, $2, $3)`
	_, err := d.Pool.Exec(ctx, query, token, userID, expiresAt)
	return err
}

func (d *DB) GetSession(ctx context.Context, token string, slideHours int) (*Session, error) {
	query := `
    SELECT token, user_id, created_at, expires_at
      FROM sessions
     WHERE token = $1 AND expires_at > now()
	`
	var s Session
	err := d.Pool.QueryRow(ctx, query, token).Scan(&s.Token, &s.UserID, &s.CreatedAt, &s.ExpiresAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}

	// Slide expiration
	if slideHours > 0 {
		slideInterval := fmt.Sprintf("%d hours", slideHours)
		_, _ = d.Pool.Exec(ctx, "UPDATE sessions SET expires_at = now() + $2::interval WHERE token = $1", token, slideInterval)
	}

	return &s, nil
}

func (d *DB) DestroySession(ctx context.Context, token string) error {
	_, err := d.Pool.Exec(ctx, "DELETE FROM sessions WHERE token = $1", token)
	return err
}

func (d *DB) PruneSessions(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at < now()")
	return err
}

// ===== API Keys =====

func (d *DB) ListApiKeys(ctx context.Context) ([]ApiKey, error) {
	query := `SELECT id, name, key_prefix, created_at, last_used_at FROM api_keys ORDER BY created_at DESC`
	rows, err := d.Pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []ApiKey
	for rows.Next() {
		var k ApiKey
		if err := rows.Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func (d *DB) CreateApiKey(ctx context.Context, id, name, keyHash, keyPrefix string) (*ApiKey, error) {
	query := `
    INSERT INTO api_keys (id, name, key_hash, key_prefix, created_at)
    VALUES ($1, $2, $3, $4, now())
    RETURNING id, name, key_prefix, created_at
	`
	var k ApiKey
	err := d.Pool.QueryRow(ctx, query, id, name, keyHash, keyPrefix).Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

func (d *DB) VerifyApiKey(ctx context.Context, keyHash string) (*ApiKey, error) {
	query := `SELECT id, name, key_prefix, created_at, last_used_at FROM api_keys WHERE key_hash = $1`
	var k ApiKey
	err := d.Pool.QueryRow(ctx, query, keyHash).Scan(&k.ID, &k.Name, &k.KeyPrefix, &k.CreatedAt, &k.LastUsedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	_, _ = d.Pool.Exec(ctx, "UPDATE api_keys SET last_used_at = now() WHERE id = $1", k.ID)
	return &k, nil
}

func (d *DB) DeleteApiKey(ctx context.Context, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM api_keys WHERE id = $1", id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (d *DB) Health(ctx context.Context) (modelsCount int, providersCount int, err error) {
	_ = d.Pool.QueryRow(ctx, "SELECT COUNT(*)::int FROM models").Scan(&modelsCount)
	_ = d.Pool.QueryRow(ctx, "SELECT COUNT(*)::int FROM providers").Scan(&providersCount)
	return modelsCount, providersCount, nil
}
