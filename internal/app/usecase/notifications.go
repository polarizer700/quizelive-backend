package usecase

import (
	"context"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type Notifications struct {
	notifications repository.NotificationRepository
}

func NewNotifications(notifications repository.NotificationRepository) *Notifications {
	return &Notifications{notifications: notifications}
}

// ListMine — уведомления текущего пользователя, новые сверху.
// Возвращает items, total и число непрочитанных — для бейджа на колокольчике.
func (n *Notifications) ListMine(ctx context.Context, limit, offset int) ([]entity.Notification, int64, int64, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return nil, 0, 0, err
	}

	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, 0, err
	}

	items, total, err := n.notifications.ListByUser(ctx, actor.UserID, page)
	if err != nil {
		return nil, 0, 0, err
	}

	unread, err := n.notifications.CountUnread(ctx, actor.UserID)
	if err != nil {
		return nil, 0, 0, err
	}

	return items, total, unread, nil
}

func (n *Notifications) MarkRead(ctx context.Context, id uuid.UUID) error {
	actor, err := identity.Require(ctx)
	if err != nil {
		return err
	}

	return n.notifications.MarkRead(ctx, actor.UserID, id)
}

func (n *Notifications) MarkAllRead(ctx context.Context) error {
	actor, err := identity.Require(ctx)
	if err != nil {
		return err
	}

	return n.notifications.MarkAllRead(ctx, actor.UserID)
}
