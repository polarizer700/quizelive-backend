package usecase

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/auth"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type Quizzes struct {
	quizzes   repository.QuizRepository
	billing   repository.BillingRepository
	issuer    auth.TokenIssuer
	scanner   QuizScanner
	analytics repository.AnalyticsRepository
}

func NewQuizzes(quizzes repository.QuizRepository, billing repository.BillingRepository, issuer auth.TokenIssuer, scanner QuizScanner, analytics repository.AnalyticsRepository) *Quizzes {
	return &Quizzes{quizzes: quizzes, billing: billing, issuer: issuer, scanner: scanner, analytics: analytics}
}

// rescanQuietly перепроверяет игру на стоп-слова после правки.
// Ошибка модерации не должна ломать сохранение — только лог.
func (q *Quizzes) rescanQuietly(ctx context.Context, quizID uuid.UUID) {
	if q.scanner == nil {
		return
	}

	if err := q.scanner.ScanQuiz(ctx, quizID); err != nil {
		slog.Error("moderation rescan failed", "category", "moderation", "quiz_id", quizID, "error", err)
	}
}

func (q *Quizzes) Create(ctx context.Context, title, description string, gameType entity.QuizGameType, breakAfterRound int) (entity.Quiz, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.Quiz{}, err
	}

	if !actor.Role.CanEditQuizzes() {
		return entity.Quiz{}, domain.ErrForbidden
	}

	title, description, err = entity.NormalizeQuizText(title, description)
	if err != nil {
		return entity.Quiz{}, err
	}

	if gameType == "" {
		gameType = entity.GameTypeQuiz
	}

	if err := entity.NormalizeGameConfig(gameType, breakAfterRound); err != nil {
		return entity.Quiz{}, err
	}

	created, err := q.quizzes.Create(ctx, entity.Quiz{
		Title:           title,
		Description:     description,
		OwnerID:         actor.UserID,
		Status:          entity.QuizStatusDraft,
		GameType:        gameType,
		BreakAfterRound: breakAfterRound,
	})
	if err != nil {
		return entity.Quiz{}, err
	}

	recordAnalytics(ctx, q.analytics, entity.AnalyticsEvent{
		Name:   "quiz_created",
		UserID: &created.OwnerID,
		QuizID: &created.ID,
	})
	q.rescanQuietly(ctx, created.ID)

	return created, nil
}

func (q *Quizzes) List(ctx context.Context, statusesRaw, gameTypesRaw, categories []string, search string, limit, offset int) ([]entity.Quiz, int64, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return nil, 0, err
	}

	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}

	gameTypes, err := gameTypesFilter(gameTypesRaw)
	if err != nil {
		return nil, 0, err
	}

	filter := repository.QuizFilter{Page: page, GameTypes: gameTypes, Categories: categories, Search: search}

	switch actor.Role {
	case entity.RoleAdmin, entity.RoleEditor:
		if actor.Role == entity.RoleEditor {
			filter.OwnerID = &actor.UserID
		}

		statuses, statusErr := statusesFilter(statusesRaw)
		if statusErr != nil {
			return nil, 0, statusErr
		}

		filter.Statuses = statuses
	case entity.RoleHost:
		filter.Statuses = []entity.QuizStatus{entity.QuizStatusPublished}
	default:
		return nil, 0, domain.ErrForbidden
	}

	return q.quizzes.List(ctx, filter)
}

// ListPublic отдаёт безопасный каталог опубликованных игр без авторизации.
func (q *Quizzes) ListPublic(ctx context.Context, gameTypesRaw, categories []string, search string, limit, offset int) ([]entity.PublicGame, int64, error) {
	page, err := normalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}

	gameTypes, err := gameTypesFilter(gameTypesRaw)
	if err != nil {
		return nil, 0, err
	}

	return q.quizzes.ListPublic(ctx, repository.PublicGameFilter{Page: page, GameTypes: gameTypes, Categories: categories, Search: search})
}

func (q *Quizzes) Get(ctx context.Context, id uuid.UUID) (entity.Quiz, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.Quiz{}, err
	}

	quiz, err := q.quizzes.Get(ctx, id)
	if err != nil {
		return entity.Quiz{}, err
	}

	if !entity.CanReadQuiz(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status) {
		return entity.Quiz{}, domain.ErrNotFound
	}

	return quiz, nil
}

type QuizUpdate struct {
	Title           *string
	Description     *string
	Status          *entity.QuizStatus
	GameType        *entity.QuizGameType
	BreakAfterRound *int
	PriceKopecks    *int64
}

func (q *Quizzes) Update(ctx context.Context, id uuid.UUID, patch QuizUpdate) (entity.Quiz, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.Quiz{}, err
	}

	quiz, err := q.quizzes.Get(ctx, id)
	if err != nil {
		return entity.Quiz{}, err
	}

	if !entity.CanReadQuiz(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status) {
		return entity.Quiz{}, domain.ErrNotFound
	}

	if !entity.CanEditQuiz(actor.Role, actor.UserID, quiz.OwnerID) {
		return entity.Quiz{}, domain.ErrForbidden
	}

	title := quiz.Title
	if patch.Title != nil {
		title = *patch.Title
	}

	description := quiz.Description
	if patch.Description != nil {
		description = *patch.Description
	}

	title, description, err = entity.NormalizeQuizText(title, description)
	if err != nil {
		return entity.Quiz{}, err
	}

	quiz.Title = title
	quiz.Description = description

	if patch.Status != nil {
		if !patch.Status.Valid() {
			return entity.Quiz{}, domain.FieldErrorf("status", "invalid", "status must be draft or published")
		}

		quiz.Status = *patch.Status
	}

	gameType := quiz.GameType
	if patch.GameType != nil {
		gameType = *patch.GameType
	}

	breakAfterRound := quiz.BreakAfterRound
	if patch.BreakAfterRound != nil {
		breakAfterRound = *patch.BreakAfterRound
	}
	if patch.PriceKopecks != nil {
		if *patch.PriceKopecks < 0 {
			return entity.Quiz{}, domain.FieldErrorf("price_kopecks", "invalid", "price cannot be negative")
		}
		quiz.PriceKopecks = *patch.PriceKopecks
	}

	if err := entity.NormalizeGameConfig(gameType, breakAfterRound); err != nil {
		return entity.Quiz{}, err
	}

	quiz.GameType = gameType
	quiz.BreakAfterRound = breakAfterRound

	updated, err := q.quizzes.Update(ctx, quiz)
	if err != nil {
		return entity.Quiz{}, err
	}

	// Публикация с открытыми флагами модерации запрещена. Сканируем сначала:
	// в этом же запросе текст могли как испортить, так и починить.
	if patch.Status != nil && *patch.Status == entity.QuizStatusPublished && q.scanner != nil {
		if err := q.scanner.ScanQuiz(ctx, updated.ID); err != nil {
			slog.Error("moderation rescan before publish failed", "category", "moderation", "quiz_id", updated.ID, "error", err)
		}

		open, err := q.scanner.OpenFlags(ctx, updated.ID)
		if err != nil {
			return entity.Quiz{}, err
		}

		if open > 0 {
			updated.Status = entity.QuizStatusDraft
			if _, err := q.quizzes.Update(ctx, updated); err != nil {
				return entity.Quiz{}, err
			}

			return entity.Quiz{}, &domain.ConflictError{Message: "Публикация заблокирована модерацией: в игре найдены стоп-слова. Исправьте текст или дождитесь проверки администратором."}
		}

		return updated, nil
	}

	q.rescanQuietly(ctx, updated.ID)

	return updated, nil
}

func (q *Quizzes) Delete(ctx context.Context, id uuid.UUID) error {
	actor, err := identity.Require(ctx)
	if err != nil {
		return err
	}

	quiz, err := q.quizzes.Get(ctx, id)
	if err != nil {
		return err
	}

	if !entity.CanReadQuiz(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status) {
		return domain.ErrNotFound
	}

	if !entity.CanEditQuiz(actor.Role, actor.UserID, quiz.OwnerID) {
		return domain.ErrForbidden
	}

	return q.quizzes.Delete(ctx, id)
}

type HostToken struct {
	Token     string
	ExpiresIn int
}

func (q *Quizzes) IssueHostToken(ctx context.Context, id uuid.UUID) (HostToken, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return HostToken{}, err
	}

	quiz, err := q.quizzes.Get(ctx, id)
	if err != nil {
		return HostToken{}, err
	}

	if !entity.CanReadQuiz(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status) {
		return HostToken{}, domain.ErrNotFound
	}

	if quiz.Status != entity.QuizStatusPublished {
		return HostToken{}, &domain.ConflictError{Message: "quiz is not published"}
	}

	if entity.CanIssueHostToken(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status, quiz.PriceKopecks) {
		return q.issueHostToken(actor, quiz.ID)
	}

	owned, err := q.billing.HasEntitlement(ctx, actor.UserID, quiz.ID)
	if err != nil {
		return HostToken{}, err
	}
	if !owned {
		return HostToken{}, domain.ErrForbidden
	}

	return q.issueHostToken(actor, quiz.ID)
}

func (q *Quizzes) issueHostToken(actor identity.Identity, quizID uuid.UUID) (HostToken, error) {
	token, expiresIn, err := q.issuer.IssueHost(entity.User{ID: actor.UserID, Role: actor.Role}, quizID)
	if err != nil {
		return HostToken{}, err
	}

	return HostToken{Token: token, ExpiresIn: int(expiresIn.Seconds())}, nil
}

func gameTypesFilter(raws []string) ([]entity.QuizGameType, error) {
	if len(raws) == 0 {
		return nil, nil
	}

	gameTypes := make([]entity.QuizGameType, 0, len(raws))
	for _, raw := range raws {
		gameType := entity.QuizGameType(raw)
		if !gameType.Valid() {
			return nil, domain.FieldErrorf("game_type", "invalid", "game_type must be quiz, pub_quiz or jeopardy")
		}
		gameTypes = append(gameTypes, gameType)
	}

	return gameTypes, nil
}

func statusesFilter(raws []string) ([]entity.QuizStatus, error) {
	if len(raws) == 0 {
		return nil, nil
	}

	statuses := make([]entity.QuizStatus, 0, len(raws))
	for _, raw := range raws {
		status := entity.QuizStatus(raw)
		if !status.Valid() {
			return nil, domain.FieldErrorf("status", "invalid", "status must be draft or published")
		}
		statuses = append(statuses, status)
	}

	return statuses, nil
}

func readableQuiz(ctx context.Context, quizzes repository.QuizRepository, id uuid.UUID) (identity.Identity, entity.Quiz, error) {
	actor, err := identity.Require(ctx)
	if err != nil {
		return identity.Identity{}, entity.Quiz{}, err
	}

	quiz, err := quizzes.Get(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return identity.Identity{}, entity.Quiz{}, domain.ErrNotFound
	}

	if err != nil {
		return identity.Identity{}, entity.Quiz{}, err
	}

	if !entity.CanReadQuiz(actor.Role, actor.UserID, quiz.OwnerID, quiz.Status) {
		return identity.Identity{}, entity.Quiz{}, domain.ErrNotFound
	}

	return actor, quiz, nil
}
