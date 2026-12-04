package rules

import (
	"slices"
	"strings"
	"testing"
)

// Разметка одними правилами: пути выбранных тегов, «?» — уровень, где правила
// не смогли выбрать ветку, «non-it» — не-IT вакансия.
func tags(title string, skills []string, text string) []string {
	a := Analyze(Input{Title: title, Skills: skills, Text: text})
	var walk func(path []string) []string
	walk = func(path []string) []string {
		if len(path) > 0 && ChildrenAt(path) == nil {
			return []string{strings.Join(path, "/")}
		}
		d := Decide(a, path)
		switch d.Kind {
		case NotIT:
			return []string{"non-it"}
		case Stop:
			return []string{strings.Join(path, "/")}
		case Ask:
			return []string{strings.Join(append(slices.Clone(path), "?"), "/")}
		}
		var out []string
		for _, p := range d.Picks {
			out = append(out, walk(append(slices.Clone(path), p.Key))...)
		}
		return out
	}
	return walk(nil)
}

// Основные теги и теги-признаки, как в Classify: признаки добавляются к основным.
func tagsWithAttributes(title string, skills []string, text string) []string {
	a := Analyze(Input{Title: title, Skills: skills, Text: text})
	var base []string
	for _, t := range tags(title, skills, text) {
		if t != "non-it" && !strings.HasSuffix(t, "?") {
			base = append(base, t)
		}
	}
	for _, p := range Attributes(a) {
		base = append(base, strings.Join(p, "/"))
	}
	return DropAncestors(base)
}

func check(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("получили %q, ждали %q", got, want)
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"Product ​​Marketing Mana​ger": "product marketing manager",
		"Вackend – разработчик":        "backend - разработчик", // первая «В» кириллическая
		"Тестир" + "o" + "вщик":        "тестировщик",           // «o» латинская
		"Стажёр":                       "стажер",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, ждали %q", in, got, want)
		}
	}
}

func TestTags(t *testing.T) {
	cases := []struct {
		title    string
		skills   []string
		expected []string
	}{

		// старые случаи
		{"Golang-разработчик", nil, []string{"backend/go"}},
		{"Go-разработчик, инструменты поддержки ФБС", nil, []string{"backend/go"}},
		{"Junior Backend разработчик Python", nil, []string{"backend/python"}},
		{"Разработчик бэкенд (middle)", []string{"Python", "FastAPI"}, []string{"backend/python"}},
		{"Senior Frontend-разработчик (React)", nil, []string{"frontend/react"}},
		{"Fullstack-разработчик (AI-native)", nil, []string{"fullstack"}},
		{"Python-разработчик (с погружением в AI)", nil, []string{"backend/python"}},
		{"Разработчик ML", nil, []string{"ai/ml"}},
		{"Системный аналитик", nil, []string{"analytics"}},
		{"Manual Mobile QA (Retail, Middle)", nil, []string{"qa/manual"}},
		{"Инженер технической поддержки (2 линия)", nil, []string{"support"}},
		{"Sub Lead Unity 3D Developer", []string{"Unity", "C#"}, []string{"gamedev"}},

		// кириллица и границы слов
		{"Программист/Ведущий программист 1С 8.2 -8.3 1, ERP", nil, []string{"backend/onec"}},
		{"Программист 1С-Битрикс на FoodTech проект", nil, []string{"backend/php"}},
		{"AQA-инженер", []string{"Golang", "Kubernetes"}, []string{"qa/automation"}},
		{"DevSecOps-инженер (SOC)", nil, []string{"security"}},
		{"Вackend - разработчик (СТРОГО ОФИС)", []string{"PHP"}, []string{"backend/php"}},
		{"Product \u200bMarketing Mana\u200bger", nil, []string{"non-it"}},

		// роль важнее инструмента
		{"Senior Python Developer (ML/AI)", []string{"Python", "SQL"}, []string{"ai/ml"}},
		{"Mobile QA Engineer (iOS/Android)", nil, []string{"qa/manual"}},
		{"Тестировщик ПО", nil, []string{"qa/manual"}},
		{"Инженер по тестированию", []string{"Selenium"}, []string{"qa/automation"}},
		{"Unreal Engine 5 Developer", []string{"C++"}, []string{"gamedev"}},
		{"Frontend-разработчик", []string{"TypeScript", "MobX", "RTK Query"}, []string{"frontend/react"}},
		{"Специалист по тестированию на проникновение", nil, []string{"security"}},
		{"Тимлид разработки (C#/.NET + Angular)", nil, []string{"fullstack", "management"}},
		{"Senior Full Stack PHP-разработчик", nil, []string{"fullstack"}},
		{"Middle Golang-разработчик в команду SRE", nil, []string{"backend/go"}},
		{"Backend-разработчик (робототехника)", []string{"Go"}, []string{"backend/go"}},

		// несколько тегов
		{"PHP-разработчик (Go) Middle", nil, []string{"backend/php", "backend/go"}},
		{"Старший .Net, Go разработчик", nil, []string{"backend/dotnet", "backend/go"}},
		{"Full-stack / AI-инженер", nil, []string{"fullstack", "ai"}},
		{"Стажёр DevOps / AI-инженер", nil, []string{"devops", "ai"}},

		// недостающие раньше ветки и не-IT
		{"Ведущий технический писатель", nil, []string{"docs"}},
		{"Директор по кибербезопасности (CISO)", nil, []string{"security"}},
		{"Embedded Linux / OpenWrt инженер", nil, []string{"embedded"}},
		{"Руководитель группы разработки", nil, []string{"management"}},
		{"Менеджер по подбору и адаптации персонала (HRG)", nil, []string{"non-it"}},
		{"Менеджер по планированию закупок и запасов", nil, []string{"non-it"}},
		{"Junior Business Development & Sales Manager", nil, []string{"non-it"}},

		// свежая проверочная выборка: аналитик уступает безопасности, роли через «/»
		{"Ведущий аналитик экспертной линии (SOC)", []string{"SIEM"}, []string{"security"}},
		{"Application Security Аналитик", []string{"OWASP"}, []string{"security"}},
		{"Архитектор сетевой безопасности", []string{"BGP"}, []string{"security"}},
		{"Python Backend / AI Engineer", []string{"Python", "Django"}, []string{"backend/python", "ai"}},
		{"Middle Auto/Manual QA", []string{"Python"}, []string{"qa/automation", "qa/manual"}},
		{"Senior/Lead Fullstack QA (Java, ручное)", []string{"Java"}, []string{"qa/manual"}},
		{"Middle/Senior QA Engineer (Manual/Auto)", nil, []string{"qa/manual", "qa/automation"}},

		// базы данных и low-code
		{"PL/pgSQL разработчик", []string{"PostgreSQL"}, []string{"database"}},
		{"Администратор базы данных ClickHouse", []string{"ClickHouse", "SQL"}, []string{"database"}},
		{"Разработчик ELMA365", []string{"JavaScript", "TypeScript"}, []string{"lowcode"}},
		{"Pega Developer", []string{"Java"}, []string{"lowcode"}},
		{"Разработчик АБС rstyle", []string{"SQL"}, []string{"lowcode"}},

		// понятия, которых не хватало
		{"Technical Manager", []string{"Python"}, []string{"management"}},
		{"Руководитель IT проектов B2G", nil, []string{"management"}},
		{"Linux Kernel Developer / Инженер-программист", []string{"C"}, []string{"embedded"}},
		{"Консультант Qlikview", []string{"QlikView"}, []string{"analytics"}},

		// без признаков стека не угадываем, а останавливаемся на ветке
		{"Senior Backend Developer", nil, []string{"backend"}}}
	for _, c := range cases {
		t.Run(c.title, func(t *testing.T) { check(t, tags(c.title, c.skills, ""), c.expected) })
	}
}

func TestTextDecidesDispute(t *testing.T) {
	check(t, tags("QA Engineer", nil, "Составление тест-кейсов, ручное тестирование веб-приложений."), []string{"qa/manual"})
	// одно упоминание автотестов в тексте — не довод: QA без признаков автоматизации — ручное
	check(t, tags("QA Engineer", nil, "Тест-кейсы и автотесты."), []string{"qa/manual"})
	check(t, tags("QA Engineer", nil, "Ручное тестирование, тест-кейсы, автотесты на Playwright."), []string{"qa/?"})
	check(t, tags("QA Engineer", nil, "Тест-кейсы, автотесты на Playwright."), []string{"qa/automation"})
	// одно упоминание в тексте — не довод: CISO не становится пентестером
	check(t, tags("Директор по кибербезопасности (CISO)", nil, "Организация пентестов."), []string{"security"})
}

func TestAITags(t *testing.T) {
	cases := []struct {
		title    string
		skills   []string
		expected []string
	}{

		{"Senior AI Engineer – LLM-приложения, RAG и агенты", nil, []string{"ai/llm"}},
		{"ИИ-инженер / AI Engineer middle+/senior (LLM-агенты)", nil, []string{"ai/llm"}},
		{"AI-инженер", []string{"LangChain", "Python"}, []string{"ai/llm"}},
		{"Инженер по внедрению ИИ", nil, []string{"ai/integration"}},
		{"Начинающий Fullstack-разработчик (автоматизация и внедрение ИИ)", nil, []string{"fullstack", "ai/integration"}},
		{"Product Manager AI автоматизация", nil, []string{"management", "ai/integration"}},
		{"Разработчик чат-ботов на Python", nil, []string{"backend/python", "ai/integration"}},
		{"AI-first Full-stack Developer — FinTech", nil, []string{"fullstack", "ai/assisted"}},
		{"Senior Backend Developer (Python)", []string{"Python", "Claude Code"}, []string{"backend/python", "ai/assisted"}},
		{"Backend разработчик AI моделей (LangChain, LangGraph, Python)", nil, []string{"backend/python", "ai/llm"}},
		{"Senior Python Developer (ML/AI)", nil, []string{"ai/ml"}},
		{"Программист по компьютерному зрению (CV / ML Engineer)", nil, []string{"ai/ml"}},
		{"Ведущий CV / AI разработчик (чертежи, Python)", nil, []string{"ai/ml"}}}
	for _, c := range cases {
		t.Run(c.title, func(t *testing.T) { check(t, tagsWithAttributes(c.title, c.skills, ""), c.expected) })
	}
}

// «AI-first» не выбирает направление сам, а только добавляется признаком.
func TestAIFirstIsOnlyAttribute(t *testing.T) {
	check(t, tags("Вайбкод-разработчик", nil, ""), []string{"?"})
	check(t, tagsWithAttributes("Вайбкод-разработчик", nil, ""), []string{"ai/assisted"})
}

func TestDomainAttributes(t *testing.T) {
	check(t, tagsWithAttributes("Mobile QA Engineer (iOS/Android)", nil, ""), []string{"qa/manual", "mobile"})
	check(t, tagsWithAttributes("Game QA Engineer", nil, ""), []string{"qa/manual", "gamedev"})
	check(t, tagsWithAttributes("Директор направления мобильной разработки", nil, ""), []string{"management", "mobile"})
	check(t, tagsWithAttributes("Senior аналитик-разработчик BI", nil, ""), []string{"analytics", "data"})
	// ветка mobile поглощает свой признак
	check(t, tagsWithAttributes("iOS-разработчик", []string{"Swift"}, ""), []string{"mobile/ios"})
}

// Fullstack раскрывается в стеки из названия и навыков, но не из текста.
func TestFullstackStacks(t *testing.T) {
	check(t, tagsWithAttributes("Full-Stack разработчик PHP/Laravel + React", nil, ""), []string{"fullstack", "backend/php", "frontend/react"})
	check(t, tagsWithAttributes("Fullstack-разработчик", []string{"Node.js", "React", "PostgreSQL"}, ""), []string{"fullstack", "backend/node", "frontend/react"})
	check(t, tagsWithAttributes("Fullstack-разработчик", nil, "Наш стек: Go, React."), []string{"fullstack"})
}
