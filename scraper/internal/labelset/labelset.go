// Package labelset ведёт файл для ручной разметки вакансий в формате JSONL:
// одна строка — одна вакансия.
//
// Поля tags, grade и comment заполняет разметчик. Файл переписывается при
// каждой новой вакансии, но уже сделанная разметка сохраняется: она берётся
// из текущего файла по полю key.
package labelset

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/data"
	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

type Item struct {
	Key         string   `json:"key"`
	Source      string   `json:"source"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Company     string   `json:"company"`
	City        string   `json:"city"`
	Experience  string   `json:"experience"`
	WorkFormat  string   `json:"work_format"`
	SalaryFrom  *int64   `json:"salary_from"`
	SalaryTo    *int64   `json:"salary_to"`
	Currency    *string  `json:"currency"`
	Skills      []string `json:"skills"`
	Description string   `json:"description"`

	Labels
}

// Labels — то, что заполняет разметчик.
type Labels struct {
	Tags    []string `json:"tags"`
	Grade   *string  `json:"grade"`
	Comment string   `json:"comment"`
}

// Run переписывает файл по всем собранным вакансиям.
func Run(st *data.Store, out string, log *slog.Logger) error {
	vs := st.Vacancies(nil)
	if err := Sync(out, vs); err != nil {
		return err
	}
	log.Info("файл для разметки", "out", out, "vacancies", len(vs))
	return nil
}

// Sync записывает вакансии в out, сохраняя разметку из текущего файла.
// Если текущий файл не читается как JSONL, он не перезаписывается.
func Sync(out string, vs []sources.Vacancy) error {
	labels, err := readLabels(out)
	if err != nil {
		return fmt.Errorf("%s: не перезаписываю, чтобы не потерять разметку: %w", out, err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".to-label-*.jsonl")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := Write(tmp, vs, labels); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}

// Write пишет по строке на вакансию; дубли по key пропускаются.
func Write(w io.Writer, vs []sources.Vacancy, labels map[string]Labels) error {
	bw := bufio.NewWriter(w)
	enc := json.NewEncoder(bw)
	enc.SetEscapeHTML(false)
	seen := make(map[string]bool, len(vs))
	for _, v := range vs {
		if seen[v.Key()] {
			continue
		}
		seen[v.Key()] = true
		it := FromVacancy(v)
		if l, ok := labels[it.Key]; ok {
			it.Labels = l
		}
		if it.Tags == nil {
			it.Tags = []string{}
		}
		if err := enc.Encode(it); err != nil {
			return err
		}
	}
	return bw.Flush()
}

func FromVacancy(v sources.Vacancy) Item {
	skills := v.SkillsRaw
	if skills == nil {
		skills = []string{}
	}
	return Item{
		Key: v.Key(), Source: v.Source, URL: v.URL, Title: v.Title, Company: v.Company, City: v.City,
		Experience: v.Experience, WorkFormat: v.WorkFormatRaw,
		SalaryFrom: v.SalaryFrom, SalaryTo: v.SalaryTo, Currency: v.Currency,
		Skills: skills, Description: v.Description,
	}
}

func readLabels(path string) (map[string]Labels, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]Labels{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]Labels{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	n := 0
	for sc.Scan() {
		n++
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var it struct {
			Key string `json:"key"`
			Labels
		}
		if err := json.Unmarshal(line, &it); err != nil {
			return nil, fmt.Errorf("строка %d: %w", n, err)
		}
		if it.Key == "" {
			return nil, fmt.Errorf("строка %d: нет поля key", n)
		}
		if len(it.Tags) > 0 || it.Grade != nil || it.Comment != "" {
			out[it.Key] = it.Labels
		}
	}
	return out, sc.Err()
}
