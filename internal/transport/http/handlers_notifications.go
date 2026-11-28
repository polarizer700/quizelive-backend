package adminhttp

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

func toNotification(notification entity.Notification) openapi.Notification {
	out := openapi.Notification{
		Id:        openapi_types.UUID(notification.ID),
		Type:      openapi.NotificationType(notification.Type),
		Title:     notification.Title,
		Body:      notification.Body,
		Link:      notification.Link,
		CreatedAt: notification.CreatedAt,
	}

	if notification.ReadAt != nil {
		out.ReadAt = notification.ReadAt
	}

	return out
}

func (s *Server) ListNotifications(ctx context.Context, request openapi.ListNotificationsRequestObject) (openapi.ListNotificationsResponseObject, error) {
	limit, offset := pageArgs(request.Params.Limit, request.Params.Offset)

	items, total, unread, err := s.notifications.ListMine(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	out := make([]openapi.Notification, 0, len(items))
	for _, item := range items {
		out = append(out, toNotification(item))
	}

	return openapi.ListNotifications200JSONResponse{Items: out, Total: total, Unread: unread}, nil
}

func (s *Server) MarkNotificationRead(ctx context.Context, request openapi.MarkNotificationReadRequestObject) (openapi.MarkNotificationReadResponseObject, error) {
	if err := s.notifications.MarkRead(ctx, uuidFrom(request.NotificationId)); err != nil {
		return nil, err
	}

	return openapi.MarkNotificationRead204Response{}, nil
}

func (s *Server) MarkAllNotificationsRead(ctx context.Context, _ openapi.MarkAllNotificationsReadRequestObject) (openapi.MarkAllNotificationsReadResponseObject, error) {
	if err := s.notifications.MarkAllRead(ctx); err != nil {
		return nil, err
	}

	return openapi.MarkAllNotificationsRead204Response{}, nil
}
