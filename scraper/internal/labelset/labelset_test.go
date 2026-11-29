package labelset

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

func vac(id, title string) sources.Vacancy {
	return sources.Vacancy{Source: "headhunter", ExternalID: id, URL: "https://hh.ru/vacancy/" + id,
		Title: title, Description: "строка 1\nстрока 2 <b>&</b>"}
}

func readItems(t *testing.T, path string) []Item {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var items []Item
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var it Item
		if err := json.Unmarshal(sc.Bytes(), &it); err != nil {
			t.Fatalf("строка не JSON: %v: %s", err, sc.Text())
		}
		items = append(items, it)
	}
	return items
}

func TestSyncWritesOneLinePerVacancy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "to-label.jsonl")
	if err := Sync(path, []sources.Vacancy{vac("1", "Go"), vac("2", "Python"), vac("1", "Go")}); err != nil {
		t.Fatal(err)
	}
	items := readItems(t, path)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2 (дубль по key пропускается)", len(items))
	}
	it := items[0]
	if it.Key != "headhunter:1" || it.Description != "строка 1\nстрока 2 <b>&</b>" || it.Tags == nil || it.Grade != nil {
		t.Fatalf("item = %+v", it)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `\u003c`) {
		t.Fatal("HTML экранирован, текст хуже читается")
	}
}

func TestSyncKeepsManualLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "to-label.jsonl")
	if err := Sync(path, []sources.Vacancy{vac("1", "Go")}); err != nil {
		t.Fatal(err)
	}
	// Разметчик заполнил первую вакансию.
	items := readItems(t, path)
	senior := "senior"
	items[0].Tags, items[0].Grade, items[0].Comment = []string{"backend/go"}, &senior, "проверено"
	line, _ := json.Marshal(items[0])
	if err := os.WriteFile(path, append(line, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	// Сборщик скачал ещё одну и обновил первую.
	if err := Sync(path, []sources.Vacancy{vac("1", "Go (обновлено)"), vac("2", "Python")}); err != nil {
		t.Fatal(err)
	}
	items = readItems(t, path)
	if len(items) != 2 {
		t.Fatalf("items = %d", len(items))
	}
	got := items[0]
	if got.Title != "Go (обновлено)" || len(got.Tags) != 1 || got.Tags[0] != "backend/go" ||
		got.Grade == nil || *got.Grade != "senior" || got.Comment != "проверено" {
		t.Fatalf("разметка потерялась: %+v", got)
	}
	if len(items[1].Tags) != 0 || items[1].Grade != nil {
		t.Fatalf("новая вакансия должна быть пустой: %+v", items[1])
	}
}

func TestSyncRefusesBrokenFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "to-label.jsonl")
	broken := "{\"key\":\"headhunter:1\",\"tags\":[\"backend/go\"]}\nне json\n"
	if err := os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Sync(path, []sources.Vacancy{vac("1", "Go")}); err == nil {
		t.Fatal("ожидалась ошибка")
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != broken {
		t.Fatal("сломанный файл перезаписан, разметка потеряна")
	}
}
