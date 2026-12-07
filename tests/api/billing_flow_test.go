package api_test

import (
	"context"
	"crypto/md5" // #nosec G501 -- подпись тестового уведомления Robokassa.
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	infraauth "github.com/polarizer700/quizelive-backend/internal/infrastructure/auth"
	pgdb "github.com/polarizer700/quizelive-backend/internal/infrastructure/postgres"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
)

func TestGamePurchaseWithoutBrowserReturn(t *testing.T) {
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

	server := newAPI(t, pool, func(cfg *config.Config) {
		cfg.KassaMerchantLogin = "shop"
		cfg.KassaPassword1 = "test-pass-1"
		cfg.KassaPassword2 = "test-pass-2"
		cfg.KassaTestMode = true
		cfg.KassaHashAlgorithm = "md5"
	})
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)

	users := repository.NewUserRepository(pool)
	admin, err := users.GetByEmail(ctx, "admin@quizelive.test")
	if err != nil {
		t.Fatal(err)
	}
	quiz, err := repository.NewQuizRepository(pool).Create(ctx, entity.Quiz{
		Title:        "Платная игра",
		OwnerID:      admin.ID,
		Status:       entity.QuizStatusPublished,
		GameType:     entity.GameTypeQuiz,
		PriceKopecks: 49900,
	})
	if err != nil {
		t.Fatal(err)
	}

	hasher, err := infraauth.NewHasher()
	if err != nil {
		t.Fatal(err)
	}
	passwordHash, err := hasher.Hash("Password123")
	if err != nil {
		t.Fatal(err)
	}
	verifiedAt := time.Now()
	if _, err = users.Create(ctx, "host@quizelive.test", passwordHash, entity.RoleHost, &verifiedAt); err != nil {
		t.Fatal(err)
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	var login struct {
		AccessToken string `json:"access_token"`
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/auth/login", "", map[string]string{
		"email": "host@quizelive.test", "password": "Password123",
	}, &login); status != http.StatusOK {
		t.Fatalf("host login status %d", status)
	}

	var catalog struct {
		Items []struct {
			PriceKopecks int64 `json:"price_kopecks"`
		} `json:"items"`
	}
	if status := doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/games/public", "", nil, &catalog); status != http.StatusOK {
		t.Fatalf("public catalog status %d", status)
	}
	if len(catalog.Items) != 1 || catalog.Items[0].PriceKopecks != 49900 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID.String()+"/host-token", login.AccessToken, nil, nil); status != http.StatusForbidden {
		t.Fatalf("unpaid host token status %d", status)
	}

	var checkout struct {
		ID         string `json:"id"`
		InvoiceID  int64  `json:"invoice_id"`
		PaymentURL string `json:"payment_url"`
	}
	checkoutBody := map[string]string{"quiz_id": quiz.ID.String(), "source": "landing"}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/billing/checkout", login.AccessToken, checkoutBody, &checkout); status != http.StatusOK {
		t.Fatalf("checkout status %d", status)
	}
	firstInvoice := checkout.InvoiceID
	if checkout.ID == "" || !strings.Contains(checkout.PaymentURL, "IsTest=1") {
		t.Fatalf("unexpected checkout: %+v", checkout)
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/billing/checkout", login.AccessToken, checkoutBody, &checkout); status != http.StatusOK || checkout.InvoiceID != firstInvoice {
		t.Fatalf("repeat checkout status %d invoice %d, want %d", status, checkout.InvoiceID, firstInvoice)
	}

	invalid := url.Values{"OutSum": {"499.00"}, "InvId": {fmt.Sprint(firstInvoice)}, "SignatureValue": {"bad"}}
	if status := doForm(client, httpServer.URL+"/api/v1/billing/robokassa/result", invalid); status != http.StatusForbidden {
		t.Fatalf("invalid result signature status %d", status)
	}

	result := url.Values{
		"OutSum":         {"499.00"},
		"InvId":          {fmt.Sprint(firstInvoice)},
		"SignatureValue": {testSignature("499.00:" + fmt.Sprint(firstInvoice) + ":test-pass-2")},
	}
	if status := doForm(client, httpServer.URL+"/api/v1/billing/robokassa/result", result); status != http.StatusOK {
		t.Fatalf("result status %d", status)
	}
	if status := doForm(client, httpServer.URL+"/api/v1/billing/robokassa/result", result); status != http.StatusOK {
		t.Fatalf("duplicate result status %d", status)
	}

	var order struct {
		Status string `json:"status"`
	}
	if status := doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/billing/orders/"+checkout.ID, login.AccessToken, nil, &order); status != http.StatusOK || order.Status != "paid" {
		t.Fatalf("order status %d: %+v", status, order)
	}
	var library struct {
		Total int `json:"total"`
	}
	if status := doJSON(t, client, http.MethodGet, httpServer.URL+"/api/v1/billing/library", login.AccessToken, nil, &library); status != http.StatusOK || library.Total != 1 {
		t.Fatalf("library status %d: %+v", status, library)
	}
	var hostToken struct {
		Token string `json:"token"`
	}
	if status := doJSON(t, client, http.MethodPost, httpServer.URL+"/api/v1/quizzes/"+quiz.ID.String()+"/host-token", login.AccessToken, nil, &hostToken); status != http.StatusOK || hostToken.Token == "" {
		t.Fatalf("paid host token status %d", status)
	}
}

func doForm(client *http.Client, endpoint string, values url.Values) int {
	request, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(values.Encode()))
	if err != nil {
		return 0
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request) // #nosec G704 -- endpoint локального httptest-сервера.
	if err != nil {
		return 0
	}
	defer func() { _ = response.Body.Close() }()
	_, _ = io.Copy(io.Discard, response.Body)

	return response.StatusCode
}

func testSignature(value string) string {
	return strings.ToUpper(fmt.Sprintf("%x", md5.Sum([]byte(value)))) // #nosec G401 -- тест протокола Robokassa.
}
