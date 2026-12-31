package usecase

import (
	"context"
	"io"
	"log/slog"
	"path"
	"strings"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/domain/identity"
	"github.com/polarizer700/quizelive-backend/internal/domain/media"
	"github.com/polarizer700/quizelive-backend/internal/domain/repository"
)

const maxQuestionImageBytes = 5 << 20
const maxQuestionAudioBytes = 20 << 20
const maxQuestionVideoBytes = 100 << 20

type Questions struct {
	quizzes   repository.QuizRepository
	questions repository.QuestionRepository
	rounds    repository.RoundRepository
	media     media.Store
	scanner   QuizScanner
	analytics repository.AnalyticsRepository
}

func NewQuestions(quizzes repository.QuizRepository, questions repository.QuestionRepository, rounds repository.RoundRepository, store media.Store, scanner QuizScanner, analytics repository.AnalyticsRepository) *Questions {
	return &Questions{quizzes: quizzes, questions: questions, rounds: rounds, media: store, scanner: scanner, analytics: analytics}
}

// rescanQuietly перепроверяет игру на стоп-слова после правки вопроса.
// Ошибка модерации не должна ломать сохранение — только лог.
func (s *Questions) rescanQuietly(ctx context.Context, quizID uuid.UUID) {
	if s.scanner == nil {
		return
	}

	if err := s.scanner.ScanQuiz(ctx, quizID); err != nil {
		slog.Error("moderation rescan failed", "category", "moderation", "quiz_id", quizID, "error", err)
	}
}

func (s *Questions) List(ctx context.Context, quizID uuid.UUID) ([]entity.Question, error) {
	if _, _, err := s.ensureRead(ctx, quizID); err != nil {
		return nil, err
	}

	rows, err := s.questions.ListByQuiz(ctx, quizID)
	if err != nil {
		return nil, err
	}

	return s.withURLs(rows), nil
}

// Categories отдаёт уникальные названия раундов — для фильтров каталога.
func (s *Questions) Categories(ctx context.Context, search string, limit int) ([]string, error) {
	if _, err := identity.Require(ctx); err != nil {
		return nil, err
	}

	if limit <= 0 || limit > 100 {
		limit = 50
	}

	return s.rounds.ListTitles(ctx, search, int32(limit)) // #nosec G115 -- диапазон проверен выше
}

func (s *Questions) Get(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error) {
	if _, _, err := s.ensureRead(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	question, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}

	return s.withURL(question), nil
}

func (s *Questions) Create(ctx context.Context, quizID uuid.UUID, input entity.Question) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	round, err := s.rounds.Get(ctx, quizID, input.RoundID)
	if err != nil {
		return entity.Question{}, err
	}

	prepared, err := entity.PrepareQuestion(input)
	if err != nil {
		return entity.Question{}, err
	}

	prepared.QuizID = quizID
	prepared.RoundID = round.ID

	question, err := s.questions.Create(ctx, prepared)
	if err != nil {
		return entity.Question{}, err
	}

	actor, err := identity.Require(ctx)
	if err != nil {
		return entity.Question{}, err
	}
	recordAnalytics(ctx, s.analytics, entity.AnalyticsEvent{
		Name:   "quiz_ready",
		UserID: &actor.UserID,
		QuizID: &quizID,
	})
	question.RoundTitle = round.Title

	s.rescanQuietly(ctx, quizID)

	return s.withURL(question), nil
}

func (s *Questions) Update(ctx context.Context, quizID, questionID uuid.UUID, input entity.Question) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	current, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}

	prepared, err := entity.PrepareQuestion(input)
	if err != nil {
		return entity.Question{}, err
	}

	prepared.ID = current.ID
	prepared.QuizID = current.QuizID
	prepared.RoundID = current.RoundID
	prepared.RoundTitle = current.RoundTitle
	prepared.Position = current.Position
	prepared.ImageKey = current.ImageKey
	prepared.ImageContentType = current.ImageContentType
	prepared.ImageSizeBytes = current.ImageSizeBytes
	prepared.ImageURL = current.ImageURL
	prepared.AudioKey = current.AudioKey
	prepared.AudioContentType = current.AudioContentType
	prepared.AudioSizeBytes = current.AudioSizeBytes
	prepared.AudioURL = current.AudioURL
	prepared.VideoKey = current.VideoKey
	prepared.VideoContentType = current.VideoContentType
	prepared.VideoSizeBytes = current.VideoSizeBytes
	prepared.VideoURL = current.VideoURL

	question, err := s.questions.Update(ctx, prepared)
	if err != nil {
		return entity.Question{}, err
	}

	s.rescanQuietly(ctx, quizID)

	return s.withURL(question), nil
}

func (s *Questions) UploadImage(ctx context.Context, quizID, questionID uuid.UUID, contentType string, body io.Reader, size int64) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	contentType = strings.ToLower(strings.TrimSpace(contentType))
	ext, ok := imageExt(contentType)
	if !ok {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "image must be jpeg, png or webp")
	}
	if size <= 0 || size > maxQuestionImageBytes {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "image must be up to 5 MB")
	}

	current, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}

	key := path.Join("questions", quizID.String(), questionID.String()+"."+ext)
	if err = s.media.Put(ctx, key, contentType, body, size); err != nil {
		return entity.Question{}, err
	}

	question, err := s.questions.SetImage(ctx, quizID, questionID, key, contentType, size)
	if err != nil {
		_ = s.media.Delete(ctx, key)
		return entity.Question{}, err
	}

	if current.ImageKey != "" && current.ImageKey != key {
		_ = s.media.Delete(ctx, current.ImageKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) DeleteImage(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	question, oldKey, err := s.questions.ClearImage(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}
	if oldKey != "" {
		_ = s.media.Delete(ctx, oldKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) UploadAudio(ctx context.Context, quizID, questionID uuid.UUID, contentType string, body io.Reader, size int64) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	contentType = strings.ToLower(strings.TrimSpace(contentType))
	ext, ok := audioExt(contentType)
	if !ok {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "audio must be mp3, m4a, ogg or wav")
	}
	if size <= 0 || size > maxQuestionAudioBytes {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "audio must be up to 20 MB")
	}

	current, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}

	key := path.Join("questions", quizID.String(), questionID.String()+"-audio."+ext)
	if err = s.media.Put(ctx, key, contentType, body, size); err != nil {
		return entity.Question{}, err
	}

	question, err := s.questions.SetAudio(ctx, quizID, questionID, key, contentType, size)
	if err != nil {
		_ = s.media.Delete(ctx, key)
		return entity.Question{}, err
	}

	if current.AudioKey != "" && current.AudioKey != key {
		_ = s.media.Delete(ctx, current.AudioKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) DeleteAudio(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	question, oldKey, err := s.questions.ClearAudio(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}
	if oldKey != "" {
		_ = s.media.Delete(ctx, oldKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) UploadVideo(ctx context.Context, quizID, questionID uuid.UUID, contentType string, body io.Reader, size int64) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	contentType = strings.ToLower(strings.TrimSpace(contentType))
	ext, ok := videoExt(contentType)
	if !ok {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "video must be mp4 or webm")
	}
	if size <= 0 || size > maxQuestionVideoBytes {
		return entity.Question{}, domain.FieldErrorf("file", "invalid", "video must be up to 100 MB")
	}

	current, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}

	key := path.Join("questions", quizID.String(), questionID.String()+"-video."+ext)
	if err = s.media.Put(ctx, key, contentType, body, size); err != nil {
		return entity.Question{}, err
	}

	question, err := s.questions.SetVideo(ctx, quizID, questionID, key, contentType, size)
	if err != nil {
		_ = s.media.Delete(ctx, key)
		return entity.Question{}, err
	}

	if current.VideoKey != "" && current.VideoKey != key {
		_ = s.media.Delete(ctx, current.VideoKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) DeleteVideo(ctx context.Context, quizID, questionID uuid.UUID) (entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return entity.Question{}, err
	}

	question, oldKey, err := s.questions.ClearVideo(ctx, quizID, questionID)
	if err != nil {
		return entity.Question{}, err
	}
	if oldKey != "" {
		_ = s.media.Delete(ctx, oldKey)
	}

	return s.withURL(question), nil
}

func (s *Questions) Delete(ctx context.Context, quizID, questionID uuid.UUID) error {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return err
	}

	current, err := s.questions.Get(ctx, quizID, questionID)
	if err != nil {
		return err
	}

	if err = s.questions.Delete(ctx, quizID, questionID); err != nil {
		return err
	}
	if current.ImageKey != "" {
		_ = s.media.Delete(ctx, current.ImageKey)
	}
	if current.AudioKey != "" {
		_ = s.media.Delete(ctx, current.AudioKey)
	}
	if current.VideoKey != "" {
		_ = s.media.Delete(ctx, current.VideoKey)
	}

	return nil
}

func (s *Questions) withURLs(rows []entity.Question) []entity.Question {
	out := make([]entity.Question, len(rows))
	for i, row := range rows {
		out[i] = s.withURL(row)
	}

	return out
}

func (s *Questions) withURL(question entity.Question) entity.Question {
	if question.ImageKey != "" && s.media != nil {
		question.ImageURL = s.media.URL(question.ImageKey)
	}
	if question.AudioKey != "" && s.media != nil {
		question.AudioURL = s.media.URL(question.AudioKey)
	}
	if question.VideoKey != "" && s.media != nil {
		question.VideoURL = s.media.URL(question.VideoKey)
	}

	return question
}

func imageExt(contentType string) (string, bool) {
	switch contentType {
	case "image/jpeg":
		return "jpg", true
	case "image/png":
		return "png", true
	case "image/webp":
		return "webp", true
	default:
		return "", false
	}
}

func ImageContentType(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return ""
	}
}

func audioExt(contentType string) (string, bool) {
	switch contentType {
	case "audio/mpeg":
		return "mp3", true
	case "audio/mp4":
		return "m4a", true
	case "audio/ogg":
		return "ogg", true
	case "audio/wav":
		return "wav", true
	default:
		return "", false
	}
}

func AudioContentType(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".ogg":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	default:
		return ""
	}
}

func videoExt(contentType string) (string, bool) {
	switch contentType {
	case "video/mp4":
		return "mp4", true
	case "video/webm":
		return "webm", true
	default:
		return "", false
	}
}

func VideoContentType(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	default:
		return ""
	}
}

func (s *Questions) Reorder(ctx context.Context, quizID, roundID uuid.UUID, ids []uuid.UUID) ([]entity.Question, error) {
	if _, _, err := s.ensureEdit(ctx, quizID); err != nil {
		return nil, err
	}

	current, err := s.questions.ListByQuiz(ctx, quizID)
	if err != nil {
		return nil, err
	}

	inRound := make([]entity.Question, 0, len(current))
	for _, question := range current {
		if question.RoundID == roundID {
			inRound = append(inRound, question)
		}
	}

	if len(ids) != len(inRound) || len(ids) == 0 && len(inRound) != 0 {
		return nil, domain.FieldErrorf("question_ids", "invalid", "question_ids must contain every question of the round exactly once")
	}

	existing := make(map[uuid.UUID]struct{}, len(inRound))
	for _, question := range inRound {
		existing[question.ID] = struct{}{}
	}

	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := existing[id]; !ok {
			return nil, domain.FieldErrorf("question_ids", "invalid", "question_ids must contain every question of the round exactly once")
		}

		if _, ok := seen[id]; ok {
			return nil, domain.FieldErrorf("question_ids", "invalid", "question_ids must contain every question of the round exactly once")
		}

		seen[id] = struct{}{}
	}

	if err = s.questions.Reorder(ctx, quizID, roundID, ids); err != nil {
		return nil, err
	}

	rows, err := s.questions.ListByQuiz(ctx, quizID)
	if err != nil {
		return nil, err
	}

	return s.withURLs(rows), nil
}

func (s *Questions) ensureRead(ctx context.Context, quizID uuid.UUID) (entity.Quiz, bool, error) {
	_, quiz, err := readableQuiz(ctx, s.quizzes, quizID)
	if err != nil {
		return entity.Quiz{}, false, err
	}

	return quiz, true, nil
}

func (s *Questions) ensureEdit(ctx context.Context, quizID uuid.UUID) (entity.Quiz, bool, error) {
	actor, quiz, err := readableQuiz(ctx, s.quizzes, quizID)
	if err != nil {
		return entity.Quiz{}, false, err
	}

	if !entity.CanEditQuiz(actor.Role, actor.UserID, quiz.OwnerID) {
		return entity.Quiz{}, false, domain.ErrForbidden
	}

	return quiz, true, nil
}
