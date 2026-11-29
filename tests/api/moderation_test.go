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

	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
)

// TestModerationFlow прогоняет полный цикл: словарь → скан → флаги → разбор → удаление слова.
func TestModerationFlow(t *testing.T) {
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

	// Игра со стоп-словом в названии и в варианте ответа.
	var quiz struct {
		ID string `json:"id"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes", login.AccessToken, map[string]string{
		"title":       "Викторина без запретов",
		"description": "Спокойная игра про города",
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

	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID+"/questions", login.AccessToken, map[string]any{
		"type":           "single",
		"text":           "Что лишнее?",
		"time_limit_sec": 20,
		"points":         100,
		"round_id":       round.ID,
		"options": []map[string]any{
			{"text": "Берлин", "is_correct": false},
			{"text": "Коксовый газ", "is_correct": true},
		},
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create question status %d", status)
	}

	// Слово, которого нет в сиде миграций 00009/00010, — иначе fresh-БД с сидом
	// отвечает 409 ещё до проверки нормализации.
	var word struct {
		ID   string `json:"id"`
		Word string `json:"word"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "  ТеСтОсЛоВо ",
	}, &word)
	if status != http.StatusCreated || word.Word != "тестослово" {
		t.Fatalf("create stop word status %d word %q", status, word.Word)
	}

	// Нормализация: частичного совпадения «кокс» внутри «коксовый» быть не должно.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "кокс",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create second stop word status %d", status)
	}

	// Дубликат слова — конфликт.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "тестослово",
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("duplicate stop word status %d", status)
	}

	var flags struct {
		Items []struct {
			ID       string `json:"id"`
			StopWord string `json:"stop_word"`
			Field    string `json:"field"`
			Status   string `json:"status"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/moderation/flags", login.AccessToken, nil, &flags)
	if status != http.StatusOK {
		t.Fatalf("list flags status %d", status)
	}

	// «коксовый газ» не должен был пойматься (совпадение по целым словам),
	// а в этой игре стоп-слов нет вовсе — флагов нет.
	if flags.Total != 0 {
		t.Fatalf("expected no flags, got %d: %+v", flags.Total, flags.Items)
	}

	// Добавляем слово, которое точно есть в названии игры.
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/stop-words", login.AccessToken, map[string]string{
		"word": "запретов",
	}, nil)
	if status != http.StatusCreated {
		t.Fatalf("create third stop word status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/moderation/flags?status=open", login.AccessToken, nil, &flags)
	if status != http.StatusOK || flags.Total != 1 {
		t.Fatalf("expected 1 open flag, got status %d total %d", status, flags.Total)
	}

	flag := flags.Items[0]
	if flag.StopWord != "запретов" || flag.Field != "quiz_title" || flag.Status != "open" {
		t.Fatalf("unexpected flag %+v", flag)
	}

	// Помечаем как ложное срабатывание.
	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/moderation/flags/"+flag.ID, login.AccessToken, map[string]string{
		"status": "dismissed",
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("resolve flag status %d", status)
	}

	// Переименовываем игру: dismissed-флаг остаётся историей, новый не создаётся.
	status = doJSON(t, client, http.MethodPatch, httpServer.URL+"/api/v1/quizzes/"+quiz.ID, login.AccessToken, map[string]string{
		"title": "Викторина без запретов и ограничений",
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("rename quiz status %d", status)
	}

	status = doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/moderation/flags", login.AccessToken, nil, &flags)
	if status != http.StatusOK || flags.Total != 1 || flags.Items[0].Status != "dismissed" {
		t.Fatalf("expected dismissed flag kept, got status %d total %d", status, flags.Total)
	}

	// Ручной полный прогон.
	var scan struct {
		TextsScanned int `json:"texts_scanned"`
		FlagsNew     int `json:"flags_new"`
		FlagsOpen    int `json:"flags_open"`
	}
	status = doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/moderation/scan", login.AccessToken, nil, &scan)
	if status != http.StatusOK || scan.TextsScanned == 0 || scan.FlagsOpen != 0 {
		t.Fatalf("scan status %d result %+v", status, scan)
	}

	// Удаляем слово — флаг уходит каскадом.
	status = doJSON(t, client, http.MethodDelete, httpServer.URL+"/api/v1/moderation/stop-words/"+word.ID, login.AccessToken, nil, nil)
	if status != http.StatusNoContent {
		t.Fatalf("delete stop word status %d", status)
	}
}
