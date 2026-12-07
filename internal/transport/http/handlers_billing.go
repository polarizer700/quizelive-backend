package adminhttp

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

func (s *Server) CreateCheckout(ctx context.Context, request openapi.CreateCheckoutRequestObject) (openapi.CreateCheckoutResponseObject, error) {
	checkout, err := s.billing.CreateCheckout(ctx, uuidFrom(request.Body.QuizId), entity.CheckoutSource(request.Body.Source))
	if err != nil {
		return nil, err
	}

	return openapi.CreateCheckout200JSONResponse(toBillingCheckout(checkout)), nil
}

func (s *Server) GetBillingOrder(ctx context.Context, request openapi.GetBillingOrderRequestObject) (openapi.GetBillingOrderResponseObject, error) {
	order, err := s.billing.Order(ctx, uuidFrom(request.OrderId))
	if err != nil {
		return nil, err
	}

	return openapi.GetBillingOrder200JSONResponse(toBillingOrder(order)), nil
}

func (s *Server) GetBillingLibrary(ctx context.Context, _ openapi.GetBillingLibraryRequestObject) (openapi.GetBillingLibraryResponseObject, error) {
	games, err := s.billing.Library(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]openapi.PublicGame, 0, len(games))
	for _, game := range games {
		items = append(items, toPublicGame(game))
	}

	return openapi.GetBillingLibrary200JSONResponse(openapi.PublicGameList{Items: items, Total: int64(len(items))}), nil
}

func (s *Server) robokassaResult(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeUseCaseError(w, r, errInvalidBody())
		return
	}
	order, err := s.billing.ConfirmResult(r.Context(), r.Form)
	if err != nil {
		writeUseCaseError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = fmt.Fprintf(w, "OK%d", order.InvoiceID)
}

func (s *Server) robokassaSuccess(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeUseCaseError(w, r, errInvalidBody())
		return
	}
	order, err := s.billing.ConfirmSuccess(r.Context(), r.Form)
	if err != nil {
		writeUseCaseError(w, r, err)
		return
	}

	s.redirectCheckout(w, r, order)
}

func (s *Server) robokassaFail(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeUseCaseError(w, r, errInvalidBody())
		return
	}
	invoiceID, err := strconv.ParseInt(r.Form.Get("InvId"), 10, 64)
	if err != nil || invoiceID <= 0 {
		writeUseCaseError(w, r, errInvalidBody())
		return
	}
	order, err := s.billing.OrderByInvoice(r.Context(), invoiceID)
	if err != nil {
		writeUseCaseError(w, r, err)
		return
	}

	s.redirectCheckout(w, r, order)
}

func (s *Server) redirectCheckout(w http.ResponseWriter, r *http.Request, order entity.BillingOrder) {
	http.Redirect(w, r, s.publicAppURL+"/checkout/"+order.ID.String(), http.StatusSeeOther)
}
