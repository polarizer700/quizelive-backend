package entity

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
)

// ModerationField — какое текстовое поле поймало стоп-слово.
type ModerationField string

const (
	FieldQuizTitle        ModerationField = "quiz_title"
	FieldQuizDescription  ModerationField = "quiz_description"
	FieldQuestionText     ModerationField = "question_text"
	FieldQuestionCategory ModerationField = "question_category"
	FieldRoundTitle       ModerationField = "round_title"
	FieldOptionText       ModerationField = "option_text"
	FieldTextAnswer       ModerationField = "text_answer"
)

func (f ModerationField) Valid() bool {
	switch f {
	case FieldQuizTitle, FieldQuizDescription, FieldQuestionText, FieldQuestionCategory, FieldRoundTitle, FieldOptionText, FieldTextAnswer:
		return true
	default:
		return false
	}
}

// Label — подпись поля по-русски для уведомлений владельцу контента.
func (f ModerationField) Label() string {
	switch f {
	case FieldQuizTitle:
		return "название игры"
	case FieldQuizDescription:
		return "описание игры"
	case FieldQuestionText:
		return "текст вопроса"
	case FieldQuestionCategory:
		return "категория вопроса"
	case FieldRoundTitle:
		return "название раунда"
	case FieldOptionText:
		return "вариант ответа"
	case FieldTextAnswer:
		return "текстовый ответ"
	default:
		return string(f)
	}
}

// ModerationFlagStatus — состояние разбора совпадения.
type ModerationFlagStatus string

const (
	FlagStatusOpen      ModerationFlagStatus = "open"
	FlagStatusReviewed  ModerationFlagStatus = "reviewed"
	FlagStatusDismissed ModerationFlagStatus = "dismissed"
)

func (s ModerationFlagStatus) Valid() bool {
	switch s {
	case FlagStatusOpen, FlagStatusReviewed, FlagStatusDismissed:
		return true
	default:
		return false
	}
}

type StopWord struct {
	ID        uuid.UUID
	Word      string
	CreatedBy *uuid.UUID
	CreatedAt time.Time
}

// ModerationFixWindow — сколько у владельца есть на исправление текста
// после флага. По истечении вопрос со стоп-словом скрывается.
const ModerationFixWindow = 24 * time.Hour

// ModerationFlag — найденное совпадение стоп-слова с текстом игры.
// StopWord и QuizTitle денормализованы для списка в админке.
type ModerationFlag struct {
	ID        uuid.UUID
	StopWordID uuid.UUID
	StopWord   string
	QuizID     uuid.UUID
	QuizTitle  string
	QuestionID *uuid.UUID
	Field      ModerationField
	Excerpt    string
	Status     ModerationFlagStatus
	CreatedAt  time.Time
	ResolvedAt *time.Time
	// FixDeadline — до этого момента владелец может исправить текст,
	// потом вопрос со стоп-словом скрывается.
	FixDeadline time.Time
	// QuestionHidden — вопрос уже скрыт модерацией (дедлайн истёк).
	QuestionHidden bool
}

// NormalizeStopWord приводит словарное слово к каноническому виду:
// нижний регистр, ё→е, схлопнутые пробелы. Так же нормализуются
// проверяемые тексты, поэтому регистр и ё/е на совпадение не влияют.
func NormalizeStopWord(raw string) (string, error) {
	word := normalizeModeration(raw)

	if n := utf8.RuneCountInString(word); n < 2 || n > 100 {
		return "", domain.FieldErrorf("word", "invalid", "word must be 2 to 100 characters")
	}

	hasLetter := false
	for _, r := range word {
		if unicode.IsLetter(r) {
			hasLetter = true
			break
		}
	}
	if !hasLetter {
		return "", domain.FieldErrorf("word", "invalid", "word must contain at least one letter")
	}

	return word, nil
}

// NormalizeModerationText нормализует проверяемый текст теми же правилами,
// что и словарь. Порядок слов и пробелы сохраняются — нужны для фраз.
func NormalizeModerationText(raw string) string {
	return normalizeModeration(raw)
}

func normalizeModeration(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	lower = strings.ReplaceAll(lower, "ё", "е")
	return strings.Join(strings.Fields(lower), " ")
}

// MatchStopWord ищет стоп-слово в уже нормализованном тексте.
// Совпадение — по целым словам (токенам), для фраз — окном по токенам,
// поэтому «кокс» не ловит «коксовый», а «синий кит» ловится целиком.
func MatchStopWord(normalizedText, normalizedWord string) bool {
	wordTokens := moderationTokens(normalizedWord)
	if len(wordTokens) == 0 {
		return false
	}

	textTokens := moderationTokens(normalizedText)
	if len(wordTokens) > len(textTokens) {
		return false
	}

	for start := 0; start+len(wordTokens) <= len(textTokens); start++ {
		matched := true
		for j := range wordTokens {
			if textTokens[start+j] != wordTokens[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}

	return false
}

func moderationTokens(normalized string) []string {
	return strings.FieldsFunc(normalized, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Excerpt обрезает фрагмент под колонку moderation_flags.excerpt (500 символов).
func Excerpt(raw string) string {
	const maxExcerpt = 500

	runes := []rune(strings.TrimSpace(raw))
	if len(runes) <= maxExcerpt {
		return string(runes)
	}

	return string(runes[:maxExcerpt])
}
