package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type SessionRepository struct {
	pool *pgxpool.Pool
}

func NewSessionRepository(pool *pgxpool.Pool) *SessionRepository {
	return &SessionRepository{pool: pool}
}

func (r *SessionRepository) Create(ctx context.Context, quizID, hostID uuid.UUID, code string) (uuid.UUID, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id uuid.UUID
	err = tx.QueryRow(ctx, `
		INSERT INTO game_sessions (quiz_id, host_id, code)
		VALUES ($1, $2, $3)
		RETURNING id
	`, quizID, hostID, code).Scan(&id)
	if err != nil {
		return uuid.Nil, mapDB(err)
	}

	if err = recordAnalyticsEvent(ctx, tx, entity.AnalyticsEvent{
		ID:            uuid.New(),
		Name:          "game_session_created",
		OccurredAt:    time.Now(),
		UserID:        &hostID,
		QuizID:        &quizID,
		GameSessionID: &id,
		Properties:    map[string]string{},
	}); err != nil {
		return uuid.Nil, err
	}

	if err = tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func (r *SessionRepository) Start(ctx context.Context, sessionID uuid.UUID, startedAt time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var quizID, hostID uuid.UUID
	err = tx.QueryRow(ctx, `
		UPDATE game_sessions
		SET started_at = $2
		WHERE id = $1 AND started_at IS NULL
		RETURNING quiz_id, host_id
	`, sessionID, startedAt).Scan(&quizID, &hostID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return mapDB(err)
	}

	if err = recordAnalyticsEvent(ctx, tx, entity.AnalyticsEvent{
		ID:            uuid.New(),
		Name:          "game_started",
		OccurredAt:    startedAt,
		UserID:        &hostID,
		QuizID:        &quizID,
		GameSessionID: &sessionID,
		Properties:    map[string]string{},
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *SessionRepository) PlayerJoined(ctx context.Context, sessionID uuid.UUID, playerID string, joinedAt time.Time) error {
	var quizID, hostID uuid.UUID
	if err := r.pool.QueryRow(ctx, `SELECT quiz_id, host_id FROM game_sessions WHERE id = $1`, sessionID).Scan(&quizID, &hostID); err != nil {
		return mapDB(err)
	}

	return recordAnalyticsEvent(ctx, r.pool, entity.AnalyticsEvent{
		ID:            uuid.New(),
		Name:          "player_joined",
		OccurredAt:    joinedAt,
		UserID:        &hostID,
		QuizID:        &quizID,
		GameSessionID: &sessionID,
		Properties:    map[string]string{"player_id": playerID},
	})
}

func (r *SessionRepository) Finish(ctx context.Context, sessionID uuid.UUID, finishedAt time.Time, results []repository.GameResult) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	var quizID, hostID uuid.UUID
	if err = tx.QueryRow(ctx, `
		UPDATE game_sessions
		SET finished_at = $2,
		    started_at = COALESCE(started_at, created_at)
		WHERE id = $1
		RETURNING quiz_id, host_id
	`, sessionID, finishedAt).Scan(&quizID, &hostID); err != nil {
		return mapDB(err)
	}

	for _, result := range results {
		if _, err = tx.Exec(ctx, `
			INSERT INTO game_results (session_id, nickname, score, rank)
			VALUES ($1, $2, $3, $4)
		`, sessionID, result.Nickname, result.Score, result.Rank); err != nil {
			return mapDB(err)
		}
	}

	if err = recordAnalyticsEvent(ctx, tx, entity.AnalyticsEvent{
		ID:            uuid.New(),
		Name:          "game_finished",
		OccurredAt:    finishedAt,
		UserID:        &hostID,
		QuizID:        &quizID,
		GameSessionID: &sessionID,
		Properties:    map[string]string{},
	}); err != nil {
		return err
	}

	return tx.Commit(ctx)
}
