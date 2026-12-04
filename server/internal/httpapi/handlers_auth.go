package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/AlexTihonow/PODBORpro/server/api"
	"github.com/AlexTihonow/PODBORpro/server/internal/auth"
)

func (a *API) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := a.Store.Ping(ctx); err != nil {
		a.Log.Warn("health: база недоступна", "err", err)
		writeJSON(w, http.StatusServiceUnavailable, api.Health{Status: api.HealthStatusUnavailable})
		return
	}
	writeJSON(w, http.StatusOK, api.Health{Status: api.HealthStatusOk})
}

func (a *API) register(w http.ResponseWriter, r *http.Request) {
	var req api.RegisterRequest
	if !readJSON(w, r, &req) {
		return
	}
	s, err := a.Auth.Register(r.Context(), req.Username, req.Password)
	var verr *auth.ValidationError
	switch {
	case errors.As(err, &verr):
		writeValidation(w, verr.Message)
	case errors.Is(err, auth.ErrUsernameTaken):
		writeError(w, http.StatusConflict, "username_taken", "Этот логин уже занят")
	case err != nil:
		a.Log.Error("register", "err", err)
		writeInternal(w)
	default:
		writeJSON(w, http.StatusCreated, tokenResponse(s))
	}
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var req api.LoginRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Username) == "" || req.Password == "" {
		writeValidation(w, "Укажите логин и пароль")
		return
	}
	s, err := a.Auth.Login(r.Context(), req.Username, req.Password)
	switch {
	case errors.Is(err, auth.ErrAccountNotFound):
		writeError(w, http.StatusNotFound, "account_not_found", "Аккаунт с таким логином не найден")
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Неверный логин или пароль")
	case err != nil:
		a.Log.Error("login", "err", err)
		writeInternal(w)
	default:
		writeJSON(w, http.StatusOK, tokenResponse(s))
	}
}

func tokenResponse(s auth.Session) api.TokenResponse {
	return api.TokenResponse{
		AccessToken: s.Token,
		TokenType:   api.Bearer,
		ExpiresAt:   s.ExpiresAt,
		User: api.User{
			Id:       s.User.ID,
			Username: s.User.Username,
			FullName: s.User.FullName,
			IsAdmin:  s.User.IsAdmin,
		},
	}
}
