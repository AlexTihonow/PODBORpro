package httpx

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

// fakeSafari изображает Safari: после смены URL страница «грузится» два опроса.
type fakeSafari struct {
	pages   []string // что вернёт outerHTML на каждом следующем переходе
	nav     int
	polls   int
	marker  bool
	visited []string
}

func (f *fakeSafari) run(_ context.Context, script string, args ...string) (string, error) {
	if strings.Contains(script, "set URL") {
		f.visited = append(f.visited, args[1])
		f.nav++
		f.polls = 0
		return "", nil
	}
	code := args[1]
	switch {
	case strings.HasPrefix(code, "window."+safariMarker+"="):
		f.marker = true
		return "1", nil
	case strings.Contains(code, "readyState"):
		f.polls++
		if f.polls < 2 {
			return "wait", nil
		}
		f.marker = false
		return "ready", nil
	case code == "document.documentElement.outerHTML":
		return f.pages[f.nav-1], nil
	case code == "location.href":
		return f.visited[len(f.visited)-1], nil
	case strings.Contains(code, "responseStatus"):
		return "0", nil
	}
	return "", nil
}

func TestSafariRender(t *testing.T) {
	f := &fakeSafari{pages: []string{"<html><body>ok</body></html>"}}
	s := &Safari{window: "1", run: f.run, prompt: NewPrompt(strings.NewReader(""), &bytes.Buffer{})}
	resp, err := s.Render(context.Background(), "https://hh.ru/vacancy/1")
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != 200 || string(resp.Body) != f.pages[0] || resp.URL != "https://hh.ru/vacancy/1" {
		t.Fatalf("resp = %+v", resp)
	}
}

func TestSafariRenderCaptchaRetries(t *testing.T) {
	captcha := `<html><head><title>Подтвердите, что вы не робот</title></head><body></body></html>`
	if !IsCaptcha([]byte(captcha)) {
		t.Fatal("заглушка капчи не распознаётся IsCaptcha")
	}
	f := &fakeSafari{pages: []string{captcha, "<html><body>ok</body></html>"}}
	out := &bytes.Buffer{}
	s := &Safari{window: "1", run: f.run, prompt: NewPrompt(strings.NewReader("\n"), out)}
	resp, err := s.Render(context.Background(), "https://hh.ru/vacancy/1")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.visited) != 2 || string(resp.Body) != f.pages[1] {
		t.Fatalf("visited=%v body=%s", f.visited, resp.Body)
	}
	if !strings.Contains(out.String(), "Safari") {
		t.Fatalf("prompt = %q", out.String())
	}
}
