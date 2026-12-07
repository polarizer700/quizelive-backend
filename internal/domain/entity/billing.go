package entity

import (
	"time"

	"github.com/google/uuid"
)

type CheckoutSource string

const (
	CheckoutSourceAdmin   CheckoutSource = "admin"
	CheckoutSourceLanding CheckoutSource = "landing"
)

func (s CheckoutSource) Valid() bool {
	return s == CheckoutSourceAdmin || s == CheckoutSourceLanding
}

type OrderStatus string

const (
	OrderStatusPending  OrderStatus = "pending"
	OrderStatusPaid     OrderStatus = "paid"
	OrderStatusRefunded OrderStatus = "refunded"
)

type BillingOrder struct {
	ID            uuid.UUID
	InvoiceID     int64
	UserID        uuid.UUID
	QuizID        uuid.UUID
	TitleSnapshot string
	AmountKopecks int64
	Status        OrderStatus
	Source        CheckoutSource
	Provider      string
	CreatedAt     time.Time
	PaidAt        *time.Time
}

type Checkout struct {
	Order      BillingOrder
	PaymentURL string
}
