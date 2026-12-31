package adminhttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/go-chi/httprate"

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	domainauth "github.com/polarizer700/quizelive-backend/internal/domain/auth"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

const refreshCookie = "quizelive_refresh"

type Server struct {
	auth          *usecase.Auth
	users         *usecase.Users
	quizzes       *usecase.Quizzes
	billing       *usecase.Billing
	questions     *usecase.Questions
	rounds        *usecase.Rounds
	moderation    *usecase.Moderation
	notifications *usecase.Notifications
	support       *usecase.Support
	analytics     *usecase.Analytics
	tokens        domainauth.TokenIssuer
	cookieSecure  bool
	corsOrigins   []string
	mediaDir      string
	serveMedia    bool
	publicAppURL  string
}

func NewServer(
	auth *usecase.Auth,
	users *usecase.Users,
	quizzes *usecase.Quizzes,
	billing *usecase.Billing,
	questions *usecase.Questions,
	rounds *usecase.Rounds,
	moderation *usecase.Moderation,
	notifications *usecase.Notifications,
	support *usecase.Support,
	analytics *usecase.Analytics,
	tokens domainauth.TokenIssuer,
	cookieSecure bool,
	corsOrigins []string,
	mediaDir string,
	serveMedia bool,
	publicAppURL string,
) *Server {
	return &Server{
		auth:          auth,
		users:         users,
		quizzes:       quizzes,
		billing:       billing,
		questions:     questions,
		rounds:        rounds,
		moderation:    moderation,
		notifications: notifications,
		support:       support,
		analytics:     analytics,
		tokens:        tokens,
		cookieSecure:  cookieSecure,
		corsOrigins:   corsOrigins,
		mediaDir:      mediaDir,
		serveMedia:    serveMedia,
		publicAppURL:  publicAppURL,
	}
}

func (s *Server) Handler() http.Handler {
	router := chi.NewRouter()
	router.Use(cors.Handler(cors.Options{
		AllowedOrigins:   s.corsOrigins,
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	router.Use(middleware.RequestID)
	// Приложение слушает loopback за Caddy на той же машине: доверяем
	// X-Forwarded-For только когда пир — loopback, иначе берём сам RemoteAddr.
	router.Use(middleware.ClientIPFromXFF("127.0.0.1/32", "::1/128"))
	router.Use(recoverRequests)
	router.Use(limitBody)
	router.Use(rateLimitAuth)
	router.Use(s.bindHTTP)
	router.Use(s.authenticate)
	router.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	api := openapi.NewStrictHandlerWithOptions(s, nil, openapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			writeUseCaseError(w, r, errInvalidBody())
		},
		ResponseErrorHandlerFunc: writeUseCaseError,
	})
	openapi.HandlerFromMux(api, router)
	router.Post("/api/v1/billing/robokassa/result", s.robokassaResult)
	router.Get("/api/v1/billing/robokassa/result", s.robokassaResult)
	router.Post("/api/v1/billing/robokassa/success", s.robokassaSuccess)
	router.Get("/api/v1/billing/robokassa/success", s.robokassaSuccess)
	router.Post("/api/v1/billing/robokassa/fail", s.robokassaFail)
	router.Get("/api/v1/billing/robokassa/fail", s.robokassaFail)
	router.Post("/api/v1/quizzes/{quizId}/questions/{questionId}/image", s.uploadQuestionImage)
	router.Delete("/api/v1/quizzes/{quizId}/questions/{questionId}/image", s.deleteQuestionImage)
	router.Post("/api/v1/quizzes/{quizId}/questions/{questionId}/audio", s.uploadQuestionAudio)
	router.Delete("/api/v1/quizzes/{quizId}/questions/{questionId}/audio", s.deleteQuestionAudio)
	router.Post("/api/v1/quizzes/{quizId}/questions/{questionId}/video", s.uploadQuestionVideo)
	router.Delete("/api/v1/quizzes/{quizId}/questions/{questionId}/video", s.deleteQuestionVideo)
	if s.serveMedia && s.mediaDir != "" {
		router.Handle("/media/*", http.StripPrefix("/media/", http.FileServer(http.Dir(s.mediaDir))))
	}

	return router
}

func recoverRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				writeUseCaseError(w, r, fmt.Errorf("panic: %v", recovered))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublic(r) {
			next.ServeHTTP(w, r)
			return
		}

		header := r.Header.Get("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			writeUseCaseError(w, r, errUnauthorized())
			return
		}

		id, err := s.tokens.ParseAccess(token)
		if err != nil {
			writeUseCaseError(w, r, err)
			return
		}

		next.ServeHTTP(w, r.WithContext(identity.With(r.Context(), id)))
	})
}

func isPublic(r *http.Request) bool {
	if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
		return true
	}

	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/media/") {
		return true
	}
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/games/public" {
		return true
	}
	if r.Method == http.MethodPost || r.Method == http.MethodGet {
		switch r.URL.Path {
		case "/api/v1/billing/robokassa/result", "/api/v1/billing/robokassa/success", "/api/v1/billing/robokassa/fail":
			return true
		}
	}

	if r.Method != http.MethodPost {
		return false
	}

	switch r.URL.Path {
	case "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/logout", "/api/v1/auth/register", "/api/v1/auth/verify-email", "/api/v1/auth/forgot-password", "/api/v1/auth/reset-password", "/api/v1/analytics/events":
		return true
	default:
		return false
	}
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(1 << 20)
		if strings.HasSuffix(r.URL.Path, "/image") && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
			limit = 6 << 20
		}
		if strings.HasSuffix(r.URL.Path, "/audio") && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
			limit = 21 << 20
		}
		if strings.HasSuffix(r.URL.Path, "/video") && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
			limit = 101 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		next.ServeHTTP(w, r)
	})
}

func rateLimitAuth(next http.Handler) http.Handler {
	limited := httprate.LimitBy(10, time.Minute, clientIPKey)(next)
	limitedAnalytics := httprate.LimitBy(120, time.Minute, clientIPKey)(next)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/analytics/events" {
			limitedAnalytics.ServeHTTP(w, r)
			return
		}

		switch r.URL.Path {
		case "/api/v1/auth/login", "/api/v1/auth/refresh", "/api/v1/auth/register", "/api/v1/auth/verify-email", "/api/v1/auth/forgot-password", "/api/v1/auth/reset-password":
			limited.ServeHTTP(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// clientIPKey ключует rate limiter по IP клиента, который разрешил
// middleware.ClientIPFromXFF (с доверием только к loopback-пиру),
// с фолбэком на адрес TCP-пира.
func clientIPKey(r *http.Request) (string, error) {
	if ip := middleware.GetClientIP(r.Context()); ip != "" {
		return ip, nil
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr, nil
	}
	return host, nil
}

type httpBag struct {
	w http.ResponseWriter
	r *http.Request
}

type httpBagKey struct{}

func (s *Server) bindHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), httpBagKey{}, &httpBag{w: w, r: r})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) setRefreshCookie(ctx context.Context, raw string, expires time.Time) {
	bag, ok := ctx.Value(httpBagKey{}).(*httpBag)
	if !ok {
		return
	}

	http.SetCookie(bag.w, &http.Cookie{ // #nosec G124 -- Secure задаётся конфигом (true в проде за HTTPS), HttpOnly и SameSite=Strict выставлены явно
		Name:     refreshCookie,
		Value:    raw,
		Path:     "/api/v1/auth",
		Expires:  expires,
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *Server) clearRefreshCookie(ctx context.Context) {
	bag, ok := ctx.Value(httpBagKey{}).(*httpBag)
	if !ok {
		return
	}

	http.SetCookie(bag.w, &http.Cookie{ // #nosec G124 -- Secure задаётся конфигом (true в проде за HTTPS), HttpOnly и SameSite=Strict выставлены явно
		Name:     refreshCookie,
		Value:    "",
		Path:     "/api/v1/auth",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.cookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func refreshFrom(ctx context.Context) string {
	bag, ok := ctx.Value(httpBagKey{}).(*httpBag)
	if !ok {
		return ""
	}

	cookie, err := bag.r.Cookie(refreshCookie)
	if err != nil {
		return ""
	}

	return cookie.Value
}
