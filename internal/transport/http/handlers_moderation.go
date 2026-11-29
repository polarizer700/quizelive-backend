package adminhttp

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/polarizer700/quizelive-backend/internal/domain/entity"
	"github.com/polarizer700/quizelive-backend/internal/transport/http/openapi"
)

func toStopWord(word entity.StopWord) openapi.StopWord {
	return openapi.StopWord{
		Id:        openapi_types.UUID(word.ID),
		Word:      word.Word,
		CreatedAt: word.CreatedAt,
	}
}

func toModerationFlag(flag entity.ModerationFlag) openapi.ModerationFlag {
	out := openapi.ModerationFlag{
		Id:             openapi_types.UUID(flag.ID),
		StopWord:       flag.StopWord,
		QuizId:         openapi_types.UUID(flag.QuizID),
		QuizTitle:      flag.QuizTitle,
		Field:          openapi.ModerationField(flag.Field),
		Excerpt:        flag.Excerpt,
		Status:         openapi.ModerationFlagStatus(flag.Status),
		CreatedAt:      flag.CreatedAt,
		FixDeadline:    flag.FixDeadline,
		QuestionHidden: flag.QuestionHidden,
	}

	if flag.QuestionID != nil {
		id := openapi_types.UUID(*flag.QuestionID)
		out.QuestionId = &id
	}

	if flag.ResolvedAt != nil {
		out.ResolvedAt = flag.ResolvedAt
	}

	return out
}

func toQuizModerationFlag(flag entity.ModerationFlag) openapi.QuizModerationFlag {
	out := openapi.QuizModerationFlag{
		Id:          openapi_types.UUID(flag.ID),
		StopWord:    flag.StopWord,
		Field:       openapi.ModerationField(flag.Field),
		Excerpt:     flag.Excerpt,
		FixDeadline: flag.FixDeadline,
	}

	if flag.QuestionID != nil {
		id := openapi_types.UUID(*flag.QuestionID)
		out.QuestionId = &id
	}

	return out
}

func (s *Server) ListStopWords(ctx context.Context, request openapi.ListStopWordsRequestObject) (openapi.ListStopWordsResponseObject, error) {
	limit, offset := pageArgs(request.Params.Limit, request.Params.Offset)

	search := ""
	if request.Params.Q != nil {
		search = *request.Params.Q
	}

	words, total, err := s.moderation.ListStopWords(ctx, search, limit, offset)
	if err != nil {
		return nil, err
	}

	items := make([]openapi.StopWord, 0, len(words))
	for _, word := range words {
		items = append(items, toStopWord(word))
	}

	return openapi.ListStopWords200JSONResponse{Items: items, Total: total}, nil
}

func (s *Server) CreateStopWord(ctx context.Context, request openapi.CreateStopWordRequestObject) (openapi.CreateStopWordResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	word, err := s.moderation.CreateStopWord(ctx, request.Body.Word)
	if err != nil {
		return nil, err
	}

	return openapi.CreateStopWord201JSONResponse(toStopWord(word)), nil
}

func (s *Server) DeleteStopWord(ctx context.Context, request openapi.DeleteStopWordRequestObject) (openapi.DeleteStopWordResponseObject, error) {
	if err := s.moderation.DeleteStopWord(ctx, uuidFrom(request.StopWordId)); err != nil {
		return nil, err
	}

	return openapi.DeleteStopWord204Response{}, nil
}

func (s *Server) ListModerationFlags(ctx context.Context, request openapi.ListModerationFlagsRequestObject) (openapi.ListModerationFlagsResponseObject, error) {
	limit, offset := pageArgs(request.Params.Limit, request.Params.Offset)

	statuses := make([]string, 0)
	if request.Params.Status != nil {
		for _, status := range *request.Params.Status {
			statuses = append(statuses, string(status))
		}
	}

	flags, total, err := s.moderation.ListFlags(ctx, statuses, limit, offset)
	if err != nil {
		return nil, err
	}

	items := make([]openapi.ModerationFlag, 0, len(flags))
	for _, flag := range flags {
		items = append(items, toModerationFlag(flag))
	}

	return openapi.ListModerationFlags200JSONResponse{Items: items, Total: total}, nil
}

func (s *Server) ResolveModerationFlag(ctx context.Context, request openapi.ResolveModerationFlagRequestObject) (openapi.ResolveModerationFlagResponseObject, error) {
	if request.Body == nil {
		return nil, errInvalidBody()
	}

	flag, err := s.moderation.ResolveFlag(ctx, uuidFrom(request.FlagId), string(request.Body.Status))
	if err != nil {
		return nil, err
	}

	return openapi.ResolveModerationFlag200JSONResponse(toModerationFlag(flag)), nil
}

func (s *Server) RunModerationScan(ctx context.Context, _ openapi.RunModerationScanRequestObject) (openapi.RunModerationScanResponseObject, error) {
	result, err := s.moderation.RunScanNow(ctx)
	if err != nil {
		return nil, err
	}

	return openapi.RunModerationScan200JSONResponse{
		TextsScanned: result.TextsScanned,
		FlagsNew:     result.FlagsNew,
		FlagsOpen:    result.FlagsOpen,
	}, nil
}

func (s *Server) ListQuizModerationFlags(ctx context.Context, request openapi.ListQuizModerationFlagsRequestObject) (openapi.ListQuizModerationFlagsResponseObject, error) {
	flags, err := s.moderation.ListFlagsForQuiz(ctx, uuidFrom(request.QuizId))
	if err != nil {
		return nil, err
	}

	items := make([]openapi.QuizModerationFlag, 0, len(flags))
	for _, flag := range flags {
		items = append(items, toQuizModerationFlag(flag))
	}

	return openapi.ListQuizModerationFlags200JSONResponse(items), nil
}

func (s *Server) RestoreModerationQuestion(ctx context.Context, request openapi.RestoreModerationQuestionRequestObject) (openapi.RestoreModerationQuestionResponseObject, error) {
	quizID, err := s.moderation.RestoreQuestion(ctx, uuidFrom(request.QuestionId))
	if err != nil {
		return nil, err
	}

	return openapi.RestoreModerationQuestion200JSONResponse{
		QuestionId: request.QuestionId,
		QuizId:     openapi_types.UUID(quizID),
	}, nil
}
