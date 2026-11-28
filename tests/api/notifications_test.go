package api_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
)

// TestNotificationsFlow: стоп-слово нашлось в игре — владелец получает уведомление,
// помечает его прочитанным, счётчик непрочитанных обновляется.
func TestNotificationsFlow(t *testing.T) {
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

	t.Cleanup(func() {
		_ = pg.Terminate(context.Background())
	})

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

	server := newAPI(t, pool)
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}

	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	var login struct {
		AccessToken string `json:"access_token"`
	}
	status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/auth/login", "", map[string]string{
		"email":    "admin@quizelive.test",
		"password": "Password123",
	}, &login)
	if status != http.StatusOK || login.AccessToken == "" {
		t.Fatalf("login status %d", status)
	}

	// Уведомлений пока нет.
	var list struct {
		Items []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Body  string `json:"body"`
			Link  string `json:"link"`
		} `json:"items"`
		Total  int64 `json:"total"`
		Unread int64 `json:"unread"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &list)
	if status != http.StatusOK || list.Total != 0 || list.Unread != 0 {
		t.Fatalf("expected empty notifications, got status %d total %d unread %d", status, list.Total, list.Unread)
	}

	// Игра со словом, которое потом попадёт в словарь.
	var quiz struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title":       "Про барнаул и окрестности",
		"description": "Спокойная игра",
	}, &quiz)
	if status != http.StatusCreated || quiz.ID == "" {
		t.Fatalf("create quiz status %d", status)
	}

	// Новое слово триггерит полный скан → флаг → уведомление владельцу.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "барнаул",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create stop word status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &list)
	if status != http.StatusOK || list.Total != 1 || list.Unread != 1 {
		t.Fatalf("expected 1 unread notification, got status %d total %d unread %d", status, list.Total, list.Unread)
	}

	notification := list.Items[0]
	if !strings.Contains(notification.Title, "Про барнаул") {
		t.Fatalf("unexpected notification title %q", notification.Title)
	}
	if !strings.Contains(notification.Body, "барнаул") || !strings.Contains(notification.Body, "название игры") {
		t.Fatalf("unexpected notification body %q", notification.Body)
	}
	if notification.Link != "/quizzes/"+quiz.ID {
		t.Fatalf("unexpected notification link %q", notification.Link)
	}

	// Повторный скан не дублирует уведомление (флаг уже есть).
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/scan", login.AccessToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("manual scan status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &list)
	if status != http.StatusOK || list.Total != 1 {
		t.Fatalf("expected still 1 notification, got status %d total %d", status, list.Total)
	}

	// Помечаем прочитанным одно уведомление.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/notifications/"+notification.ID+"/read", login.AccessToken, nil, nil)
	if status != http.StatusNoContent {
		t.Fatalf("mark read status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &list)
	if status != http.StatusOK || list.Unread != 0 {
		t.Fatalf("expected 0 unread after mark read, got status %d unread %d", status, list.Unread)
	}

	// И «прочитать все» на пустом списке непрочитанных — тоже ок.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/notifications/read-all", login.AccessToken, nil, nil)
	if status != http.StatusNoContent {
		t.Fatalf("mark all read status %d", status)
	}

	// Публикация игры с открытым флагом запрещена.
	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, map[string]string{
		"status": "published",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("publish flagged quiz status %d, want 409", status)
	}

	var quizState struct {
		Status string `json:"status"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, nil, &quizState)
	if status != http.StatusOK || quizState.Status != "draft" {
		t.Fatalf("quiz should stay draft, got status %d state %q", status, quizState.Status)
	}

	// Чиним название и публикуем одним запросом: скан перед публикацией
	// снимает старый флаг — публикация проходит.
	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, map[string]string{
		"title":  "Про города и реки",
		"status": "published",
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("publish cleaned quiz status %d", status)
	}

	// Новое стоп-слово ловит уже опубликованную игру: она снимается
	// с публикации, владелец получает второе уведомление.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "города",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create second stop word status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, nil, &quizState)
	if status != http.StatusOK || quizState.Status != "draft" {
		t.Fatalf("quiz should be unpublished, got status %d state %q", status, quizState.Status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &list)
	if status != http.StatusOK || list.Total != 2 || list.Unread != 1 {
		t.Fatalf("expected 2 notifications with 1 unread, got status %d total %d unread %d", status, list.Total, list.Unread)
	}
	if !strings.Contains(list.Items[0].Title, "снята с публикации") {
		t.Fatalf("unexpected second notification title %q", list.Items[0].Title)
	}
}
