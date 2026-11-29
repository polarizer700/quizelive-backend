package entity

import (
	"time"

	"github.com/google/uuid"
)

type AnalyticsEvent struct {
	ID            uuid.UUID
	Name          string
	OccurredAt    time.Time
	AnonymousID   *uuid.UUID
	VisitID       *uuid.UUID
	UserID        *uuid.UUID
	QuizID        *uuid.UUID
	GameSessionID *uuid.UUID
	Properties    map[string]string
}
