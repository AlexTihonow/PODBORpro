package export

import (
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/jsonfile"
)

const (
	UpdatesFile = "updates.json"
	maxUpdates  = 30
	maxNewIDs   = 300
)

type Updates struct {
	Items []Update `json:"items"`
}

type Update struct {
	At       time.Time  `json:"at"`
	Added    int        `json:"added"`
	Removed  int        `json:"removed"`
	Total    int        `json:"total"`
	Tags     []TagCount `json:"tags"`
	Untagged int        `json:"untagged"`
	IDs      []int64    `json:"ids"`
}

type TagCount struct {
	Path  string `json:"path"`
	Label string `json:"label"`
	Count int    `json:"count"`
}

func diff(prev []Vacancy, next Catalog) *Update {
	before := make(map[int64]bool, len(prev))
	for _, v := range prev {
		before[v.ID] = true
	}
	after := make(map[int64]bool, len(next.Items))
	u := Update{At: next.GeneratedAt, Total: len(next.Items), Tags: []TagCount{}, IDs: []int64{}}
	counts := map[string]*TagCount{}
	for _, v := range next.Items {
		after[v.ID] = true
		if before[v.ID] {
			continue
		}
		u.Added++
		if len(u.IDs) < maxNewIDs {
			u.IDs = append(u.IDs, v.ID)
		}
		if len(v.Tags) == 0 {
			u.Untagged++
		}
		for _, t := range v.Tags {
			c := counts[t.Path]
			if c == nil {
				label := t.Label
				if label == "" {
					label = strings.TrimPrefix(t.Path, "it/")
				}
				c = &TagCount{Path: t.Path, Label: label}
				counts[t.Path] = c
			}
			c.Count++
		}
	}
	for id := range before {
		if !after[id] {
			u.Removed++
		}
	}
	if u.Added == 0 && u.Removed == 0 {
		return nil
	}
	for _, c := range counts {
		u.Tags = append(u.Tags, *c)
	}
	slices.SortFunc(u.Tags, func(a, b TagCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Label, b.Label)
	})
	return &u
}

func recordUpdate(dir string, prev *Catalog, next Catalog, log *slog.Logger) error {
	if prev == nil {
		return nil
	}
	u := diff(prev.Items, next)
	if u == nil {
		return nil
	}
	path := filepath.Join(dir, UpdatesFile)
	var all Updates
	if err := jsonfile.Read(path, &all); err != nil {
		log.Warn("сводка обновлений повреждена, начинаю заново", "path", path, "err", err)
		all = Updates{}
	}
	all.Items = append([]Update{*u}, all.Items...)
	if len(all.Items) > maxUpdates {
		all.Items = all.Items[:maxUpdates]
	}
	log.Info("сводка обновлений", "added", u.Added, "removed", u.Removed, "path", path)
	return jsonfile.Write(path, all)
}
