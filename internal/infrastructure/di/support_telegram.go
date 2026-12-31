package di

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.uber.org/fx"

	"github.com/polarizer700/quizelive-backend/internal/app/usecase"
	"github.com/polarizer700/quizelive-backend/internal/config"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/telegram"
)

func newSupportTelegram(cfg *config.Config) (*telegram.Client, error) {
	var chatID int64
	var err error
	if raw := strings.TrimSpace(cfg.TelegramSupportChatID); raw != "" {
		chatID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("TELEGRAM_SUPPORT_CHAT_ID must be an integer: %w", err)
		}
	}

	return telegram.NewClient(cfg.TelegramSupportToken, chatID), nil
}

func asSupportTelegramSender(client *telegram.Client) usecase.SupportTelegramSender {
	return client
}

func StartSupportTelegramPoller(lc fx.Lifecycle, client *telegram.Client, support *usecase.Support) {
	if !client.Enabled() {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			wg.Add(1)
			go func() {
				defer wg.Done()
				pollSupportTelegram(ctx, client, support)
			}()
			return nil
		},
		OnStop: func(context.Context) error {
			cancel()
			wg.Wait()
			return nil
		},
	})
}

func pollSupportTelegram(ctx context.Context, client *telegram.Client, support *usecase.Support) {
	var offset int64
	for {
		if ctx.Err() != nil {
			return
		}

		updates, err := client.Updates(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Error("support telegram polling failed", "category", "support", "error", err)
			if !sleepSupportTelegram(ctx, 5*time.Second) {
				return
			}
			continue
		}

		failed := false
		for _, update := range updates {
			nextOffset := update.ID + 1
			message := update.Message
			if message == nil || !client.AcceptsChat(message.Chat.ID) || message.ReplyToMessage == nil {
				offset = nextOffset
				continue
			}

			reply := entity.SupportTelegramReply{
				UpdateID:         update.ID,
				ChatID:           message.Chat.ID,
				MessageID:        message.ID,
				ReplyToMessageID: message.ReplyToMessage.ID,
				AuthorName:       telegramAuthorName(message.From),
				Body:             message.Text,
			}
			if err := support.HandleTelegramReply(ctx, reply); err != nil {
				slog.Error("support telegram reply failed", "category", "support", "update_id", update.ID, "error", err)
				failed = true
				break
			}
			offset = nextOffset
		}
		if failed && !sleepSupportTelegram(ctx, 3*time.Second) {
			return
		}
	}
}

func telegramAuthorName(user *telegram.User) string {
	if user == nil {
		return "Поддержка"
	}
	if user.Username != "" {
		return "@" + user.Username
	}

	name := strings.TrimSpace(user.FirstName + " " + user.LastName)
	if name == "" {
		return "Поддержка"
	}

	return name
}

func sleepSupportTelegram(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
