package repository

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
)

type Page struct {
	Limit  int32
	Offset int32
}

type UserRepository interface {
	Create(ctx context.Context, email, passwordHash string, role entity.Role, verifiedAt *time.Time) (entity.User, error)
	GetByID(ctx context.Context, id uuid.UUID) (entity.User, error)
	GetByEmail(ctx context.Context, email string) (entity.User, error)
	List(ctx context.Context, page Page) ([]entity.User, int64, error)
	Update(ctx context.Context, user entity.User) (entity.User, error)
	MarkEmailVerified(ctx context.Context, id uuid.UUID, at time.Time) error
	Delete(ctx context.Context, id uuid.UUID) error
}

type EmailVerificationRepository interface {
	// ReplacePending забывает старые неиспользованные ссылки и сохраняет новую.
	ReplacePending(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error
	// Consume помечает ссылку использованной и подтверждает почту пользователя.
	Consume(ctx context.Context, tokenHash []byte, at time.Time) (uuid.UUID, error)
}

type PasswordResetRepository interface {
	ReplacePending(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error
	Consume(ctx context.Context, tokenHash []byte, at time.Time) (uuid.UUID, error)
}

type RefreshToken struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	ExpiresAt time.Time
	RevokedAt *time.Time
}

type RefreshTokenRepository interface {
	Insert(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) (RefreshToken, error)
	FindByHash(ctx context.Context, tokenHash []byte) (RefreshToken, error)
	// RevokeIfActive отзывает токен, только если он ещё активен.
	// false значит, что токен уже отозван или не найден.
	RevokeIfActive(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)
	RevokeAllForUser(ctx context.Context, userID uuid.UUID, at time.Time) error
}

type QuizFilter struct {
	OwnerID    *uuid.UUID
	Statuses   []entity.QuizStatus
	GameTypes  []entity.QuizGameType
	Categories []string
	Search     string
	Page       Page
}

type PublicGameFilter struct {
	GameTypes  []entity.QuizGameType
	Categories []string
	Search     string
	Page       Page
}

type QuizRepository interface {
	Create(ctx context.Context, quiz entity.Quiz) (entity.Quiz, error)
	Get(ctx context.Context, id uuid.UUID) (entity.Quiz, error)
	List(ctx context.Context, filter QuizFilter) ([]entity.Quiz, int64, error)
	ListPublic(ctx context.Context, filter PublicGameFilter) ([]entity.PublicGame, int64, error)
	Update(ctx context.Context, quiz entity.Quiz) (entity.Quiz, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

type BillingRepository interface {
	CreatePendingOrder(ctx context.Context, order entity.BillingOrder) (entity.BillingOrder, error)
	GetOrder(ctx context.Context, id, userID uuid.UUID) (entity.BillingOrder, error)
	GetOrderByInvoice(ctx context.Context, invoiceID int64) (entity.BillingOrder, error)
	MarkOrderPaid(ctx context.Context, invoiceID, amountKopecks int64) (entity.BillingOrder, error)
	HasEntitlement(ctx context.Context, userID, quizID uuid.UUID) (bool, error)
	ListPurchasedGames(ctx context.Context, userID uuid.UUID) ([]entity.PublicGame, error)
}

type AnalyticsRepository interface {
	Record(ctx context.Context, event entity.AnalyticsEvent) error
	RegisterUser(ctx context.Context, userID uuid.UUID, visitID *uuid.UUID, registeredAt time.Time) error
}

type GameResult struct {
	Nickname string
	Score    int
	Rank     int
}

type StopWordRepository interface {
	Create(ctx context.Context, word string, createdBy *uuid.UUID) (entity.StopWord, error)
	Get(ctx context.Context, id uuid.UUID) (entity.StopWord, error)
	List(ctx context.Context, search string, page Page) ([]entity.StopWord, int64, error)
	Delete(ctx context.Context, id uuid.UUID) error
}

// ModerationText — один проверяемый текст (название игры, вопрос, вариант и т.д.).
type ModerationText struct {
	QuizID     uuid.UUID
	QuestionID *uuid.UUID
	Field      entity.ModerationField
	Text       string
}

// ModerationScanResult — итог прогона сканера.
type ModerationScanResult struct {
	TextsScanned int
	FlagsNew     int
	FlagsOpen    int
}

type ModerationRepository interface {
	// ListAllStopWords — полный словарь для сканера (без пагинации).
	ListAllStopWords(ctx context.Context) ([]entity.StopWord, error)
	ListTexts(ctx context.Context) ([]ModerationText, error)
	ListTextsByQuiz(ctx context.Context, quizID uuid.UUID) ([]ModerationText, error)
	// InsertFlagIfAbsent возвращает true, если флаг новый.
	InsertFlagIfAbsent(ctx context.Context, flag entity.ModerationFlag) (bool, error)
	ListOpenFlags(ctx context.Context, quizID *uuid.UUID) ([]entity.ModerationFlag, error)
	DeleteFlags(ctx context.Context, ids []uuid.UUID) error
	ListFlags(ctx context.Context, statuses []entity.ModerationFlagStatus, page Page) ([]entity.ModerationFlag, int64, error)
	ResolveFlag(ctx context.Context, id uuid.UUID, status entity.ModerationFlagStatus, resolvedBy uuid.UUID) (entity.ModerationFlag, error)
	CountOpenFlags(ctx context.Context) (int64, error)
	// CountOpenFlagsForQuiz — открытые флаги одной игры: блокируют публикацию.
	CountOpenFlagsForQuiz(ctx context.Context, quizID uuid.UUID) (int64, error)
	// UnpublishQuizzes снимает с публикации игры со свежими флагами.
	// Возвращает id только тех, что реально были опубликованы.
	UnpublishQuizzes(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)
	// ListQuizOwners — владельцы игр для уведомлений о новых флагах.
	ListQuizOwners(ctx context.Context, ids []uuid.UUID) ([]QuizOwnerRef, error)
	// ListOpenFlagsForQuiz — открытые флаги игры для владельца: слово, поле, дедлайн.
	ListOpenFlagsForQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.ModerationFlag, error)
	// ListExpiredQuestionFlags — открытые флаги с истёкшим дедлайном по вопросам,
	// которые ещё не скрыты.
	ListExpiredQuestionFlags(ctx context.Context) ([]entity.ModerationFlag, error)
	// HideQuestions скрывает вопросы: правки и видимость блокируются до возврата админом.
	HideQuestions(ctx context.Context, ids []uuid.UUID) error
	// UnhideQuestion возвращает скрытый вопрос. restored=false — скрытия не было.
	UnhideQuestion(ctx context.Context, questionID uuid.UUID) (quizID uuid.UUID, restored bool, err error)
	// ResetOpenFlagDeadlines даёт возвращённому вопросу новый дедлайн на открытых флагах.
	ResetOpenFlagDeadlines(ctx context.Context, questionID uuid.UUID) error
}

type GameSessionRepository interface {
	Create(ctx context.Context, quizID, hostID uuid.UUID, code string) (uuid.UUID, error)
	Start(ctx context.Context, sessionID uuid.UUID, startedAt time.Time) error
	PlayerJoined(ctx context.Context, sessionID uuid.UUID, playerID string, joinedAt time.Time) error
	Finish(ctx context.Context, sessionID uuid.UUID, finishedAt time.Time, results []GameResult) error
}

// QuizOwnerRef — владелец игры для рассылки уведомлений о модерации.
type QuizOwnerRef struct {
	QuizID  uuid.UUID
	OwnerID uuid.UUID
	Title   string
	Status  entity.QuizStatus
}

type SupportRepository interface {
	Create(ctx context.Context, ticket entity.SupportTicket, message entity.SupportMessage) (entity.SupportTicketDetails, error)
	List(ctx context.Context, userID *uuid.UUID, page Page) ([]entity.SupportTicket, int64, error)
	Get(ctx context.Context, id uuid.UUID) (entity.SupportTicketDetails, error)
	GetByTelegramMessageID(ctx context.Context, telegramMessageID int64) (entity.SupportTicket, error)
	// AddMessage сохраняет сообщение и уведомление владельца атомарно.
	AddMessage(ctx context.Context, message entity.SupportMessage, notification *entity.Notification) (entity.SupportMessage, error)
	SetTelegramMessageID(ctx context.Context, messageID uuid.UUID, telegramMessageID int64) error
	UpdateStatus(ctx context.Context, id uuid.UUID, status entity.SupportTicketStatus) (entity.SupportTicket, error)
}

type NotificationRepository interface {
	Create(ctx context.Context, notification entity.Notification) (entity.Notification, error)
	ListByUser(ctx context.Context, userID uuid.UUID, page Page) ([]entity.Notification, int64, error)
	CountUnread(ctx context.Context, userID uuid.UUID) (int64, error)
	// MarkRead помечает прочитанным только своё уведомление: чужое считается не найденным.
	MarkRead(ctx context.Context, userID, id uuid.UUID) error
	MarkAllRead(ctx context.Context, userID uuid.UUID) error
}

type QuestionRepository interface {
	Create(ctx context.Context, question entity.Question) (entity.Question, error)
	Get(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error)
	ListByQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.Question, error)
	Update(ctx context.Context, question entity.Question) (entity.Question, error)
	Delete(ctx context.Context, quizID, questionID uuid.UUID) error
	// Reorder задаёт порядок вопросов внутри раунда.
	Reorder(ctx context.Context, quizID, roundID uuid.UUID, ids []uuid.UUID) error
	SetImage(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error)
	ClearImage(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error)
	SetAudio(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error)
	ClearAudio(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error)
	SetVideo(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error)
	ClearVideo(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error)
}

type RoundRepository interface {
	Create(ctx context.Context, round entity.Round) (entity.Round, error)
	Get(ctx context.Context, quizID, roundID uuid.UUID) (entity.Round, error)
	ListByQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.Round, error)
	Update(ctx context.Context, round entity.Round) (entity.Round, error)
	// Delete явно удаляет вопросы раунда и сам раунд в одной транзакции —
	// в БД каскадов нет (RESTRICT), случайное удаление невозможно.
	Delete(ctx context.Context, quizID, roundID uuid.UUID) error
	Reorder(ctx context.Context, quizID uuid.UUID, ids []uuid.UUID) error
	// ListTitles отдаёт уникальные названия раундов для фильтров каталога.
	ListTitles(ctx context.Context, search string, limit int32) ([]string, error)
}
