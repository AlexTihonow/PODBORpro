-- +goose Up
-- Вход по логину вместо почты. У существующих пользователей логином становится их почта.
ALTER TABLE users RENAME COLUMN email TO username;
ALTER INDEX users_email_idx RENAME TO users_username_idx;

-- +goose Down
ALTER INDEX users_username_idx RENAME TO users_email_idx;
ALTER TABLE users RENAME COLUMN username TO email;
