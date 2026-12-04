package export

import (
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/data"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/jsonfile"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

func TestExportBuildsCatalog(t *testing.T) {
	st, _ := data.Open(t.TempDir())
	model := "laya"
	older := sources.Vacancy{
		Source: "headhunter", ExternalID: "101", Title: "Go", PublishedAt: time.Unix(100, 0),
		SkillsRaw:   []string{"Go", "Английский \u2014 B1 \u2014 Средний", "Английский язык"},
		Description: "Описание&nbsp;вакансии",
		Labels:      map[string]sources.Label{"grade": {Value: "senior", Confidence: 0.9, Source: "rule"}},
		Tags:        []sources.Tag{{Path: "it/backend/go", Label: "Backend / Go", Confidence: 0.8}},
		TaggedWith:  &model,
	}
	newer := sources.Vacancy{Source: "habr", ExternalID: "7", Title: "QA", PublishedAt: time.Unix(200, 0), SkillsRaw: []string{"go"}}
	st.PutVacancy(older)
	st.PutVacancy(newer)

	out := filepath.Join(t.TempDir(), "catalog.json")
	if err := Run(st, out, 0, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	var c Catalog
	if err := jsonfile.Read(out, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != 2 || c.Items[0].ID != 7 || c.Model == nil || *c.Model != "laya" {
		t.Fatalf("каталог: %+v", c)
	}
	go101 := c.Items[1]
	if go101.Grade != "senior" || go101.Description != "Описание вакансии" || len(go101.Skills) != 1 {
		t.Errorf("вакансия: %+v", go101)
	}
	if go101.Skills[0].ID != c.Items[0].Skills[0].ID {
		t.Error("один навык в разном регистре должен получить один id")
	}
	if c.Items[0].Tags == nil || c.Items[0].Labels == nil {
		t.Error("пустые теги и метки должны быть [] и {}, а не null")
	}
}

func TestExportKeepsNewest(t *testing.T) {
	st, _ := data.Open(t.TempDir())
	for i, id := range []string{"1", "2", "3"} {
		st.PutVacancy(sources.Vacancy{Source: "habr", ExternalID: id, Title: "Go", PublishedAt: time.Unix(int64(100*(i+1)), 0)})
	}
	out := filepath.Join(t.TempDir(), "catalog.json")
	if err := Run(st, out, 2, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	var c Catalog
	if err := jsonfile.Read(out, &c); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != 2 || c.Items[0].ID != 3 || c.Items[1].ID != 2 {
		t.Errorf("должны остаться две самые свежие: %+v", c.Items)
	}
}

func TestExportRecordsUpdates(t *testing.T) {
	st, _ := data.Open(t.TempDir())
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	out := filepath.Join(dir, "vacancies.json")
	goTag := []sources.Tag{{Path: "it/backend/go", Label: "Backend / Go"}}
	put := func(id string, at int64, tags []sources.Tag) {
		st.PutVacancy(sources.Vacancy{Source: "habr", ExternalID: id, Title: "v" + id, PublishedAt: time.Unix(at, 0), Tags: tags})
	}
	put("1", 100, goTag)
	put("2", 200, nil)

	if err := Run(st, out, 0, quiet); err != nil {
		t.Fatal(err)
	}
	var u Updates
	jsonfile.Read(filepath.Join(dir, UpdatesFile), &u)
	if len(u.Items) != 0 {
		t.Fatalf("первый экспорт не должен давать сводку: %+v", u)
	}

	if err := Run(st, out, 0, quiet); err != nil {
		t.Fatal(err)
	}
	jsonfile.Read(filepath.Join(dir, UpdatesFile), &u)
	if len(u.Items) != 0 {
		t.Fatalf("без новых вакансий сводки нет: %+v", u)
	}

	put("3", 300, goTag)
	put("4", 400, append([]sources.Tag{{Path: "it/qa/manual", Label: "QA / Ручное тестирование"}}, goTag...))
	put("5", 500, nil)
	if err := Run(st, out, 3, quiet); err != nil {
		t.Fatal(err)
	}
	jsonfile.Read(filepath.Join(dir, UpdatesFile), &u)
	if len(u.Items) != 1 {
		t.Fatalf("ждали одну сводку: %+v", u)
	}
	got := u.Items[0]
	if got.Added != 3 || got.Removed != 2 || got.Total != 3 || got.Untagged != 1 || len(got.IDs) != 3 {
		t.Errorf("сводка: %+v", got)
	}
	want := []TagCount{{Path: "it/backend/go", Label: "Backend / Go", Count: 2}, {Path: "it/qa/manual", Label: "QA / Ручное тестирование", Count: 1}}
	if len(got.Tags) != 2 || got.Tags[0] != want[0] || got.Tags[1] != want[1] {
		t.Errorf("теги: %+v", got.Tags)
	}
}
