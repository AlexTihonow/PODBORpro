package rules

import (
	"reflect"
	"testing"

	"github.com/AlexTihonow/PODBORpro/scraper/internal/sources"
)

func TestClassifyClearVacancy(t *testing.T) {
	r := Classify(Item{
		Title:         "Senior Go-разработчик",
		Text:          "Требования: Go, английский B2",
		WorkFormatRaw: "удалённо",
		Skills:        []string{"Go"},
	})
	want := []sources.Tag{{Path: "it/backend/go", Label: "Backend / Go", Confidence: 0.97, Stopped: "leaf", Source: "rule"}}
	if !reflect.DeepEqual(r.Tags, want) {
		t.Errorf("теги %+v", r.Tags)
	}
	if r.Labels["grade"].Value != "senior" || r.Labels["work_format"].Value != "remote" || r.Labels["english"].Value != true {
		t.Errorf("метки %+v", r.Labels)
	}
	if r.NeedsReview {
		t.Error("ясная вакансия не должна требовать проверки")
	}
}

func TestClassifyStopsWithoutStack(t *testing.T) {
	r := Classify(Item{Title: "Senior Backend Developer", WorkFormatRaw: "гибрид"})
	want := []sources.Tag{{Path: "it/backend", Label: "Backend", Confidence: 0.97, Stopped: "no_evidence", Source: "rule"}}
	if !reflect.DeepEqual(r.Tags, want) {
		t.Errorf("без признаков стека тег должен остановиться на ветке: %+v", r.Tags)
	}
}

func TestClassifyCloseCandidatesStopAtBranch(t *testing.T) {
	r := Classify(Item{
		Title:         "Старший тестировщик",
		Text:          "Ручное тестирование, тест-кейсы, автотесты на Playwright.",
		WorkFormatRaw: "удалённо",
	})
	if len(r.Tags) != 1 || r.Tags[0].Path != "it/qa" || r.Tags[0].Stopped != "low_confidence" {
		t.Errorf("спорные ветки должны остановиться на it/qa: %+v", r.Tags)
	}
}

func TestClassifyUndecidedAsksForReview(t *testing.T) {
	r := Classify(Item{Title: "Специалист автоматизации", Text: "Будет плюсом английский."})
	if len(r.Tags) != 0 {
		t.Errorf("теги %+v", r.Tags)
	}
	unknown := sources.Label{Value: nil, Confidence: 0, Source: "rule"}
	if r.Labels["grade"] != unknown || r.Labels["work_format"] != unknown {
		t.Errorf("грейд и формат должны остаться пустыми: %+v", r.Labels)
	}
	if r.Labels["english"] != (sources.Label{Value: true, Confidence: 0.6, Source: "rule"}) {
		t.Errorf("английский без уровня: %+v", r.Labels["english"])
	}
	if !r.NeedsReview {
		t.Error("нужна проверка")
	}
}

func TestClassifyGradeFromExperience(t *testing.T) {
	r := Classify(Item{
		Title:         "Инженер по автоматизации тестирования",
		Text:          "Автотесты на Python.",
		Experience:    "3\u20136 лет",
		WorkFormatRaw: "на месте работодателя",
	})
	if len(r.Tags) == 0 || r.Tags[0].Path != "it/qa/automation" {
		t.Errorf("теги %+v", r.Tags)
	}
	if r.Labels["grade"] != (sources.Label{Value: "middle", Confidence: 0.6, Source: "rule"}) || r.Labels["work_format"].Value != "office" {
		t.Errorf("метки %+v", r.Labels)
	}
	if g := Classify(Item{Title: "Аналитик", Experience: "не требуется"}).Labels["grade"].Value; g != "junior" {
		t.Errorf("без опыта - junior, а не %v", g)
	}
}

func TestGradesForExperience(t *testing.T) {
	for in, want := range map[string][2]string{
		"не требуется":  {"intern", "junior"},
		"1\u20133 года": {"junior", "middle"},
		"3\u20136 лет":  {"middle", "senior"},
		"более 6 лет":   {"senior", "lead"},
	} {
		if got, ok := gradesForExperience(in); !ok || got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
	if _, ok := gradesForExperience(""); ok {
		t.Error("пустой опыт не даёт грейда")
	}
}
