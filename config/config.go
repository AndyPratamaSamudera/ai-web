package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL     string
	Port            string
	AuthUsername    string
	AuthPassword    string
	SessionTTLHours int
	CookieSecure    bool
	DevMode         bool
	StaticDir       string
	PublicURL       string // public base URL, e.g. https://ai.example.com (shown in the curl snippet)
	// HistoryLimit caps how many stored messages of a conversationId are sent
	// back to the model, so long-lived API conversations do not grow the prompt
	// without bound (and hit provider tokens-per-minute limits).
	HistoryLimit int
	// AllowRegistration lets anyone create an account on the sign-in page
	// (ALLOW_REGISTRATION, default on). Each account has its own models, chats
	// and API keys; nobody else's models or keys are ever used for it.
	AllowRegistration bool
	// AuthEmail (AUTH_EMAIL, optional) lets the owner sign in with an email
	// address too; the AUTH_USERNAME keeps working.
	AuthEmail string
	// AuthName (AUTH_NAME, optional) is the owner's display name.
	AuthName string

	// Email codes for sign-up and password reset go through email-sender
	// (the same service and settings as Kanban). Without them, sign-up and
	// "Forgot password" are off.
	EmailAPIURL         string
	EmailAccessCode     string
	EmailSender         string
	EmailSenderPassword string
	OTPExpiryMinutes    int
}

func Load() *Config {
	loadEnvFile()

	cfg := &Config{
		DatabaseURL:       getEnv("DATABASE_URL", "postgresql://postgres:postgres@localhost:5432/ai"),
		Port:              getEnv("PORT", "3000"),
		AuthUsername:      strings.ToLower(strings.TrimSpace(getEnv("AUTH_USERNAME", "admin"))),
		AuthPassword:      getEnv("AUTH_PASSWORD", ""),
		SessionTTLHours:   168,
		CookieSecure:      getEnv("COOKIE_SECURE", "0") == "1",
		DevMode:           getEnv("DEV", "1") == "1" || getEnv("DEV_MODE", "true") == "true",
		HistoryLimit:      20,
		AllowRegistration: getEnv("ALLOW_REGISTRATION", "1") != "0",
	}

	if limitStr := os.Getenv("CHAT_HISTORY_LIMIT"); limitStr != "" {
		if limit, err := strconv.Atoi(limitStr); err == nil && limit >= 0 {
			cfg.HistoryLimit = limit
		}
	}

	cfg.AuthEmail = strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_EMAIL")))
	cfg.AuthName = strings.Join(strings.Fields(os.Getenv("AUTH_NAME")), " ")

	cfg.EmailAPIURL = strings.TrimSpace(getEnv("EMAIL_API_URL", "https://email-sender.andypratamasamudera.com/send-email"))
	cfg.EmailAccessCode = strings.TrimSpace(os.Getenv("EMAIL_ACCESS_CODE"))
	cfg.EmailSender = strings.TrimSpace(os.Getenv("EMAIL_SENDER"))
	cfg.EmailSenderPassword = strings.ReplaceAll(os.Getenv("EMAIL_SENDER_PASSWORD"), " ", "") // app passwords are shown with spaces
	cfg.OTPExpiryMinutes = 15
	if v, err := strconv.Atoi(os.Getenv("OTP_EXPIRY_MINUTES")); err == nil && v >= 5 && v <= 60 {
		cfg.OTPExpiryMinutes = v
	}

	cfg.PublicURL = strings.TrimRight(strings.TrimSpace(getEnv("PUBLIC_URL", "http://localhost:"+cfg.Port)), "/")

	if ttlStr := os.Getenv("SESSION_TTL_HOURS"); ttlStr != "" {
		if ttl, err := strconv.Atoi(ttlStr); err == nil && ttl > 0 {
			cfg.SessionTTLHours = ttl
		}
	}

	cfg.StaticDir = resolveStaticDir()
	if cfg.StaticDir != "" {
		cfg.DevMode = true
	}

	return cfg
}

func resolveStaticDir() string {
	candidates := []string{
		"static",
		"ai-web/static",
	}

	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "static"))
	}

	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			if abs, err := filepath.Abs(c); err == nil {
				return abs
			}
			return c
		}
	}
	return ""
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func loadEnvFile() {
	paths := []string{".env", "../.env"}
	for _, p := range paths {
		if abs, err := filepath.Abs(p); err == nil {
			if _, err := os.Stat(abs); err == nil {
				parseEnv(abs)
				break
			}
		}
	}
}

func parseEnv(filePath string) {
	file, err := os.Open(filePath)
	if err != nil {
		return
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		eqIdx := strings.Index(line, "=")
		if eqIdx == -1 {
			continue
		}
		key := strings.TrimSpace(line[:eqIdx])
		val := strings.TrimSpace(line[eqIdx+1:])
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if os.Getenv(key) == "" {
			os.Setenv(key, val)
		}
	}
}
