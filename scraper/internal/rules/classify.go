// Package rules размечает вакансии правилами: теги по дереву направлений, грейд,
// формат работы и требование английского. Без модели и без сети.
package rules

import (
	"regexp"
	"strings"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

// Version попадает в tagged_with: при изменении правил её стоит поднять,
// чтобы отличать разметку разных версий.
const Version = "rules@0.3.0"

const ruleConfidence = 0.95

type Item struct {
	Title         string
	Text          string
	Experience    string
	WorkFormatRaw string
	Skills        []string
}

type Result struct {
	Tags        []sources.Tag
	Labels      map[string]sources.Label // grade, work_format, english
	NeedsReview bool
}

func Classify(item Item) Result {
	analysis := Analyze(Input{Title: item.Title, Skills: item.Skills, Text: item.Text})
	tags := withAttributes(analysis, walk(analysis, nil, 1))

	grade, ok := gradeFromTitle(item.Title)
	if !ok {
		grade, ok = gradeFromExperience(item.Experience)
	}
	if !ok {
		grade = unknown()
	}
	format, ok := workFormatFromSource(item.WorkFormatRaw)
	if !ok {
		format = unknown()
	}
	return Result{
		Tags:        tags,
		Labels:      map[string]sources.Label{"grade": grade, "work_format": format, "english": englishRule(item.Text, item.Skills)},
		NeedsReview: len(tags) == 0 || grade.Value == nil,
	}
}

func walk(a Analysis, path []string, conf float64) []sources.Tag {
	if len(path) > 0 && ChildrenAt(path) == nil {
		return finish(path, conf, "leaf")
	}
	d := Decide(a, path)
	switch d.Kind {
	case NotIT:
		return nil
	case Stop:
		return finish(path, conf, "no_evidence")
	case Pick:
		var tags []sources.Tag
		for _, p := range d.Picks {
			next := append(append([]string{}, path...), p.Key)
			tags = append(tags, walk(a, next, min(conf, p.Confidence))...)
		}
		return tags
	default: // Ask: правила не уверены, какую ветку выбрать, — остаёмся на текущем уровне.
		return finish(path, conf, "low_confidence")
	}
}

// Добавляет теги-признаки (AI-интеграция, AI-assisted и т. п.) к основным тегам.
func withAttributes(a Analysis, tags []sources.Tag) []sources.Tag {
	if Decide(a, nil).Kind == NotIT {
		return tags
	}
	all := append([]sources.Tag{}, tags...)
	for _, path := range Attributes(a) {
		all = append(all, finish(path, ruleConfidence, "leaf")...)
	}
	paths := make([]string, len(all))
	for i, t := range all {
		paths[i] = t.Path
	}
	keep := map[string]bool{}
	for _, p := range DropAncestors(paths) {
		keep[p] = true
	}
	var out []sources.Tag
	for _, t := range all {
		if keep[t.Path] {
			delete(keep, t.Path)
			out = append(out, t)
		}
	}
	return out
}

func finish(path []string, conf float64, stopped string) []sources.Tag {
	if len(path) == 0 {
		return nil
	}
	return []sources.Tag{{
		Path:       TagRoot + "/" + strings.Join(path, "/"),
		Label:      LabelFor(path),
		Confidence: round3(conf),
		Stopped:    stopped,
		Source:     "rule",
	}}
}

func unknown() sources.Label { return sources.Label{Value: nil, Confidence: 0, Source: "rule"} }

// ——— Грейд, формат работы, английский ———

var gradePatterns = []struct {
	grade   string
	pattern *regexp.Regexp
}{
	{"intern", regexp.MustCompile(`(?i)(стаж[её]р|интерн|intern|trainee|практикант)`)},
	{"lead", regexp.MustCompile(`(?i)(team ?lead|tech ?lead|тимлид|техлид|\blead\b|руководител|head of)`)},
	{"senior", regexp.MustCompile(`(?i)(senior|сеньор|синьор|старш|ведущ)`)},
	{"middle", regexp.MustCompile(`(?i)(middle|мидл)`)},
	{"junior", regexp.MustCompile(`(?i)(junior|джун|младш)`)},
}

var (
	english      = regexp.MustCompile(`(?i)(англ|english)`)
	englishLevel = regexp.MustCompile(`(?i)((англ|english)[^.\n]{0,40}\b([abc][12]|intermediate|upper|advanced|fluent|свободн|разговорн))|(\b[abc][12]\b[^.\n]{0,20}(англ|english))`)
)

var experienceGrades = []struct {
	pattern *regexp.Regexp
	grades  [2]string
}{
	{regexp.MustCompile(`(?i)(не требуется|нет опыта|без опыта)`), [2]string{"intern", "junior"}},
	{regexp.MustCompile(`1\s*[–-]\s*3`), [2]string{"junior", "middle"}},
	{regexp.MustCompile(`3\s*[–-]\s*6`), [2]string{"middle", "senior"}},
	{regexp.MustCompile(`(?i)(более 6|от 6|6\+)`), [2]string{"senior", "lead"}},
}

// Грейд из названия, если в нём назван ровно один уровень.
func gradeFromTitle(title string) (sources.Label, bool) {
	var found []string
	for _, g := range gradePatterns {
		if g.pattern.MatchString(title) {
			found = append(found, g.grade)
		}
	}
	if len(found) != 1 {
		return sources.Label{}, false
	}
	return sources.Label{Value: found[0], Confidence: ruleConfidence, Source: "rule"}, true
}

// Грейд по требуемому опыту, если в названии его нет: нижняя граница диапазона.
// Стажёра по одному опыту не ставим — «без опыта» чаще значит junior.
func gradeFromExperience(experience string) (sources.Label, bool) {
	r, ok := gradesForExperience(experience)
	if !ok {
		return sources.Label{}, false
	}
	value := r[0]
	if value == "intern" {
		value = r[1]
	}
	return sources.Label{Value: value, Confidence: 0.6, Source: "rule"}, true
}

// Два соседних грейда, подходящих под опыт с сайта.
func gradesForExperience(experience string) ([2]string, bool) {
	for _, e := range experienceGrades {
		if e.pattern.MatchString(experience) {
			return e.grades, true
		}
	}
	return [2]string{}, false
}

func workFormatFromSource(raw string) (sources.Label, bool) {
	text := strings.ToLower(raw)
	value := ""
	switch {
	case text == "":
		return sources.Label{}, false
	case strings.Contains(text, "удал"):
		value = "remote"
	case strings.Contains(text, "гибрид"):
		value = "hybrid"
	case strings.Contains(text, "на месте"), strings.Contains(text, "офис"):
		value = "office"
	default:
		return sources.Label{}, false
	}
	return sources.Label{Value: value, Confidence: ruleConfidence, Source: "source"}, true
}

// Английский: уровень назван — требуется; не упомянут — не требуется; упомянут без
// уровня («будет плюсом») — скорее требуется.
func englishRule(text string, skills []string) sources.Label {
	haystack := strings.Join(skills, ". ") + ". " + text
	switch {
	case englishLevel.MatchString(haystack):
		return sources.Label{Value: true, Confidence: ruleConfidence, Source: "rule"}
	case !english.MatchString(haystack):
		return sources.Label{Value: false, Confidence: 0.9, Source: "rule"}
	default:
		return sources.Label{Value: true, Confidence: 0.6, Source: "rule"}
	}
}
