package httpx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Safari открывает страницы в обычном Safari через AppleScript. В отличие от
// safaridriver, окно остаётся обычным: проверку «не робот» можно пройти руками,
// и сессия при этом не обрывается. Нужно один раз включить в Safari
// «Разработка → Разрешить JavaScript из Apple Events».
type Safari struct {
	mu     sync.Mutex
	window string
	prompt *Prompt
	run    func(ctx context.Context, script string, args ...string) (string, error)
}

// Маркер ставится на текущую страницу перед переходом: пока он виден,
// новая страница ещё не открылась.
const safariMarker = "__podborNav"

func NewSafari(prompt *Prompt) (*Safari, error) {
	if prompt == nil {
		prompt = NewPrompt(os.Stdin, os.Stderr)
	}
	s := &Safari{prompt: prompt, run: osascript}
	id, err := s.run(context.Background(), `tell application "Safari"
	make new document with properties {URL:"about:blank"}
	return id of front window
end tell`)
	if err != nil {
		return nil, fmt.Errorf("запуск Safari: %w", err)
	}
	s.window = strings.TrimSpace(id)
	if _, err := s.js(context.Background(), "1"); err != nil {
		return nil, fmt.Errorf("Safari не выполняет JavaScript: включите «Разработка → Разрешить JavaScript из Apple Events»: %w", err)
	}
	return s, nil
}

func (s *Safari) Close() {}

func (s *Safari) Render(ctx context.Context, url string) (Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	resp, err := s.open(ctx, url)
	if err != nil || !IsCaptcha(resp.Body) {
		return resp, err
	}
	if err := s.prompt.Wait("Сайт показал проверку «не робот». Пройдите её в окне Safari и нажмите Enter"); err != nil {
		return resp, err
	}
	return s.open(ctx, url)
}

func (s *Safari) open(ctx context.Context, url string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	if _, err := s.js(ctx, "window."+safariMarker+"=1"); err != nil {
		return Response{}, err
	}
	if _, err := s.run(ctx, `on run argv
	tell application "Safari" to set URL of current tab of window id (item 1 of argv as integer) to (item 2 of argv)
end run`, s.window, url); err != nil {
		return Response{}, err
	}
	for {
		state, err := s.js(ctx, "(typeof window."+safariMarker+"==='undefined'&&document.readyState==='complete')?'ready':'wait'")
		if err == nil && state == "ready" {
			break
		}
		select {
		case <-ctx.Done():
			return Response{}, fmt.Errorf("Safari: страница не загрузилась: %w", ctx.Err())
		case <-time.After(300 * time.Millisecond):
		}
	}
	if err := sleepCtx(ctx, time.Second); err != nil {
		return Response{}, err
	}
	html, err := s.js(ctx, "document.documentElement.outerHTML")
	if err != nil {
		return Response{}, err
	}
	final, err := s.js(ctx, "location.href")
	if err != nil {
		return Response{}, err
	}
	status := 200
	if raw, err := s.js(ctx, "String((performance.getEntriesByType('navigation')[0]||{}).responseStatus||0)"); err == nil {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			status = n
		}
	}
	return Response{Status: status, Body: []byte(html), URL: final}, nil
}

func (s *Safari) js(ctx context.Context, code string) (string, error) {
	return s.run(ctx, `on run argv
	tell application "Safari" to do JavaScript (item 2 of argv) in current tab of window id (item 1 of argv as integer)
end run`, s.window, code)
}

func osascript(ctx context.Context, script string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "osascript", append([]string{"-e", script}, args...)...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}
