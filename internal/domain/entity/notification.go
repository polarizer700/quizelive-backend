package entity

import (
	"time"

	"github.com/google/uuid"
)

// NotificationType — событие, о котором уведомляем пользователя.
type NotificationType string

const (
	NotificationModerationFlag NotificationType = "moderation_flag"
	NotificationSupportReply   NotificationType = "support_reply"
)

func (t NotificationType) Valid() bool {
	return t == NotificationModerationFlag || t == NotificationSupportReply
}

// Notification — внутреннее уведомление админки для конкретного пользователя.
type Notification struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	Type      NotificationType
	Title     string
	Body      string
	Link      string
	ReadAt    *time.Time
	CreatedAt time.Time
}
