package config

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	Port           string
	AdminPassword  string
	DBPath         string
	UploadDir      string
	SessionSecret  []byte
	APIToken       string
	TypeSafeAPIKey string
	TypeSafeModel  string
	TypeSafeURL    string
}

func Load() Config {
	loadDotEnv(".env")

	port := envOr("PORT", "3000")
	adminPassword := envOr("ADMIN_PASSWORD", "admin")
	if os.Getenv("ADMIN_PASSWORD") == "" {
		log.Println("WARNING: ADMIN_PASSWORD not set, using default \"admin\"")
	}

	dbPath := envOr("DB_PATH", "./data/quiz.db")
	uploadDir := envOr("UPLOAD_DIR", filepath.Join(filepath.Dir(dbPath), "uploads"))

	secret := loadOrCreateSecret(os.Getenv("SESSION_SECRET"), filepath.Dir(dbPath))

	return Config{
		Port:           port,
		AdminPassword:  adminPassword,
		DBPath:         dbPath,
		UploadDir:      uploadDir,
		SessionSecret:  secret,
		APIToken:       strings.TrimSpace(os.Getenv("API_TOKEN")),
		TypeSafeAPIKey: strings.TrimSpace(os.Getenv("TYPESAFE_API_KEY")),
		TypeSafeModel:  envOr("TYPESAFE_MODEL", "jev-latest"),
		TypeSafeURL:    envOr("TYPESAFE_BASE_URL", "https://api.typesafe.ai"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// loadOrCreateSecret returns SESSION_SECRET if configured, or loads/persists a
// random 32-byte key in dataDir so container restarts don't invalidate sessions.
func loadOrCreateSecret(envSecret, dataDir string) []byte {
	if envSecret != "" {
		return []byte(envSecret)
	}

	_ = os.MkdirAll(dataDir, 0o755)
	keyPath := filepath.Join(dataDir, ".session_secret")

	if data, err := os.ReadFile(keyPath); err == nil {
		trimmed := strings.TrimSpace(string(data))
		if len(trimmed) >= 32 {
			return []byte(trimmed)
		}
	}

	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Fatalf("generate session secret: %v", err)
	}
	hexKey := hex.EncodeToString(buf)
	if err := os.WriteFile(keyPath, []byte(hexKey), 0o600); err != nil {
		log.Printf("WARNING: could not persist session secret to %s: %v", keyPath, err)
	}
	return []byte(hexKey)
}

// loadDotEnv parses a simple KEY=VALUE .env file without overriding existing env vars.
func loadDotEnv(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}
