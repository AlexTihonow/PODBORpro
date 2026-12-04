package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/AlexTihonow/PODBORpro/server/api"
	"github.com/AlexTihonow/PODBORpro/server/internal/auth"
	"github.com/AlexTihonow/PODBORpro/server/internal/store"
	"github.com/AlexTihonow/PODBORpro/server/migrations"
)

func newDBServer(t *testing.T) *httptest.Server {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL не задан - тест с базой пропущен")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	must(t, err)
	t.Cleanup(pool.Close)

	must(t, migrations.Up(ctx, stdlib.OpenDBFromPool(pool)))
	_, err = pool.Exec(ctx, `TRUNCATE users CASCADE`)
	must(t, err)

	st := store.New(pool)
	tokens, err := auth.NewTokens(testSecret)
	must(t, err)
	h, err := New(Config{Auth: auth.NewService(st, tokens), Tokens: tokens, Store: st, WebDir: t.TempDir(), Log: discardLog(),
		Resume: ResumeConfig{Store: st}, Applications: ApplicationsConfig{Store: st, Vacancies: testCatalog{}}})
	must(t, err)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func register(t *testing.T, srv *httptest.Server, body string) string {
	t.Helper()
	resp, b := do(t, srv, "POST", "/api/v1/auth/register", "", body)
	if resp.StatusCode != 201 {
		t.Fatalf("регистрация: %d %s", resp.StatusCode, b)
	}
	var tr api.TokenResponse
	must(t, json.Unmarshal(b, &tr))
	return tr.AccessToken
}

const ivan = `{"username": "Ivan_Petrov", "password": "s3cret-pass"}`

func TestRegisterAndLogin(t *testing.T) {
	srv := newDBServer(t)

	resp, body := do(t, srv, "POST", "/api/v1/auth/register", "", ivan)
	if resp.StatusCode != 201 {
		t.Fatalf("регистрация: %d %s", resp.StatusCode, body)
	}
	var reg api.TokenResponse
	must(t, json.Unmarshal(body, &reg))
	if reg.AccessToken == "" || reg.User.Username != "Ivan_Petrov" || reg.User.FullName != "Ivan_Petrov" {
		t.Fatalf("регистрация: %s", body)
	}

	resp, body = do(t, srv, "GET", "/api/v1/me", reg.AccessToken, "")
	if resp.StatusCode != 200 {
		t.Fatalf("токен из регистрации не принят: %d", resp.StatusCode)
	}
	for _, want := range []string{`"target_title":null`, `"target_grade":null`, `"salary_from":null`,
		`"cities":[]`, `"skills":[]`, `"tone":"neutral"`, `"resume_status":"none"`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("GET /me: нет %s в %s", want, body)
		}
	}

	t.Run("повторный логин -> 409", func(t *testing.T) {
		resp, body := do(t, srv, "POST", "/api/v1/auth/register", "", ivan)
		if resp.StatusCode != 409 || errorCode(t, body) != "username_taken" {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
	})
	t.Run("логин в другом регистре -> 409", func(t *testing.T) {
		resp, body := do(t, srv, "POST", "/api/v1/auth/register", "",
			`{"username": "IVAN_PETROV", "password": "other-pass"}`)
		if resp.StatusCode != 409 || errorCode(t, body) != "username_taken" {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
	})
	t.Run("вход с верным паролем", func(t *testing.T) {
		resp, body := do(t, srv, "POST", "/api/v1/auth/login", "", `{"username": " ivan_petrov ", "password": "s3cret-pass"}`)
		if resp.StatusCode != 200 {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
		var tr api.TokenResponse
		must(t, json.Unmarshal(body, &tr))
		if tr.User.Id != reg.User.Id || tr.TokenType != api.Bearer {
			t.Fatalf("%s", body)
		}
	})

	t.Run("вход с неверным паролем -> 401", func(t *testing.T) {
		resp, body := do(t, srv, "POST", "/api/v1/auth/login", "", `{"username": "Ivan_Petrov", "password": "wrong-pass"}`)
		if resp.StatusCode != 401 || errorCode(t, body) != "invalid_credentials" {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
	})
	t.Run("вход с неизвестным логином -> 404 account_not_found", func(t *testing.T) {
		resp, body := do(t, srv, "POST", "/api/v1/auth/login", "", `{"username": "nobody", "password": "wrong-pass"}`)
		if resp.StatusCode != 404 || errorCode(t, body) != "account_not_found" {
			t.Fatalf("%d %s", resp.StatusCode, body)
		}
	})
}

func TestRegisterNameIsUsername(t *testing.T) {
	srv := newDBServer(t)
	resp, b := do(t, srv, "POST", "/api/v1/auth/register", "", `{"username": "  Мария.К  ", "password": "s3cret-pass"}`)
	if resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	var reg api.TokenResponse
	must(t, json.Unmarshal(b, &reg))
	if reg.User.Username != "Мария.К" || reg.User.FullName != "Мария.К" {
		t.Fatalf("логин %q, имя %q", reg.User.Username, reg.User.FullName)
	}
}

func TestRegisterValidation(t *testing.T) {
	srv := newDBServer(t)
	cases := map[string]string{
		"короткий логин":  `{"username": "iv", "password": "s3cret-pass"}`,
		"пробел в логине": `{"username": "ivan petrov", "password": "s3cret-pass"}`,
		"без логина":      `{"password": "s3cret-pass"}`,
		"короткий пароль": `{"username": "ivan", "password": "1234567"}`,
		"не JSON":         `{"username":`,
		"пустое тело":     ``,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			resp, b := do(t, srv, "POST", "/api/v1/auth/register", "", body)
			if resp.StatusCode != 400 {
				t.Fatalf("%d %s", resp.StatusCode, b)
			}
			if code := errorCode(t, b); code != "validation_error" && code != "invalid_json" {
				t.Fatalf("код %s", code)
			}
		})
	}
}

func discardLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPatchMe(t *testing.T) {
	srv := newDBServer(t)
	ivanTok := register(t, srv, ivan)
	petrTok := register(t, srv, `{"username": "petr", "password": "s3cret-pass"}`)

	resp, body := do(t, srv, "PATCH", "/api/v1/me", ivanTok,
		`{"full_name": "  Иван Сидоров ", "target_grade": "middle", "cities": ["Москва"], "work_formats": ["remote"], "salary_from": 150000}`)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}

	resp, body = do(t, srv, "PATCH", "/api/v1/me", ivanTok, `{"tone": "friendly"}`)
	var me api.Me
	must(t, json.Unmarshal(body, &me))
	p := me.Profile
	if resp.StatusCode != 200 || me.FullName != "Иван Сидоров" || p.Tone != api.Friendly || *p.TargetGrade != "middle" ||
		*p.SalaryFrom != 150000 || len(p.Cities) != 1 || p.WorkFormats[0] != api.WorkFormatRemote || p.TargetTitle != nil {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}

	_, body = do(t, srv, "GET", "/api/v1/me", petrTok, "")
	if !strings.Contains(string(body), `"salary_from":null`) || !strings.Contains(string(body), `"tone":"neutral"`) {
		t.Fatalf("чужой профиль изменился: %s", body)
	}

	long := `"` + strings.Repeat("Я", 101) + `"`
	for name, c := range map[string]struct {
		body, code string
	}{
		"неверный уровень":       {`{"target_grade": "lead"}`, "validation_error"},
		"11 городов":             {`{"cities": ["1","2","3","4","5","6","7","8","9","10","11"]}`, "validation_error"},
		"длинный город":          {`{"cities": [` + long + `]}`, "validation_error"},
		"длинная должность":      {`{"target_title": ` + long + `}`, "validation_error"},
		"неверный формат":        {`{"work_formats": ["moon"]}`, "validation_error"},
		"отрицательная зарплата": {`{"salary_from": -1}`, "validation_error"},
		"неверный тон":           {`{"tone": "rude"}`, "validation_error"},
		"пустое имя":             {`{"full_name": "  "}`, "validation_error"},
		"не JSON":                {`{"tone":`, "invalid_json"},
	} {
		t.Run(name, func(t *testing.T) {
			resp, b := do(t, srv, "PATCH", "/api/v1/me", ivanTok, c.body)
			if resp.StatusCode != 400 || errorCode(t, b) != c.code {
				t.Fatalf("%d %s", resp.StatusCode, b)
			}
		})
	}

	city := `"` + strings.Repeat("Я", 60) + `"`
	if resp, b := do(t, srv, "PATCH", "/api/v1/me", ivanTok, `{"cities": [`+city+`]}`); resp.StatusCode != 200 {
		t.Fatalf("город в 60 букв: %d %s", resp.StatusCode, b)
	}
}

func TestMeDeletedUser(t *testing.T) {
	srv := newDBServer(t)
	tokens, _ := auth.NewTokens(testSecret)
	tok, _, _ := tokens.Issue(auth.Claims{UserID: 999999})
	for _, m := range []string{"GET", "PATCH"} {
		if resp, b := do(t, srv, m, "/api/v1/me", tok, "{}"); resp.StatusCode != 404 || errorCode(t, b) != "not_found" {
			t.Errorf("%s: %d %s", m, resp.StatusCode, b)
		}
	}
}

func TestProfileSkillNames(t *testing.T) {
	srv := newDBServer(t)
	tok := register(t, srv, ivan)

	resp, body := do(t, srv, "PATCH", "/api/v1/me", tok, `{"skill_names": [" Go ", "PostgreSQL", "go", "", "Docker  Compose"]}`)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var me api.Me
	must(t, json.Unmarshal(body, &me))
	var names []string
	for _, s := range me.Profile.Skills {
		names = append(names, s.Name)
	}
	if strings.Join(names, "|") != "Go|PostgreSQL|Docker Compose" || me.Profile.Skills[0].Id != 1 {
		t.Fatalf("навыки: %+v", me.Profile.Skills)
	}

	resp, body = do(t, srv, "PATCH", "/api/v1/me", tok, `{"target_title": "Go-разработчик"}`)
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"name":"PostgreSQL"`) {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}

	resp, body = do(t, srv, "PATCH", "/api/v1/me", tok, `{"skill_names": ["`+strings.Repeat("я", 61)+`"]}`)
	if resp.StatusCode != 400 || errorCode(t, body) != "validation_error" {
		t.Fatalf("длинный навык: %d %s", resp.StatusCode, body)
	}
}

func TestResumeSavedToDB(t *testing.T) {
	srv := newDBServer(t)
	data := testResumeDOCX(t)

	tok := register(t, srv, `{"username": "anna", "password": "s3cret-pass"}`)
	if resp, body := uploadFile(t, srv, tok, "cv.docx", data); resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var me api.Me
	_, body := do(t, srv, "GET", "/api/v1/me", tok, "")
	must(t, json.Unmarshal(body, &me))
	if me.FullName != "anna" || me.Profile.ResumeStatus != api.ResumeStatusReady {
		t.Fatalf("после загрузки логин должен остаться именем: %s", body)
	}
}
