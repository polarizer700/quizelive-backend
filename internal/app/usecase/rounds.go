package usecase

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/media"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

type Rounds struct {
	quizzes   repository.QuizRepository
	rounds    repository.RoundRepository
	questions repository.QuestionRepository
	media     media.Store
	scanner   QuizScanner
}

func NewRounds(quizzes repository.QuizRepository, rounds repository.RoundRepository, questions repository.QuestionRepository, store media.Store, scanner QuizScanner) *Rounds {
	return &Rounds{quizzes: quizzes, rounds: rounds, questions: questions, media: store, scanner: scanner}
}

// rescanQuietly перепроверяет игру на стоп-слова после правки раунда.
func (s *Rounds) rescanQuietly(ctx context.Context, quizID uuid.UUID) {
	if s.scanner == nil {
		return
	}

	if err := s.scanner.ScanQuiz(ctx, quizID); err != nil {
		slog.Error("moderation rescan failed", "category", "moderation", "quiz_id", quizID, "error", err)
	}
}

func (s *Rounds) List(ctx context.Context, quizID uuid.UUID) ([]entity.Round, error) {
	if _, _, err := s.ensureRead(ctx, quizID); err != nil {
		return nil, err
	}

	return s.rounds.ListByQuiz(ctx, quizID)
}

// Titles отдаёт уникальные названия раундов — для фильтров каталога.
func (s *Rounds) Titles(ctx context.Context, search string, limit int) ([]string, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}

	if limit <= 0 || limit > 100 {
		limit = 50
	}

	return s.rounds.ListTitles(ctx, search, int32(limit)) // #nosec G115 -- диапазон проверен выше
}

func (s *Rounds) Create(ctx context.Context, quizID uuid.UUID, input entity.Round) (entity.Round, error) {
	quiz, _, err := s.ensureEdit(ctx, quizID)
	if err != nil {
		return entity.Round{}, err
	}

	prepared, err := prepareRoundForQuiz(quiz, input)
	if err != nil {
		return entity.Round{}, err
	}

	prepared.QuizID = quizID

	round, err := s.rounds.Create(ctx, prepared)
	if err != nil {
		return entity.Round{}, err
	}

	s.rescanQuietly(ctx, quizID)

	return round, nil
}

func (s *Rounds) Update(ctx context.Context, quizID, roundID uuid.UUID, input entity.Round) (entity.Round, error) {
	quiz, _, err := s.ensureEdit(ctx, quizID)
	if err != nil {
		return entity.Round{}, err
	}

	current, err := s.rounds.Get(ctx, quizID, roundID)
	if err != nil {
		return entity.Round{}, err
	}

	prepared, err := prepareRoundForQuiz(quiz, input)
	if err != nil {
		return entity.Round{}, err
	}

	prepared.ID = current.ID
	prepared.QuizID = current.QuizID
	prepared.Position = current.Position

	round, err := s.rounds.Update(ctx, prepared)
	if err != nil {
		return entity.Round{}, err
	}

	s.rescanQuietly(ctx, quizID)

	return round, nil
}

// Delete явно удаляет вопросы раунда и сам раунд (каскадов в БД нет),
// затем чистит картинки удалённых вопросов из хранилища.
func (s *Rounds) Delete(ctx context.Context, quizID, roundID uuid.UUID) error {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return err
	}

	if _, err := s.rounds.Get(ctx, quizID, roundID); err != nil {
		return err
	}

	questions, err := s.questions.ListByQuiz(ctx, quizID)
	if err != nil {
		return err
	}

	imageKeys := make([]string, 0)
	for _, question := range questions {
		if question.RoundID == roundID && question.ImageKey != "" {
			imageKeys = append(imageKeys, question.ImageKey)
		}
	}

	if err = s.rounds.Delete(ctx, quizID, roundID); err != nil {
		return err
	}

	for _, key := range imageKeys {
		_ = s.media.Delete(ctx, key)
	}

	s.rescanQuietly(ctx, quizID)

	return nil
}

func (s *Rounds) Reorder(ctx context.Context, quizID uuid.UUID, ids []uuid.UUID) ([]entity.Round, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return nil, err
	}

	current, err := s.rounds.ListByQuiz(ctx, quizID)
	if err != nil {
		return nil, err
	}

	if len(ids) != len(current) || len(ids) == 0 && len(current) != 0 {
		return nil, domain.FieldErrorf("round_ids", "invalid", "round_ids must contain every round exactly once")
	}

	existing := make(map[uuid.UUID]struct{}, len(current))
	for _, round := range current {
		existing[round.ID] = struct{}{}
	}

	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := existing[id]; !ok {
			return nil, domain.FieldErrorf("round_ids", "invalid", "round_ids must contain every round exactly once")
		}

		if _, ok := seen[id]; ok {
			return nil, domain.FieldErrorf("round_ids", "invalid", "round_ids must contain every round exactly once")
		}

		seen[id] = struct{}{}
	}

	if err = s.rounds.Reorder(ctx, quizID, ids); err != nil {
		return nil, err
	}

	return s.rounds.ListByQuiz(ctx, quizID)
}

func prepareRoundForQuiz(quiz entity.Quiz, input entity.Round) (entity.Round, error) {
	prepared, err := entity.PrepareRound(input)
	if err != nil {
		return entity.Round{}, err
	}

	if !entity.MechanicAllowed(quiz.GameType, prepared.Mechanic) {
		return entity.Round{}, domain.FieldErrorf("mechanic", "invalid", "mechanic is not allowed for this game type")
	}

	return prepared, nil
}

func (s *Rounds) ensureRead(ctx context.Context, quizID uuid.UUID) (entity.Quiz, bool, error) {
	_, quiz, err := readableQuiz(ctx, s.quizzes, quizID)
	if err != nil {
		return entity.Quiz{}, false, err
	}

	return quiz, true, nil
}

func (s *Rounds) ensureEdit(ctx context.Context, quizID uuid.UUID) (entity.Quiz, bool, error) {
	actor, quiz, err := readableQuiz(ctx, s.quizzes, quizID)
	if err != nil {
		return entity.Quiz{}, false, err
	}

	if !entity.CanEditQuiz(actor.Role, actor.UserID, quiz.OwnerID) {
		return entity.Quiz{}, false, domain.ErrForbidden
	}

	return quiz, true, nil
}
