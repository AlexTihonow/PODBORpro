package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/config"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/data"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/export"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/fetch"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/httpx"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/labelset"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/links"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/logx"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/push"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources/habr"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources/hh"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/tag"
)

var registry = map[string]func(sources.Getter) sources.Source{
	hh.Code:   func(g sources.Getter) sources.Source { return hh.New(g) },
	habr.Code: func(g sources.Getter) sources.Source { return habr.New(g) },
}

const usage = `использование: scraper <links|fetch|tag|push|export|labelset|all> [флаги]

флаги:
`

type flags struct {
	config      string
	dataDir     string
	profile     string
	browser     bool
	engine      string
	limit       int
	retryFailed bool
	refetch     bool
	since       string
	exportPath  string
	labelPath   string
}

func main() {
	if len(os.Args) < 2 || strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprint(os.Stderr, usage)
		newFlagSet(&flags{}).PrintDefaults()
		os.Exit(2)
	}
	cmd := os.Args[1]
	var f flags
	fs := newFlagSet(&f)
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
	log := logx.New(logx.FromEnv())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cmd, f, log); err != nil {
		if errors.Is(err, context.Canceled) {
			log.Info("остановлено; повторный запуск той же командой продолжит с места остановки")
			os.Exit(130)
		}
		log.Error("сбор завершился с ошибкой", "err", err)
		os.Exit(1)
	}
}

func newFlagSet(f *flags) *flag.FlagSet {
	fs := flag.NewFlagSet("scraper", flag.ContinueOnError)
	fs.StringVar(&f.config, "config", "sources.yaml", "файл настроек")
	fs.StringVar(&f.dataDir, "data", "data", "папка с результатами этапов")
	fs.StringVar(&f.profile, "profile", "normal", "normal — обычный запуск; bootstrap — первый сбор: вся выдача, bootstrap_queries, сайты параллельно")
	fs.BoolVar(&f.browser, "browser", false, "открывать страницы в Chrome с окном; при проверке «не робот» ждать, пока вы её пройдёте")
	fs.StringVar(&f.engine, "engine", "auto", "-browser: auto — Chrome, а если его нет, Safari (macOS); chrome; safari — обычный Safari через AppleScript")
	fs.IntVar(&f.limit, "limit", 0, "fetch: не больше стольких страниц за запуск (0 — без ограничения)")
	fs.BoolVar(&f.retryFailed, "retry-failed", false, "fetch: заново разобрать страницы из data/html/failed/")
	fs.BoolVar(&f.refetch, "refetch", false, "fetch: скачать заново вакансии, скачанные за -since")
	fs.StringVar(&f.since, "since", "7d", "fetch -refetch: за какой срок (7d, 36h)")
	fs.StringVar(&f.labelPath, "label-out", "data/to-label.jsonl", "файл для ручной разметки (JSONL); fetch и all обновляют его после каждой вакансии, пустая строка — не вести")
	fs.StringVar(&f.exportPath, "out", "../web/data/vacancies.json", "export: куда записать каталог для демо")
	return fs
}

type site struct {
	code string
	cfg  config.Source
	src  sources.Source
	get  *httpx.Client

	attempted bool
	stopErr   error
	fetched   int
	errors    int
}

func (s *site) blocked() bool { return errors.Is(s.stopErr, httpx.ErrBlocked) }

func (s *site) status() string {
	switch {
	case s.stopErr == nil:
		return "success"
	case s.fetched > 0:
		return "partial"
	}
	return "failed"
}

type app struct {
	f     flags
	cfg   config.Config
	st    *data.Store
	sites []*site
	log   *slog.Logger
	start time.Time

	bootstrap bool
	browser   *httpx.Browser
	safari    *httpx.Safari
	browserMu sync.Mutex
	tagPushMu sync.Mutex
	siteMu    sync.Mutex
}

func run(ctx context.Context, cmd string, f flags, log *slog.Logger) error {
	switch cmd {
	case "links", "fetch", "tag", "push", "export", "labelset", "all":
	default:
		return fmt.Errorf("неизвестная команда %q, нужна links, fetch, tag, push, export, labelset или all", cmd)
	}
	if f.engine != "auto" && f.engine != "chrome" && f.engine != "safari" {
		return fmt.Errorf("-engine: auto, chrome или safari, а не %q", f.engine)
	}
	if f.profile != "normal" && f.profile != "bootstrap" {
		return fmt.Errorf("-profile: normal или bootstrap, а не %q", f.profile)
	}
	cfg, err := config.Load(f.config)
	if err != nil {
		return err
	}
	st, err := data.Open(f.dataDir)
	if err != nil {
		return err
	}
	log.Info("запуск", "command", cmd, "profile", f.profile, "data", f.dataDir, "limit", f.limit,
		"laya", cfg.LayaURL, "push", cfg.PodborURL != "")
	a := &app{f: f, cfg: cfg, st: st, log: log, start: time.Now().UTC(), bootstrap: f.profile == "bootstrap"}
	if (cmd == "fetch" || cmd == "all") && f.labelPath != "" {
		a.watchLabelset()
	}
	defer func() { log.Info("готово", "took", time.Since(a.start).Round(time.Second).String()) }()
	if cmd == "links" || cmd == "fetch" || cmd == "all" {
		if err := a.openSites(); err != nil {
			return err
		}
		defer a.closeBrowser()
	}

	switch cmd {
	case "links":
		a.stageLinks(ctx)
		return a.collected(ctx)
	case "fetch":
		a.stageFetch(ctx)
		return a.collected(ctx)
	case "tag":
		defer logx.Group("tag")()
		_, err := tag.Run(ctx, st, tag.NewClient(cfg.LayaURL), log)
		return err
	case "push":
		defer logx.Group("push")()
		_, err := push.Push(ctx, st, push.NewClient(cfg.PodborURL, cfg.ImportToken), nil, log)
		return err
	case "export":
		defer logx.Group("export")()
		return export.Run(st, f.exportPath, log)
	case "labelset":
		return labelset.Run(st, f.labelPath, log)
	}

	a.stageLinks(ctx)
	a.stageFetch(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	endPush := logx.Group("tag + push")
	pushErr := a.tagAndPush(ctx)
	endPush()
	collectErr := a.collected(ctx)
	endExport := logx.Group("export")
	exportErr := export.Run(st, f.exportPath, log)
	endExport()
	return errors.Join(collectErr, pushErr, exportErr)
}

func (a *app) openSites() error {
	needBrowser := a.f.browser
	for _, sc := range a.cfg.Sources {
		if sc.IsEnabled() && sc.Render == "browser" {
			needBrowser = true
		}
	}
	if needBrowser {
		if err := a.openBrowser(a.f.browser); err != nil {
			return err
		}
	}
	for _, sc := range a.cfg.Sources {
		if !sc.IsEnabled() {
			continue
		}
		mk, ok := registry[sc.Code]
		if !ok {
			return fmt.Errorf("sources.yaml: неизвестный источник %q", sc.Code)
		}
		opt := httpx.Options{UserAgent: a.cfg.UserAgent, PauseMin: a.cfg.Pause.Min, PauseMax: a.cfg.Pause.Max,
			Log: a.log.With("source", sc.Code)}
		if a.f.browser || sc.Render == "browser" {
			switch {
			case a.safari != nil:
				opt.Render = a.safari
			case a.browser != nil:
				opt.Render = a.browser.Tab()
			}
		}
		if opt.Render == nil && interactive() {
			opt.Fallback = a.windowRenderer
		}
		get := httpx.New(opt)
		a.sites = append(a.sites, &site{code: sc.Code, cfg: sc, src: mk(get), get: get})
	}
	if len(a.sites) == 0 {
		return errors.New("sources.yaml: нет включённых источников")
	}
	return nil
}

// watchLabelset держит файл для разметки в актуальном состоянии: пишет его
// сразу и переписывает после каждой новой или изменённой вакансии.
func (a *app) watchLabelset() {
	var mu sync.Mutex
	var lastErr string
	update := func(vs []sources.Vacancy) {
		mu.Lock()
		defer mu.Unlock()
		err := labelset.Sync(a.f.labelPath, vs)
		switch {
		case err != nil && err.Error() != lastErr:
			a.log.Warn("файл для разметки не обновлён", "out", a.f.labelPath, "err", err)
		case err == nil && lastErr != "":
			a.log.Info("файл для разметки снова обновляется", "out", a.f.labelPath)
		}
		lastErr = ""
		if err != nil {
			lastErr = err.Error()
		}
	}
	update(a.st.Vacancies(nil))
	a.st.OnVacancies = update
}

// interactive сообщает, запущен ли сборщик из терминала: только тогда есть
// кому пройти проверку «не робот» в окне браузера.
func interactive() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// windowRenderer открывает браузер с окном, когда сайт заблокировал HTTP-запрос,
// чтобы проверку «не робот» можно было пройти руками.
func (a *app) windowRenderer() (httpx.Renderer, error) {
	a.browserMu.Lock()
	defer a.browserMu.Unlock()
	switch {
	case a.safari != nil:
		return a.safari, nil
	case a.browser != nil && a.browser.Window():
		return a.browser.Tab(), nil
	case a.browser != nil:
		return nil, errors.New("Chrome уже запущен без окна; запустите с -browser")
	}
	if err := a.openBrowser(true); err != nil {
		return nil, err
	}
	if a.safari != nil {
		return a.safari, nil
	}
	return a.browser.Tab(), nil
}

// openBrowser запускает движок из -engine. В режиме auto сначала пробует Chrome,
// а на macOS без Chrome переходит на Safari.
func (a *app) openBrowser(window bool) error {
	if a.f.engine == "safari" {
		sf, err := httpx.NewSafari(nil)
		if err != nil {
			return err
		}
		a.safari = sf
		return nil
	}
	b, err := httpx.NewBrowser(httpx.BrowserOptions{
		UserAgent:  a.cfg.UserAgent,
		ProfileDir: filepath.Join(a.f.dataDir, "browser_profile"),
		Window:     window,
	})
	if err == nil {
		a.browser = b
		a.log.Info("браузер", "engine", "chrome")
		return nil
	}
	if a.f.engine == "chrome" || runtime.GOOS != "darwin" {
		return err
	}
	a.log.Warn("Chrome не запустился, открываю Safari", "err", err)
	sf, serr := httpx.NewSafari(nil)
	if serr != nil {
		return errors.Join(err, serr)
	}
	a.safari = sf
	a.log.Info("браузер", "engine", "safari")
	return nil
}

func (a *app) closeBrowser() {
	if a.browser != nil {
		a.browser.Close()
	}
}

func (a *app) eachSite(ctx context.Context, fn func(*site) error) {
	var wg sync.WaitGroup
	for _, s := range a.sites {
		if s.stopErr != nil || ctx.Err() != nil {
			continue
		}
		if until, ok := a.st.Suspended(s.code); ok {
			s.stopErr = fmt.Errorf("сайт блокировал сбор %d запуска подряд, пропускаем до %s",
				data.BlocksToSuspend, until.Format(time.RFC3339))
			a.log.Warn("сайт пропущен", "source", s.code, "until", until.Format(time.RFC3339))
			continue
		}
		s.attempted = true
		do := func() {
			if err := fn(s); err != nil && ctx.Err() == nil {
				a.siteMu.Lock()
				s.stopErr = err
				a.siteMu.Unlock()
				a.log.Warn("сбор сайта остановлен", "source", s.code, "reason", reason(err))
			}
		}
		if a.bootstrap {
			wg.Go(do)
		} else {
			do()
		}
	}
	wg.Wait()
}

func reason(err error) string {
	switch {
	case errors.Is(err, httpx.ErrBlocked):
		return "blocked"
	case errors.Is(err, httpx.ErrRateLimited):
		return "rate_limited"
	case errors.Is(err, httpx.ErrDisallowed):
		return "robots"
	}
	return "error"
}

func (a *app) stageLinks(ctx context.Context) {
	defer logx.Group("links")()
	a.eachSite(ctx, func(s *site) error {
		stats, err := links.Run(ctx, a.st, s.src, a.cfg.Queries(s.cfg, a.bootstrap), a.bootstrap, a.log)
		a.siteMu.Lock()
		s.errors += stats.Errors + stats.Disallowed
		a.siteMu.Unlock()
		return err
	})
}

func (a *app) stageFetch(ctx context.Context) {
	defer logx.Group("fetch")()
	opt := fetch.Options{Limit: fetch.NewLimit(a.f.limit), RetryFailed: a.f.retryFailed}
	if a.f.refetch {
		d, err := parseSince(a.f.since)
		if err != nil {
			a.log.Error("-since", "err", err)
			return
		}
		t := time.Now().Add(-d)
		opt.Refetch = &t
	}
	if a.bootstrap {
		opt.Every = 500
		opt.OnEvery = func(ctx context.Context) error {
			if err := a.tagAndPush(ctx); err != nil {
				a.log.Warn("промежуточная отправка не удалась, повторим в конце", "err", err)
			}
			return nil
		}
	}
	a.eachSite(ctx, func(s *site) error {
		stats, err := fetch.Run(ctx, a.st, s.src, s.get, opt, a.log)
		a.siteMu.Lock()
		s.fetched += stats.Created + stats.Updated + stats.Unchanged
		s.errors += stats.Errors + stats.Failed
		a.siteMu.Unlock()
		return err
	})
}

func (a *app) tagAndPush(ctx context.Context) error {
	a.tagPushMu.Lock()
	defer a.tagPushMu.Unlock()
	if _, err := tag.Run(ctx, a.st, tag.NewClient(a.cfg.LayaURL), a.log); err != nil {
		a.log.Warn("разметка не удалась, вакансии уйдут без тегов", "err", err)
	}
	if a.cfg.PodborURL == "" {
		a.log.Info("PODBOR_URL не задан, отправка на сервер пропущена")
		return nil
	}
	_, err := push.Push(ctx, a.st, push.NewClient(a.cfg.PodborURL, a.cfg.ImportToken), a.runReport(), a.log)
	if err != nil {
		return fmt.Errorf("отправка: %w", err)
	}
	return nil
}

func (a *app) runReport() *push.Run {
	a.siteMu.Lock()
	defer a.siteMu.Unlock()
	r := &push.Run{StartedAt: a.start}
	for _, s := range a.sites {
		sr := push.SourceRun{Source: s.code, Status: s.status(), Fetched: s.fetched, Errors: s.errors}
		if s.stopErr != nil {
			sr.Error = reason(s.stopErr)
		}
		r.Sources = append(r.Sources, sr)
	}
	return r
}

func (a *app) collected(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	defer logx.Group("итог")()
	ok := 0
	for _, s := range a.sites {
		if s.attempted {
			r := ""
			if s.stopErr != nil {
				r = reason(s.stopErr)
			}
			if err := a.st.SiteResult(s.code, s.blocked(), r); err != nil {
				return err
			}
		}
		if s.status() != "failed" {
			ok++
		}
		a.log.Info("итог сайта", "source", s.code, "status", s.status(), "fetched", s.fetched, "errors", s.errors)
	}
	if ok == 0 {
		return errors.New("не собрался ни один сайт")
	}
	return nil
}

func parseSince(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		d, err := strconv.Atoi(n)
		if err != nil || d < 0 {
			return 0, fmt.Errorf("не понял срок %q", s)
		}
		return time.Duration(d) * 24 * time.Hour, nil
	}
	return time.ParseDuration(s)
}
