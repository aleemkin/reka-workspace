package postgres

import (
	"context"
	"database/sql"
)

type Settings struct{ database *sql.DB }

func NewSettings(database *sql.DB) *Settings {
	return &Settings{database: database}
}

func (s *Settings) Voice(ctx context.Context, user string) (string, error) {
	var voice string
	err := s.database.QueryRowContext(ctx, "SELECT speech_voice FROM users WHERE id=$1", user).Scan(&voice)
	return voice, err
}

func (s *Settings) SetVoice(ctx context.Context, user, voice string) (string, error) {
	var saved string
	err := s.database.QueryRowContext(ctx, "UPDATE users SET speech_voice=$1 WHERE id=$2 RETURNING speech_voice", voice, user).Scan(&saved)
	return saved, err
}
