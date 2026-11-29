package di

import (
	"context"
	"log/slog"
	"time"

	"go.uber.org/fx"

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	"github.com/polarizer700/quizelive-backend/internal/config"
)

// StartModerationCron — ежедневный полный прогон сканера стоп-слов.
// Ловит то, что точечные проверки при редактировании пропустить не могут,
// но покрывает случай «слово добавили, а старый контент никто не трогал».
func StartModerationCron(lc fx.Lifecycle, moderation *usecase.Moderation, cfg *config.Config) {
	if !cfg.ModerationScanEnabled {
		slog.Info("moderation nightly scan disabled", "category", "lifecycle")
		return
	}

	ctx, cancel := context.WithCancel(context.Background())

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go moderationCronLoop(ctx, moderation, cfg.ModerationScanHour)
			go moderationEscalateLoop(ctx, moderation)
			return nil
		},
		OnStop: func(context.Context) error {
			cancel()
			return nil
		},
	})
}

// escalationInterval — как часто проверяем просроченные дедлайны.
// Раз в час: точность до часа для окна в 24 часа достаточна.
const escalationInterval = time.Hour

// moderationEscalateLoop скрывает вопросы с просроченным дедлайном на
// исправление стоп-слов. Прогон сразу при старте — за время простоя
// сервера дедлайны могли истечь.
func moderationEscalateLoop(ctx context.Context, moderation *usecase.Moderation) {
	ticker := time.NewTicker(escalationInterval)
	defer ticker.Stop()

	for {
		escalateCtx, escalateCancel := context.WithTimeout(ctx, 5*time.Minute)
		hidden, err := moderation.Escalate(escalateCtx)
		escalateCancel()

		if err != nil {
			slog.Error("moderation escalation failed", "category", "moderation", "error", err)
		} else if hidden > 0 {
			slog.Info("moderation escalation hid questions", "category", "moderation", "questions_hidden", hidden)
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func moderationCronLoop(ctx context.Context, moderation *usecase.Moderation, hour int) {
	for {
		wait := untilNextRun(time.Now(), hour)
		slog.Info("moderation scan scheduled", "category", "moderation", "in", wait.String())

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		scanCtx, scanCancel := context.WithTimeout(ctx, 10*time.Minute)
		result, err := moderation.ScanAll(scanCtx)
		scanCancel()

		if err != nil {
			slog.Error("moderation nightly scan failed", "category", "moderation", "error", err)
			continue
		}

		slog.Info("moderation nightly scan done",
			"category", "moderation",
			"texts_scanned", result.TextsScanned,
			"flags_new", result.FlagsNew,
			"flags_open", result.FlagsOpen,
		)
	}
}

// untilNextRun — пауза до ближайшего запуска в hour:00 локального времени.
func untilNextRun(now time.Time, hour int) time.Duration {
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, now.Location())
	if !next.After(now) {
		next = next.Add(24 * time.Hour)
	}

	return next.Sub(now)
}
