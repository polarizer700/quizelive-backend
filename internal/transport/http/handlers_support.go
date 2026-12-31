package adminhttp

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

func toSupportTicket(ticket entity.SupportTicket) openapi.SupportTicket {
	return openapi.SupportTicket{
		Id:        openapi_types.UUID(ticket.ID),
		UserId:    openapi_types.UUID(ticket.UserID),
		UserEmail: openapi_types.Email(ticket.UserEmail),
		Subject:   ticket.Subject,
		Status:    openapi.SupportTicketStatus(ticket.Status),
		CreatedAt: ticket.CreatedAt,
		UpdatedAt: ticket.UpdatedAt,
	}
}

func toSupportMessage(message entity.SupportMessage) openapi.SupportMessage {
	return openapi.SupportMessage{
		Id:         openapi_types.UUID(message.ID),
		TicketId:   openapi_types.UUID(message.TicketID),
		Author:     openapi.SupportAuthor(message.Author),
		AuthorName: message.AuthorName,
		Body:       message.Body,
		CreatedAt:  message.CreatedAt,
	}
}

func toSupportDetails(details entity.SupportTicketDetails) openapi.SupportTicketDetails {
	messages := make([]openapi.SupportMessage, 0, len(details.Messages))
	for _, message := range details.Messages {
		messages = append(messages, toSupportMessage(message))
	}

	return openapi.SupportTicketDetails{Ticket: toSupportTicket(details.Ticket), Messages: messages}
}

func (s *Server) ListSupportTickets(ctx context.Context, request openapi.ListSupportTicketsRequestObject) (openapi.ListSupportTicketsResponseObject, error) {
	limit, offset := pageArgs(request.Params.Limit, request.Params.Offset)
	items, total, err := s.support.List(ctx, limit, offset)
	if err != nil {
		return nil, err
	}

	out := make([]openapi.SupportTicket, 0, len(items))
	for _, item := range items {
		out = append(out, toSupportTicket(item))
	}

	return openapi.ListSupportTickets200JSONResponse{Items: out, Total: total}, nil
}

func (s *Server) CreateSupportTicket(ctx context.Context, request openapi.CreateSupportTicketRequestObject) (openapi.CreateSupportTicketResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	details, err := s.support.Create(ctx, request.Body.Subject, request.Body.Message)
	if err != nil {
		return nil, err
	}

	return openapi.CreateSupportTicket201JSONResponse(toSupportDetails(details)), nil
}

func (s *Server) GetSupportTicket(ctx context.Context, request openapi.GetSupportTicketRequestObject) (openapi.GetSupportTicketResponseObject, error) {
	details, err := s.support.Get(ctx, uuidFrom(request.TicketId))
	if err != nil {
		return nil, err
	}

	return openapi.GetSupportTicket200JSONResponse(toSupportDetails(details)), nil
}

func (s *Server) CreateSupportMessage(ctx context.Context, request openapi.CreateSupportMessageRequestObject) (openapi.CreateSupportMessageResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	message, err := s.support.AddMessage(ctx, uuidFrom(request.TicketId), request.Body.Message)
	if err != nil {
		return nil, err
	}

	return openapi.CreateSupportMessage201JSONResponse(toSupportMessage(message)), nil
}

func (s *Server) UpdateSupportTicketStatus(ctx context.Context, request openapi.UpdateSupportTicketStatusRequestObject) (openapi.UpdateSupportTicketStatusResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	ticket, err := s.support.UpdateStatus(ctx, uuidFrom(request.TicketId), entity.SupportTicketStatus(request.Body.Status))
	if err != nil {
		return nil, err
	}

	return openapi.UpdateSupportTicketStatus200JSONResponse(toSupportTicket(ticket)), nil
}
