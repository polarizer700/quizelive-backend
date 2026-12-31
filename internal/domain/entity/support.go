package entity

import (
	"time"

	"github.com/google/uuid"
)

type SupportTicketStatus string

const (
	SupportTicketOpen   SupportTicketStatus = "open"
	SupportTicketClosed SupportTicketStatus = "closed"
)

func (s SupportTicketStatus) Valid() bool {
	return s == SupportTicketOpen || s == SupportTicketClosed
}

type SupportAuthor string

const (
	SupportAuthorUser    SupportAuthor = "user"
	SupportAuthorSupport SupportAuthor = "support"
)

func (a SupportAuthor) Valid() bool {
	return a == SupportAuthorUser || a == SupportAuthorSupport
}

type SupportTicket struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	UserEmail string
	Subject   string
	Status    SupportTicketStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

type SupportMessage struct {
	ID                uuid.UUID
	TicketID          uuid.UUID
	Author            SupportAuthor
	AuthorName        string
	Body              string
	TelegramMessageID *int64
	TelegramUpdateID  *int64
	CreatedAt         time.Time
}

type SupportTicketDetails struct {
	Ticket   SupportTicket
	Messages []SupportMessage
}

type SupportTelegramReply struct {
	UpdateID         int64
	ChatID           int64
	MessageID        int64
	ReplyToMessageID int64
	AuthorName       string
	Body             string
}
