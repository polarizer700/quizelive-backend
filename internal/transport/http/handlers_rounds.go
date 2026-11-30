package adminhttp

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

func (s *Server) ListRounds(ctx context.Context, request openapi.ListRoundsRequestObject) (openapi.ListRoundsResponseObject, error) {
	rounds, err := s.rounds.List(ctx, uuidFrom(request.QuizId))
	if err != nil {
		return nil, err
	}

	return openapi.ListRounds200JSONResponse(toRounds(rounds)), nil
}

func (s *Server) CreateRound(ctx context.Context, request openapi.CreateRoundRequestObject) (openapi.CreateRoundResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	round, err := s.rounds.Create(ctx, uuidFrom(request.QuizId), entity.Round{
		Title:    request.Body.Title,
		Mechanic: entity.RoundMechanic(request.Body.Mechanic),
		Config:   configBytes(request.Body.Config),
	})
	if err != nil {
		return nil, err
	}

	return openapi.CreateRound201JSONResponse(toRound(round)), nil
}

func (s *Server) UpdateRound(ctx context.Context, request openapi.UpdateRoundRequestObject) (openapi.UpdateRoundResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	round, err := s.rounds.Update(ctx, uuidFrom(request.QuizId), uuidFrom(request.RoundId), entity.Round{
		Title:    request.Body.Title,
		Mechanic: entity.RoundMechanic(request.Body.Mechanic),
		Config:   configBytes(request.Body.Config),
	})
	if err != nil {
		return nil, err
	}

	return openapi.UpdateRound200JSONResponse(toRound(round)), nil
}

func (s *Server) DeleteRound(ctx context.Context, request openapi.DeleteRoundRequestObject) (openapi.DeleteRoundResponseObject, error) {
	if err := s.rounds.Delete(ctx, uuidFrom(request.QuizId), uuidFrom(request.RoundId)); err != nil {
		return nil, err
	}

	return openapi.DeleteRound204Response{}, nil
}

func (s *Server) ReorderRounds(ctx context.Context, request openapi.ReorderRoundsRequestObject) (openapi.ReorderRoundsResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	ids := make([]uuid.UUID, 0, len(request.Body.RoundIds))
	for _, id := range request.Body.RoundIds {
		ids = append(ids, uuidFrom(id))
	}

	rounds, err := s.rounds.Reorder(ctx, uuidFrom(request.QuizId), ids)
	if err != nil {
		return nil, err
	}

	return openapi.ReorderRounds200JSONResponse(toRounds(rounds)), nil
}

func configBytes(config *map[string]interface{}) []byte {
	if config == nil || len(*config) == 0 {
		return nil
	}

	data, err := json.Marshal(*config)
	if err != nil {
		return nil
	}

	return data
}
