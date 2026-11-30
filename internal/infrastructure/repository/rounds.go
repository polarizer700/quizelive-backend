package repository

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/infrastructure/repository/sqlcdb"
)

type RoundRepository struct {
	pool *pgxpool.Pool
	q    *sqlcdb.Queries
}

func NewRoundRepository(pool *pgxpool.Pool) *RoundRepository {
	return &RoundRepository{pool: pool, q: sqlcdb.New(pool)}
}

func (r *RoundRepository) Create(ctx context.Context, round entity.Round) (entity.Round, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return entity.Round{}, err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)

	position, err := q.NextRoundPosition(ctx, round.QuizID)
	if err != nil {
		return entity.Round{}, mapDB(err)
	}

	row, err := q.CreateRound(ctx, sqlcdb.CreateRoundParams{
		QuizID:   round.QuizID,
		Title:    round.Title,
		Position: position,
		Mechanic: string(round.Mechanic),
		Config:   round.Config,
	})
	if err != nil {
		return entity.Round{}, mapDB(err)
	}

	if err = tx.Commit(ctx); err != nil {
		return entity.Round{}, err
	}

	return toRound(row), nil
}

func (r *RoundRepository) Get(ctx context.Context, quizID, roundID uuid.UUID) (entity.Round, error) {
	row, err := r.q.GetRound(ctx, sqlcdb.GetRoundParams{ID: roundID, QuizID: quizID})
	if err != nil {
		return entity.Round{}, mapDB(err)
	}

	return toRound(row), nil
}

func (r *RoundRepository) ListByQuiz(ctx context.Context, quizID uuid.UUID) ([]entity.Round, error) {
	rows, err := r.q.ListRoundsByQuiz(ctx, quizID)
	if err != nil {
		return nil, mapDB(err)
	}

	out := make([]entity.Round, 0, len(rows))
	for _, row := range rows {
		out = append(out, entity.Round{
			ID:             row.ID,
			QuizID:         row.QuizID,
			Title:          row.Title,
			Position:       int(row.Position),
			Mechanic:       entity.RoundMechanic(row.Mechanic),
			Config:         row.Config,
			QuestionsCount: int(row.QuestionsCount),
		})
	}

	return out, nil
}

func (r *RoundRepository) Update(ctx context.Context, round entity.Round) (entity.Round, error) {
	row, err := r.q.UpdateRound(ctx, sqlcdb.UpdateRoundParams{
		ID:       round.ID,
		QuizID:   round.QuizID,
		Title:    round.Title,
		Mechanic: string(round.Mechanic),
		Config:   round.Config,
	})
	if err != nil {
		return entity.Round{}, mapDB(err)
	}

	return toRound(row), nil
}

func (r *RoundRepository) Delete(ctx context.Context, quizID, roundID uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)

	if _, err = q.GetRound(ctx, sqlcdb.GetRoundParams{ID: roundID, QuizID: quizID}); err != nil {
		return mapDB(err)
	}

	if err = q.DeleteQuestionsByRound(ctx, roundID); err != nil {
		return mapDB(err)
	}

	if err = q.DeleteRound(ctx, sqlcdb.DeleteRoundParams{ID: roundID, QuizID: quizID}); err != nil {
		return mapDB(err)
	}

	return tx.Commit(ctx)
}

func (r *RoundRepository) Reorder(ctx context.Context, quizID uuid.UUID, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}

	defer func() { _ = tx.Rollback(ctx) }()

	q := r.q.WithTx(tx)
	if err = q.NegateRoundPositions(ctx, quizID); err != nil {
		return mapDB(err)
	}

	for i, id := range ids {
		if err = q.SetRoundPosition(ctx, sqlcdb.SetRoundPositionParams{
			QuizID:   quizID,
			ID:       id,
			Position: int32(i + 1),
		}); err != nil {
			return mapDB(err)
		}
	}

	return tx.Commit(ctx)
}

func (r *RoundRepository) ListTitles(ctx context.Context, search string, limit int32) ([]string, error) {
	params := sqlcdb.ListRoundTitlesParams{RowLimit: limit}
	if search = strings.TrimSpace(search); search != "" {
		params.Search = &search
	}

	titles, err := r.q.ListRoundTitles(ctx, params)
	if err != nil {
		return nil, mapDB(err)
	}

	return titles, nil
}

func toRound(row sqlcdb.Round) entity.Round {
	return entity.Round{
		ID:       row.ID,
		QuizID:   row.QuizID,
		Title:    row.Title,
		Position: int(row.Position),
		Mechanic: entity.RoundMechanic(row.Mechanic),
		Config:   row.Config,
	}
}
