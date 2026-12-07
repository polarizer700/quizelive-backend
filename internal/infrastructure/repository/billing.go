package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type BillingRepository struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

func NewBillingRepository(pool *pgxpool.Pool) *BillingRepository {
	return &BillingRepository{pool: pool, q: sqlcdb.New(pool)}
}

func (r *BillingRepository) CreatePendingOrder(ctx context.Context, order entity.BillingOrder) (entity.BillingOrder, error) {
	row, err := r.q.CreatePendingOrder(ctx, sqlcdb.CreatePendingOrderParams{
		UserID:        order.UserID,
		QuizID:        order.QuizID,
		TitleSnapshot: order.TitleSnapshot,
		AmountKopecks: order.AmountKopecks,
		Source:        string(order.Source),
	})
	if err == nil {
		return mapBillingOrder(row)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return entity.BillingOrder{}, mapDB(err)
	}

	row, err = r.q.GetPendingOrder(ctx, sqlcdb.GetPendingOrderParams{UserID: order.UserID, QuizID: order.QuizID})
	if err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}

	return mapBillingOrder(row)
}

func (r *BillingRepository) GetOrder(ctx context.Context, id, userID uuid.UUID) (entity.BillingOrder, error) {
	row, err := r.q.GetBillingOrder(ctx, sqlcdb.GetBillingOrderParams{ID: id, UserID: userID})
	if err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}

	return mapBillingOrder(row)
}

func (r *BillingRepository) GetOrderByInvoice(ctx context.Context, invoiceID int64) (entity.BillingOrder, error) {
	row, err := r.q.GetBillingOrderByInvoice(ctx, &invoiceID)
	if err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}

	return mapBillingOrder(row)
}

func (r *BillingRepository) MarkOrderPaid(ctx context.Context, invoiceID, amountKopecks int64) (entity.BillingOrder, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.BillingOrder{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)
	row, err := q.LockBillingOrderByInvoice(ctx, &invoiceID)
	if err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}

	order, err := mapBillingOrder(row)
	if err != nil {
		return entity.BillingOrder{}, err
	}
	if order.AmountKopecks != amountKopecks {
		return entity.BillingOrder{}, &domain.ConflictError{Message: "payment amount does not match order"}
	}
	if order.Status == entity.OrderStatusPaid {
		return order, nil
	}
	if order.Status != entity.OrderStatusPending {
		return entity.BillingOrder{}, &domain.ConflictError{Message: "order cannot be paid"}
	}

	if err = q.InsertBillingEvent(ctx, invoiceID); err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}
	if err = q.GrantGameEntitlement(ctx, sqlcdb.GrantGameEntitlementParams{
		UserID:  order.UserID,
		QuizID:  order.QuizID,
		OrderID: order.ID,
	}); err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}

	row, err = q.MarkBillingOrderPaid(ctx, &invoiceID)
	if err != nil {
		return entity.BillingOrder{}, mapDB(err)
	}
	order, err = mapBillingOrder(row)
	if err != nil {
		return entity.BillingOrder{}, err
	}

	return order, tx.Commit(ctx)
}

func (r *BillingRepository) HasEntitlement(ctx context.Context, userID, quizID uuid.UUID) (bool, error) {
	return r.q.HasGameEntitlement(ctx, sqlcdb.HasGameEntitlementParams{UserID: userID, QuizID: quizID})
}

func (r *BillingRepository) ListPurchasedGames(ctx context.Context, userID uuid.UUID) ([]entity.PublicGame, error) {
	rows, err := r.q.ListPurchasedGames(ctx, userID)
	if err != nil {
		return nil, mapDB(err)
	}

	games := make([]entity.PublicGame, 0, len(rows))
	for _, row := range rows {
		games = append(games, entity.PublicGame{
			ID:             row.ID,
			Title:          row.Title,
			Description:    row.Description,
			OwnerID:        row.OwnerID,
			GameType:       entity.QuizGameType(row.GameType),
			QuestionsCount: int(row.QuestionsCount),
			PriceKopecks:   row.PriceKopecks,
			CreatedAt:      timeFrom(row.CreatedAt),
		})
	}

	return games, nil
}

func mapBillingOrder(row sqlcdb.BillingOrder) (entity.BillingOrder, error) {
	if row.InvoiceID == nil {
		return entity.BillingOrder{}, fmt.Errorf("billing order %s has no invoice id", row.ID)
	}

	return entity.BillingOrder{
		ID:            row.ID,
		InvoiceID:     *row.InvoiceID,
		UserID:        row.UserID,
		QuizID:        row.QuizID,
		TitleSnapshot: row.TitleSnapshot,
		AmountKopecks: row.AmountKopecks,
		Status:        entity.OrderStatus(row.Status),
		Source:        entity.CheckoutSource(row.Source),
		Provider:      row.Provider,
		CreatedAt:     timeFrom(row.CreatedAt),
		PaidAt:        timePtr(row.PaidAt),
	}, nil
}
