package entity

import (
	"time"

	"github.com/google/uuid"
)

// NotificationType — о чём уведомление. Пока одно: модерация нашла стоп-слово.
type NotificationType string

const NotificationModerationFlag NotificationType = "moderation_flag"

func (t NotificationType) Valid() bool {
	return t == NotificationModerationFlag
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
