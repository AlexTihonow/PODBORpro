package tag

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/data"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/rules"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestTagStoresAnswers(t *testing.T) {
	st, _ := data.Open(t.TempDir())
	for i := range ChunkSize + 20 {
		v := sources.Vacancy{Source: "fake", ExternalID: strconv.Itoa(i), Title: "Senior Go-разработчик",
			Description: "Требования: Go, английский B2", WorkFormatRaw: "удалённо", SkillsRaw: []string{"Go"}}
		v.ContentHash = v.Hash()
		st.PutVacancy(v)
	}

	s, err := Run(context.Background(), st, quiet)
	if err != nil {
		t.Fatal(err)
	}
	if s.Tagged != ChunkSize+20 {
		t.Errorf("итог %+v", s)
	}
	v := st.Vacancies(nil)[0]
	if v.TaggedWith == nil || *v.TaggedWith != rules.Version || v.NeedsReview == nil || *v.NeedsReview ||
		len(v.Tags) != 1 || v.Tags[0].Path != "it/backend/go" || v.Labels["grade"].Value != "senior" ||
		v.Labels["work_format"].Value != "remote" || v.Labels["english"].Value != true {
		t.Errorf("ответ не сохранён: %+v", v)
	}

	s, _ = Run(context.Background(), st, quiet)
	if s.Pending != 0 {
		t.Errorf("повторная разметка %d вакансий", s.Pending)
	}
}

func TestTagRedoesOtherVersions(t *testing.T) {
	st, _ := data.Open(t.TempDir())
	old := "duration465/laya-onnx@94d8afa/multilingual"
	v := sources.Vacancy{Source: "fake", ExternalID: "1", Title: "Golang-разработчик", Description: "d"}
	v.ContentHash = v.Hash()
	v.TaggedWith, v.TaggedHash = &old, v.ContentHash
	v.Tags = []sources.Tag{{Path: "it/qa", Source: "laya"}}
	st.PutVacancy(v)

	if s, _ := Run(context.Background(), st, quiet); s.Tagged != 1 {
		t.Fatalf("разметку старой модели нужно заменить: %+v", s)
	}
	got := st.Vacancies(nil)[0]
	if *got.TaggedWith != rules.Version || len(got.Tags) != 1 || got.Tags[0].Path != "it/backend/go" {
		t.Errorf("теги не заменены: %+v", got)
	}
}

func TestText(t *testing.T) {
	v := sources.Vacancy{
		Title:      "Junior+ Golang разработчик",
		Experience: "1\u20133 года",
		SkillsRaw:  []string{"Go", "PostgreSQL"},
		Description: "Ищем разработчика в команду платёжного шлюза.\nТребования:\n- Go от года\n- SQL\n" +
			"Условия:\n- ДМС и печеньки\n" + strings.Repeat("хвост ", 1000),
	}
	got := Text(v)
	if !strings.HasPrefix(got, "Опыт: 1\u20133 года. Требования: Go от года SQL Навыки: Go, PostgreSQL. Ищем") {
		t.Errorf("порядок частей: %.200s", got)
	}
	if n := len([]rune(got)); n > MaxText {
		t.Errorf("длина %d > %d", n, MaxText)
	}
}
