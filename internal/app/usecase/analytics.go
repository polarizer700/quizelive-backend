package usecase

import (
	"context"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type Analytics struct {
	events repository.AnalyticsRepository
}

func NewAnalytics(events repository.AnalyticsRepository) *Analytics {
	return &Analytics{events: events}
}

func (a *Analytics) TrackPublic(ctx context.Context, eventID uuid.UUID, name string, anonymousID, visitID uuid.UUID, properties map[string]string) error {
	if eventID == uuid.Nil || anonymousID == uuid.Nil || visitID == uuid.Nil {
		return domain.FieldErrorf("event_id", "invalid", "analytics identifiers must be non-zero UUIDs")
	}
	if name != "landing_view" && name != "signup_cta_clicked" {
		return domain.FieldErrorf("event_name", "invalid", "unsupported public analytics event")
	}
	for key, value := range properties {
		limit := 200
		if key == "referrer" || key == "landing_page" {
			limit = 2048
		}
		if key == "external_click_id" {
			limit = 500
		}
		if utf8.RuneCountInString(value) > limit {
			return domain.FieldErrorf(key, "too_long", "analytics property is too long")
		}
	}

	return a.events.Record(ctx, entity.AnalyticsEvent{
		ID:          eventID,
		Name:        name,
		OccurredAt:  time.Now(),
		AnonymousID: &anonymousID,
		VisitID:     &visitID,
		Properties:  properties,
	})
}

func recordAnalytics(ctx context.Context, events repository.AnalyticsRepository, event entity.AnalyticsEvent) {
	if events == nil {
		return
	}
	if event.ID == uuid.Nil {
		event.ID = uuid.New()
	}
	if event.OccurredAt.IsZero() {
		event.OccurredAt = time.Now()
	}
	if err := events.Record(ctx, event); err != nil {
		slog.Error("analytics event failed", "category", "analytics", "event", event.Name, "error", err)
	}
}
