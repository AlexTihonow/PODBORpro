// Package tag размечает собранные вакансии правилами (internal/rules).
package tag

import (
	"context"
	"log/slog"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/data"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/rules"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

const (
	// ChunkSize — сколько вакансий размечается между сохранениями хранилища.
	ChunkSize = 100
	MaxText   = 2400
)

type Stats struct {
	Pending int
	Tagged  int
}

// pending: вакансия ещё не размечена, её текст изменился или её разметили не
// текущей версией правил (например, старой моделью).
func pending(v sources.Vacancy) bool {
	return v.NeedsTagging() || *v.TaggedWith != rules.Version
}

func Run(ctx context.Context, st *data.Store, log *slog.Logger) (Stats, error) {
	todo := st.Vacancies(pending)
	s := Stats{Pending: len(todo)}
	if len(todo) > 0 {
		log.Info("разметка правилами", "pending", len(todo), "rules", rules.Version)
	}
	defer func() { log.Info("разметка", "pending", s.Pending, "tagged", s.Tagged) }()

	for start := 0; start < len(todo); start += ChunkSize {
		if err := ctx.Err(); err != nil {
			return s, err
		}
		chunk := todo[start:min(start+ChunkSize, len(todo))]
		started := time.Now()
		results := classifyAll(chunk)
		keys := make([]string, len(chunk))
		byKey := make(map[string]rules.Result, len(chunk))
		for i, v := range chunk {
			keys[i] = v.Key()
			byKey[v.Key()] = results[i]
		}
		err := st.UpdateVacancies(keys, func(v *sources.Vacancy) {
			r := byKey[v.Key()]
			review := r.NeedsReview
			version := rules.Version
			v.Tags, v.Labels, v.NeedsReview = r.Tags, r.Labels, &review
			v.TaggedWith, v.TaggedHash = &version, v.ContentHash
		})
		if err != nil {
			return s, err
		}
		s.Tagged += len(chunk)
		log.Info("пачка размечена", "done", start+len(chunk), "of", len(todo),
			"took", time.Since(started).Round(time.Millisecond).String())
	}
	return s, nil
}

// classifyAll размечает вакансии параллельно на всех ядрах; порядок ответов
// совпадает с порядком вакансий.
func classifyAll(vs []sources.Vacancy) []rules.Result {
	out := make([]rules.Result, len(vs))
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(vs)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				out[i] = rules.Classify(Input(vs[i]))
			}
		}()
	}
	for i := range vs {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

// Input — то, что правила видят в вакансии.
func Input(v sources.Vacancy) rules.Item {
	return rules.Item{
		Title:         v.Title,
		Text:          Text(v),
		Experience:    v.Experience,
		WorkFormatRaw: v.WorkFormatRaw,
		Skills:        v.SkillsRaw,
	}
}

var (
	reqWords  = []string{"требован", "ожидаем", "ждём", "ждем", "нам важно", "необходим", "важно уметь", "requirements", "you have"}
	stopWords = []string{"условия", "предлагаем", "обязанност", "задачи", "чем предстоит", "будет плюсом", "плюсом", "о компании", "что мы даём", "что мы даем", "бонус"}
)

func Text(v sources.Vacancy) string {
	var parts []string
	if v.Experience != "" {
		parts = append(parts, "Опыт: "+v.Experience+".")
	}
	if v.WorkFormatRaw != "" {
		parts = append(parts, "Формат работы: "+v.WorkFormatRaw+".")
	}
	req := Requirements(v.Description)
	if len(v.SkillsRaw) > 0 {
		req = strings.TrimSpace(req + " Навыки: " + strings.Join(v.SkillsRaw, ", ") + ".")
	}
	if req != "" {
		parts = append(parts, "Требования: "+req)
	}
	parts = append(parts, strings.ReplaceAll(v.Description, "\n", " "))
	return truncate(strings.Join(parts, " "), MaxText)
}

func Requirements(desc string) string {
	var out []string
	collecting := false
	for _, line := range strings.Split(desc, "\n") {
		low := strings.ToLower(line)
		heading := !strings.HasPrefix(line, "- ") && utf8.RuneCountInString(line) < 60
		switch {
		case heading && hasAny(low, reqWords):
			collecting = true
		case collecting && heading && hasAny(low, stopWords):
			return strings.Join(out, " ")
		case collecting:
			out = append(out, strings.TrimPrefix(line, "- "))
		}
	}
	return strings.Join(out, " ")
}

func hasAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
