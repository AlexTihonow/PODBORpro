package resume

import (
	"slices"
	"strings"
	"testing"
)

func TestParseEdgeCases(t *testing.T) {
	p := Parse("РЕЗЮМЕ\nIvan Petrov\nГородская больница №1\nОпыт работы 1 год\nGoogle, годовой отчёт", nil)
	if p.FullName != "Ivan Petrov" {
		t.Errorf("имя %q", p.FullName)
	}
	if p.City != "" {
		t.Errorf("'Городская' - не город: %q", p.City)
	}
	if slices.Contains(p.Skills, "Go") {
		t.Errorf("Go найден внутри Google/годовой: %v", p.Skills)
	}
	if p.Grade != "junior" {
		t.Errorf("уровень %q", p.Grade)
	}

	p = Parse("Петров Пётр\nДолжность: Senior Python Developer\nЗарплата от 300000 руб.", nil)
	if p.Grade != "senior" || p.SalaryFrom != 300000 || p.TargetTitle != "Senior Python Developer" {
		t.Errorf("%+v", p)
	}
}

func TestExtractRejectsOtherFiles(t *testing.T) {
	if _, err := ExtractText([]byte("просто текст")); err != ErrUnsupported {
		t.Fatalf("ожидалась ErrUnsupported, получено %v", err)
	}
	if _, err := ExtractText([]byte("%PDF-1.4 broken")); err == nil || strings.Contains(err.Error(), "panic") {
		t.Fatalf("битый PDF: %v", err)
	}
}
