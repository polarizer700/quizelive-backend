package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain/media"
	infraauth "github.com/polarizer700/quizelive-backend/internal/infrastructure/auth"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/mail"
	inframedia "github.com/polarizer700/quizelive-backend/internal/infrastructure/media"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/payment"
	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
	adminhttp "github.com/polarizer700/quizelive-backend/internal/transport/http"
)

func TestPublishedQuizHostToken(t *testing.T) {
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

		t.Cleanup(func() {
			_ = pg.Terminate(context.Background())
		})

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
		t.Fatalf("login status %d token %q", status, login.AccessToken)
	}

	var jeopardyQuiz struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title":     "Своя игра",
		"game_type": "jeopardy",
	}, &jeopardyQuiz)
	if status != http.StatusCreated || jeopardyQuiz.ID == "" {
		t.Fatalf("create jeopardy quiz status %d id %q", status, jeopardyQuiz.ID)
	}

	var category struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+jeopardyQuiz.ID+"/rounds", login.AccessToken, map[string]string{
		"title":    "История",
		"mechanic": "board_column",
	}, &category)
	if status != http.StatusCreated || category.ID == "" {
		t.Fatalf("create category without config status %d id %q", status, category.ID)
	}

	var quiz struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title": "Город",
	}, &quiz)
	if status != http.StatusCreated || quiz.ID == "" {
		t.Fatalf("create quiz status %d id %q", status, quiz.ID)
	}

	var round struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/rounds", login.AccessToken, map[string]string{
		"title":    "Раунд 1",
		"mechanic": "standard",
	}, &round)
	if status != http.StatusCreated || round.ID == "" {
		t.Fatalf("create round status %d id %q", status, round.ID)
	}

	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, map[string]any{
		"type":           "single",
		"text":           "Столица",
		"time_limit_sec": 20,
		"points":         1000,
		"round_id":       round.ID,
		"options": []map[string]any{
			{"text": "Берлин", "is_correct": true},
			{"text": "Рим", "is_correct": true},
		},
	}, nil)
	if status != http.StatusBadRequest {
		t.Fatalf("invalid question status %d", status)
	}

	var question struct {
		ID              string `json:"id"`
		VideoPauseAtSec int    `json:"video_pause_at_sec"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, map[string]any{
		"type":               "single",
		"text":               "Столица",
		"time_limit_sec":     20,
		"points":             1000,
		"round_id":           round.ID,
		"video_pause_at_sec": 12,
		"options": []map[string]any{
			{"text": "Берлин", "is_correct": false},
			{"text": "Париж", "is_correct": true},
		},
	}, &question)
	if status != http.StatusCreated || question.VideoPauseAtSec != 12 {
		t.Fatalf("question status %d video pause %d", status, question.VideoPauseAtSec)
	}

	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions/"+question.ID, login.AccessToken, map[string]any{
		"type":               "single",
		"text":               "Столица",
		"time_limit_sec":     20,
		"points":             1000,
		"round_id":           round.ID,
		"video_pause_at_sec": 18,
		"options": []map[string]any{
			{"text": "Берлин", "is_correct": false},
			{"text": "Париж", "is_correct": true},
		},
	}, &question)
	if status != http.StatusOK || question.VideoPauseAtSec != 18 {
		t.Fatalf("question update status %d video pause %d", status, question.VideoPauseAtSec)
	}

	var uploaded struct {
		VideoURL        string `json:"video_url"`
		VideoPauseAtSec int    `json:"video_pause_at_sec"`
	}
	status = doFile(t, client, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions/"+question.ID+"/video", login.AccessToken, "question.mp4", []byte("test video"), &uploaded)
	if status != http.StatusOK || uploaded.VideoURL == "" || uploaded.VideoPauseAtSec != 18 {
		t.Fatalf("video upload status %d url %q pause %d", status, uploaded.VideoURL, uploaded.VideoPauseAtSec)
	}

	published := "published"
	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, map[string]string{
		"status": published,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("publish status %d", status)
	}

	var hostToken struct {
		Token string `json:"token"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/host-token", login.AccessToken, nil, &hostToken)
	if status != http.StatusOK || hostToken.Token == "" {
		t.Fatalf("host token status %d", status)
	}

	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/auth/refresh", "", nil, &login)
	if status != http.StatusOK || login.AccessToken == "" {
		t.Fatalf("refresh status %d", status)
	}
}

func newAPI(t *testing.T, pool *pgxpool.Pool, options ...func(*config.Config)) http.Handler {
	t.Helper()

	cfg := &config.Config{
		JWTSeed:    "Jeb0jFvxV6LN0pEN6anTCBMb1Qb9O0XwuUOgnIrDub8=",
		AccessTTL:  15 * time.Minute,
		RefreshTTL: time.Hour,
		HostTTL:    2 * time.Minute,
	}
	for _, option := range options {
		option(cfg)
	}

	hasher, err := infraauth.NewHasher()
	if err != nil {
		t.Fatal(err)
	}

	tokens, err := infraauth.NewTokenManager(cfg)
	if err != nil {
		t.Fatal(err)
	}

	users := usecase.NewUsers(repository.NewUserRepository(pool), hasher)
	if _, err = users.CreateAdmin(context.Background(), "admin@quizelive.test", "Password123"); err != nil {
		t.Fatal(err)
	}

	moderation := usecase.NewModeration(
		repository.NewStopWordRepository(pool),
		repository.NewModerationRepository(pool),
		repository.NewNotificationRepository(pool),
		repository.NewQuizRepository(pool),
	)
	analytics := repository.NewAnalyticsRepository(pool)
	billingRepository := repository.NewBillingRepository(pool)
	quizRepository := repository.NewQuizRepository(pool)

	return adminhttp.NewServer(
		usecase.NewAuth(
			repository.NewUserRepository(pool),
			repository.NewRefreshTokenRepository(pool),
			repository.NewEmailVerificationRepository(pool),
			repository.NewPasswordResetRepository(pool),
			analytics,
			hasher,
			tokens,
			mail.NewLogSender(),
			cfg.RefreshTTL,
			24*time.Hour,
			"http://localhost:5173",
		),
		users,
		usecase.NewQuizzes(quizRepository, billingRepository, tokens, moderation, analytics),
		usecase.NewBilling(quizRepository, billingRepository, payment.NewRobokassa(cfg)),
		usecase.NewQuestions(
			repository.NewQuizRepository(pool),
			repository.NewQuestionRepository(pool),
			repository.NewRoundRepository(pool),
			mustDiskStore(t),
			moderation,
			analytics,
		),
		usecase.NewRounds(
			repository.NewQuizRepository(pool),
			repository.NewRoundRepository(pool),
			repository.NewQuestionRepository(pool),
			mustDiskStore(t),
			moderation,
		),
		moderation,
		usecase.NewNotifications(repository.NewNotificationRepository(pool)),
		usecase.NewSupport(repository.NewSupportRepository(pool), nil),
		usecase.NewAnalytics(analytics),
		tokens,
		false,
		[]string{"http://localhost"},
		t.TempDir(),
		true,
		"http://localhost:5173",
	).Handler()
}

func mustDiskStore(t *testing.T) media.Store {
	t.Helper()
	store, err := inframedia.NewDiskStore(t.TempDir(), "http://127.0.0.1:8086/media")
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func doFile(t *testing.T, client *http.Client, url, access, filename string, content []byte, dest any) int {
	t.Helper()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}

	// #nosec G704 -- тестовый хелпер: url всегда адрес локального httptest-сервера
	req, err := http.NewRequest(http.MethodPost, url, &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+access)

	// #nosec G704 -- запрос идёт только на локальный httptest-сервер
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	payload, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if dest != nil && res.StatusCode < 300 && len(payload) > 0 {
		if err = json.Unmarshal(payload, dest); err != nil {
			t.Fatalf("decode %s: %v body %s", url, err, payload)
		}
	}
	if res.StatusCode >= 400 {
		t.Logf("POST %s -> %d %s", url, res.StatusCode, payload)
	}

	return res.StatusCode
}

func doJSON(t *testing.T, client *http.Client, method, url, access string, body any, dest any) int {
	t.Helper()

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}

		reader = bytes.NewReader(raw)
	}

	// #nosec G704 -- тестовый хелпер: url всегда адрес локального httptest-сервера
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}

	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}

	// #nosec G704 -- тестовый хелпер: запрос идёт только на локальный httptest-сервер
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()

	payload, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	if dest != nil && res.StatusCode < 300 && len(payload) > 0 {
		if err = json.Unmarshal(payload, dest); err != nil {
			t.Fatalf("decode %s: %v body %s", url, err, payload)
		}
	}

	if res.StatusCode >= 400 {
		t.Logf("%s %s -> %d %s", method, url, res.StatusCode, payload)
	}

	return res.StatusCode
}
