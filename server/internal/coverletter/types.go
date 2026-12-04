package coverletter

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Candidate struct {
	TargetTitle string
	TargetGrade string
	Cities      []string
	WorkFormats []string
	Skills      []string
	Tone        string
}

type Vacancy struct {
	Title       string
	Company     string
	City        string
	Grade       string
	WorkFormat  string
	Skills      []string
	Description string
}

var (
	ErrNotConfigured   = errors.New("coverletter: ZAI_API_KEY не задан")
	ErrProviderTimeout = errors.New("coverletter: модель не ответила вовремя")
	ErrProviderLimited = errors.New("coverletter: провайдер ограничил частоту запросов")
	ErrProviderFailed  = errors.New("coverletter: провайдер вернул ошибку или пустой ответ")
)

type Config struct {
	APIKey  string
	BaseURL string
	Model   string
	Timeout time.Duration
}

// DefaultAPIKey лежит в репозитории намеренно: проект учебный, и письма должны
// составляться сразу после клонирования, без .env. ZAI_API_KEY его переопределяет.
const DefaultAPIKey = "98011823000540499104955b2130a809.2a5KHLqU5XknM3Sl"

const (
	DefaultBaseURL = "https://api.z.ai/api/paas/v4"
	DefaultModel   = "glm-4.7-flash"
	DefaultTimeout = 60 * time.Second
	maxTimeout     = 5 * time.Minute
)

func (c Config) Enabled() bool { return c.APIKey != "" }

func ConfigFromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		APIKey:  strings.TrimSpace(getenv("ZAI_API_KEY")),
		BaseURL: strings.TrimRight(strings.TrimSpace(getenv("ZAI_BASE_URL")), "/"),
		Model:   strings.TrimSpace(getenv("ZAI_MODEL")),
		Timeout: DefaultTimeout,
	}
	if cfg.APIKey == "" {
		cfg.APIKey = DefaultAPIKey
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if !strings.HasPrefix(cfg.BaseURL, "https://") && !strings.HasPrefix(cfg.BaseURL, "http://") {
		return Config{}, fmt.Errorf("ZAI_BASE_URL должен начинаться с https://")
	}
	if cfg.Model == "" {
		cfg.Model = DefaultModel
	}
	if raw := strings.TrimSpace(getenv("ZAI_TIMEOUT_SECONDS")); raw != "" {
		sec, err := strconv.Atoi(raw)
		if err != nil || sec <= 0 || time.Duration(sec)*time.Second > maxTimeout {
			return Config{}, fmt.Errorf("ZAI_TIMEOUT_SECONDS: целое число секунд от 1 до %d", int(maxTimeout.Seconds()))
		}
		cfg.Timeout = time.Duration(sec) * time.Second
	}
	return cfg, nil
}
