package rules

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Приводит русский текст вакансии к виду, на котором шаблоны работают одинаково:
// без невидимых символов, без латинских «двойников» внутри кириллических слов
// (и наоборот), в нижнем регистре, с «е» вместо «ё» и обычными дефисами.

var cyrToLat = map[rune]rune{
	'А': 'A', 'В': 'B', 'Е': 'E', 'К': 'K', 'М': 'M', 'Н': 'H', 'О': 'O', 'Р': 'P', 'С': 'C', 'Т': 'T', 'Х': 'X', 'У': 'Y',
	'а': 'a', 'е': 'e', 'к': 'k', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y', 'х': 'x',
}

var latToCyr = func() map[rune]rune {
	m := make(map[rune]rune, len(cyrToLat))
	for cyr, lat := range cyrToLat {
		m[lat] = cyr
	}
	return m
}()

func invisible(r rune) bool {
	return r == '\u00AD' || (r >= '\u200B' && r <= '\u200F') || (r >= '\u202A' && r <= '\u202E') ||
		(r >= '\u2060' && r <= '\u2064') || r == 0xFEFF
}

func dash(r rune) bool { return (r >= '\u2010' && r <= '\u2015') || r == '\u2212' }

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// FixHomoglyphs в слове из смеси алфавитов заменяет буквы меньшинства на похожие
// буквы большинства: «Вackend» (первая «В» кириллическая) → «Backend»,
// «тестирoвщик» → «тестировщик».
func FixHomoglyphs(text string) string {
	rs := []rune(text)
	for i := 0; i < len(rs); {
		if !wordRune(rs[i]) {
			i++
			continue
		}
		j := i
		cyr, lat := 0, 0
		for j < len(rs) && wordRune(rs[j]) {
			if unicode.Is(unicode.Cyrillic, rs[j]) {
				cyr++
			} else if unicode.Is(unicode.Latin, rs[j]) {
				lat++
			}
			j++
		}
		if cyr > 0 && lat > 0 {
			m := latToCyr
			if lat >= cyr {
				m = cyrToLat
			}
			for k := i; k < j; k++ {
				if to, ok := m[rs[k]]; ok {
					rs[k] = to
				}
			}
		}
		i = j
	}
	return string(rs)
}

var spaces = regexp.MustCompile(`[ \t\x{00A0}]+`)

func Normalize(text string) string {
	text = strings.Map(func(r rune) rune {
		if invisible(r) {
			return -1
		}
		return r
	}, norm.NFKC.String(text))
	text = strings.ToLower(FixHomoglyphs(text))
	text = strings.Map(func(r rune) rune {
		switch {
		case r == 'ё':
			return 'е'
		case dash(r):
			return '-'
		}
		return r
	}, text)
	return strings.TrimSpace(spaces.ReplaceAllString(text, " "))
}

var skillSep = regexp.MustCompile(`\s*[•·;|]\s*`)

// SplitSkills: навыки со страницы иногда приходят одной строкой:
// «• Golang • PostgreSQL • Kafka».
func SplitSkills(skills []string) []string {
	var out []string
	for _, skill := range skills {
		for _, s := range skillSep.Split(skill, -1) {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}
