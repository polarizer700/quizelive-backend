package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type NotificationRepository struct {
	q *sqlcdb.Queries
}

func NewNotificationRepository(pool *pgxpool.Pool) *NotificationRepository {
	return &NotificationRepository{q: sqlcdb.New(pool)}
}

func (r *NotificationRepository) Create(ctx context.Context, notification entity.Notification) (entity.Notification, error) {
	row, err := r.q.CreateNotification(ctx, sqlcdb.CreateNotificationParams{
		UserID: notification.UserID,
		Type:   string(notification.Type),
		Title:  notification.Title,
		Body:   notification.Body,
		Link:   notification.Link,
	})
	if err != nil {
		return entity.Notification{}, mapDB(err)
	}

	return mapNotification(row), nil
}

func (r *NotificationRepository) ListByUser(ctx context.Context, userID uuid.UUID, page repository.Page) ([]entity.Notification, int64, error) {
	rows, err := r.q.ListNotificationsByUser(ctx, sqlcdb.ListNotificationsByUserParams{
		UserID:    userID,
		RowLimit:  page.Limit,
		RowOffset: page.Offset,
	})
	if err != nil {
		return nil, 0, mapDB(err)
	}

	total, err := r.q.CountNotificationsByUser(ctx, userID)
	if err != nil {
		return nil, 0, mapDB(err)
	}

	items := make([]entity.Notification, 0, len(rows))
	for _, row := range rows {
		items = append(items, mapNotification(row))
	}

	return items, total, nil
}

func (r *NotificationRepository) CountUnread(ctx context.Context, userID uuid.UUID) (int64, error) {
	total, err := r.q.CountUnreadNotifications(ctx, userID)
	if err != nil {
		return 0, mapDB(err)
	}

	return total, nil
}

func (r *NotificationRepository) MarkRead(ctx context.Context, userID, id uuid.UUID) error {
	return mapDB(r.q.MarkNotificationRead(ctx, sqlcdb.MarkNotificationReadParams{ID: id, UserID: userID}))
}

func (r *NotificationRepository) MarkAllRead(ctx context.Context, userID uuid.UUID) error {
	return mapDB(r.q.MarkAllNotificationsRead(ctx, userID))
}

func mapNotification(row sqlcdb.Notification) entity.Notification {
	return entity.Notification{
		ID:        row.ID,
		UserID:    row.UserID,
		Type:      entity.NotificationType(row.Type),
		Title:     row.Title,
		Body:      row.Body,
		Link:      row.Link,
		ReadAt:    timePtr(row.ReadAt),
		CreatedAt: timeFrom(row.CreatedAt),
	}
}
