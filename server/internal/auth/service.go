package auth

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/AlexTihonow/PODBORpro/server/internal/store"
)

const (
	bcryptCost     = 10
	minPasswordLen = 8

	minUsernameLen = 3
	maxUsernameLen = 32

	maxPasswordBytes = 72
)

var (
	ErrUsernameTaken      = errors.New("auth: username taken")
	ErrInvalidCredentials = errors.New("auth: invalid credentials")

	ErrAccountNotFound = errors.New("auth: account not found")
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

type Session struct {
	User      store.User
	Token     string
	ExpiresAt time.Time
}

type Service struct {
	store  *store.Store
	tokens *Tokens
}

const DefaultFullName = "Соискатель"

func NewService(s *store.Store, t *Tokens) *Service {
	return &Service{store: s, tokens: t}
}

// Register создаёт пользователя. Логин сохраняется как введён и сразу
// становится отображаемым именем - его видно в шапке приложения.
func (s *Service) Register(ctx context.Context, username, password string) (Session, error) {
	username = strings.TrimSpace(username)
	if err := validateUsername(username); err != nil {
		return Session{}, err
	}
	if err := validatePassword(password); err != nil {
		return Session{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return Session{}, err
	}
	u, err := s.store.CreateUser(ctx, username, string(hash), username)
	if errors.Is(err, store.ErrUsernameTaken) {
		return Session{}, ErrUsernameTaken
	}
	if err != nil {
		return Session{}, err
	}
	return s.session(u)
}

func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	u, err := s.store.GetUserByUsername(ctx, strings.TrimSpace(username))
	if errors.Is(err, store.ErrNotFound) {
		return Session{}, ErrAccountNotFound
	}
	if err != nil {
		return Session{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return Session{}, ErrInvalidCredentials
	}
	return s.session(u)
}

func (s *Service) session(u store.User) (Session, error) {
	tok, exp, err := s.tokens.Issue(Claims{UserID: u.ID, IsAdmin: u.IsAdmin})
	return Session{User: u, Token: tok, ExpiresAt: exp}, err
}

func validateUsername(username string) error {
	n := utf8.RuneCountInString(username)
	if n < minUsernameLen || n > maxUsernameLen {
		return &ValidationError{"Логин должен быть от 3 до 32 символов"}
	}
	for _, r := range username {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '.' && r != '-' {
			return &ValidationError{"В логине можно использовать только буквы, цифры, _ . -"}
		}
	}
	return nil
}

func validatePassword(password string) error {
	if utf8.RuneCountInString(password) < minPasswordLen {
		return &ValidationError{"Пароль должен быть не короче 8 символов"}
	}
	if len(password) > maxPasswordBytes {
		return &ValidationError{"Пароль слишком длинный"}
	}
	return nil
}
