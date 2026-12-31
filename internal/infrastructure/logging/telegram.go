package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

type TelegramConfig struct {
	Token   string
	ChatID  string
	Service string
}

type telegramSink struct {
	token   string
	chatID  string
	service string
	client  *http.Client

	mu       sync.Mutex
	lastSent map[string]time.Time
}

func newTelegramSink(cfg TelegramConfig) *telegramSink {
	return &telegramSink{
		token:    strings.TrimSpace(cfg.Token),
		chatID:   strings.TrimSpace(cfg.ChatID),
		service:  strings.TrimSpace(cfg.Service),
		client:   &http.Client{Timeout: 8 * time.Second},
		lastSent: map[string]time.Time{},
	}
}

func (s *telegramSink) enabled() bool {
	return s != nil && s.token != "" && s.chatID != ""
}

func (s *telegramSink) send(ctx context.Context, level slog.Level, msg string, attrs []slog.Attr) {
	if !s.enabled() {
		return
	}

	category := "general"
	var parts []string
	for _, attr := range attrs {
		if attr.Key == "category" {
			category = attr.Value.String()
			continue
		}
		parts = append(parts, fmt.Sprintf("%s=%v", attr.Key, attr.Value.Any()))
	}

	fingerprint := level.String() + "|" + category + "|" + msg
	s.mu.Lock()
	if last, ok := s.lastSent[fingerprint]; ok && time.Since(last) < 45*time.Second {
		s.mu.Unlock()
		return
	}
	s.lastSent[fingerprint] = time.Now()
	s.mu.Unlock()

	icon := "⚠️"
	if level >= slog.LevelError {
		icon = "🚨"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s %s · %s\n", icon, level.String(), s.service)
	fmt.Fprintf(&b, "category: %s\n", category)
	fmt.Fprintf(&b, "message: %s\n", msg)
	if len(parts) > 0 {
		fmt.Fprintf(&b, "details:\n%s", strings.Join(parts, "\n"))
	}

	for _, chunk := range splitTelegramMessage(b.String()) {
		s.sendChunk(ctx, chunk)
	}
}

func (s *telegramSink) sendChunk(ctx context.Context, text string) {
	payload, _ := json.Marshal(map[string]any{
		"chat_id":                  s.chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	})

	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", s.token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
}

func splitTelegramMessage(text string) []string {
	const limit = 4096
	runes := []rune(text)
	chunks := make([]string, 0, len(runes)/limit+1)
	for len(runes) > limit {
		chunks = append(chunks, string(runes[:limit]))
		runes = runes[limit:]
	}
	if len(runes) > 0 {
		chunks = append(chunks, string(runes))
	}

	return chunks
}

type telegramHandler struct {
	next  slog.Handler
	sink  *telegramSink
	attrs []slog.Attr
}

func (h *telegramHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *telegramHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Level >= slog.LevelWarn && h.sink.enabled() {
		attrs := make([]slog.Attr, 0, len(h.attrs)+record.NumAttrs()+1)
		attrs = append(attrs, h.attrs...)
		record.Attrs(func(attr slog.Attr) bool {
			attrs = append(attrs, attr)
			return true
		})
		if record.Level >= slog.LevelError && !hasStacktrace(attrs) {
			attrs = append(attrs, slog.String("stacktrace", string(debug.Stack())))
		}
		go h.sink.send(context.WithoutCancel(ctx), record.Level, record.Message, attrs)
	}
	return h.next.Handle(ctx, record)
}

func hasStacktrace(attrs []slog.Attr) bool {
	for _, attr := range attrs {
		if attr.Key == "stacktrace" {
			return true
		}
	}

	return false
}

func (h *telegramHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	combined = append(combined, h.attrs...)
	combined = append(combined, attrs...)
	return &telegramHandler{next: h.next.WithAttrs(attrs), sink: h.sink, attrs: combined}
}

func (h *telegramHandler) WithGroup(name string) slog.Handler {
	return &telegramHandler{next: h.next.WithGroup(name), sink: h.sink, attrs: h.attrs}
}

// Configure installs a slog default that mirrors Warn/Error into Telegram when configured.
func Configure(cfg TelegramConfig) {
	base := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})
	sink := newTelegramSink(cfg)
	slog.SetDefault(slog.New(&telegramHandler{next: base, sink: sink}))
}
