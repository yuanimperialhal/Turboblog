package blog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isolateConfig(t *testing.T) {
	t.Helper()
	for _, key := range strings.Fields(`
		ENV_FILE HOST PORT PUBLIC_URL TRUST_PROXY DATABASE_URL SQLITE_FILE SEED_DATA_FILE UPLOAD_DIR DIST_DIR
		ADMIN_TOKEN ADMIN_PASSWORD JSON_BODY_LIMIT IMAGE_UPLOAD_LIMIT COMMENT_RATE_LIMIT_WINDOW_MS
		COMMENT_RATE_LIMIT_MAX CAPTCHA_FAILURE_LIMIT SENSITIVE_WORDS
		AI_API_BASE AI_API_URL AI_PROVIDER AI_MODEL AI_API_KEY AI_TIMEOUT_SECONDS AI_MAX_CONTEXT_CHARS AI_MAX_CONCURRENT
		AGENT_URL AGENT_TOKEN EMBEDDING_API_URL EMBEDDING_MODEL EMBEDDING_API_KEY EMBEDDING_DIMENSIONS
		RERANK_API_URL RERANK_API_KEY RERANK_MODEL RAG_TOP_K RAG_TOP_N RAG_MIN_SIMILARITY
		RAG_CHUNK_SIZE RAG_OVERLAP RAG_TIMEOUT_SECONDS`) {
		t.Setenv(key, "")
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLoadConfigFilePrecedenceAndIsolation(t *testing.T) {
	isolateConfig(t)
	file := filepath.Join(t.TempDir(), "custom.env")
	t.Setenv("ENV_FILE", file)
	t.Setenv("ADMIN_PASSWORD", "")
	t.Setenv("AI_API_KEY", "system")
	if err := os.WriteFile(file, []byte(`DATABASE_URL='postgres://localhost/blog'
ADMIN_PASSWORD=file-password
AI_API_KEY=from-file
AI_API_URL=https://chat.invalid/v1/chat/completions
AGENT_URL=http://127.0.0.1:8090/ask
AGENT_TOKEN='test #1 $token'
EMBEDDING_API_URL=https://embed.invalid/v1/embeddings
EMBEDDING_API_KEY=embed-test
EMBEDDING_MODEL=small
EMBEDDING_DIMENSIONS=128
RERANK_API_URL=https://rank.invalid/v2/rerank
RERANK_API_KEY=rank-test
RERANK_MODEL=rank
RAG_CHUNK_SIZE=240
RAG_OVERLAP=0
RAG_TOP_K=7
RAG_TOP_N=3
RAG_TIMEOUT_SECONDS=0.5
SENSITIVE_WORDS=
`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != "postgres://localhost/blog" || c.AdminPassword != "" || c.AIKey != "system" || c.AIURL != "https://chat.invalid/v1/chat/completions" || c.AgentURL != "http://127.0.0.1:8090/ask" || c.AgentToken != "test #1 $token" || len(c.SensitiveWords) != 0 {
		t.Fatal("incorrect file or process priority")
	}
	r := c.RAG
	if r.EmbeddingURL != "https://embed.invalid/v1/embeddings" || r.EmbeddingKey != "embed-test" || r.EmbeddingModel != "small" || r.Dimensions != 128 || r.RerankURL != "https://rank.invalid/v2/rerank" || r.RerankKey != "rank-test" || r.RerankModel != "rank" || r.ChunkSize != 240 || r.Overlap != 0 || r.TopK != 7 || r.TopN != 3 || r.Timeout != 500*time.Millisecond {
		t.Fatal("RAG values not loaded")
	}
	if _, ok := os.LookupEnv("AGENT_TOKEN"); ok {
		t.Fatal("configuration file changed the process environment")
	}
	t.Setenv("DATABASE_URL", "")
	c, err = LoadConfig()
	if err != nil || c.DatabaseURL != "" {
		t.Fatal("explicitly empty database override ignored")
	}
}

func TestLoadConfigDirectoriesAndOptOut(t *testing.T) {
	isolateConfig(t)
	root := t.TempDir()
	backend := filepath.Join(root, "backend")
	if err := os.Mkdir(backend, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(backend, ".env"), []byte("AGENT_TOKEN=local-test"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cwd := range []string{root, backend} {
		t.Chdir(cwd)
		c, err := LoadConfig()
		if err != nil || c.AgentToken != "local-test" || c.RAG.Dimensions != 1536 || c.RAG.ChunkSize != 500 || c.RAG.Overlap != 80 || c.RAG.TopK != 12 || c.RAG.TopN != 4 || c.RAG.Timeout != 10*time.Second || c.RAG.MinSimilarity != 0.35 {
			t.Fatal("unexpected config defaults")
		}
		for got, want := range map[string]string{c.SQLiteFile: "backend/data/turbo-blog-django.sqlite", c.SeedDataFile: "backend/data/db.json", c.DistDir: "frontend/dist", c.UploadDir: "assets/uploads"} {
			abs, err := filepath.Abs(got)
			if err != nil || abs != filepath.Join(root, want) {
				t.Fatalf("wrong default path for %s", want)
			}
		}
	}
	t.Setenv("ENV_FILE", "")
	c, err := LoadConfig()
	if err != nil || c.AgentToken != "" {
		t.Fatal("ENV_FILE opt-out ignored")
	}
}

func TestLoadConfigSanitizesErrors(t *testing.T) {
	isolateConfig(t)
	file := filepath.Join(t.TempDir(), "secret-placeholder")
	t.Setenv("ENV_FILE", file)
	for _, data := range []string{"", "!secret-placeholder", "DATABASE_URL=postgres://name:secret-placeholder@db:bad/database", "RAG_TOP_K=secret-placeholder", "RAG_TOP_K=2\nRAG_TOP_N=3", "RAG_MIN_SIMILARITY=NaN", "RAG_MIN_SIMILARITY=+Inf", "RAG_MIN_SIMILARITY=-0.1"} {
		if data != "" {
			if err := os.WriteFile(file, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := LoadConfig(); err == nil || strings.Contains(err.Error(), "secret-placeholder") {
			t.Fatal("missing or unsafe configuration error")
		}
	}
}

func TestLoadConfigLiteralSecrets(t *testing.T) {
	isolateConfig(t)
	file := filepath.Join(t.TempDir(), "博客 设置.env")
	t.Setenv("ENV_FILE", file)
	if err := os.WriteFile(file, []byte("\uFEFFADMIN_PASSWORD=\"a'b# $VALUE\"\r\nEMBEDDING_API_KEY=a$KEY\r\nRAG_MIN_SIMILARITY=0.6\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig()
	if err != nil || c.AdminPassword != "a'b# $VALUE" || c.RAG.EmbeddingKey != "a$KEY" || c.RAG.MinSimilarity != 0.6 {
		t.Fatal("literal values or similarity threshold not preserved")
	}
}

func TestAIMaxConcurrent(t *testing.T) {
	isolateConfig(t)
	for value, want := range map[string]int{"": 4, "0": 4, "-1": 4, "bad": 4, "2": 2} {
		t.Setenv("AI_MAX_CONCURRENT", value)
		if got := FromEnv().AIMaxConcurrent; got != want {
			t.Errorf("AI_MAX_CONCURRENT=%q: got %d, want %d", value, got, want)
		}
	}
}

func TestConfig(t *testing.T) {
	isolateConfig(t)
	t.Setenv("AI_PROVIDER", "deepseek")
	t.Setenv("AI_TIMEOUT_SECONDS", "0.25")
	cfg := FromEnv()
	if cfg.Address != "127.0.0.1:8080" || cfg.SQLiteFile != "data/turbo-blog-django.sqlite" || cfg.DistDir != "../frontend/dist" || cfg.UploadDir != "../assets/uploads" || cfg.AdminToken != "" || cfg.AdminPassword != "" || cfg.AIURL != "https://api.deepseek.com/chat/completions" || cfg.AIModel != "deepseek-chat" || cfg.AITimeout != 250*time.Millisecond {
		t.Fatal("configuration mismatch")
	}
}
