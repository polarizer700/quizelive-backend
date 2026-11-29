package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
)

type AnalyticsRepository struct {
	pool *pgxpool.Pool
}

func NewAnalyticsRepository(pool *pgxpool.Pool) *AnalyticsRepository {
	return &AnalyticsRepository{pool: pool}
}

func (r *AnalyticsRepository) Record(ctx context.Context, event entity.AnalyticsEvent) error {
	return recordAnalyticsEvent(ctx, r.pool, event)
}

func (r *AnalyticsRepository) RegisterUser(ctx context.Context, userID uuid.UUID, visitID *uuid.UUID, registeredAt time.Time) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var anonymousID *uuid.UUID
	firstVisitAt := registeredAt
	properties := map[string]string{}
	if visitID != nil {
		var raw []byte
		err = tx.QueryRow(ctx, `
			SELECT anonymous_id, MIN(occurred_at) OVER (), properties
			FROM analytics_events
			WHERE visit_id = $1
			  AND event_name IN ('landing_view', 'signup_cta_clicked')
			ORDER BY occurred_at DESC
			LIMIT 1
		`, *visitID).Scan(&anonymousID, &firstVisitAt, &raw)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil && len(raw) > 0 {
			if err = json.Unmarshal(raw, &properties); err != nil {
				return err
			}
		}
	}

	event := entity.AnalyticsEvent{
		ID:          uuid.New(),
		Name:        "user_registered",
		OccurredAt:  registeredAt,
		AnonymousID: anonymousID,
		VisitID:     visitID,
		UserID:      &userID,
		Properties:  map[string]string{},
	}
	if err = recordAnalyticsEvent(ctx, tx, event); err != nil {
		return err
	}

	if visitID != nil {
		_, err = tx.Exec(ctx, `
			INSERT INTO user_attributions (
				user_id, anonymous_id, visit_id, first_visit_at, registered_at,
				utm_source, utm_medium, utm_campaign, utm_term, utm_content,
				external_click_id, referrer, landing_page
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
			ON CONFLICT (user_id) DO NOTHING
		`, userID, anonymousID, *visitID, firstVisitAt, registeredAt,
			properties["utm_source"], properties["utm_medium"], properties["utm_campaign"],
			properties["utm_term"], properties["utm_content"], properties["external_click_id"],
			properties["referrer"], properties["landing_page"])
		if err != nil {
			return err
		}
	}

	return tx.Commit(ctx)
}

type analyticsExecutor interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

func recordAnalyticsEvent(ctx context.Context, db analyticsExecutor, event entity.AnalyticsEvent) error {
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now()
	}
	if event.Properties == nil {
		event.Properties = map[string]string{}
	}

	_, err := db.Exec(ctx, `
		INSERT INTO analytics_events (
			id, event_name, occurred_at, anonymous_id, visit_id, user_id, quiz_id, game_session_id, properties
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT DO NOTHING
	`, event.ID, event.Name, event.OccurredAt, event.AnonymousID, event.VisitID,
		event.UserID, event.QuizID, event.GameSessionID, event.Properties)
	return mapDB(err)
}
