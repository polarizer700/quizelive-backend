package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
)

const telegramMessageLimit = 4096

type Client struct {
	token  string
	chatID int64
	client *http.Client
}

func NewClient(token string, chatID int64) *Client {
	return &Client{
		token:  strings.TrimSpace(token),
		chatID: chatID,
		client: &http.Client{Timeout: 35 * time.Second},
	}
}

func (c *Client) Enabled() bool {
	return c != nil && c.token != "" && c.chatID != 0
}

func (c *Client) AcceptsChat(chatID int64) bool {
	return c.Enabled() && c.chatID == chatID
}

type User struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type Message struct {
	ID   int64  `json:"message_id"`
	Text string `json:"text"`
	From *User  `json:"from"`
	Chat struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	ReplyToMessage *Message `json:"reply_to_message"`
}

type Update struct {
	ID      int64    `json:"update_id"`
	Message *Message `json:"message"`
}

func (c *Client) SendSupportMessage(ctx context.Context, ticket entity.SupportTicket, message entity.SupportMessage) (int64, error) {
	if !c.Enabled() {
		return 0, nil
	}

	author := "Пользователь"
	if message.Author == entity.SupportAuthorSupport {
		author = "Поддержка"
		if message.AuthorName != "" {
			author += " · " + message.AuthorName
		}
	}
	text := fmt.Sprintf("Тикет #%s\nОт: %s\nТема: %s\nАвтор сообщения: %s\n\n%s\n\nЧтобы ответить пользователю, отправьте reply на это сообщение.", ticket.ID.String()[:8], ticket.UserEmail, ticket.Subject, author, message.Body)

	chunks := splitMessage(text)
	var firstID int64
	for _, chunk := range chunks {
		id, err := c.sendMessage(ctx, chunk)
		if err != nil {
			return firstID, err
		}
		if firstID == 0 {
			firstID = id
		}
	}

	return firstID, nil
}

func (c *Client) Updates(ctx context.Context, offset int64) ([]Update, error) {
	query := url.Values{
		"offset":          {strconv.FormatInt(offset, 10)},
		"timeout":         {"25"},
		"allowed_updates": {`["message"]`},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.apiURL("getUpdates")+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}

	var response struct {
		OK          bool     `json:"ok"`
		Description string   `json:"description"`
		Result      []Update `json:"result"`
	}
	if err := c.do(req, &response); err != nil {
		return nil, err
	}
	if !response.OK {
		return nil, fmt.Errorf("telegram getUpdates: %s", response.Description)
	}

	return response.Result, nil
}

func (c *Client) sendMessage(ctx context.Context, text string) (int64, error) {
	payload, err := json.Marshal(map[string]any{
		"chat_id":                  c.chatID,
		"text":                     text,
		"disable_web_page_preview": true,
	})
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiURL("sendMessage"), bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")

	var response struct {
		OK          bool    `json:"ok"`
		Description string  `json:"description"`
		Result      Message `json:"result"`
	}
	if err := c.do(req, &response); err != nil {
		return 0, err
	}
	if !response.OK {
		return 0, fmt.Errorf("telegram sendMessage: %s", response.Description)
	}

	return response.Result.ID, nil
}

func (c *Client) apiURL(method string) string {
	return "https://api.telegram.org/bot" + c.token + "/" + method
}

func (c *Client) do(req *http.Request, target any) error {
	resp, err := c.client.Do(req)
	if err != nil {
		message := strings.ReplaceAll(err.Error(), c.token, "<redacted>")
		return fmt.Errorf("telegram request: %s", message)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fmt.Errorf("telegram response: %w", err)
	}

	return nil
}

func splitMessage(text string) []string {
	runes := []rune(text)
	chunks := make([]string, 0, (len(runes)/telegramMessageLimit)+1)
	for len(runes) > telegramMessageLimit {
		cut := telegramMessageLimit
		for i := telegramMessageLimit - 1; i > telegramMessageLimit/2; i-- {
			if runes[i] == '\n' {
				cut = i + 1
				break
			}
		}
		chunks = append(chunks, string(runes[:cut]))
		runes = runes[cut:]
	}
	if len(runes) > 0 {
		chunks = append(chunks, string(runes))
	}

	return chunks
}
