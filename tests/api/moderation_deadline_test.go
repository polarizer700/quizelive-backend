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

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
)

// TestModerationDeadlineEscalation проверяет окно в 24 часа: флаг даёт дедлайн,
// просроченный вопрос скрывается эскалацией, а возврат снимает скрытие и
// продлевает дедлайн.
func TestModerationDeadlineEscalation(t *testing.T) {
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

	var quiz struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title": "Викторина про запрещённые темы",
	}, &quiz)
	if status != http.StatusCreated || quiz.ID == "" {
		t.Fatalf("create quiz status %d", status)
	}

	var round struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/rounds", login.AccessToken, map[string]string{
		"title":    "Раунд 1",
		"mechanic": "standard",
	}, &round)
	if status != http.StatusCreated || round.ID == "" {
		t.Fatalf("create round status %d", status)
	}

	var question struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, map[string]any{
		"type":           "single",
		"text":           "Что такое кокаин?",
		"time_limit_sec": 20,
		"points":         100,
		"round_id":       round.ID,
		"options": []map[string]any{
			{"text": "Алкалоид", "is_correct": true},
			{"text": "Металл", "is_correct": false},
		},
	}, &question)
	if status != http.StatusCreated || question.ID == "" {
		t.Fatalf("create question status %d", status)
	}

	// Создание вопроса запускает точечный скан — флаг появляется сразу,
	// с дедлайном примерно через 24 часа.
	var flags []struct {
		ID          string  `json:"id"`
		StopWord    string  `json:"stop_word"`
		Field       string  `json:"field"`
		QuestionID  *string `json:"question_id"`
		FixDeadline string  `json:"fix_deadline"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/moderation-flags", login.AccessToken, nil, &flags)
	if status != http.StatusOK || len(flags) != 1 {
		t.Fatalf("expected 1 flag, got status %d flags %+v", status, flags)
	}

	flag := flags[0]
	if flag.StopWord != "кокаин" || flag.Field != "question_text" || flag.QuestionID == nil || *flag.QuestionID != question.ID {
		t.Fatalf("unexpected flag %+v", flag)
	}

	deadline, err := time.Parse(time.RFC3339, flag.FixDeadline)
	if err != nil {
		t.Fatalf("parse fix_deadline: %v", err)
	}
	if until := time.Until(deadline); until < 23*time.Hour || until > 25*time.Hour {
		t.Fatalf("fix_deadline should be ~24h ahead, got %v", until)
	}

	// Дедлайн истёк — эскалация скрывает вопрос.
	if _, err = pool.Exec(ctx, "UPDATE moderation_flags SET fix_deadline = now() - interval '1 minute'"); err != nil {
		t.Fatal(err)
	}

	moderation := usecase.NewModeration(
		repository.NewStopWordRepository(pool),
		repository.NewModerationRepository(pool),
		repository.NewNotificationRepository(pool),
		repository.NewQuizRepository(pool),
	)

	hidden, err := moderation.Escalate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if hidden != 1 {
		t.Fatalf("expected 1 hidden question, got %d", hidden)
	}

	var questions []struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, nil, &questions)
	if status != http.StatusOK || len(questions) != 0 {
		t.Fatalf("hidden question must disappear, got status %d questions %+v", status, questions)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions/"+question.ID, login.AccessToken, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("hidden question get status %d, want 404", status)
	}

	// Уведомление владельцу о скрытии.
	var notifications struct {
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/notifications", login.AccessToken, nil, &notifications)
	if status != http.StatusOK {
		t.Fatalf("list notifications status %d", status)
	}

	found := false
	for _, item := range notifications.Items {
		if strings.Contains(item.Title, "скрыла вопросы") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no escalation notification: %+v", notifications.Items)
	}

	// Возврат вопроса через модерацию: снимает скрытие, продлевает дедлайн.
	var restored struct {
		QuestionID string `json:"question_id"`
		QuizID     string `json:"quiz_id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/questions/"+question.ID+"/restore", login.AccessToken, nil, &restored)
	if status != http.StatusOK || restored.QuestionID != question.ID || restored.QuizID != quiz.ID {
		t.Fatalf("restore status %d result %+v", status, restored)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, nil, &questions)
	if status != http.StatusOK || len(questions) != 1 || questions[0].ID != question.ID {
		t.Fatalf("restored question must be back, got status %d questions %+v", status, questions)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/moderation-flags", login.AccessToken, nil, &flags)
	if status != http.StatusOK || len(flags) != 1 {
		t.Fatalf("expected flag back after restore, got status %d flags %+v", status, flags)
	}

	deadline, err = time.Parse(time.RFC3339, flags[0].FixDeadline)
	if err != nil {
		t.Fatalf("parse fix_deadline after restore: %v", err)
	}
	if until := time.Until(deadline); until < 23*time.Hour {
		t.Fatalf("restore must reset deadline to ~24h ahead, got %v", until)
	}

	// Повторная эскалация: дедлайн продлён — вопрос остаётся видимым.
	hidden, err = moderation.Escalate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if hidden != 0 {
		t.Fatalf("restored question must survive escalation, hid %d", hidden)
	}
}
