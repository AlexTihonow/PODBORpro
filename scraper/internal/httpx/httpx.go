package httpx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrBlocked     = errors.New("сайт заблокировал запрос (403 или проверка «не робот»)")
	ErrRateLimited = errors.New("сайт просит снизить частоту запросов (429/503)")
	ErrDisallowed  = errors.New("адрес запрещён в robots.txt")
)

type Response struct {
	Status int
	Body   []byte
	URL    string
}

type Renderer interface {
	Render(ctx context.Context, url string) (Response, error)
}

type Options struct {
	UserAgent  string
	Agent      string
	PauseMin   time.Duration
	PauseMax   time.Duration
	Timeout    time.Duration
	RetryAfter time.Duration
	Retries    int
	Render     Renderer
	// Fallback вызывается, когда сайт заблокировал обычный HTTP-запрос
	// (403 или проверка «не робот»). Он возвращает браузер с окном, в котором
	// можно пройти проверку; дальше все запросы сайта идут через него.
	Fallback func() (Renderer, error)
	HTTP     *http.Client
	Sleep    func(ctx context.Context, d time.Duration) error
	Log      *slog.Logger
}

const maxBody = 15 << 20

type Client struct {
	opt  Options
	http *http.Client

	mu     sync.Mutex
	last   time.Time
	robots map[string]*Robots
}

func New(opt Options) *Client {
	if opt.Agent == "" {
		opt.Agent, _, _ = strings.Cut(opt.UserAgent, "/")
	}
	if opt.Timeout == 0 {
		opt.Timeout = 30 * time.Second
	}
	if opt.RetryAfter == 0 {
		opt.RetryAfter = 10 * time.Minute
	}
	if opt.Retries == 0 {
		opt.Retries = 3
	}
	if opt.Sleep == nil {
		opt.Sleep = sleep
	}
	if opt.Log == nil {
		opt.Log = slog.New(slog.DiscardHandler)
	}
	c := &Client{opt: opt, robots: map[string]*Robots{}}
	hc := http.Client{Timeout: opt.Timeout}
	if opt.HTTP != nil {
		hc = *opt.HTTP
	}
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("слишком много перенаправлений")
		}
		if isCaptchaURL(req.URL) {
			return ErrBlocked
		}
		if !c.allowed(req.Context(), req.URL) {
			return fmt.Errorf("%w: перенаправление", ErrDisallowed)
		}
		return nil
	}
	c.http = &hc
	return c
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) Allowed(ctx context.Context, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.allowed(ctx, u)
}

func (c *Client) allowed(ctx context.Context, u *url.URL) bool {
	host := u.Scheme + "://" + u.Host
	r, ok := c.robots[host]
	if !ok {
		r = c.fetchRobots(ctx, host)
		c.robots[host] = r
	}
	return r.Allowed(u.RequestURI())
}

func (c *Client) fetchRobots(ctx context.Context, host string) *Robots {
	if err := c.pause(ctx); err != nil {
		return DisallowAll
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, host+"/robots.txt", nil)
	if err != nil {
		return DisallowAll
	}
	req.Header.Set("User-Agent", c.opt.UserAgent)
	plain := http.Client{Timeout: c.http.Timeout, Transport: c.http.Transport}
	resp, err := plain.Do(req)
	c.last = time.Now()
	if err != nil {
		return DisallowAll
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode >= 500:
		return DisallowAll
	case resp.StatusCode >= 400:
		return AllowAll
	case resp.StatusCode == 200:
		return ParseRobots(body, c.opt.Agent)
	}
	return AllowAll
}

func (c *Client) pause(ctx context.Context) error {
	if c.last.IsZero() || c.opt.PauseMax <= 0 {
		return ctx.Err()
	}
	d := c.opt.PauseMin
	if c.opt.PauseMax > c.opt.PauseMin {
		d += rand.N(c.opt.PauseMax - c.opt.PauseMin)
	}
	if wait := d - time.Since(c.last); wait > 0 {
		return c.opt.Sleep(ctx, wait)
	}
	return ctx.Err()
}

func (c *Client) Get(ctx context.Context, rawURL string) (Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return Response{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.allowed(ctx, u) {
		c.opt.Log.Debug("запрещено robots.txt", "url", rawURL)
		return Response{}, ErrDisallowed
	}
	resp, err := c.get(ctx, rawURL)
	if errors.Is(err, ErrBlocked) && ctx.Err() == nil && c.switchToBrowser() {
		return c.get(ctx, rawURL)
	}
	return resp, err
}

// switchToBrowser переводит клиент с HTTP на браузер из Options.Fallback.
func (c *Client) switchToBrowser() bool {
	if c.opt.Render != nil || c.opt.Fallback == nil {
		return false
	}
	r, err := c.opt.Fallback()
	if err != nil {
		c.opt.Log.Warn("браузер для проверки «не робот» не открылся", "err", err)
		return false
	}
	c.opt.Log.Warn("сайт заблокировал запрос, дальше открываю страницы в браузере")
	c.opt.Render = r
	return true
}

func (c *Client) get(ctx context.Context, rawURL string) (Response, error) {
	log := c.opt.Log
	var lastErr error
	for attempt := range c.opt.Retries {
		if attempt > 0 {
			wait := time.Duration(attempt) * 10 * time.Second
			log.Warn("повтор запроса", "url", rawURL, "attempt", attempt+1, "of", c.opt.Retries, "wait", wait.String(), "err", lastErr)
			if err := c.opt.Sleep(ctx, wait); err != nil {
				return Response{}, err
			}
		}
		if err := c.pause(ctx); err != nil {
			return Response{}, err
		}
		started := time.Now()
		resp, retryAfter, err := c.do(ctx, rawURL)
		c.last = time.Now()
		log.Debug("запрос", "url", rawURL, "status", resp.Status, "bytes", len(resp.Body),
			"took", c.last.Sub(started).Round(time.Millisecond).String(), "err", err)
		switch {
		case errors.Is(err, ErrBlocked), errors.Is(err, ErrDisallowed), ctx.Err() != nil:
			return Response{}, err
		case err != nil:
			lastErr = err
			continue
		}
		switch {
		case resp.Status == http.StatusTooManyRequests || resp.Status == http.StatusServiceUnavailable:
			if retryAfter == 0 {
				retryAfter = c.opt.RetryAfter
			}
			log.Warn("сайт просит подождать", "url", rawURL, "status", resp.Status, "wait", retryAfter.String())
			if err := c.opt.Sleep(ctx, retryAfter); err != nil {
				return Response{}, err
			}
			c.last = time.Now()
			return Response{}, ErrRateLimited
		case resp.Status == http.StatusForbidden:
			log.Warn("доступ закрыт", "url", rawURL, "status", resp.Status)
			return Response{}, ErrBlocked
		case resp.Status >= 500:
			lastErr = fmt.Errorf("ответ %d", resp.Status)
			continue
		case isCaptchaPage(resp):
			log.Warn("проверка «не робот»", "url", rawURL)
			return Response{}, ErrBlocked
		}
		return resp, nil
	}
	return Response{}, lastErr
}

func (c *Client) do(ctx context.Context, rawURL string) (Response, time.Duration, error) {
	if c.opt.Render != nil {
		r, err := c.opt.Render.Render(ctx, rawURL)
		return r, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Response{}, 0, err
	}
	req.Header.Set("User-Agent", c.opt.UserAgent)
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9")
	resp, err := c.http.Do(req)
	if err != nil {
		var uerr *url.Error
		if errors.As(err, &uerr) && (errors.Is(uerr.Err, ErrBlocked) || errors.Is(uerr.Err, ErrDisallowed)) {
			return Response{}, 0, uerr.Err
		}
		return Response{}, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return Response{}, 0, err
	}
	return Response{Status: resp.StatusCode, Body: body, URL: resp.Request.URL.String()},
		parseRetryAfter(resp.Header.Get("Retry-After")), nil
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

func IsCaptcha(body []byte) bool {
	m := titleRe.FindSubmatch(body)
	if m == nil {
		return false
	}
	t := bytes.ToLower(m[1])
	return bytes.Contains(t, []byte("не робот")) || bytes.Contains(t, []byte("captcha")) ||
		bytes.Contains(t, []byte("капча"))
}

// isCaptchaPage узнаёт проверку по заголовку или по адресу, на который
// перенаправил сайт (hh.ru уводит на /account/captcha).
func isCaptchaPage(r Response) bool {
	if IsCaptcha(r.Body) {
		return true
	}
	u, err := url.Parse(r.URL)
	return err == nil && isCaptchaURL(u)
}

func isCaptchaURL(u *url.URL) bool {
	return strings.Contains(strings.ToLower(u.Path), "captcha")
}
