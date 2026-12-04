-- +goose Up
ALTER TABLE profiles ADD COLUMN skill_names text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE profiles DROP COLUMN skill_names;
