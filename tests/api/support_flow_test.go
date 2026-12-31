package api_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os/exec"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
)

func TestSupportFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("docker is not available")
	}

	ctx := context.Background()
	pg, err := postgres.Run(ctx, "postgres:17-alpine",
		postgres.WithDatabase("quizelive"),
		postgres.WithUsername("quizelive"),
		postgres.WithPassword("quizelive"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Terminate(context.Background()) })

	dsn, err := pg.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if err = pgdb.Up(dsn); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	httpServer := httptest.NewServer(newAPI(t, pool))
	t.Cleanup(httpServer.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	adminClient := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	userClient := &http.Client{Timeout: 10 * time.Second}

	var adminLogin struct {
		AccessToken string `json:"access_token"`
	}
	status := doJSON(t, adminClient, http.MethodPost, httpServer.URL+"/api/v1/auth/login", "", map[string]string{
		"email": "admin@quizelive.test", "password": "Password123",
	}, &adminLogin)
	if status != http.StatusOK {
		t.Fatalf("admin login status %d", status)
	}

	status = doJSON(t, adminClient, http.MethodPost, httpServer.URL+"/api/v1/users", adminLogin.AccessToken, map[string]string{
		"email": "host@quizelive.test", "password": "Password123", "role": "host",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create host status %d", status)
	}
	var userLogin struct {
		AccessToken string `json:"access_token"`
	}
	status = doJSON(t, userClient, http.MethodPost, httpServer.URL+"/api/v1/auth/login", "", map[string]string{
		"email": "host@quizelive.test", "password": "Password123",
	}, &userLogin)
	if status != http.StatusOK {
		t.Fatalf("host login status %d", status)
	}

	type message struct {
		ID         string `json:"id"`
		Author     string `json:"author"`
		AuthorName string `json:"author_name"`
		Body       string `json:"body"`
	}
	type details struct {
		Ticket struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"ticket"`
		Messages []message `json:"messages"`
	}
	var created details
	status = doJSON(t, userClient, http.MethodPost, httpServer.URL+"/api/v1/support/tickets", userLogin.AccessToken, map[string]string{
		"subject": "Не запускается игра", "message": "После входа вижу пустой экран.",
	}, &created)
	if status != http.StatusCreated || created.Ticket.ID == "" || len(created.Messages) != 1 {
		t.Fatalf("create ticket status %d details %+v", status, created)
	}

	var ticketList struct {
		Items []struct {
			ID        string `json:"id"`
			UserEmail string `json:"user_email"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	status = doJSON(t, adminClient, http.MethodGet, httpServer.URL+"/api/v1/support/tickets", adminLogin.AccessToken, nil, &ticketList)
	if status != http.StatusOK || ticketList.Total != 1 || ticketList.Items[0].UserEmail != "host@quizelive.test" {
		t.Fatalf("admin list status %d list %+v", status, ticketList)
	}

	status = doJSON(t, adminClient, http.MethodPost, httpServer.URL+"/api/v1/support/tickets/"+created.Ticket.ID+"/messages", adminLogin.AccessToken, map[string]string{
		"message": "Проверьте, пожалуйста, браузер.",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("admin reply status %d", status)
	}

	var notifications struct {
		Items []struct {
			Type string `json:"type"`
			Link string `json:"link"`
		} `json:"items"`
		Unread int64 `json:"unread"`
	}
	status = doJSON(t, userClient, http.MethodGet, httpServer.URL+"/api/v1/notifications", userLogin.AccessToken, nil, &notifications)
	if status != http.StatusOK || notifications.Unread != 1 || notifications.Items[0].Type != "support_reply" || notifications.Items[0].Link != "/support/"+created.Ticket.ID {
		t.Fatalf("support notification status %d payload %+v", status, notifications)
	}

	if _, err := pool.Exec(ctx, "UPDATE support_messages SET telegram_message_id = $1 WHERE id = $2", int64(777), created.Messages[0].ID); err != nil {
		t.Fatal(err)
	}
	support := usecase.NewSupport(repository.NewSupportRepository(pool), nil)
	reply := entity.SupportTelegramReply{
		UpdateID: 888, ChatID: -100123, MessageID: 999, ReplyToMessageID: 777,
		AuthorName: "@agent", Body: "Исправлено, можно проверять.",
	}
	if err := support.HandleTelegramReply(ctx, reply); err != nil {
		t.Fatal(err)
	}
	if err := support.HandleTelegramReply(ctx, reply); err != nil {
		t.Fatal(err)
	}

	var afterTelegram details
	status = doJSON(t, userClient, http.MethodGet, httpServer.URL+"/api/v1/support/tickets/"+created.Ticket.ID, userLogin.AccessToken, nil, &afterTelegram)
	if status != http.StatusOK || len(afterTelegram.Messages) != 3 {
		t.Fatalf("telegram reply status %d messages %+v", status, afterTelegram.Messages)
	}
	last := afterTelegram.Messages[2]
	if last.Author != "support" || last.AuthorName != "@agent" || last.Body != reply.Body {
		t.Fatalf("unexpected telegram message %+v", last)
	}

	status = doJSON(t, userClient, http.MethodGet, httpServer.URL+"/api/v1/notifications", userLogin.AccessToken, nil, &notifications)
	if status != http.StatusOK || notifications.Unread != 2 {
		t.Fatalf("telegram notification status %d payload %+v", status, notifications)
	}

	status = doJSON(t, adminClient, http.MethodPatch, httpServer.URL+"/api/v1/support/tickets/"+created.Ticket.ID, adminLogin.AccessToken, map[string]string{
		"status": "closed",
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("close ticket status %d", status)
	}
	status = doJSON(t, userClient, http.MethodPost, httpServer.URL+"/api/v1/support/tickets/"+created.Ticket.ID+"/messages", userLogin.AccessToken, map[string]string{
		"message": "Ещё один вопрос",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("closed ticket reply status %d, want 409", status)
	}

	var adminTicket details
	status = doJSON(t, adminClient, http.MethodPost, httpServer.URL+"/api/v1/support/tickets", adminLogin.AccessToken, map[string]string{
		"subject": "Внутренний вопрос", "message": "Только для администратора",
	}, &adminTicket)
	if status != http.StatusCreated {
		t.Fatalf("admin ticket status %d", status)
	}
	status = doJSON(t, userClient, http.MethodGet, httpServer.URL+"/api/v1/support/tickets/"+adminTicket.Ticket.ID, userLogin.AccessToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("foreign ticket status %d, want 403", status)
	}
	status = doJSON(t, userClient, http.MethodGet, httpServer.URL+"/api/v1/support/tickets", userLogin.AccessToken, nil, &ticketList)
	if status != http.StatusOK || ticketList.Total != 1 {
		t.Fatalf("host list should contain only own ticket, status %d payload %+v", status, ticketList)
	}
}
