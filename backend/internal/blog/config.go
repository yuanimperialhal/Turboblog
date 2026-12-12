package blog

import (
	"errors"
	"net"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"turboblog/internal/rag"
)

const defaultAIMaxConcurrent = 4

type Config struct {
	PublicURL                                             string
	TrustProxy                                            bool
	Address, SQLiteFile, SeedDataFile, UploadDir, DistDir string
	AdminToken, AdminPassword                             string
	BodyLimit, ImageLimit, RateMax, CaptchaFailures       int
	RateWindow                                            time.Duration
	SensitiveWords                                        []string
	AIKey, AIURL, AIModel                                 string
	AITimeout                                             time.Duration
	AIMaxContext, AIMaxConcurrent                         int
	DatabaseURL, AgentURL, AgentToken                     string
	RAG                                                   rag.Config
}

// LoadConfig accepts both repository-root and backend working directories.
// File values stay local to this Config and are never exported to subprocesses.
func LoadConfig() (Config, error) {
	root := "."
	if info, err := os.Stat("backend"); err == nil && info.IsDir() {
		root = "backend"
	}
	filename, explicit := os.LookupEnv("ENV_FILE")
	if !explicit {
		filename = path.Join(root, ".env")
	}
	var values map[string]string
	if filename != "" {
		var err error
		values, err = readEnvironment(filename)
		if err != nil && (explicit || !errors.Is(err, os.ErrNotExist)) {
			// godotenv parse errors may include the original line, including keys.
			return Config{}, errors.New("cannot read or parse the backend environment file; check ENV_FILE and .env syntax")
		}
	}
	cfg := configFrom(root, values)
	if cfg.DatabaseURL != "" {
		u, err := url.Parse(cfg.DatabaseURL)
		if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" {
			return Config{}, errors.New("invalid DATABASE_URL: expected a PostgreSQL connection URL")
		}
	}
	r := cfg.RAG
	if r.Dimensions < 1 || r.Dimensions > 16000 || r.ChunkSize < 1 || r.ChunkSize > 8192 ||
		r.Overlap < 0 || r.Overlap >= r.ChunkSize || r.TopK < 1 || r.TopK > 100 ||
		r.TopN < 1 || r.TopN > r.TopK || r.Timeout <= 0 || !(r.MinSimilarity >= 0 && r.MinSimilarity <= 1) {
		return Config{}, errors.New("invalid EMBEDDING_DIMENSIONS or RAG settings: check chunk size, overlap, top K/N, minimum similarity and timeout")
	}
	return cfg, nil
}

// The Node agent treats $ literally. Prevent godotenv from interpolating parts
// of a credential by temporarily substituting a byte disallowed in env values.
func readEnvironment(filename string) (map[string]string, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	if strings.ContainsRune(text, 0) {
		return nil, errors.New("invalid environment file")
	}
	values, err := godotenv.Unmarshal(strings.ReplaceAll(text, "$", "\x00"))
	if err != nil {
		return nil, err
	}
	for key, v := range values {
		values[key] = strings.ReplaceAll(v, "\x00", "$")
	}
	return values, nil
}

// FromEnv retains the original environment-only API for legacy callers.
func FromEnv() Config {
	return configFrom(".", nil)
}

func configFrom(root string, values map[string]string) Config {
	lookup := func(key string) (string, bool) {
		if value, ok := os.LookupEnv(key); ok {
			return value, true
		}
		value, ok := values[key]
		return value, ok
	}
	get := func(key string) string { value, _ := lookup(key); return value }
	number := func(key string, fallback int) int {
		n, err := strconv.Atoi(get(key))
		if err != nil || n <= 0 {
			return fallback
		}
		return n
	}
	base, model := strings.TrimRight(get("AI_API_BASE"), "/"), get("AI_MODEL")
	switch get("AI_PROVIDER") {
	case "deepseek":
		base = first(base, "https://api.deepseek.com")
		model = first(model, "deepseek-chat")
	case "openai":
		base = first(base, "https://api.openai.com/v1")
		model = first(model, "gpt-4o-mini")
	}
	if base != "" {
		base += "/chat/completions"
	}
	timeout, err := strconv.ParseFloat(get("AI_TIMEOUT_SECONDS"), 64)
	if err != nil || !(timeout > 0 && timeout <= 3600) {
		timeout = 20
	}
	cfg := Config{
		PublicURL:    strings.TrimRight(strings.TrimSpace(get("PUBLIC_URL")), "/"),
		TrustProxy:   strings.EqualFold(get("TRUST_PROXY"), "true"),
		Address:      net.JoinHostPort(first(get("HOST"), "127.0.0.1"), first(get("PORT"), "8080")),
		DatabaseURL:  get("DATABASE_URL"),
		SQLiteFile:   first(get("SQLITE_FILE"), path.Join(root, "data/turbo-blog-django.sqlite")),
		SeedDataFile: first(get("SEED_DATA_FILE"), path.Join(root, "data/db.json")),
		UploadDir:    first(get("UPLOAD_DIR"), path.Join(root, "../assets/uploads")),
		DistDir:      first(get("DIST_DIR"), path.Join(root, "../frontend/dist")),
		AdminToken:   get("ADMIN_TOKEN"), AdminPassword: get("ADMIN_PASSWORD"),
		BodyLimit: number("JSON_BODY_LIMIT", 8<<20), ImageLimit: number("IMAGE_UPLOAD_LIMIT", 5<<20),
		RateWindow: time.Duration(number("COMMENT_RATE_LIMIT_WINDOW_MS", 60000)) * time.Millisecond,
		RateMax:    number("COMMENT_RATE_LIMIT_MAX", 6), CaptchaFailures: number("CAPTCHA_FAILURE_LIMIT", 5),
		AIKey: get("AI_API_KEY"), AIURL: first(get("AI_API_URL"), base), AIModel: model,
		AITimeout: time.Duration(timeout * float64(time.Second)), AIMaxContext: number("AI_MAX_CONTEXT_CHARS", 5000),
		AIMaxConcurrent: number("AI_MAX_CONCURRENT", defaultAIMaxConcurrent),
		AgentURL:        get("AGENT_URL"), AgentToken: get("AGENT_TOKEN"),
		RAG: ragConfig(get),
	}
	words, ok := lookup("SENSITIVE_WORDS")
	if !ok {
		words = "spam,广告,博彩,辱骂"
	}
	for _, word := range strings.Split(strings.ToLower(words), ",") {
		if v := strings.TrimSpace(word); v != "" {
			cfg.SensitiveWords = append(cfg.SensitiveWords, v)
		}
	}
	return cfg
}

func ragConfig(get func(string) string) rag.Config {
	// An explicit overlap of zero disables overlap and must not become the default.
	integer := func(key string, fallback int) int {
		if get(key) == "" {
			return fallback
		}
		n, err := strconv.Atoi(get(key))
		if err != nil {
			return -1
		}
		return n
	}
	timeout, err := strconv.ParseFloat(first(get("RAG_TIMEOUT_SECONDS"), "10"), 64)
	if err != nil || !(timeout > 0 && timeout <= 3600) {
		timeout = 0
	}
	size, k := integer("RAG_CHUNK_SIZE", 500), integer("RAG_TOP_K", 12)
	similarity, err := strconv.ParseFloat(first(get("RAG_MIN_SIMILARITY"), "0.35"), 64)
	if err != nil {
		similarity = -1
	}
	return rag.Config{
		EmbeddingURL: get("EMBEDDING_API_URL"), EmbeddingKey: get("EMBEDDING_API_KEY"), EmbeddingModel: get("EMBEDDING_MODEL"),
		RerankURL: get("RERANK_API_URL"), RerankKey: get("RERANK_API_KEY"), RerankModel: get("RERANK_MODEL"),
		Dimensions: integer("EMBEDDING_DIMENSIONS", 1536), ChunkSize: size, Overlap: integer("RAG_OVERLAP", min(80, size/5)),
		TopK: k, TopN: integer("RAG_TOP_N", min(4, k)), Timeout: time.Duration(timeout * float64(time.Second)), MinSimilarity: similarity,
	}
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
