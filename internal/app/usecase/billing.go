package usecase

import (
	"context"
	"net/url"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type PaymentProvider interface {
	PaymentURL(order entity.BillingOrder) (string, error)
	VerifyResult(values url.Values) (int64, int64, error)
	VerifySuccess(values url.Values) (int64, error)
}

type Billing struct {
	quizzes  repository.QuizRepository
	billing  repository.BillingRepository
	provider PaymentProvider
}

func NewBilling(quizzes repository.QuizRepository, billing repository.BillingRepository, provider PaymentProvider) *Billing {
	return &Billing{quizzes: quizzes, billing: billing, provider: provider}
}

func (b *Billing) CreateCheckout(ctx context.Context, quizID uuid.UUID, source entity.CheckoutSource) (entity.Checkout, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.Checkout{}, err
	}
	if !source.Valid() {
		return entity.Checkout{}, domain.FieldErrorf("source", "invalid", "source must be admin or landing")
	}

	quiz, err := b.quizzes.Get(ctx, quizID)
	if err != nil {
		return entity.Checkout{}, err
	}
	if quiz.Status != entity.QuizStatusPublished {
		return entity.Checkout{}, domain.ErrNotFound
	}
	if entity.CanIssueHostToken(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status, quiz.PriceKopecks) {
		return entity.Checkout{}, &domain.ConflictError{Message: "game is already available"}
	}

	owned, err := b.billing.HasEntitlement(ctx, actor.UserID, quiz.ID)
	if err != nil {
		return entity.Checkout{}, err
	}
	if owned {
		return entity.Checkout{}, &domain.ConflictError{Message: "game is already purchased"}
	}

	order, err := b.billing.CreatePendingOrder(ctx, entity.BillingOrder{
		UserID:        actor.UserID,
		QuizID:        quiz.ID,
		TitleSnapshot: quiz.Title,
		AmountKopecks: quiz.PriceKopecks,
		Source:        source,
	})
	if err != nil {
		return entity.Checkout{}, err
	}
	paymentURL, err := b.provider.PaymentURL(order)
	if err != nil {
		return entity.Checkout{}, err
	}

	return entity.Checkout{Order: order, PaymentURL: paymentURL}, nil
}

func (b *Billing) Order(ctx context.Context, id uuid.UUID) (entity.BillingOrder, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.BillingOrder{}, err
	}

	return b.billing.GetOrder(ctx, id, actor.UserID)
}

func (b *Billing) OrderByInvoice(ctx context.Context, invoiceID int64) (entity.BillingOrder, error) {
	return b.billing.GetOrderByInvoice(ctx, invoiceID)
}

func (b *Billing) ConfirmResult(ctx context.Context, values url.Values) (entity.BillingOrder, error) {
	invoiceID, amountKopecks, err := b.provider.VerifyResult(values)
	if err != nil {
		return entity.BillingOrder{}, err
	}

	return b.billing.MarkOrderPaid(ctx, invoiceID, amountKopecks)
}

func (b *Billing) ConfirmSuccess(ctx context.Context, values url.Values) (entity.BillingOrder, error) {
	invoiceID, err := b.provider.VerifySuccess(values)
	if err != nil {
		return entity.BillingOrder{}, err
	}

	return b.billing.GetOrderByInvoice(ctx, invoiceID)
}

func (b *Billing) Library(ctx context.Context) ([]entity.PublicGame, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return nil, err
	}

	return b.billing.ListPurchasedGames(ctx, actor.UserID)
}
