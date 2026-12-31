package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type SupportRepository struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

func NewSupportRepository(pool *pgxpool.Pool) *SupportRepository {
	return &SupportRepository{pool: pool, q: sqlcdb.New(pool)}
}

func (r *SupportRepository) Create(ctx context.Context, ticket entity.SupportTicket, message entity.SupportMessage) (entity.SupportTicketDetails, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := r.q.WithTx(tx)

	created, err := q.CreateSupportTicket(ctx, sqlcdb.CreateSupportTicketParams{
		UserID:  ticket.UserID,
		Subject: ticket.Subject,
	})
	if err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}

	message.TicketID = created.ID
	if _, err := q.CreateSupportMessage(ctx, supportMessageParams(message)); err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}

	if err := tx.Commit(ctx); err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}

	return r.Get(ctx, created.ID)
}

func (r *SupportRepository) List(ctx context.Context, userID *uuid.UUID, page repository.Page) ([]entity.SupportTicket, int64, error) {
	ownerID := pgUUIDPtr(userID)
	rows, err := r.q.ListSupportTickets(ctx, sqlcdb.ListSupportTicketsParams{
		UserID:    ownerID,
		RowLimit:  page.Limit,
		RowOffset: page.Offset,
	})
	if err != nil {
		return nil, 0, mapDB(err)
	}

	total, err := r.q.CountSupportTickets(ctx, ownerID)
	if err != nil {
		return nil, 0, mapDB(err)
	}

	items := make([]entity.SupportTicket, 0, len(rows))
	for _, row := range rows {
		items = append(items, supportTicket(row.ID, row.UserID, row.UserEmail, row.Subject, row.Status, row.CreatedAt, row.UpdatedAt))
	}

	return items, total, nil
}

func (r *SupportRepository) Get(ctx context.Context, id uuid.UUID) (entity.SupportTicketDetails, error) {
	row, err := r.q.GetSupportTicket(ctx, id)
	if err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}

	rows, err := r.q.ListSupportMessages(ctx, id)
	if err != nil {
		return entity.SupportTicketDetails{}, mapDB(err)
	}

	messages := make([]entity.SupportMessage, 0, len(rows))
	for _, row := range rows {
		messages = append(messages, mapSupportMessage(row))
	}

	return entity.SupportTicketDetails{
		Ticket:   supportTicket(row.ID, row.UserID, row.UserEmail, row.Subject, row.Status, row.CreatedAt, row.UpdatedAt),
		Messages: messages,
	}, nil
}

func (r *SupportRepository) GetByTelegramMessageID(ctx context.Context, telegramMessageID int64) (entity.SupportTicket, error) {
	row, err := r.q.GetSupportTicketByTelegramMessageID(ctx, &telegramMessageID)
	if err != nil {
		return entity.SupportTicket{}, mapDB(err)
	}

	return supportTicket(row.ID, row.UserID, row.UserEmail, row.Subject, row.Status, row.CreatedAt, row.UpdatedAt), nil
}

func (r *SupportRepository) AddMessage(ctx context.Context, message entity.SupportMessage, notification *entity.Notification) (entity.SupportMessage, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.SupportMessage{}, mapDB(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := r.q.WithTx(tx)

	row, err := q.CreateSupportMessage(ctx, supportMessageParams(message))
	if err != nil {
		return entity.SupportMessage{}, mapDB(err)
	}

	if err := q.TouchSupportTicket(ctx, message.TicketID); err != nil {
		return entity.SupportMessage{}, mapDB(err)
	}

	if notification != nil {
		if _, err := q.CreateNotification(ctx, sqlcdb.CreateNotificationParams{
			UserID: notification.UserID,
			Type:   string(notification.Type),
			Title:  notification.Title,
			Body:   notification.Body,
			Link:   notification.Link,
		}); err != nil {
			return entity.SupportMessage{}, mapDB(err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return entity.SupportMessage{}, mapDB(err)
	}

	return mapSupportMessage(row), nil
}

func (r *SupportRepository) SetTelegramMessageID(ctx context.Context, messageID uuid.UUID, telegramMessageID int64) error {
	return mapDB(r.q.SetSupportMessageTelegramID(ctx, sqlcdb.SetSupportMessageTelegramIDParams{
		ID:                messageID,
		TelegramMessageID: &telegramMessageID,
	}))
}

func (r *SupportRepository) UpdateStatus(ctx context.Context, id uuid.UUID, status entity.SupportTicketStatus) (entity.SupportTicket, error) {
	if _, err := r.q.UpdateSupportTicketStatus(ctx, sqlcdb.UpdateSupportTicketStatusParams{ID: id, Status: string(status)}); err != nil {
		return entity.SupportTicket{}, mapDB(err)
	}

	details, err := r.Get(ctx, id)
	if err != nil {
		return entity.SupportTicket{}, err
	}

	return details.Ticket, nil
}

func supportMessageParams(message entity.SupportMessage) sqlcdb.CreateSupportMessageParams {
	return sqlcdb.CreateSupportMessageParams{
		TicketID:          message.TicketID,
		Author:            string(message.Author),
		AuthorName:        message.AuthorName,
		Body:              message.Body,
		TelegramMessageID: message.TelegramMessageID,
		TelegramUpdateID:  message.TelegramUpdateID,
	}
}

func supportTicket(id, userID uuid.UUID, email, subject, status string, createdAt, updatedAt pgtype.Timestamptz) entity.SupportTicket {
	return entity.SupportTicket{
		ID:        id,
		UserID:    userID,
		UserEmail: email,
		Subject:   subject,
		Status:    entity.SupportTicketStatus(status),
		CreatedAt: timeFrom(createdAt),
		UpdatedAt: timeFrom(updatedAt),
	}
}

func mapSupportMessage(row sqlcdb.SupportMessage) entity.SupportMessage {
	return entity.SupportMessage{
		ID:                row.ID,
		TicketID:          row.TicketID,
		Author:            entity.SupportAuthor(row.Author),
		AuthorName:        row.AuthorName,
		Body:              row.Body,
		TelegramMessageID: row.TelegramMessageID,
		TelegramUpdateID:  row.TelegramUpdateID,
		CreatedAt:         timeFrom(row.CreatedAt),
	}
}
