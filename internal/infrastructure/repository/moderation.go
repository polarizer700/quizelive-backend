package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type StopWordRepository struct {
	q *sqlcdb.Queries
}

func NewStopWordRepository(pool *pgxpool.Pool) *StopWordRepository {
	return &StopWordRepository{q: sqlcdb.New(pool)}
}

func (r *StopWordRepository) Create(ctx context.Context, word string, createdBy *uuid.UUID) (entity.StopWord, error) {
	row, err := r.q.CreateStopWord(ctx, sqlcdb.CreateStopWordParams{
		Word:      word,
		CreatedBy: pgUUIDPtr(createdBy),
	})
	if err != nil {
		return entity.StopWord{}, mapDB(err)
	}

	return mapStopWord(row), nil
}

func (r *StopWordRepository) Get(ctx context.Context, id uuid.UUID) (entity.StopWord, error) {
	row, err := r.q.GetStopWord(ctx, id)
	if err != nil {
		return entity.StopWord{}, mapDB(err)
	}

	return mapStopWord(row), nil
}

func (r *StopWordRepository) List(ctx context.Context, search string, page repository.Page) ([]entity.StopWord, int64, error) {
	var searchArg *string
	if value := strings.TrimSpace(search); value != "" {
		searchArg = &value
	}

	rows, err := r.q.ListStopWords(ctx, sqlcdb.ListStopWordsParams{
		Search:    searchArg,
		RowLimit:  page.Limit,
		RowOffset: page.Offset,
	})
	if err != nil {
		return nil, 0, mapDB(err)
	}

	total, err := r.q.CountStopWords(ctx, searchArg)
	if err != nil {
		return nil, 0, mapDB(err)
	}

	words := make([]entity.StopWord, 0, len(rows))
	for _, row := range rows {
		words = append(words, mapStopWord(row))
	}

	return words, total, nil
}

func (r *StopWordRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return mapDB(r.q.DeleteStopWord(ctx, id))
}

func mapStopWord(row sqlcdb.StopWord) entity.StopWord {
	return entity.StopWord{
		ID:        row.ID,
		Word:      row.Word,
		CreatedBy: uuidPtr(row.CreatedBy),
		CreatedAt: timeFrom(row.CreatedAt),
	}
}

func pgUUIDPtr(value *uuid.UUID) pgtype.UUID {
	if value == nil {
		return pgtype.UUID{}
	}

	return pgtype.UUID{Bytes: *value, Valid: true}
}

func uuidPtr(value pgtype.UUID) *uuid.UUID {
	if !value.Valid {
		return nil
	}

	id := uuid.UUID(value.Bytes)

	return &id
}

type ModerationRepository struct {
	q *sqlcdb.Queries
}

func NewModerationRepository(pool *pgxpool.Pool) *ModerationRepository {
	return &ModerationRepository{q: sqlcdb.New(pool)}
}

func (r *ModerationRepository) ListAllStopWords(ctx context.Context) ([]entity.StopWord, error) {
	rows, err := r.q.ListAllStopWords(ctx)
	if err != nil {
		return nil, mapDB(err)
	}

	words := make([]entity.StopWord, 0, len(rows))
	for _, row := range rows {
		words = append(words, entity.StopWord{ID: row.ID, Word: row.Word})
	}

	return words, nil
}

func (r *ModerationRepository) ListTexts(ctx context.Context) ([]repository.ModerationText, error) {
	rows, err := r.q.ListModerationTexts(ctx)
	if err != nil {
		return nil, mapDB(err)
	}

	texts := make([]repository.ModerationText, 0, len(rows))
	for _, row := range rows {
		texts = append(texts, mapModerationText(row.QuizID, row.QuestionID, row.Field, row.Text))
	}

	return texts, nil
}

func (r *ModerationRepository) ListTextsByQuiz(ctx context.Context, quizID uuid.UUID) ([]repository.ModerationText, error) {
	rows, err := r.q.ListModerationTextsByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	texts := make([]repository.ModerationText, 0, len(rows))
	for _, row := range rows {
		texts = append(texts, mapModerationText(row.QuizID, row.QuestionID, row.Field, row.Text))
	}

	return texts, nil
}

func mapModerationText(quizID uuid.UUID, questionID pgtype.UUID, field, text string) repository.ModerationText {
	return repository.ModerationText{
		QuizID:     quizID,
		QuestionID: uuidPtr(questionID),
		Field:      entity.ModerationField(field),
		Text:       text,
	}
}

func (r *ModerationRepository) InsertFlagIfAbsent(ctx context.Context, flag entity.ModerationFlag) (bool, error) {
	affected, err := r.q.InsertModerationFlagIfAbsent(ctx, sqlcdb.InsertModerationFlagIfAbsentParams{
		StopWordID: flag.StopWordID,
		QuizID:     flag.QuizID,
		QuestionID: pgUUIDPtr(flag.QuestionID),
		Field:      string(flag.Field),
		Excerpt:    flag.Excerpt,
	})
	if err != nil {
		return false, mapDB(err)
	}

	return affected > 0, nil
}

func (r *ModerationRepository) ListOpenFlags(ctx context.Context, quizID *uuid.UUID) ([]entity.ModerationFlag, error) {
	rows, err := r.q.ListOpenModerationFlags(ctx, pgUUIDPtr(quizID))
	if err != nil {
		return nil, mapDB(err)
	}

	flags := make([]entity.ModerationFlag, 0, len(rows))
	for _, row := range rows {
		flags = append(flags, entity.ModerationFlag{
			ID:         row.ID,
			StopWordID: row.StopWordID,
			QuizID:     row.QuizID,
			QuestionID: uuidPtr(row.QuestionID),
			Field:      entity.ModerationField(row.Field),
			Status:     entity.FlagStatusOpen,
		})
	}

	return flags, nil
}

func (r *ModerationRepository) DeleteFlags(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}

	return mapDB(r.q.DeleteModerationFlags(ctx, ids))
}

func (r *ModerationRepository) ListFlags(ctx context.Context, statuses []entity.ModerationFlagStatus, page repository.Page) ([]entity.ModerationFlag, int64, error) {
	statusArg := make([]string, 0, len(statuses))
	for _, status := range statuses {
		statusArg = append(statusArg, string(status))
	}

	rows, err := r.q.ListModerationFlags(ctx, sqlcdb.ListModerationFlagsParams{
		Statuses:  statusArg,
		RowLimit:  page.Limit,
		RowOffset: page.Offset,
	})
	if err != nil {
		return nil, 0, mapDB(err)
	}

	total, err := r.q.CountModerationFlags(ctx, statusArg)
	if err != nil {
		return nil, 0, mapDB(err)
	}

	flags := make([]entity.ModerationFlag, 0, len(rows))
	for _, row := range rows {
		flags = append(flags, entity.ModerationFlag{
			ID:             row.ID,
			StopWord:       row.StopWord,
			QuizID:         row.QuizID,
			QuizTitle:      row.QuizTitle,
			QuestionID:     uuidPtr(row.QuestionID),
			Field:          entity.ModerationField(row.Field),
			Excerpt:        row.Excerpt,
			Status:         entity.ModerationFlagStatus(row.Status),
			CreatedAt:      timeFrom(row.CreatedAt),
			ResolvedAt:     timePtr(row.ResolvedAt),
			FixDeadline:    timeFrom(row.FixDeadline),
			QuestionHidden: row.QuestionHidden,
		})
	}

	return flags, total, nil
}

func (r *ModerationRepository) ResolveFlag(ctx context.Context, id uuid.UUID, status entity.ModerationFlagStatus, resolvedBy uuid.UUID) (entity.ModerationFlag, error) {
	row, err := r.q.ResolveModerationFlag(ctx, sqlcdb.ResolveModerationFlagParams{
		ID:         id,
		Status:     string(status),
		ResolvedBy: pgUUIDPtr(&resolvedBy),
	})
	if err != nil {
		return entity.ModerationFlag{}, mapDB(err)
	}

	return entity.ModerationFlag{
		ID:          row.ID,
		StopWordID:  row.StopWordID,
		QuizID:      row.QuizID,
		QuestionID:  uuidPtr(row.QuestionID),
		Field:       entity.ModerationField(row.Field),
		Excerpt:     row.Excerpt,
		Status:      entity.ModerationFlagStatus(row.Status),
		CreatedAt:   timeFrom(row.CreatedAt),
		ResolvedAt:  timePtr(row.ResolvedAt),
		FixDeadline: timeFrom(row.FixDeadline),
	}, nil
}

func (r *ModerationRepository) CountOpenFlags(ctx context.Context) (int64, error) {
	total, err := r.q.CountOpenModerationFlags(ctx)
	if err != nil {
		return 0, mapDB(err)
	}

	return total, nil
}

func (r *ModerationRepository) CountOpenFlagsForQuiz(ctx context.Context, quizID uuid.UUID) (int64, error) {
	total, err := r.q.CountOpenModerationFlagsByQuiz(ctx, quizID)
	if err != nil {
		return 0, mapDB(err)
	}

	return total, nil
}

func (r *ModerationRepository) UnpublishQuizzes(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	rows, err := r.q.UnpublishQuizzes(ctx, ids)
	if err != nil {
		return nil, mapDB(err)
	}

	return rows, nil
}

func (r *ModerationRepository) ListQuizOwners(ctx context.Context, ids []uuid.UUID) ([]repository.QuizOwnerRef, error) {
	if len(ids) == 0 {
		return nil, nil
	}

	rows, err := r.q.ListQuizOwners(ctx, ids)
	if err != nil {
		return nil, mapDB(err)
	}

	owners := make([]repository.QuizOwnerRef, 0, len(rows))
	for _, row := range rows {
		owners = append(owners, repository.QuizOwnerRef{
			QuizID:  row.ID,
			OwnerID: row.OwnerID,
			Title:   row.Title,
			Status:  entity.QuizStatus(row.Status),
		})
	}

	return owners, nil
}

func (r *ModerationRepository) ListOpenFlagsForQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.ModerationFlag, error) {
	rows, err := r.q.ListOpenModerationFlagsByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	flags := make([]entity.ModerationFlag, 0, len(rows))
	for _, row := range rows {
		flags = append(flags, entity.ModerationFlag{
			ID:          row.ID,
			StopWord:    row.StopWord,
			QuizID:      quizID,
			QuestionID:  uuidPtr(row.QuestionID),
			Field:       entity.ModerationField(row.Field),
			Excerpt:     row.Excerpt,
			Status:      entity.FlagStatusOpen,
			FixDeadline: timeFrom(row.FixDeadline),
		})
	}

	return flags, nil
}

func (r *ModerationRepository) ListExpiredQuestionFlags(ctx context.Context) ([]entity.ModerationFlag, error) {
	rows, err := r.q.ListExpiredQuestionFlags(ctx)
	if err != nil {
		return nil, mapDB(err)
	}

	flags := make([]entity.ModerationFlag, 0, len(rows))
	for _, row := range rows {
		flags = append(flags, entity.ModerationFlag{
			ID:         row.ID,
			QuizID:     row.QuizID,
			QuestionID: uuidPtr(row.QuestionID),
			Status:     entity.FlagStatusOpen,
		})
	}

	return flags, nil
}

func (r *ModerationRepository) HideQuestions(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}

	return mapDB(r.q.HideQuestionsByModeration(ctx, ids))
}

func (r *ModerationRepository) UnhideQuestion(ctx context.Context, questionID uuid.UUID) (uuid.UUID, bool, error) {
	row, err := r.q.UnhideQuestionByModeration(ctx, questionID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, false, nil
		}

		return uuid.Nil, false, mapDB(err)
	}

	return row.QuizID, true, nil
}

func (r *ModerationRepository) ResetOpenFlagDeadlines(ctx context.Context, questionID uuid.UUID) error {
	return mapDB(r.q.ResetOpenFlagDeadlinesByQuestion(ctx, pgUUIDPtr(&questionID)))
}
