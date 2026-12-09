package db

import (
	"context"
	"encoding/json"
	"errors"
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
	UserID         string    `json:"-"` // the account that owns the model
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
	Email        *string   `json:"email,omitempty"` // lowercase; the owner may have none
	Name         *string   `json:"name,omitempty"`  // display name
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
	UserID     string     `json:"-"`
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
    CREATE TABLE IF NOT EXISTS users (
      id            VARCHAR(64) PRIMARY KEY,
      email         VARCHAR(254),
      name          VARCHAR(60),
      email_verified_at TIMESTAMPTZ,
      password_hash TEXT         NOT NULL,
      created_at    TIMESTAMPTZ  NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS models (
      user_id      VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id           VARCHAR(64)  NOT NULL,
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
      base_url     VARCHAR(255),
      PRIMARY KEY (user_id, id)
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
      user_id    VARCHAR(64) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      id         VARCHAR(64) NOT NULL,
      title      TEXT        NOT NULL,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      PRIMARY KEY (user_id, id)
    );

    CREATE TABLE IF NOT EXISTS messages (
      id         BIGSERIAL PRIMARY KEY,
      user_id    VARCHAR(64) NOT NULL,
      chat_id    VARCHAR(64) NOT NULL,
      role       VARCHAR(16) NOT NULL CHECK (role IN ('user', 'assistant')),
      text       TEXT        NOT NULL DEFAULT '',
      model      VARCHAR(120),
      files      JSONB       NOT NULL DEFAULT '[]'::jsonb,
      created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
      FOREIGN KEY (user_id, chat_id) REFERENCES chats(user_id, id) ON DELETE CASCADE
    );

    CREATE TABLE IF NOT EXISTS sessions (
      token       VARCHAR(128) PRIMARY KEY,
      user_id     VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      created_at  TIMESTAMPTZ  NOT NULL DEFAULT now(),
      expires_at  TIMESTAMPTZ  NOT NULL
    );

    -- Sign-ups waiting for their email code. Nobody here is a user yet: a row
    -- moves to users when its code is entered, and is deleted then. Deleting
    -- rows here (all of them, if bots fill it) never touches a real account.
    CREATE TABLE IF NOT EXISTS user_registrations (
      id             BIGSERIAL PRIMARY KEY,
      email          VARCHAR(254) NOT NULL UNIQUE,
      name           VARCHAR(60)  NOT NULL,
      password_hash  TEXT         NOT NULL,
      otp_hash       TEXT         NOT NULL,
      otp_expires_at TIMESTAMPTZ  NOT NULL,
      otp_attempts   INT          NOT NULL DEFAULT 0,
      ip_address     VARCHAR(64),
      created_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
      sent_at        TIMESTAMPTZ  NOT NULL DEFAULT now()
    );

    -- Password reset codes; one open request per account.
    CREATE TABLE IF NOT EXISTS password_resets (
      user_id        VARCHAR(64)  PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
      otp_hash       TEXT         NOT NULL,
      otp_expires_at TIMESTAMPTZ  NOT NULL,
      otp_attempts   INT          NOT NULL DEFAULT 0,
      ip_address     VARCHAR(64),
      sent_at        TIMESTAMPTZ  NOT NULL DEFAULT now()
    );

    CREATE TABLE IF NOT EXISTS api_keys (
      id           VARCHAR(64) PRIMARY KEY,
      user_id      VARCHAR(64)  NOT NULL REFERENCES users(id) ON DELETE CASCADE,
      name         VARCHAR(120) NOT NULL,
      key_hash     VARCHAR(64)  NOT NULL UNIQUE,
      key_prefix   VARCHAR(16)  NOT NULL,
      created_at   TIMESTAMPTZ  NOT NULL DEFAULT now(),
      last_used_at TIMESTAMPTZ
    );
	`
	if _, err := d.Pool.Exec(ctx, schema); err != nil {
		return err
	}

	// Migrate models columns from older schema versions
	migrations := []string{
		"ALTER TABLE users ADD COLUMN IF NOT EXISTS email VARCHAR(254)",
		"ALTER TABLE users ADD COLUMN IF NOT EXISTS name VARCHAR(60)",
		"ALTER TABLE users ADD COLUMN IF NOT EXISTS email_verified_at TIMESTAMPTZ",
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

// MigrateToAccounts gives every model, chat, message and API key made before
// accounts existed (when ai-web had a single user) to that user, and makes
// model and chat IDs unique per account instead of across the whole server.
// It runs on every start and does nothing once the tables have a user_id.
func (d *DB) MigrateToAccounts(ctx context.Context) error {
	var pending bool
	err := d.Pool.QueryRow(ctx, `
    SELECT NOT EXISTS (
      SELECT 1 FROM information_schema.columns
       WHERE table_schema = current_schema() AND table_name = 'chats' AND column_name = 'user_id')`).Scan(&pending)
	if err != nil || !pending {
		return err
	}

	// The data belongs to the one user of the single-user version (made from
	// AUTH_USERNAME). It has no email; once the owner signs up with
	// AUTH_EMAIL, AdoptLegacyAccounts moves everything to that account.
	var owner string
	err = d.Pool.QueryRow(ctx, "SELECT id FROM users ORDER BY created_at LIMIT 1").Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) {
		owner = "legacy-owner" // data without any user: keep it for the owner to adopt
		if _, err := d.Pool.Exec(ctx, "INSERT INTO users (id, password_hash) VALUES ($1, '')", owner); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}

	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	steps := []string{
		// models: owned by an account, IDs unique per account
		`ALTER TABLE models ADD COLUMN user_id VARCHAR(64)`,
		`UPDATE models SET user_id = $1`,
		`ALTER TABLE models ALTER COLUMN user_id SET NOT NULL`,
		`ALTER TABLE models DROP CONSTRAINT models_pkey`,
		`ALTER TABLE models ADD PRIMARY KEY (user_id, id)`,
		`ALTER TABLE models ADD FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE`,
		// chats and messages: same, a message points at its account's chat
		`ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_chat_id_fkey`,
		`ALTER TABLE chats ADD COLUMN user_id VARCHAR(64)`,
		`UPDATE chats SET user_id = $1`,
		`ALTER TABLE chats ALTER COLUMN user_id SET NOT NULL`,
		`ALTER TABLE chats DROP CONSTRAINT chats_pkey`,
		`ALTER TABLE chats ADD PRIMARY KEY (user_id, id)`,
		`ALTER TABLE chats ADD FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE`,
		`ALTER TABLE messages ADD COLUMN user_id VARCHAR(64)`,
		`UPDATE messages SET user_id = $1`,
		`ALTER TABLE messages ALTER COLUMN user_id SET NOT NULL`,
		`ALTER TABLE messages ADD FOREIGN KEY (user_id, chat_id) REFERENCES chats(user_id, id) ON DELETE CASCADE`,
		// API keys act for the account that made them
		`ALTER TABLE api_keys ADD COLUMN IF NOT EXISTS user_id VARCHAR(64)`,
		`UPDATE api_keys SET user_id = $1 WHERE user_id IS NULL`,
		`ALTER TABLE api_keys ALTER COLUMN user_id SET NOT NULL`,
		`ALTER TABLE api_keys ADD FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE`,
	}
	for _, q := range steps {
		var err error
		if strings.Contains(q, "$1") {
			_, err = tx.Exec(ctx, q, owner)
		} else {
			_, err = tx.Exec(ctx, q)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", q, err)
		}
	}
	return tx.Commit(ctx)
}

// CreateIndexes adds the indexes; called after MigrateToAccounts, since some
// of them cover the user_id columns it adds.
func (d *DB) CreateIndexes(ctx context.Context) error {
	_, err := d.Pool.Exec(ctx, `
    DROP INDEX IF EXISTS idx_messages_chat;
    CREATE INDEX IF NOT EXISTS idx_messages_user_chat ON messages (user_id, chat_id, id);
    CREATE INDEX IF NOT EXISTS idx_chats_user_updated ON chats (user_id, updated_at DESC);
    CREATE INDEX IF NOT EXISTS idx_sessions_expiry ON sessions (expires_at);
    CREATE INDEX IF NOT EXISTS idx_api_keys_hash ON api_keys (key_hash);
    CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email ON users (email) WHERE email IS NOT NULL;
    DROP INDEX IF EXISTS idx_chats_updated;`)
	return err
}

// ===== Models =====
// Every model, chat and API key belongs to one account (userID); queries never
// cross accounts.

const modelColumns = `
    m.user_id, m.id, m.name, m.vendor, m.capabilities, m.priority,
    COALESCE(m.description, ''), COALESCE(m.color, '#6b7280'),
    COALESCE(m.api_format, 'openai'), COALESCE(m.base_url, ''),
    COALESCE(m.api_key, ''), m.api_model,
    (m.api_key IS NOT NULL AND m.api_key <> '') AS has_key,
    p.name AS provider_name, p.format AS provider_format, m.created_at`

func scanModel(row pgx.Row) (Model, error) {
	var m Model
	err := row.Scan(
		&m.UserID, &m.ID, &m.Name, &m.Vendor, &m.Capabilities, &m.Priority,
		&m.Description, &m.Color, &m.ApiFormat, &m.BaseURL,
		&m.ApiKey, &m.ApiModel, &m.HasKey, &m.ProviderName, &m.ProviderFormat,
		&m.CreatedAt,
	)
	return m, err
}

func (d *DB) queryModels(ctx context.Context, query string, args ...any) ([]Model, error) {
	rows, err := d.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var models []Model
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		models = append(models, m)
	}
	return models, rows.Err()
}

// ListModels lists the account's models without their API keys.
func (d *DB) ListModels(ctx context.Context, userID string) ([]Model, error) {
	models, err := d.queryModels(ctx, `
    SELECT `+modelColumns+`
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     WHERE m.user_id = $1
     ORDER BY m.priority ASC, m.name ASC`, userID)
	for i := range models {
		models[i].ApiKey = ""
	}
	return models, err
}

// UsableModels lists the account's models that can be called (a Base URL, and
// an API key unless the format needs none), API keys included.
func (d *DB) UsableModels(ctx context.Context, userID string) ([]Model, error) {
	return d.queryModels(ctx, `
    SELECT `+modelColumns+`
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     WHERE m.user_id = $1
       AND (m.base_url IS NOT NULL AND m.base_url <> '')
       AND ((m.api_key IS NOT NULL AND m.api_key <> '') OR m.api_format = 'local')
     ORDER BY m.priority ASC, array_length(m.capabilities, 1) ASC`, userID)
}

// GetModel finds one of the account's models by ID or display name, API key included.
func (d *DB) GetModel(ctx context.Context, userID, id string) (*Model, error) {
	m, err := scanModel(d.Pool.QueryRow(ctx, `
    SELECT `+modelColumns+`
      FROM models m
      LEFT JOIN providers p ON p.id = m.provider_id
     WHERE m.user_id = $1 AND (LOWER(m.id) = LOWER($2) OR LOWER(m.name) = LOWER($2))
     ORDER BY (LOWER(m.id) = LOWER($2)) DESC
     LIMIT 1`, userID, strings.TrimSpace(id)))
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
    INSERT INTO models (user_id, id, name, vendor, capabilities, priority, description, color,
                        api_format, api_key, base_url, api_model)
    VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
    RETURNING created_at
	`
	return d.Pool.QueryRow(ctx, query,
		m.UserID, m.ID, m.Name, m.Vendor, m.Capabilities, m.Priority, m.Description, m.Color,
		m.ApiFormat, m.ApiKey, m.BaseURL, m.ApiModel,
	).Scan(&m.CreatedAt)
}

// UpdateModel replaces the account's model oldID with m (m.UserID must be set).
func (d *DB) UpdateModel(ctx context.Context, oldID string, m *Model) error {
	query := `
    UPDATE models
       SET id = $3, name = $4, vendor = $5, capabilities = $6, priority = $7,
           description = $8, color = $9, api_format = $10, api_key = $11,
           base_url = $12, api_model = $13, provider_id = NULL
     WHERE user_id = $1 AND id = $2
	`
	ct, err := d.Pool.Exec(ctx, query,
		m.UserID, oldID, m.ID, m.Name, m.Vendor, m.Capabilities, m.Priority,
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

func (d *DB) DeleteModel(ctx context.Context, userID, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM models WHERE user_id = $1 AND id = $2", userID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// ===== Chats & Messages =====

func (d *DB) ListChats(ctx context.Context, userID string) ([]Chat, error) {
	query := `
    SELECT c.id, c.title, c.created_at, c.updated_at,
           COUNT(m.id)::int AS message_count
      FROM chats c
      LEFT JOIN messages m ON m.user_id = c.user_id AND m.chat_id = c.id
     WHERE c.user_id = $1
     GROUP BY c.user_id, c.id
     ORDER BY c.updated_at DESC
	`
	rows, err := d.Pool.Query(ctx, query, userID)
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
	return chats, rows.Err()
}

func (d *DB) GetChatDetail(ctx context.Context, userID, chatID string) (*ChatDetail, error) {
	var detail ChatDetail
	queryChat := `SELECT id, title, created_at, updated_at FROM chats WHERE user_id = $1 AND id = $2`
	err := d.Pool.QueryRow(ctx, queryChat, userID, chatID).Scan(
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
     WHERE user_id = $1 AND chat_id = $2
     ORDER BY id ASC
	`
	rows, err := d.Pool.Query(ctx, queryMsgs, userID, chatID)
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
	return &detail, rows.Err()
}

func (d *DB) UpsertChat(ctx context.Context, userID, id, title string) (*Chat, error) {
	query := `
    INSERT INTO chats (user_id, id, title)
    VALUES ($1, $2, $3)
    ON CONFLICT (user_id, id) DO UPDATE
      SET title = EXCLUDED.title, updated_at = now()
    RETURNING id, title, created_at, updated_at
	`
	var c Chat
	err := d.Pool.QueryRow(ctx, query, userID, id, title).Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) UpdateChatTitle(ctx context.Context, userID, id, title string) (*Chat, error) {
	query := `
    UPDATE chats
       SET title = $3, updated_at = now()
     WHERE user_id = $1 AND id = $2
    RETURNING id, title, created_at, updated_at
	`
	var c Chat
	err := d.Pool.QueryRow(ctx, query, userID, id, title).Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

func (d *DB) DeleteChat(ctx context.Context, userID, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM chats WHERE user_id = $1 AND id = $2", userID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

func (d *DB) CreateMessage(ctx context.Context, userID, chatID, role, text string, model *string, files json.RawMessage) (*Message, error) {
	if len(files) == 0 {
		files = json.RawMessage("[]")
	}
	query := `
    INSERT INTO messages (user_id, chat_id, role, text, model, files)
    VALUES ($1, $2, $3, $4, $5, $6)
    RETURNING id, chat_id, role, text, model, files, created_at
	`
	var m Message
	err := d.Pool.QueryRow(ctx, query, userID, chatID, role, text, model, files).Scan(
		&m.ID, &m.ChatID, &m.Role, &m.Text, &m.Model, &m.Files, &m.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ===== Users & Sessions =====

func (d *DB) GetUser(ctx context.Context, username string) (*User, error) {
	return d.getUser(ctx, "id", username)
}

// GetUserByLogin finds the account for what was typed at sign-in: an email
// address, or the owner's username (which never contains "@").
func (d *DB) GetUserByLogin(ctx context.Context, login string) (*User, error) {
	if strings.Contains(login, "@") {
		return d.getUser(ctx, "email", login)
	}
	return d.getUser(ctx, "id", login)
}

func (d *DB) getUser(ctx context.Context, column, value string) (*User, error) {
	var u User
	err := d.Pool.QueryRow(ctx, "SELECT id, email, name, password_hash, created_at FROM users WHERE "+column+" = $1", value).
		Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.CreatedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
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

func (d *DB) ListApiKeys(ctx context.Context, userID string) ([]ApiKey, error) {
	query := `SELECT id, user_id, name, key_prefix, created_at, last_used_at FROM api_keys WHERE user_id = $1 ORDER BY created_at DESC`
	rows, err := d.Pool.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []ApiKey
	for rows.Next() {
		var k ApiKey
		if err := rows.Scan(&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.CreatedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (d *DB) CreateApiKey(ctx context.Context, userID, id, name, keyHash, keyPrefix string) (*ApiKey, error) {
	query := `
    INSERT INTO api_keys (id, user_id, name, key_hash, key_prefix, created_at)
    VALUES ($1, $2, $3, $4, $5, now())
    RETURNING id, user_id, name, key_prefix, created_at
	`
	var k ApiKey
	err := d.Pool.QueryRow(ctx, query, id, userID, name, keyHash, keyPrefix).Scan(&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &k, nil
}

// VerifyApiKey finds the key with this hash (any account's); nil if none.
func (d *DB) VerifyApiKey(ctx context.Context, keyHash string) (*ApiKey, error) {
	query := `SELECT id, user_id, name, key_prefix, created_at, last_used_at FROM api_keys WHERE key_hash = $1`
	var k ApiKey
	err := d.Pool.QueryRow(ctx, query, keyHash).Scan(&k.ID, &k.UserID, &k.Name, &k.KeyPrefix, &k.CreatedAt, &k.LastUsedAt)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	_, _ = d.Pool.Exec(ctx, "UPDATE api_keys SET last_used_at = now() WHERE id = $1", k.ID)
	return &k, nil
}

func (d *DB) DeleteApiKey(ctx context.Context, userID, id string) error {
	ct, err := d.Pool.Exec(ctx, "DELETE FROM api_keys WHERE user_id = $1 AND id = $2", userID, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return nil
}

// Health counts the account's models.
func (d *DB) Health(ctx context.Context, userID string) (modelsCount int, err error) {
	err = d.Pool.QueryRow(ctx, "SELECT COUNT(*)::int FROM models WHERE user_id = $1", userID).Scan(&modelsCount)
	return modelsCount, err
}
