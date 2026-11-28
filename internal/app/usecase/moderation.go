package usecase

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

// QuizScanner — точечная перепроверка одной игры после правок.
// Внедряется в Quizzes/Questions опционально: nil значит «модерация не подключена».
type QuizScanner interface {
	ScanQuiz(ctx context.Context, quizID uuid.UUID) error
}

type Moderation struct {
	stopWords repository.StopWordRepository
	flags     repository.ModerationRepository
}

func NewModeration(stopWords repository.StopWordRepository, flags repository.ModerationRepository) *Moderation {
	return &Moderation{stopWords: stopWords, flags: flags}
}

func (m *Moderation) CreateStopWord(ctx context.Context, raw string) (entity.StopWord, error) {
	actor, err := requireAdmin(ctx)
	if err != nil {
		return entity.StopWord{}, err
	}

	word, err := entity.NormalizeStopWord(raw)
	if err != nil {
		return entity.StopWord{}, err
	}

	created, err := m.stopWords.Create(ctx, word, &actor.UserID)
	if err != nil {
		return entity.StopWord{}, err
	}

	// Новое слово может найтись в старом контенте — прогоняем полный скан.
	// Ошибка скана не отменяет создание слова: ночной прогон доберёт.
	if _, err := m.scanAll(ctx); err != nil {
		slog.Error("moderation scan after stop word create failed", "category", "moderation", "error", err)
	}

	return created, nil
}

func (m *Moderation) ListStopWords(ctx context.Context, search string, limit, offset int) ([]entity.StopWord, int64, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, 0, err
	}

	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}

	return m.stopWords.List(ctx, search, page)
}

func (m *Moderation) DeleteStopWord(ctx context.Context, id uuid.UUID) error {
	if _, err := requireAdmin(ctx); err != nil {
		return err
	}

	if _, err := m.stopWords.Get(ctx, id); err != nil {
		return err
	}

	return m.stopWords.Delete(ctx, id)
}

func (m *Moderation) ListFlags(ctx context.Context, statusesRaw []string, limit, offset int) ([]entity.ModerationFlag, int64, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, 0, err
	}

	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}

	statuses := make([]entity.ModerationFlagStatus, 0, len(statusesRaw))
	for _, raw := range statusesRaw {
		status := entity.ModerationFlagStatus(raw)
		if !status.Valid() {
			return nil, 0, domain.FieldErrorf("status", "invalid", "status must be open, reviewed or dismissed")
		}
		statuses = append(statuses, status)
	}

	return m.flags.ListFlags(ctx, statuses, page)
}

func (m *Moderation) ResolveFlag(ctx context.Context, id uuid.UUID, statusRaw string) (entity.ModerationFlag, error) {
	actor, err := requireAdmin(ctx)
	if err != nil {
		return entity.ModerationFlag{}, err
	}

	status := entity.ModerationFlagStatus(statusRaw)
	if !status.Valid() {
		return entity.ModerationFlag{}, domain.FieldErrorf("status", "invalid", "status must be open, reviewed or dismissed")
	}

	flag, err := m.flags.ResolveFlag(ctx, id, status, actor.UserID)
	if err != nil {
		return entity.ModerationFlag{}, err
	}

	// Флаг вернули в открытые — возможно, текст уже поправили: перепроверим игру.
	if status == entity.FlagStatusOpen {
		if err := m.ScanQuiz(ctx, flag.QuizID); err != nil {
			slog.Error("moderation rescan after reopen failed", "category", "moderation", "error", err)
		}
	}

	return flag, nil
}

// RunScanNow — ручной полный прогон из админки (только админ).
func (m *Moderation) RunScanNow(ctx context.Context) (repository.ModerationScanResult, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return repository.ModerationScanResult{}, err
	}

	return m.scanAll(ctx)
}

// ScanAll — полный прогон для ночного планировщика и CLI.
// Контекста пользователя нет, права не проверяются: вызывать только из доверенных мест.
func (m *Moderation) ScanAll(ctx context.Context) (repository.ModerationScanResult, error) {
	return m.scanAll(ctx)
}

// ScanQuiz — точечная перепроверка после правок игры или вопроса.
func (m *Moderation) ScanQuiz(ctx context.Context, quizID uuid.UUID) error {
	texts, err := m.flags.ListTextsByQuiz(ctx, quizID)
	if err != nil {
		return err
	}

	_, err = m.scan(ctx, texts, &quizID)

	return err
}

func (m *Moderation) scanAll(ctx context.Context) (repository.ModerationScanResult, error) {
	texts, err := m.flags.ListTexts(ctx)
	if err != nil {
		return repository.ModerationScanResult{}, err
	}

	return m.scan(ctx, texts, nil)
}

// scan сверяет тексты со словарём и сводит moderation_flags к актуальному виду:
// новые совпадения добавляются, открытые флаги, которые перестали совпадать
// (текст поправили), удаляются. quizID ограничивает сверку одной игрой.
func (m *Moderation) scan(ctx context.Context, texts []repository.ModerationText, quizID *uuid.UUID) (repository.ModerationScanResult, error) {
	words, err := m.flags.ListAllStopWords(ctx)
	if err != nil {
		return repository.ModerationScanResult{}, err
	}

	type flagKey struct {
		stopWordID uuid.UUID
		quizID     uuid.UUID
		questionID uuid.UUID
		field      entity.ModerationField
	}

	matched := make(map[flagKey]string)
	for _, text := range texts {
		normalized := entity.NormalizeModerationText(text.Text)
		if normalized == "" {
			continue
		}

		for _, word := range words {
			if !entity.MatchStopWord(normalized, word.Word) {
				continue
			}

			questionID := uuid.Nil
			if text.QuestionID != nil {
				questionID = *text.QuestionID
			}

			matched[flagKey{stopWordID: word.ID, quizID: text.QuizID, questionID: questionID, field: text.Field}] = text.Text
		}
	}

	created := 0
	for key, rawText := range matched {
		var questionID *uuid.UUID
		if key.questionID != uuid.Nil {
			id := key.questionID
			questionID = &id
		}

		inserted, err := m.flags.InsertFlagIfAbsent(ctx, entity.ModerationFlag{
			StopWordID: key.stopWordID,
			QuizID:     key.quizID,
			QuestionID: questionID,
			Field:      key.field,
			Excerpt:    entity.Excerpt(rawText),
		})
		if err != nil {
			return repository.ModerationScanResult{}, err
		}
		if inserted {
			created++
		}
	}

	open, err := m.flags.ListOpenFlags(ctx, quizID)
	if err != nil {
		return repository.ModerationScanResult{}, err
	}

	stale := make([]uuid.UUID, 0)
	for _, flag := range open {
		questionID := uuid.Nil
		if flag.QuestionID != nil {
			questionID = *flag.QuestionID
		}

		key := flagKey{stopWordID: flag.StopWordID, quizID: flag.QuizID, questionID: questionID, field: flag.Field}
		if _, ok := matched[key]; !ok {
			stale = append(stale, flag.ID)
		}
	}

	if err := m.flags.DeleteFlags(ctx, stale); err != nil {
		return repository.ModerationScanResult{}, err
	}

	openTotal, err := m.flags.CountOpenFlags(ctx)
	if err != nil {
		return repository.ModerationScanResult{}, err
	}

	return repository.ModerationScanResult{
		TextsScanned: len(texts),
		FlagsNew:     created,
		FlagsOpen:    int(openTotal), // #nosec G115 -- счётчик таблицы, в int влезает
	}, nil
}

func requireAdmin(ctx context.Context) (identity.Identity, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return identity.Identity{}, err
	}

	if !actor.Role.CanManageUsers() {
		return identity.Identity{}, domain.ErrForbidden
	}

	return actor, nil
}
