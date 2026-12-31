package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type SupportTelegramSender interface {
	SendSupportMessage(ctx context.Context, ticket entity.SupportTicket, message entity.SupportMessage) (int64, error)
}

type Support struct {
	support  repository.SupportRepository
	telegram SupportTelegramSender
}

func NewSupport(support repository.SupportRepository, telegram SupportTelegramSender) *Support {
	return &Support{support: support, telegram: telegram}
}

func (s *Support) Create(ctx context.Context, subject, body string) (entity.SupportTicketDetails, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.SupportTicketDetails{}, err
	}

	subject, body, err = normalizeSupportTicket(subject, body)
	if err != nil {
		return entity.SupportTicketDetails{}, err
	}

	details, err := s.support.Create(ctx, entity.SupportTicket{UserID: actor.UserID, Subject: subject}, entity.SupportMessage{
		Author: entity.SupportAuthorUser,
		Body:   body,
	})
	if err != nil {
		return entity.SupportTicketDetails{}, err
	}

	if len(details.Messages) > 0 {
		s.deliver(ctx, details.Ticket, details.Messages[0])
	}

	return details, nil
}

func (s *Support) List(ctx context.Context, limit, offset int) ([]entity.SupportTicket, int64, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return nil, 0, err
	}

	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}

	var userID *uuid.UUID
	if actor.Role != entity.RoleAdmin {
		userID = &actor.UserID
	}

	return s.support.List(ctx, userID, page)
}

func (s *Support) Get(ctx context.Context, id uuid.UUID) (entity.SupportTicketDetails, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.SupportTicketDetails{}, err
	}

	details, err := s.support.Get(ctx, id)
	if err != nil {
		return entity.SupportTicketDetails{}, err
	}
	if !canAccessSupportTicket(actor, details.Ticket) {
		return entity.SupportTicketDetails{}, domain.ErrForbidden
	}

	return details, nil
}

func (s *Support) AddMessage(ctx context.Context, ticketID uuid.UUID, body string) (entity.SupportMessage, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.SupportMessage{}, err
	}

	body, err = normalizeSupportMessage(body)
	if err != nil {
		return entity.SupportMessage{}, err
	}

	details, err := s.support.Get(ctx, ticketID)
	if err != nil {
		return entity.SupportMessage{}, err
	}
	if !canAccessSupportTicket(actor, details.Ticket) {
		return entity.SupportMessage{}, domain.ErrForbidden
	}
	if details.Ticket.Status == entity.SupportTicketClosed {
		return entity.SupportMessage{}, &domain.ConflictError{Message: "ticket is closed"}
	}

	message := entity.SupportMessage{TicketID: ticketID, Author: entity.SupportAuthorUser, Body: body}
	var notification *entity.Notification
	if actor.Role == entity.RoleAdmin {
		message.Author = entity.SupportAuthorSupport
		message.AuthorName = "Поддержка"
		notification = supportReplyNotification(details.Ticket, body)
	}

	created, err := s.support.AddMessage(ctx, message, notification)
	if err != nil {
		return entity.SupportMessage{}, err
	}
	s.deliver(ctx, details.Ticket, created)

	return created, nil
}

func (s *Support) UpdateStatus(ctx context.Context, ticketID uuid.UUID, status entity.SupportTicketStatus) (entity.SupportTicket, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return entity.SupportTicket{}, err
	}
	if !status.Valid() {
		return entity.SupportTicket{}, domain.FieldErrorf("status", "invalid", "status must be open or closed")
	}

	if _, err := s.support.Get(ctx, ticketID); err != nil {
		return entity.SupportTicket{}, err
	}

	return s.support.UpdateStatus(ctx, ticketID, status)
}

func (s *Support) HandleTelegramReply(ctx context.Context, reply entity.SupportTelegramReply) error {
	if reply.UpdateID == 0 || reply.MessageID == 0 || reply.ReplyToMessageID == 0 {
		return nil
	}

	body, err := normalizeSupportMessage(reply.Body)
	if err != nil {
		return nil
	}

	ticket, err := s.support.GetByTelegramMessageID(ctx, reply.ReplyToMessageID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}

	authorName := strings.TrimSpace(reply.AuthorName)
	if authorName == "" {
		authorName = "Поддержка"
	}
	_, err = s.support.AddMessage(ctx, entity.SupportMessage{
		TicketID:          ticket.ID,
		Author:            entity.SupportAuthorSupport,
		AuthorName:        authorName,
		Body:              body,
		TelegramMessageID: &reply.MessageID,
		TelegramUpdateID:  &reply.UpdateID,
	}, supportReplyNotification(ticket, body))
	if errors.Is(err, domain.ErrConflict) {
		return nil
	}

	return err
}

func (s *Support) deliver(ctx context.Context, ticket entity.SupportTicket, message entity.SupportMessage) {
	if s.telegram == nil {
		return
	}

	telegramMessageID, err := s.telegram.SendSupportMessage(context.WithoutCancel(ctx), ticket, message)
	if err != nil {
		slog.Error("support telegram delivery failed", "category", "support", "ticket_id", ticket.ID, "error", err)
	}
	if telegramMessageID == 0 {
		return
	}
	if err := s.support.SetTelegramMessageID(context.WithoutCancel(ctx), message.ID, telegramMessageID); err != nil {
		slog.Error("support telegram message link failed", "category", "support", "ticket_id", ticket.ID, "error", err)
	}
}

func canAccessSupportTicket(actor identity.Identity, ticket entity.SupportTicket) bool {
	return actor.Role == entity.RoleAdmin || actor.UserID == ticket.UserID
}

func supportReplyNotification(ticket entity.SupportTicket, body string) *entity.Notification {
	return &entity.Notification{
		UserID: ticket.UserID,
		Type:   entity.NotificationSupportReply,
		Title:  fmt.Sprintf("Новый ответ по тикету «%s»", ticket.Subject),
		Body:   supportNotificationPreview(body),
		Link:   "/support/" + ticket.ID.String(),
	}
}

func supportNotificationPreview(body string) string {
	const limit = 300
	if utf8.RuneCountInString(body) <= limit {
		return body
	}

	runes := []rune(body)
	return string(runes[:limit-1]) + "…"
}

func normalizeSupportTicket(subject, body string) (string, string, error) {
	subject = strings.TrimSpace(subject)
	if length := utf8.RuneCountInString(subject); length < 3 || length > 200 {
		return "", "", domain.FieldErrorf("subject", "invalid", "subject must be 3 to 200 characters")
	}

	body, err := normalizeSupportMessage(body)
	if err != nil {
		return "", "", err
	}

	return subject, body, nil
}

func normalizeSupportMessage(body string) (string, error) {
	body = strings.TrimSpace(body)
	if length := utf8.RuneCountInString(body); length < 1 || length > 5000 {
		return "", domain.FieldErrorf("message", "invalid", "message must be 1 to 5000 characters")
	}

	return body, nil
}
