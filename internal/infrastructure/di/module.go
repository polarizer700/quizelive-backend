package di

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"

	gameapp "github.com/polarizer700/quizelive-backend/internal/app/game"
	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain/auth"
	"github.com/polarizer700/quizelive-backend/internal/domain/media"
	domainrepo "github.com/polarizer700/quizelive-backend/internal/domain/repository"
	infraauth "github.com/polarizer700/quizelive-backend/internal/infrastructure/auth"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/logging"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/mail"
	inframedia "github.com/polarizer700/quizelive-backend/internal/infrastructure/media"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/payment"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository"
	adminhttp "github.com/polarizer700/quizelive-backend/internal/transport/http"
	wsgame "github.com/polarizer700/quizelive-backend/internal/transport/ws"
)

func Module() fx.Option {
	return fx.Options(
		fx.Provide(config.Load),
		fx.Invoke(configureAdminLogging),
		fx.Provide(newPool),
		fx.Provide(infraauth.NewHasher),
		fx.Provide(infraauth.NewTokenManager),
		fx.Provide(repository.NewUserRepository),
		fx.Provide(repository.NewAnalyticsRepository),
		fx.Provide(repository.NewRefreshTokenRepository),
		fx.Provide(repository.NewQuizRepository),
		fx.Provide(repository.NewBillingRepository),
		fx.Provide(repository.NewQuestionRepository),
		fx.Provide(repository.NewRoundRepository),
		fx.Provide(repository.NewEmailVerificationRepository),
		fx.Provide(repository.NewPasswordResetRepository),
		fx.Provide(repository.NewStopWordRepository),
		fx.Provide(repository.NewModerationRepository),
		fx.Provide(repository.NewNotificationRepository),
		fx.Provide(repository.NewSupportRepository),
		fx.Provide(asUserRepository),
		fx.Provide(asAnalyticsRepository),
		fx.Provide(asRefreshTokenRepository),
		fx.Provide(asEmailVerificationRepository),
		fx.Provide(asPasswordResetRepository),
		fx.Provide(asQuizRepository),
		fx.Provide(asBillingRepository),
		fx.Provide(asQuestionRepository),
		fx.Provide(asRoundRepository),
		fx.Provide(asStopWordRepository),
		fx.Provide(asModerationRepository),
		fx.Provide(asNotificationRepository),
		fx.Provide(asSupportRepository),
		fx.Provide(asQuizScanner),
		fx.Provide(asPasswordHasher),
		fx.Provide(asTokenIssuer),
		fx.Provide(newMailer),
		fx.Provide(newMediaStore),
		fx.Provide(newSupportTelegram),
		fx.Provide(asSupportTelegramSender),
		fx.Provide(payment.NewRobokassa),
		fx.Provide(asPaymentProvider),
		fx.Provide(newAuth),
		fx.Provide(usecase.NewAnalytics),
		fx.Provide(usecase.NewUsers),
		fx.Provide(usecase.NewModeration),
		fx.Provide(usecase.NewNotifications),
		fx.Provide(usecase.NewSupport),
		fx.Provide(usecase.NewQuizzes),
		fx.Provide(usecase.NewBilling),
		fx.Provide(usecase.NewQuestions),
		fx.Provide(usecase.NewRounds),
		fx.Provide(newHTTPServer),
		fx.Invoke(StartSupportTelegramPoller),
		fx.Invoke(StartModerationCron),
	)
}

func GameModule() fx.Option {
	return fx.Options(
		fx.Provide(config.Load),
		fx.Invoke(configureGameLogging),
		fx.Provide(newPool),
		fx.Provide(infraauth.NewTokenManager),
		fx.Provide(repository.NewQuizRepository),
		fx.Provide(repository.NewQuestionRepository),
		fx.Provide(repository.NewSessionRepository),
		fx.Provide(asQuizRepository),
		fx.Provide(asQuestionRepository),
		fx.Provide(asSessionRepository),
		fx.Provide(asHostParser),
		fx.Provide(gameapp.NewLoader),
		fx.Provide(gameapp.NewHub),
		fx.Provide(wsgame.NewServer),
		fx.Invoke(StartGame),
	)
}

func configureAdminLogging(cfg *config.Config) {
	logging.Configure(logging.TelegramConfig{
		Token:   cfg.TelegramToken,
		ChatID:  cfg.TelegramChatID,
		Service: "admin-api",
	})
}

func configureGameLogging(cfg *config.Config) {
	logging.Configure(logging.TelegramConfig{
		Token:   cfg.TelegramToken,
		ChatID:  cfg.TelegramChatID,
		Service: "game-server",
	})
}

func newAuth(
	users domainrepo.UserRepository,
	tokens domainrepo.RefreshTokenRepository,
	verifications domainrepo.EmailVerificationRepository,
	resets domainrepo.PasswordResetRepository,
	analytics domainrepo.AnalyticsRepository,
	hasher auth.PasswordHasher,
	issuer auth.TokenIssuer,
	mailer auth.Mailer,
	cfg *config.Config,
) *usecase.Auth {
	return usecase.NewAuth(users, tokens, verifications, resets, analytics, hasher, issuer, mailer, cfg.RefreshTTL, cfg.VerifyTTL, cfg.PublicAppURL)
}

func newMailer(cfg *config.Config) auth.Mailer {
	if cfg.SMTPHost == "" {
		return mail.NewLogSender()
	}

	return mail.NewSMTPSender(cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword, cfg.MailFrom)
}

func newMediaStore(cfg *config.Config) (media.Store, error) {
	return inframedia.NewDiskStore(cfg.MediaDir, cfg.MediaPublicURL)
}

func asUserRepository(repo *repository.UserRepository) domainrepo.UserRepository { return repo }

func asAnalyticsRepository(repo *repository.AnalyticsRepository) domainrepo.AnalyticsRepository {
	return repo
}

func asRefreshTokenRepository(repo *repository.RefreshTokenRepository) domainrepo.RefreshTokenRepository {
	return repo
}

func asEmailVerificationRepository(repo *repository.EmailVerificationRepository) domainrepo.EmailVerificationRepository {
	return repo
}

func asPasswordResetRepository(repo *repository.PasswordResetRepository) domainrepo.PasswordResetRepository {
	return repo
}

func asQuizRepository(repo *repository.QuizRepository) domainrepo.QuizRepository { return repo }

func asBillingRepository(repo *repository.BillingRepository) domainrepo.BillingRepository {
	return repo
}

func asPaymentProvider(provider *payment.Robokassa) usecase.PaymentProvider { return provider }

func asQuestionRepository(repo *repository.QuestionRepository) domainrepo.QuestionRepository {
	return repo
}

func asRoundRepository(repo *repository.RoundRepository) domainrepo.RoundRepository { return repo }

func asStopWordRepository(repo *repository.StopWordRepository) domainrepo.StopWordRepository {
	return repo
}

func asModerationRepository(repo *repository.ModerationRepository) domainrepo.ModerationRepository {
	return repo
}

func asNotificationRepository(repo *repository.NotificationRepository) domainrepo.NotificationRepository {
	return repo
}

func asSupportRepository(repo *repository.SupportRepository) domainrepo.SupportRepository {
	return repo
}

func asQuizScanner(moderation *usecase.Moderation) usecase.QuizScanner { return moderation }

func asSessionRepository(repo *repository.SessionRepository) domainrepo.GameSessionRepository {
	return repo
}

func asHostParser(manager *infraauth.TokenManager) auth.HostTokenParser { return manager }

func asPasswordHasher(hasher *infraauth.Hasher) auth.PasswordHasher { return hasher }

func asTokenIssuer(issuer *infraauth.TokenManager) auth.TokenIssuer { return issuer }

func newHTTPServer(
	cfg *config.Config,
	authn *usecase.Auth,
	users *usecase.Users,
	quizzes *usecase.Quizzes,
	billing *usecase.Billing,
	questions *usecase.Questions,
	rounds *usecase.Rounds,
	moderation *usecase.Moderation,
	notifications *usecase.Notifications,
	support *usecase.Support,
	analytics *usecase.Analytics,
	tokens auth.TokenIssuer,
) *http.Server {
	handler := adminhttp.NewServer(
		authn,
		users,
		quizzes,
		billing,
		questions,
		rounds,
		moderation,
		notifications,
		support,
		analytics,
		tokens,
		cfg.CookieSecure,
		cfg.CORSOrigins(),
		cfg.MediaDir,
		cfg.AppEnv == "local",
		cfg.PublicAppURL,
	).Handler()

	return &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

func newPool(lc fx.Lifecycle, cfg *config.Config) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			return pool.Ping(ctx)
		},
		OnStop: func(context.Context) error {
			pool.Close()
			return nil
		},
	})

	return pool, nil
}

func StartGame(lc fx.Lifecycle, server *wsgame.Server, cfg *config.Config) {
	httpServer := &http.Server{
		Addr:              cfg.GameHTTPAddr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				slog.Info("game-server listening", "category", "lifecycle", "addr", httpServer.Addr)
				if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					slog.Error("game-server stopped", "category", "lifecycle", "error", err)
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			return httpServer.Shutdown(ctx)
		},
	})
}

func StartHTTP(lc fx.Lifecycle, server *http.Server) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				slog.Info("admin-api listening", "category", "lifecycle", "addr", server.Addr)
				if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					slog.Error("admin-api stopped", "category", "lifecycle", "error", err)
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			return server.Shutdown(ctx)
		},
	})
}

var _ auth.TokenIssuer = (*infraauth.TokenManager)(nil)
var _ auth.HostTokenParser = (*infraauth.TokenManager)(nil)
var _ auth.PasswordHasher = (*infraauth.Hasher)(nil)
var _ auth.Mailer = (*mail.LogSender)(nil)
var _ auth.Mailer = (*mail.SMTPSender)(nil)
