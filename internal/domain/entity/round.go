package entity

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain"
)

// RoundMechanic — механика раунда: как ведущий и зал играют его содержимое.
// standard — вопросы по очереди; matching — один вопрос на сопоставление;
// blitz — быстрый раунд; board_column — колонка доски в своей игре.
type RoundMechanic string

const (
	RoundMechanicStandard    RoundMechanic = "standard"
	RoundMechanicMatching    RoundMechanic = "matching"
	RoundMechanicBlitz       RoundMechanic = "blitz"
	RoundMechanicBoardColumn RoundMechanic = "board_column"
)

func (m RoundMechanic) Valid() bool {
	switch m {
	case RoundMechanicStandard, RoundMechanicMatching, RoundMechanicBlitz, RoundMechanicBoardColumn:
		return true
	default:
		return false
	}
}

// MechanicAllowed ограничивает механики типом игры: у викторины только
// стандартные раунды, у своей игры — колонки доски, у квиза — всё остальное.
func MechanicAllowed(gameType QuizGameType, mechanic RoundMechanic) bool {
	switch gameType {
	case GameTypeQuiz:
		return mechanic == RoundMechanicStandard
	case GameTypePubQuiz:
		return mechanic == RoundMechanicStandard || mechanic == RoundMechanicMatching || mechanic == RoundMechanicBlitz
	case GameTypeJeopardy:
		return mechanic == RoundMechanicBoardColumn
	default:
		return false
	}
}

// DefaultMechanic — механика раунда по умолчанию для типа игры.
func DefaultMechanic(gameType QuizGameType) RoundMechanic {
	if gameType == GameTypeJeopardy {
		return RoundMechanicBoardColumn
	}

	return RoundMechanicStandard
}

type Round struct {
	ID       uuid.UUID
	QuizID   uuid.UUID
	Title    string
	Position int
	Mechanic RoundMechanic
	// Config — произвольный JSON-конфиг раунда. Для своей игры здесь хранится сетка номиналов.
	Config []byte
	// QuestionsCount заполняется только при чтении списка — для отображения.
	QuestionsCount int
}

// PrepareRound проверяет название и механику раунда и заполняет конфигурацию по умолчанию.
func PrepareRound(r Round) (Round, error) {
	r.Title = strings.TrimSpace(r.Title)
	if n := utf8.RuneCountInString(r.Title); n < 1 || n > 100 {
		return Round{}, domain.FieldErrorf("title", "invalid", "title must be 1 to 100 characters")
	}

	if !r.Mechanic.Valid() {
		return Round{}, domain.FieldErrorf("mechanic", "invalid", "mechanic must be standard, matching, blitz or board_column")
	}

	if len(r.Config) == 0 {
		r.Config = []byte("{}")
	}

	return r, nil
}
