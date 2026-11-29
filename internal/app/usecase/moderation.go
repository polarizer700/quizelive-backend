package usecase

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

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
	// OpenFlags — сколько открытых флагов модерации висит на игре.
	OpenFlags(ctx context.Context, quizID uuid.UUID) (int, error)
}

type Moderation struct {
	stopWords     repository.StopWordRepository
	flags         repository.ModerationRepository
	notifications repository.NotificationRepository
	quizzes       repository.QuizRepository
}

func NewModeration(stopWords repository.StopWordRepository, flags repository.ModerationRepository, notifications repository.NotificationRepository, quizzes repository.QuizRepository) *Moderation {
	return &Moderation{stopWords: stopWords, flags: flags, notifications: notifications, quizzes: quizzes}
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

// ListFlagsForQuiz — открытые флаги игры для её владельца (и админа):
// где именно нарушение и до какого момента его можно исправить.
func (m *Moderation) ListFlagsForQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.ModerationFlag, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return nil, err
	}

	quiz, err := m.quizzes.Get(ctx, quizID)
	if err != nil {
		return nil, err
	}

	if !entity.CanEditQuiz(actor.Role, actor.UserID, quiz.OwnerID) {
		return nil, domain.ErrForbidden
	}

	return m.flags.ListOpenFlagsForQuiz(ctx, quizID)
}

// RestoreQuestion возвращает скрытый модерацией вопрос (обращение в поддержку).
// После возврата игра перепроверяется: если текст не исправлен, флаг создастся
// заново с новым дедлайном в 24 часа. ErrNotFound — вопрос не был скрыт.
func (m *Moderation) RestoreQuestion(ctx context.Context, questionID uuid.UUID) (uuid.UUID, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return uuid.Nil, err
	}

	quizID, restored, err := m.flags.UnhideQuestion(ctx, questionID)
	if err != nil {
		return uuid.Nil, err
	}
	if !restored {
		return uuid.Nil, domain.ErrNotFound
	}

	if err := m.flags.ResetOpenFlagDeadlines(ctx, questionID); err != nil {
		return uuid.Nil, err
	}

	if err := m.ScanQuiz(ctx, quizID); err != nil {
		slog.Error("moderation rescan after restore failed", "category", "moderation", "error", err)
	}

	return quizID, nil
}

// Escalate скрывает вопросы с просроченным дедлайном: правка и видимость
// блокируются, пока администратор не вернёт вопрос вручную. Владелец
// получает уведомление. Вызывать только из доверенных мест (крон).
func (m *Moderation) Escalate(ctx context.Context) (int, error) {
	expired, err := m.flags.ListExpiredQuestionFlags(ctx)
	if err != nil {
		return 0, err
	}
	if len(expired) == 0 {
		return 0, nil
	}

	questionIDs := make([]uuid.UUID, 0, len(expired))
	seenQuestions := make(map[uuid.UUID]struct{})
	quizIDs := make(map[uuid.UUID]struct{})
	for _, flag := range expired {
		if flag.QuestionID == nil {
			continue
		}
		if _, seen := seenQuestions[*flag.QuestionID]; seen {
			continue
		}
		seenQuestions[*flag.QuestionID] = struct{}{}
		quizIDs[flag.QuizID] = struct{}{}
		questionIDs = append(questionIDs, *flag.QuestionID)
	}

	if err := m.flags.HideQuestions(ctx, questionIDs); err != nil {
		return 0, err
	}

	ownerQuizIDs := make([]uuid.UUID, 0, len(quizIDs))
	for quizID := range quizIDs {
		ownerQuizIDs = append(ownerQuizIDs, quizID)
	}

	owners, err := m.flags.ListQuizOwners(ctx, ownerQuizIDs)
	if err != nil {
		slog.Error("moderation escalate owners lookup failed", "category", "moderation", "error", err)
		return len(questionIDs), nil
	}

	for _, owner := range owners {
		if _, err := m.notifications.Create(ctx, entity.Notification{
			UserID: owner.OwnerID,
			Type:   entity.NotificationModerationFlag,
			Title:  fmt.Sprintf("Модерация скрыла вопросы в игре «%s»", owner.Title),
			Body:   "Прошло 24 часа на исправление стоп-слов. Вопросы со стоп-слома скрыты и больше не редактируются. Если это ошибка — напишите в поддержку: администратор вернёт вопрос.",
			Link:   "/quizzes/" + owner.QuizID.String(),
		}); err != nil {
			slog.Error("moderation escalate notify failed", "category", "moderation", "error", err)
		}
	}

	return len(questionIDs), nil
}

// ScanAll — полный прогон для ночного планировщика и CLI.
// Контекста пользователя нет, права не проверяются: вызывать только из доверенных мест.
func (m *Moderation) ScanAll(ctx context.Context) (repository.ModerationScanResult, error) {
	return m.scanAll(ctx)
}

// RunScanNow — ручной полный прогон из админки (только админ).
func (m *Moderation) RunScanNow(ctx context.Context) (repository.ModerationScanResult, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return repository.ModerationScanResult{}, err
	}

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

// OpenFlags — число открытых флагов на игре; больше нуля — публиковать нельзя.
func (m *Moderation) OpenFlags(ctx context.Context, quizID uuid.UUID) (int, error) {
	total, err := m.flags.CountOpenFlagsForQuiz(ctx, quizID)
	if err != nil {
		return 0, err
	}

	return int(total), nil // #nosec G115 -- счётчик таблицы, в int влезает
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

	wordByID := make(map[uuid.UUID]string, len(words))
	for _, word := range words {
		wordByID[word.ID] = word.Word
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
	createdByQuiz := make(map[uuid.UUID][]string)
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
			createdByQuiz[key.quizID] = append(createdByQuiz[key.quizID], fmt.Sprintf("«%s» — %s", wordByID[key.stopWordID], key.field.Label()))
		}
	}

	// Владелец игры узнаёт о новых совпадениях сразу, а не от админа.
	// Опубликованные игры со свежими флагами снимаем с публикации —
	// публичный доступ к запрещённому контенту недопустим.
	// Уведомление/блокировка не должны ломать скан — только лог.
	quizIDs := make([]uuid.UUID, 0, len(createdByQuiz))
	for quizID := range createdByQuiz {
		quizIDs = append(quizIDs, quizID)
	}

	unpublished, err := m.flags.UnpublishQuizzes(ctx, quizIDs)
	if err != nil {
		slog.Error("moderation unpublish flagged quizzes failed", "category", "moderation", "error", err)
	}

	if err := m.notifyOwners(ctx, createdByQuiz, unpublished); err != nil {
		slog.Error("moderation notify owners failed", "category", "moderation", "error", err)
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

// notifyOwners шлёт владельцам игр по одному уведомлению со списком новых
// совпадений за этот прогон. Флаги дедуплицируются уникальным индексом,
// поэтому повторные сканы не спамят. Игры из unpublished сняты с публикации
// этим же прогоном — об этом честно пишем в тексте.
func (m *Moderation) notifyOwners(ctx context.Context, createdByQuiz map[uuid.UUID][]string, unpublished []uuid.UUID) error {
	if len(createdByQuiz) == 0 {
		return nil
	}

	quizIDs := make([]uuid.UUID, 0, len(createdByQuiz))
	for quizID := range createdByQuiz {
		quizIDs = append(quizIDs, quizID)
	}

	wasPublished := make(map[uuid.UUID]bool, len(unpublished))
	for _, quizID := range unpublished {
		wasPublished[quizID] = true
	}

	owners, err := m.flags.ListQuizOwners(ctx, quizIDs)
	if err != nil {
		return err
	}

	for _, owner := range owners {
		details := createdByQuiz[owner.QuizID]
		shown := details
		if len(shown) > 5 {
			shown = shown[:5]
		}

		body := "Модерация нашла: " + strings.Join(shown, "; ")
		if len(details) > len(shown) {
			body += fmt.Sprintf(" и ещё %d", len(details)-len(shown))
		}

		title := fmt.Sprintf("Стоп-слова в игре «%s»", owner.Title)
		if wasPublished[owner.QuizID] {
			title = fmt.Sprintf("Игра «%s» снята с публикации", owner.Title)
			body += " Игра снята с публикации — исправьте текст и опубликуйте снова после проверки администратором."
		} else {
			body += " Публикация заблокирована, пока совпадения не устранены или не проверены администратором."
		}
		body += " На исправление — 24 часа, потом вопросы со стоп-словами будут скрыты без права правки."

		if _, err := m.notifications.Create(ctx, entity.Notification{
			UserID: owner.OwnerID,
			Type:   entity.NotificationModerationFlag,
			Title:  title,
			Body:   body,
			Link:   "/quizzes/" + owner.QuizID.String(),
		}); err != nil {
			return err
		}
	}

	return nil
}

func requireAdmin(ctx context.Context) (identity.Identity, error) {	actor, err := identity.Require(ctx)
	if err != nil {
		return identity.Identity{}, err
	}

	if !actor.Role.CanManageUsers() {
		return identity.Identity{}, domain.ErrForbidden
	}

	return actor, nil
}
