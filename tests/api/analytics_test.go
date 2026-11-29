package api_test

import (
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
)

func TestAnalyticsFunnel(t *testing.T) {
	if testing.Short() {
		t.Skip("integration")
	}
	ctx := context.Background()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		if err := exec.Command("docker", "info").Run(); err != nil {
			t.Skip("docker is not available and TEST_DATABASE_URL is empty")
		}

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

		dsn, err = pg.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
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
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	eventID := uuid.New()
	anonymousID := uuid.New()
	visitID := uuid.New()
	landing := map[string]any{
		"event_id":     eventID,
		"event_name":   "landing_view",
		"anonymous_id": anonymousID,
		"visit_id":     visitID,
		"landing_page": "https://quizlive.ru/?utm_source=integration",
		"utm_source":   "integration",
		"utm_medium":   "test",
		"utm_campaign": "funnel",
	}
	for range 2 {
		if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/analytics/events", "", landing, nil); status != http.StatusNoContent {
			t.Fatalf("landing status %d", status)
		}
	}

	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/auth/register", "", map[string]any{
		"email":    "editor@quizelive.test",
		"password": "Password123",
		"visit_id": visitID,
	}, nil); status != http.StatusNoContent {
		t.Fatalf("register status %d", status)
	}

	var userID uuid.UUID
	var source string
	if err = pool.QueryRow(ctx, `SELECT user_id, utm_source FROM user_attributions WHERE visit_id = $1`, visitID).Scan(&userID, &source); err != nil {
		t.Fatal(err)
	}
	if source != "integration" {
		t.Fatalf("attribution source %q", source)
	}
	if _, err = pool.Exec(ctx, `UPDATE users SET email_verified_at = now() WHERE id = $1`, userID); err != nil {
		t.Fatal(err)
	}

	var login struct {
		AccessToken string `json:"access_token"`
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/auth/login", "", map[string]string{
		"email":    "editor@quizelive.test",
		"password": "Password123",
	}, &login); status != http.StatusOK {
		t.Fatalf("login status %d", status)
	}

	var quiz struct {
		ID uuid.UUID `json:"id"`
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title": "Аналитика",
	}, &quiz); status != http.StatusCreated {
		t.Fatalf("quiz status %d", status)
	}
	var round struct {
		ID uuid.UUID `json:"id"`
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID.String()+"/rounds", login.AccessToken, map[string]string{
		"title":    "Раунд 1",
		"mechanic": "standard",
	}, &round); status != http.StatusCreated {
		t.Fatalf("round status %d", status)
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID.String()+"/questions", login.AccessToken, map[string]any{
		"type":           "single",
		"text":           "Сколько этапов?",
		"time_limit_sec": 20,
		"points":         100,
		"round_id":       round.ID,
		"options": []map[string]any{
			{"text": "Четыре", "is_correct": true},
			{"text": "Два", "is_correct": false},
		},
	}, nil); status != http.StatusCreated {
		t.Fatalf("question status %d", status)
	}

	sessions := repository.NewSessionRepository(pool)
	sessionID, err := sessions.Create(ctx, quiz.ID, userID, "FUNNEL")
	if err != nil {
		t.Fatal(err)
	}
	startedAt := time.Now()
	for range 2 {
		if err = sessions.Start(ctx, sessionID, startedAt); err != nil {
			t.Fatal(err)
		}
		if err = sessions.PlayerJoined(ctx, sessionID, "player-1", startedAt); err != nil {
			t.Fatal(err)
		}
	}
	if err = sessions.Finish(ctx, sessionID, startedAt.Add(time.Minute), nil); err != nil {
		t.Fatal(err)
	}

	assertEventCount(t, ctx, pool, "landing_view", 1)
	assertEventCount(t, ctx, pool, "user_registered", 1)
	assertEventCount(t, ctx, pool, "quiz_created", 1)
	assertEventCount(t, ctx, pool, "quiz_ready", 1)
	assertEventCount(t, ctx, pool, "game_session_created", 1)
	assertEventCount(t, ctx, pool, "player_joined", 1)
	assertEventCount(t, ctx, pool, "game_started", 1)
	assertEventCount(t, ctx, pool, "game_finished", 1)

	var visits, registrations, quizCreators, starters, finishers, activated int
	var visitToGame float64
	if err = pool.QueryRow(ctx, `
		SELECT visits, registrations, quiz_creators, game_starters, game_finishers, activated_7d, visit_to_game
		FROM funnel_daily
		WHERE utm_source = 'integration'
	`).Scan(&visits, &registrations, &quizCreators, &starters, &finishers, &activated, &visitToGame); err != nil {
		t.Fatal(err)
	}
	if visits != 1 || registrations != 1 || quizCreators != 1 || starters != 1 || finishers != 1 || activated != 1 || visitToGame != 100 {
		t.Fatalf("unexpected funnel: visits=%d registrations=%d quizzes=%d starters=%d finishers=%d activated=%d conversion=%v",
			visits, registrations, quizCreators, starters, finishers, activated, visitToGame)
	}
}

func assertEventCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, name string, expected int) {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM analytics_events WHERE event_name = $1`, name).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != expected {
		t.Fatalf("event %s: got %d, want %d", name, count, expected)
	}
}
