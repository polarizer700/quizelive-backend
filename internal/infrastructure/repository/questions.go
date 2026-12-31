package repository

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type QuestionRepository struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

func NewQuestionRepository(pool *pgxpool.Pool) *QuestionRepository {
	return &QuestionRepository{pool: pool, q: sqlcdb.New(pool)}
}

func (r *QuestionRepository) Create(ctx context.Context, question entity.Question) (entity.Question, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.Question{}, err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)

	position, err := q.NextQuestionPosition(ctx, question.RoundID)
	if err != nil {
		return entity.Question{}, mapDB(err)
	}

	row, err := q.CreateQuestion(ctx, sqlcdb.CreateQuestionParams{
		QuizID:          question.QuizID,
		RoundID:         question.RoundID,
		Position:        position,
		Type:            string(question.Type),
		Text:            question.Text,
		TimeLimitSec:    int32(question.TimeLimitSec), // #nosec G115 -- entity.PrepareQuestion гарантирует диапазон 5..300
		Points:          int32(question.Points),       // #nosec G115 -- entity.PrepareQuestion гарантирует диапазон 1..10000
		VideoPauseAtSec: nullableVideoPause(question.VideoPauseAtSec),
	})
	if err != nil {
		return entity.Question{}, mapDB(err)
	}

	options, err := replaceChildren(ctx, q, row.ID, question)
	if err != nil {
		return entity.Question{}, err
	}

	if err = tx.Commit(ctx); err != nil {
		return entity.Question{}, err
	}

	return assemble(row.ID, row.QuizID, row.RoundID, row.Position, row.Type, row.Text, row.TimeLimitSec, row.Points, row.VideoPauseAtSec, "", options, question.TextAnswers), nil
}

func (r *QuestionRepository) Get(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error) {
	questions, err := r.ListByQuiz(ctx, quizID)
	if err != nil {
		return entity.Question{}, err
	}

	for _, question := range questions {
		if question.ID == questionID {
			return question, nil
		}
	}

	return entity.Question{}, domain.ErrNotFound
}

func (r *QuestionRepository) ListByQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.Question, error) {
	rows, err := r.q.ListQuestionsByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	options, err := r.q.ListOptionsByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	answers, err := r.q.ListTextAnswersByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	optionsByQuestion := map[uuid.UUID][]entity.AnswerOption{}
	for _, option := range options {
		optionsByQuestion[option.QuestionID] = append(optionsByQuestion[option.QuestionID], entity.AnswerOption{
			ID:        option.ID,
			Position:  int(option.Position),
			Text:      option.Text,
			IsCorrect: option.IsCorrect,
		})
	}

	answersByQuestion := map[uuid.UUID][]string{}
	for _, answer := range answers {
		answersByQuestion[answer.QuestionID] = append(answersByQuestion[answer.QuestionID], answer.NormalizedValue)
	}

	images, err := r.loadMedia(ctx, quizID, "image")
	if err != nil {
		return nil, err
	}

	audios, err := r.loadMedia(ctx, quizID, "audio")
	if err != nil {
		return nil, err
	}

	videos, err := r.loadMedia(ctx, quizID, "video")
	if err != nil {
		return nil, err
	}

	out := make([]entity.Question, 0, len(rows))
	for _, row := range rows {
		question := assemble(row.ID, row.QuizID, row.RoundID, row.Position, row.Type, row.Text, row.TimeLimitSec, row.Points, row.VideoPauseAtSec, row.RoundTitle, optionsByQuestion[row.ID], answersByQuestion[row.ID])
		if image, ok := images[row.ID]; ok {
			question.ImageKey = image.Key
			question.ImageContentType = image.ContentType
			question.ImageSizeBytes = image.Size
		}
		if audio, ok := audios[row.ID]; ok {
			question.AudioKey = audio.Key
			question.AudioContentType = audio.ContentType
			question.AudioSizeBytes = audio.Size
		}
		if video, ok := videos[row.ID]; ok {
			question.VideoKey = video.Key
			question.VideoContentType = video.ContentType
			question.VideoSizeBytes = video.Size
		}
		out = append(out, question)
	}

	return out, nil
}

type questionMedia struct {
	Key         string
	ContentType string
	Size        int64
}

// loadMedia читает медиа-поля (image_*, audio_* или video_*) вопросов игры одним запросом.
func (r *QuestionRepository) loadMedia(ctx context.Context, quizID uuid.UUID, kind string) (map[uuid.UUID]questionMedia, error) {
	query := fmt.Sprintf(`
		SELECT id, %[1]s_key, %[1]s_content_type, %[1]s_size_bytes
		FROM questions
		WHERE quiz_id = $1
		  AND %[1]s_key IS NOT NULL
	`, kind) // kind — внутренняя константа вызова ("image"/"audio"/"video"), не ввод пользователя
	rows, err := r.pool.Query(ctx, query, quizID)
	if err != nil {
		return nil, mapDB(err)
	}
	defer rows.Close()

	out := map[uuid.UUID]questionMedia{}
	for rows.Next() {
		var id uuid.UUID
		var key, contentType *string
		var size *int64
		if err := rows.Scan(&id, &key, &contentType, &size); err != nil {
			return nil, mapDB(err)
		}
		if key == nil || contentType == nil || size == nil {
			continue
		}
		out[id] = questionMedia{Key: *key, ContentType: *contentType, Size: *size}
	}

	return out, mapDB(rows.Err())
}

func (r *QuestionRepository) SetImage(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE questions
		SET image_key = $3,
		    image_content_type = $4,
		    image_size_bytes = $5
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID, key, contentType, size)
	if err != nil {
		return entity.Question{}, mapDB(err)
	}
	if tag.RowsAffected() == 0 {
		return entity.Question{}, domain.ErrNotFound
	}

	return r.Get(ctx, quizID, questionID)
}

func (r *QuestionRepository) ClearImage(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error) {
	var oldKey *string
	err := r.pool.QueryRow(ctx, `
		SELECT image_key
		FROM questions
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID).Scan(&oldKey)
	if err != nil {
		if err == pgx.ErrNoRows {
			return entity.Question{}, "", domain.ErrNotFound
		}
		return entity.Question{}, "", mapDB(err)
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE questions
		SET image_key = NULL,
		    image_content_type = NULL,
		    image_size_bytes = NULL
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID)
	if err != nil {
		return entity.Question{}, "", mapDB(err)
	}

	question, err := r.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, "", err
	}
	if oldKey == nil {
		return question, "", nil
	}
	return question, *oldKey, nil
}

func (r *QuestionRepository) SetAudio(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE questions
		SET audio_key = $3,
		    audio_content_type = $4,
		    audio_size_bytes = $5
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID, key, contentType, size)
	if err != nil {
		return entity.Question{}, mapDB(err)
	}
	if tag.RowsAffected() == 0 {
		return entity.Question{}, domain.ErrNotFound
	}

	return r.Get(ctx, quizID, questionID)
}

func (r *QuestionRepository) ClearAudio(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error) {
	var oldKey *string
	err := r.pool.QueryRow(ctx, `
		SELECT audio_key
		FROM questions
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID).Scan(&oldKey)
	if err != nil {
		if err == pgx.ErrNoRows {
			return entity.Question{}, "", domain.ErrNotFound
		}
		return entity.Question{}, "", mapDB(err)
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE questions
		SET audio_key = NULL,
		    audio_content_type = NULL,
		    audio_size_bytes = NULL
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID)
	if err != nil {
		return entity.Question{}, "", mapDB(err)
	}

	question, err := r.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, "", err
	}
	if oldKey == nil {
		return question, "", nil
	}
	return question, *oldKey, nil
}

func (r *QuestionRepository) SetVideo(ctx context.Context, quizID, questionID uuid.UUID, key, contentType string, size int64) (entity.Question, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE questions
		SET video_key = $3,
		    video_content_type = $4,
		    video_size_bytes = $5
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID, key, contentType, size)
	if err != nil {
		return entity.Question{}, mapDB(err)
	}
	if tag.RowsAffected() == 0 {
		return entity.Question{}, domain.ErrNotFound
	}

	return r.Get(ctx, quizID, questionID)
}

func (r *QuestionRepository) ClearVideo(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, string, error) {
	var oldKey *string
	err := r.pool.QueryRow(ctx, `
		SELECT video_key
		FROM questions
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID).Scan(&oldKey)
	if err != nil {
		if err == pgx.ErrNoRows {
			return entity.Question{}, "", domain.ErrNotFound
		}
		return entity.Question{}, "", mapDB(err)
	}

	_, err = r.pool.Exec(ctx, `
		UPDATE questions
		SET video_key = NULL,
		    video_content_type = NULL,
		    video_size_bytes = NULL
		WHERE id = $1
		  AND quiz_id = $2
	`, questionID, quizID)
	if err != nil {
		return entity.Question{}, "", mapDB(err)
	}

	question, err := r.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, "", err
	}
	if oldKey == nil {
		return question, "", nil
	}
	return question, *oldKey, nil
}

func (r *QuestionRepository) Update(ctx context.Context, question entity.Question) (entity.Question, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.Question{}, err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)

	row, err := q.UpdateQuestion(ctx, sqlcdb.UpdateQuestionParams{
		ID:              question.ID,
		Type:            string(question.Type),
		Text:            question.Text,
		TimeLimitSec:    int32(question.TimeLimitSec), // #nosec G115 -- entity.PrepareQuestion гарантирует диапазон 5..300
		Points:          int32(question.Points),       // #nosec G115 -- entity.PrepareQuestion гарантирует диапазон 1..10000
		VideoPauseAtSec: nullableVideoPause(question.VideoPauseAtSec),
	})
	if err != nil {
		return entity.Question{}, mapDB(err)
	}

	options, err := replaceChildren(ctx, q, row.ID, question)
	if err != nil {
		return entity.Question{}, err
	}

	if err = tx.Commit(ctx); err != nil {
		return entity.Question{}, err
	}

	return assemble(row.ID, row.QuizID, row.RoundID, row.Position, row.Type, row.Text, row.TimeLimitSec, row.Points, row.VideoPauseAtSec, question.RoundTitle, options, question.TextAnswers), nil
}

func (r *QuestionRepository) Delete(ctx context.Context, quizID, questionID uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)

	current, err := q.ListQuestionsByQuiz(ctx, quizID)
	if err != nil {
		return mapDB(err)
	}

	var roundID uuid.UUID
	found := false
	for _, question := range current {
		if question.ID == questionID {
			roundID = question.RoundID
			found = true
			break
		}
	}

	if !found {
		return domain.ErrNotFound
	}

	if err = q.DeleteQuestion(ctx, sqlcdb.DeleteQuestionParams{ID: questionID, QuizID: quizID}); err != nil {
		return mapDB(err)
	}

	// Перенумеровываем оставшиеся вопросы раунда без дырок.
	if err = q.NegateQuestionPositions(ctx, roundID); err != nil {
		return mapDB(err)
	}

	position := int32(1)
	for _, question := range current {
		if question.ID == questionID || question.RoundID != roundID {
			continue
		}

		if err = q.SetQuestionPosition(ctx, sqlcdb.SetQuestionPositionParams{
			RoundID:  roundID,
			ID:       question.ID,
			Position: position,
		}); err != nil {
			return mapDB(err)
		}

		position++
	}

	return tx.Commit(ctx)
}

func (r *QuestionRepository) Reorder(ctx context.Context, quizID, roundID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)
	if err = q.NegateQuestionPositions(ctx, roundID); err != nil {
		return mapDB(err)
	}

	for i, id := range ids {
		if err = q.SetQuestionPosition(ctx, sqlcdb.SetQuestionPositionParams{
			RoundID:  roundID,
			ID:       id,
			Position: int32(i + 1),
		}); err != nil {
			return mapDB(err)
		}
	}

	return tx.Commit(ctx)
}

func replaceChildren(ctx context.Context, q *sqlcdb.Queries, questionID uuid.UUID, question entity.Question) ([]entity.AnswerOption, error) {
	if err := q.DeleteOptionsByQuestion(ctx, questionID); err != nil {
		return nil, mapDB(err)
	}

	if err := q.DeleteTextAnswersByQuestion(ctx, questionID); err != nil {
		return nil, mapDB(err)
	}

	options := make([]entity.AnswerOption, 0, len(question.Options))
	for _, option := range question.Options {
		row, err := q.CreateOption(ctx, sqlcdb.CreateOptionParams{
			QuestionID: questionID,
			Position:   int32(option.Position), // #nosec G115 -- позиции назначает PrepareQuestion последовательно от 0 до len(Options)-1
			Text:       option.Text,
			IsCorrect:  option.IsCorrect,
		})
		if err != nil {
			return nil, mapDB(err)
		}

		options = append(options, entity.AnswerOption{
			ID:        row.ID,
			Position:  int(row.Position),
			Text:      row.Text,
			IsCorrect: row.IsCorrect,
		})
	}

	for _, answer := range question.TextAnswers {
		if err := q.CreateTextAnswer(ctx, sqlcdb.CreateTextAnswerParams{
			QuestionID:      questionID,
			NormalizedValue: answer,
		}); err != nil {
			return nil, mapDB(err)
		}
	}

	return options, nil
}

func assemble(
	id, quizID, roundID uuid.UUID,
	position int32,
	typ, text string,
	timeLimitSec, points int32,
	videoPauseAtSec *int32,
	roundTitle string,
	options []entity.AnswerOption,
	answers []string,
) entity.Question {
	if options == nil {
		options = []entity.AnswerOption{}
	}

	if answers == nil {
		answers = []string{}
	}

	return entity.Question{
		ID:              id,
		QuizID:          quizID,
		RoundID:         roundID,
		Position:        int(position),
		Type:            entity.QuestionType(typ),
		Text:            text,
		TimeLimitSec:    int(timeLimitSec),
		Points:          int(points),
		RoundTitle:      roundTitle,
		Options:         options,
		TextAnswers:     answers,
		VideoPauseAtSec: videoPauseSeconds(videoPauseAtSec),
	}
}

func nullableVideoPause(seconds int) *int32 {
	if seconds == 0 {
		return nil
	}

	value := int32(seconds) // #nosec G115 -- entity.PrepareQuestion гарантирует диапазон 1..86400
	return &value
}

func videoPauseSeconds(value *int32) int {
	if value == nil {
		return 0
	}

	return int(*value)
}
