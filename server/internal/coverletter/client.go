package coverletter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type thinking struct {
	Type string `json:"type"`
}

type chatRequest struct {
	Model       string    `json:"model"`
	Messages    []Message `json:"messages"`
	Temperature float64   `json:"temperature"`
	MaxTokens   int       `json:"max_tokens"`
	Stream      bool      `json:"stream"`

	Thinking thinking `json:"thinking"`
}

type chatResponse struct {
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

type providerError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type Completion struct {
	Content      string
	FinishReason string
}

type Completer interface {
	Complete(ctx context.Context, messages []Message, temperature float64, maxTokens int) (Completion, error)
}

const (
	maxResponseBytes = 1 << 20
	retryPause       = 500 * time.Millisecond
	overloadPause    = 2 * time.Second
	maxAttempts      = 2

	zaiOverloadedCode = "1305"
)

type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config) *Client {
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout + 5*time.Second}}
}

func (c *Client) Complete(ctx context.Context, messages []Message, temperature float64, maxTokens int) (Completion, error) {
	if !c.cfg.Enabled() {
		return Completion{}, ErrNotConfigured
	}
	body, err := json.Marshal(chatRequest{
		Model:       c.cfg.Model,
		Messages:    messages,
		Temperature: temperature,
		MaxTokens:   maxTokens,
		Thinking:    thinking{Type: "disabled"},
	})
	if err != nil {
		return Completion{}, fmt.Errorf("coverletter: сборка запроса: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	var lastErr error
	var pause time.Duration
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return Completion{}, timeoutOr(ctx, lastErr)
			case <-time.After(pause):
			}
		}
		res, wait, err := c.once(ctx, body)
		if err == nil {
			return res, nil
		}
		lastErr, pause = err, wait
		if pause == 0 || ctx.Err() != nil {
			break
		}

		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < pause+time.Second {
			break
		}
	}
	return Completion{}, timeoutOr(ctx, lastErr)
}

func timeoutOr(ctx context.Context, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w: %v", ErrProviderTimeout, err)
	}
	return err
}

func (c *Client) once(ctx context.Context, body []byte) (res Completion, retry time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Completion{}, 0, fmt.Errorf("%w: адрес запроса: %v", ErrProviderFailed, err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Completion{}, 0, ctx.Err()
		}

		return Completion{}, retryPause, fmt.Errorf("%w: сеть: %v", ErrProviderFailed, err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return Completion{}, 0, ctx.Err()
		}
		return Completion{}, retryPause, fmt.Errorf("%w: чтение ответа: %v", ErrProviderFailed, err)
	}
	if len(raw) > maxResponseBytes {
		return Completion{}, 0, fmt.Errorf("%w: ответ больше %d байт", ErrProviderFailed, maxResponseBytes)
	}

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		var wait time.Duration
		if providerCode(raw) == zaiOverloadedCode {
			wait = overloadPause
		}
		return Completion{}, wait, fmt.Errorf("%w: %s", ErrProviderLimited, describe(resp.StatusCode, raw))
	case resp.StatusCode >= 500:
		return Completion{}, retryPause, fmt.Errorf("%w: %s", ErrProviderFailed, describe(resp.StatusCode, raw))
	case resp.StatusCode != http.StatusOK:
		return Completion{}, 0, fmt.Errorf("%w: %s", ErrProviderFailed, describe(resp.StatusCode, raw))
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Completion{}, 0, fmt.Errorf("%w: ответ не JSON: %v", ErrProviderFailed, err)
	}
	if len(parsed.Choices) == 0 {
		return Completion{}, 0, fmt.Errorf("%w: в ответе нет choices", ErrProviderFailed)
	}
	choice := parsed.Choices[0]
	if strings.TrimSpace(choice.Message.Content) == "" {
		return Completion{}, 0, fmt.Errorf("%w: пустой choices[0].message.content (finish_reason=%q)",
			ErrProviderFailed, choice.FinishReason)
	}
	return Completion{Content: choice.Message.Content, FinishReason: choice.FinishReason}, 0, nil
}

func providerCode(raw []byte) string {
	var pe providerError
	_ = json.Unmarshal(raw, &pe)
	return pe.Error.Code
}

func describe(status int, raw []byte) string {
	var pe providerError
	if json.Unmarshal(raw, &pe) == nil && (pe.Error.Code != "" || pe.Error.Message != "") {
		return fmt.Sprintf("HTTP %d, код %q: %s", status, pe.Error.Code, truncateRunes(pe.Error.Message, 200))
	}
	return fmt.Sprintf("HTTP %d", status)
}
