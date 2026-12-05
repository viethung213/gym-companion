package grpc

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect/v2"
	workoutexecutionv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/message"
	workoutexecutionv1service "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/workout_execution/v1/service/workoutexecutionv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/apperror"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/command"
	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/derror"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// GRPCHandler implements WorkoutExecutionServiceServer and AdminWorkoutExecutionServiceServer.
type GRPCHandler struct {
	workoutexecutionv1service.UnimplementedWorkoutExecutionServiceServer
	workoutexecutionv1service.UnimplementedAdminWorkoutExecutionServiceServer
	startSessionHandler          *command.StartWorkoutSessionHandler
	startScheduledSessionHandler *command.StartScheduledWorkoutSessionHandler
	logSetHandler                *command.LogWorkoutSetHandler
	completeSessionHandler       *command.CompleteWorkoutSessionHandler
	shareSessionHandler          *command.ShareWorkoutSessionHandler
	abortSessionHandler          *command.AbortWorkoutSessionHandler
	syncLogsHandler              *command.SyncWorkoutLogsHandler
	getMotionSpecQuery           *query.GetMotionSpecificationQueryHandler
	getPRsQuery                  *query.GetPersonalRecordsQueryHandler
	getErrorsQuery               *query.GetWorkoutSessionErrorsQueryHandler
	getHistoryQuery              *query.GetWorkoutHistoryQueryHandler
	getTrainingStatsQuery        *query.GetTrainingStatsQueryHandler
	getTrainingProgressQuery     *query.GetTrainingProgressQueryHandler
	getSessionDetailQuery        *query.GetWorkoutSessionDetailQueryHandler
	updateMotionSpecHandler      *command.UpdateMotionSpecificationHandler
	deleteMotionSpecHandler      *command.DeleteMotionSpecificationHandler
	listMotionSpecsQuery         *query.ListMotionSpecificationsQueryHandler
	searchMotionSpecsQuery       *query.SearchMotionSpecificationsQueryHandler
	getMotionSpecStatsQuery      *query.GetMotionSpecificationStatsQueryHandler
	getPresignedUploadURLQuery   *query.GetPresignedUploadURLQueryHandler
	patchMotionSpecAssetHandler  *command.PatchMotionSpecificationAssetHandler
	soloTrackingService          *command.SoloTrackingService
	getActiveSessionQuery        *query.GetActiveWorkoutSessionQueryHandler
}

var _ workoutexecutionv1service.WorkoutExecutionServiceServer = (*GRPCHandler)(nil)
var _ workoutexecutionv1service.AdminWorkoutExecutionServiceServer = (*GRPCHandler)(nil)

// NewGRPCHandler constructs GRPCHandler.
func NewGRPCHandler(
	startSessionHandler *command.StartWorkoutSessionHandler,
	startScheduledSessionHandler *command.StartScheduledWorkoutSessionHandler,
	logSetHandler *command.LogWorkoutSetHandler,
	completeSessionHandler *command.CompleteWorkoutSessionHandler,
	shareSessionHandler *command.ShareWorkoutSessionHandler,
	abortSessionHandler *command.AbortWorkoutSessionHandler,
	syncLogsHandler *command.SyncWorkoutLogsHandler,
	getMotionSpecQuery *query.GetMotionSpecificationQueryHandler,
	getPRsQuery *query.GetPersonalRecordsQueryHandler,
	getErrorsQuery *query.GetWorkoutSessionErrorsQueryHandler,
	getHistoryQuery *query.GetWorkoutHistoryQueryHandler,
	getSessionDetailQuery *query.GetWorkoutSessionDetailQueryHandler,
	updateMotionSpecHandler *command.UpdateMotionSpecificationHandler,
	deleteMotionSpecHandler *command.DeleteMotionSpecificationHandler,
	listMotionSpecsQuery *query.ListMotionSpecificationsQueryHandler,
	searchMotionSpecsQuery *query.SearchMotionSpecificationsQueryHandler,
	getMotionSpecStatsQuery *query.GetMotionSpecificationStatsQueryHandler,
	getPresignedUploadURLQuery *query.GetPresignedUploadURLQueryHandler,
	patchMotionSpecAssetHandler *command.PatchMotionSpecificationAssetHandler,
	soloTrackingService *command.SoloTrackingService,
	getActiveSessionQuery *query.GetActiveWorkoutSessionQueryHandler,
	getTrainingStatsQuery *query.GetTrainingStatsQueryHandler,
	getTrainingProgressQuery *query.GetTrainingProgressQueryHandler,
) *GRPCHandler {
	return &GRPCHandler{
		startSessionHandler:          startSessionHandler,
		startScheduledSessionHandler: startScheduledSessionHandler,
		logSetHandler:                logSetHandler,
		completeSessionHandler:       completeSessionHandler,
		shareSessionHandler:          shareSessionHandler,
		abortSessionHandler:          abortSessionHandler,
		syncLogsHandler:              syncLogsHandler,
		getMotionSpecQuery:           getMotionSpecQuery,
		getPRsQuery:                  getPRsQuery,
		getErrorsQuery:               getErrorsQuery,
		getHistoryQuery:              getHistoryQuery,
		getTrainingStatsQuery:        getTrainingStatsQuery,
		getTrainingProgressQuery:     getTrainingProgressQuery,
		getSessionDetailQuery:        getSessionDetailQuery,
		updateMotionSpecHandler:      updateMotionSpecHandler,
		deleteMotionSpecHandler:      deleteMotionSpecHandler,
		listMotionSpecsQuery:         listMotionSpecsQuery,
		searchMotionSpecsQuery:       searchMotionSpecsQuery,
		getMotionSpecStatsQuery:      getMotionSpecStatsQuery,
		getPresignedUploadURLQuery:   getPresignedUploadURLQuery,
		patchMotionSpecAssetHandler:  patchMotionSpecAssetHandler,
		soloTrackingService:          soloTrackingService,
		getActiveSessionQuery:        getActiveSessionQuery,
	}
}

// SoloTrackingService returns the underlying SoloTrackingService instance.
func (h *GRPCHandler) SoloTrackingService() *command.SoloTrackingService {
	return h.soloTrackingService
}

func extractUserID(ctx context.Context) (string, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err == nil && actor.UserID != "" {
		return actor.UserID, nil
	}

	return "", status.Errorf(codes.Unauthenticated, "unauthenticated request: missing or invalid JWT identity: %v", err)
}

func requireAdmin(ctx context.Context) (middleware.Actor, error) {
	actor, err := middleware.RequireAdmin(ctx)
	switch {
	case errors.Is(err, middleware.ErrForbidden):
		return middleware.Actor{}, status.Error(codes.PermissionDenied, "forbidden: admin role required")
	case err != nil:
		return middleware.Actor{}, status.Errorf(codes.Unauthenticated, "unauthenticated request: %v", err)
	}
	return actor, nil
}

func requireAdminOrCoach(ctx context.Context) (middleware.Actor, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return middleware.Actor{}, status.Errorf(codes.Unauthenticated, "unauthenticated request: %v", err)
	}
	if !actor.IsAdmin() && !strings.EqualFold(actor.Role, "Coach") {
		return middleware.Actor{}, status.Errorf(codes.PermissionDenied, "forbidden: admin or coach role required")
	}
	return actor, nil
}

func (h *GRPCHandler) StartWorkoutSession(ctx context.Context, req *workoutexecutionv1message.StartWorkoutSessionRequest) (*workoutexecutionv1message.StartWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	cmd := command.StartWorkoutSessionCommand{
		UserID: userID,
		PlanID: req.GetPlanId(),
	}

	res, err := h.startSessionHandler.Handle(ctx, cmd)
	if err != nil {
		return nil, toGRPCError("failed to start workout session", err)
	}

	return &workoutexecutionv1message.StartWorkoutSessionResponse{
		SessionId: res.SessionID,
		StartedAt: parseTimestampOrNow(res.StartedAt),
	}, nil
}

func (h *GRPCHandler) StartScheduledWorkoutSession(ctx context.Context, req *workoutexecutionv1message.StartScheduledWorkoutSessionRequest) (*workoutexecutionv1message.StartScheduledWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	cmd := command.StartScheduledWorkoutSessionCommand{
		SessionID: req.GetSessionId(),
		UserID:    userID,
	}

	res, err := h.startScheduledSessionHandler.Handle(ctx, cmd)
	if err != nil {
		return nil, toGRPCError("failed to start scheduled workout session", err)
	}

	return &workoutexecutionv1message.StartScheduledWorkoutSessionResponse{
		SessionId: res.SessionID,
		StartedAt: parseTimestampOrNow(res.StartedAt),
	}, nil
}

func (h *GRPCHandler) LogWorkoutSet(ctx context.Context, req *workoutexecutionv1message.LogWorkoutSetRequest) (*workoutexecutionv1message.LogWorkoutSetResponse, error) {
	return h.logWorkoutSet(ctx, req, nil)
}

func (h *GRPCHandler) logWorkoutSet(
	ctx context.Context,
	req *workoutexecutionv1message.LogWorkoutSetRequest,
	expectedVersion *int64,
) (*workoutexecutionv1message.LogWorkoutSetResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	reps := make([]vo.RepLog, 0, len(req.GetReps()))
	for _, r := range req.GetReps() {
		reps = append(reps, vo.NewRepLog(int(r.GetRepNumber()), r.GetRomPercentage(), r.GetErrorCodes(), r.GetJointAngles()))
	}

	cmd := command.LogWorkoutSetCommand{
		SessionID:       req.GetSessionId(),
		UserID:          userID,
		SetNumber:       int(req.GetSetNumber()),
		ExerciseID:      req.GetExerciseId(),
		TargetReps:      int(req.GetTargetReps()),
		ActualReps:      int(req.GetActualReps()),
		Weight:          req.GetWeight(),
		FormScore:       req.FormScore,
		RPE:             req.GetRpe(),
		CameraAngle:     req.GetCameraAngle(),
		Reps:            reps,
		ExpectedVersion: expectedVersion,
	}

	res, err := h.logSetHandler.Handle(ctx, cmd)
	if err != nil {
		return nil, toGRPCError("failed to log workout set", err)
	}

	return &workoutexecutionv1message.LogWorkoutSetResponse{
		SetLogId: res.SetLogID,
		Version:  res.Version,
	}, nil
}

func (h *GRPCHandler) LogWorkoutSetVersioned(
	ctx context.Context,
	req *workoutexecutionv1message.LogWorkoutSetVersionedRequest,
) (*workoutexecutionv1message.LogWorkoutSetVersionedResponse, error) {
	if _, err := extractUserID(ctx); err != nil {
		return nil, err
	}
	if req.GetSet() == nil {
		return nil, status.Error(codes.InvalidArgument, "set is required")
	}
	result, err := h.logWorkoutSet(ctx, req.GetSet(), &req.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	return &workoutexecutionv1message.LogWorkoutSetVersionedResponse{
		SetLogId: result.GetSetLogId(), Version: result.GetVersion(),
	}, nil
}

func (h *GRPCHandler) GetActiveWorkoutSession(ctx context.Context, _ *workoutexecutionv1message.GetActiveWorkoutSessionRequest) (*workoutexecutionv1message.GetActiveWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	active, err := h.getActiveSessionQuery.Handle(ctx, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch active session: %v", err)
	}
	if active == nil {
		return &workoutexecutionv1message.GetActiveWorkoutSessionResponse{}, nil
	}

	pb := &workoutexecutionv1message.ActiveWorkoutSession{
		SessionId: active.SessionID,
		PlanId:    active.PlanID,
		UpdatedAt: timestamppb.New(active.UpdatedAt),
	}
	if active.StartedAt != nil {
		pb.StartedAt = timestamppb.New(*active.StartedAt)
	}
	return &workoutexecutionv1message.GetActiveWorkoutSessionResponse{Session: pb}, nil
}

func (h *GRPCHandler) AbortWorkoutSession(ctx context.Context, req *workoutexecutionv1message.AbortWorkoutSessionRequest) (*workoutexecutionv1message.AbortWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	cmd := command.AbortWorkoutSessionCommand{
		SessionID: req.GetSessionId(),
		UserID:    userID,
		Reason:    req.GetReason(),
	}

	res, err := h.abortSessionHandler.Handle(ctx, cmd)
	if err != nil {
		return nil, toGRPCError("failed to abort workout session", err)
	}

	return &workoutexecutionv1message.AbortWorkoutSessionResponse{
		SessionId: res.SessionID,
		AbortedAt: parseTimestampOrNow(res.AbortedAt),
	}, nil
}

func (h *GRPCHandler) CompleteWorkoutSession(ctx context.Context, req *workoutexecutionv1message.CompleteWorkoutSessionRequest) (*workoutexecutionv1message.CompleteWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	var weightUpdate *float32
	if req.WeightUpdateKg != nil {
		w := req.GetWeightUpdateKg()
		weightUpdate = &w
	}

	cmd := command.CompleteWorkoutSessionCommand{
		SessionID:       req.GetSessionId(),
		UserID:          userID,
		ConfirmOverload: req.GetConfirmOverload(),
		WeightUpdateKg:  weightUpdate,
	}

	res, err := h.completeSessionHandler.Handle(ctx, cmd)
	if err != nil {
		if errors.Is(err, derror.ErrOverloadConfirmationRequired) {
			const key, reason = "fitai-error-reason", "overload-confirmation-required"
			if info, ok := connect.CallInfoForServerContext(ctx); ok {
				info.ResponseTrailer().Set(key, reason)
			} else {
				_ = grpc.SetTrailer(ctx, metadata.Pairs(key, reason))
			}
		}
		return nil, toGRPCError("failed to complete workout session", err)
	}

	return &workoutexecutionv1message.CompleteWorkoutSessionResponse{
		SessionId:        res.SessionID,
		CompletedAt:      parseTimestampOrNow(res.CompletedAt),
		TotalSets:        int32(res.TotalSets),
		TotalVolume:      res.TotalVolume,
		AverageFormScore: res.AverageFormScore,
		AverageRpe:       res.AverageRPE,
	}, nil
}

func (h *GRPCHandler) ShareWorkoutSession(ctx context.Context, req *workoutexecutionv1message.ShareWorkoutSessionRequest) (*workoutexecutionv1message.ShareWorkoutSessionResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	if req == nil || req.GetSessionId() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "session_id is required")
	}

	cmd := command.ShareWorkoutSessionCommand{
		SessionID:  req.GetSessionId(),
		UserID:     userID,
		Caption:    req.GetCaption(),
		MediaURLs:  req.GetMediaUrls(),
		Visibility: req.GetVisibility(),
	}

	res, err := h.shareSessionHandler.Handle(ctx, cmd)
	if err != nil {
		return nil, toGRPCError("failed to share workout session", err)
	}

	return &workoutexecutionv1message.ShareWorkoutSessionResponse{
		SessionId: res.SessionID,
		IsShared:  res.IsShared,
		SharedAt:  timestamppb.New(res.SharedAt),
	}, nil
}

func (h *GRPCHandler) SyncWorkoutLogs(ctx context.Context, req *workoutexecutionv1message.SyncWorkoutLogsRequest) (*workoutexecutionv1message.SyncWorkoutLogsResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	errorsDTO := make([]command.ErrorLogDTO, 0, len(req.GetErrors()))
	for _, e := range req.GetErrors() {
		var ts timestamppb.Timestamp
		if e.GetTimestamp() != nil {
			ts = *e.GetTimestamp()
		}
		errorsDTO = append(errorsDTO, command.ErrorLogDTO{
			ErrorCode:  e.GetErrorCode(),
			Severity:   e.GetSeverity(),
			Timestamp:  ts.AsTime(),
			SetNumber:  int(e.GetSetNumber()),
			RepNumber:  int(e.GetRepNumber()),
			ExerciseID: e.GetExerciseId(),
		})
	}

	cmd := command.SyncWorkoutLogsCommand{
		SessionID: req.GetSessionId(),
		UserID:    userID,
		Errors:    errorsDTO,
	}

	if err := h.syncLogsHandler.Handle(ctx, cmd); err != nil {
		return nil, toGRPCError("failed to sync logs", err)
	}

	return &workoutexecutionv1message.SyncWorkoutLogsResponse{}, nil
}

func (h *GRPCHandler) GetMotionSpecification(ctx context.Context, req *workoutexecutionv1message.GetMotionSpecificationRequest) (*workoutexecutionv1message.GetMotionSpecificationResponse, error) {
	spec, err := h.getMotionSpecQuery.Handle(ctx, req.GetExerciseId(), req.GetCoachPersonality())
	if err != nil {
		return nil, status.Errorf(codes.NotFound, "motion spec not found: %v", err)
	}

	return &workoutexecutionv1message.GetMotionSpecificationResponse{
		ExerciseId:             spec.ExerciseID,
		ExerciseName:           spec.ExerciseName,
		OnnxPoseUrl:            spec.OnnxPoseURL,
		OnnxReidUrl:            spec.OnnxReidURL,
		LocalRulesUrl:          spec.LocalRulesURL,
		DialogueEngineUrl:      spec.DialogueEngineURL,
		RecommendedCameraAngle: spec.RecommendedCameraAngle,
	}, nil
}

func (h *GRPCHandler) GetPersonalRecords(ctx context.Context, req *workoutexecutionv1message.GetPersonalRecordsRequest) (*workoutexecutionv1message.GetPersonalRecordsResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	records, err := h.getPRsQuery.Handle(ctx, userID, req.GetExerciseIds())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch PRs: %v", err)
	}

	pbRecords := make([]*workoutexecutionv1message.PersonalRecord, len(records))
	for i, r := range records {
		pbRecords[i] = &workoutexecutionv1message.PersonalRecord{
			ExerciseId: r.ExerciseID(),
			OneRepMax:  r.OneRepMax(),
			Weight:     r.Weight(),
			Reps:       int32(r.Reps()),
			AchievedAt: timestamppb.New(r.AchievedAt()),
		}
	}

	return &workoutexecutionv1message.GetPersonalRecordsResponse{
		Records: pbRecords,
	}, nil
}

func (h *GRPCHandler) GetWorkoutSessionErrors(ctx context.Context, req *workoutexecutionv1message.GetWorkoutSessionErrorsRequest) (*workoutexecutionv1message.GetWorkoutSessionErrorsResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	errs, err := h.getErrorsQuery.Handle(ctx, req.GetSessionId(), userID)
	if err != nil {
		return nil, toGRPCError("failed to fetch session errors", err)
	}

	pbErrors := make([]*workoutexecutionv1message.ErrorLog, len(errs))
	for i, e := range errs {
		pbErrors[i] = &workoutexecutionv1message.ErrorLog{
			ErrorCode:  e.ErrorCode,
			Severity:   e.Severity,
			Timestamp:  timestamppb.New(e.Timestamp),
			SetNumber:  int32(e.SetNumber),
			RepNumber:  int32(e.RepNumber),
			ExerciseId: e.ExerciseID,
		}
	}

	return &workoutexecutionv1message.GetWorkoutSessionErrorsResponse{
		SessionId: req.GetSessionId(),
		Errors:    pbErrors,
	}, nil
}

func (h *GRPCHandler) GetWorkoutHistory(ctx context.Context, req *workoutexecutionv1message.GetWorkoutHistoryRequest) (*workoutexecutionv1message.GetWorkoutHistoryResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	sessions, err := h.getHistoryQuery.Handle(ctx, userID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch workout history: %v", err)
	}

	pbSessions := make([]*workoutexecutionv1message.WorkoutSessionSummary, len(sessions))
	for i, s := range sessions {
		summary := s.CalculateSummary()
		var sessionDate time.Time
		if s.StartedAt() != nil {
			sessionDate = *s.StartedAt()
		} else {
			sessionDate = s.CreatedAt()
		}

		pbSessions[i] = &workoutexecutionv1message.WorkoutSessionSummary{
			SessionId:        s.ID(),
			Date:             timestamppb.New(sessionDate),
			TotalSets:        int32(summary.TotalSets),
			TotalVolume:      summary.TotalVolume,
			AverageFormScore: summary.AverageFormScore,
		}
	}

	return &workoutexecutionv1message.GetWorkoutHistoryResponse{
		Sessions: pbSessions,
	}, nil
}

func (h *GRPCHandler) GetWorkoutSessionDetail(ctx context.Context, req *workoutexecutionv1message.GetWorkoutSessionDetailRequest) (*workoutexecutionv1message.GetWorkoutSessionDetailResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	sessionID := req.GetSessionId()
	if sessionID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "session_id is required")
	}

	session, err := h.getSessionDetailQuery.Handle(ctx, sessionID, userID)
	if err != nil {
		if errors.Is(err, derror.ErrForbidden) {
			return nil, status.Errorf(codes.PermissionDenied, "access to workout session denied: %v", err)
		}
		if errors.Is(err, derror.ErrWorkoutSessionNotFound) {
			return nil, status.Errorf(codes.NotFound, "workout session not found: %v", err)
		}
		return nil, toGRPCError("failed to get workout session detail", err)
	}

	summary := session.CalculateSummary()
	rawSets := session.Sets()
	pbSets := make([]*workoutexecutionv1message.WorkoutSetDetail, len(rawSets))
	for i, set := range rawSets {
		pbReps := make([]*workoutexecutionv1message.RepLog, len(set.Reps))
		for j, rep := range set.Reps {
			pbReps[j] = &workoutexecutionv1message.RepLog{
				RepNumber:     int32(rep.RepNumber),
				RomPercentage: rep.ROMPercentage,
				ErrorCodes:    rep.GetErrorCodes(),
				JointAngles:   rep.GetJointAngles(),
			}
		}

		pbSets[i] = &workoutexecutionv1message.WorkoutSetDetail{
			Id:          set.ID,
			SetNumber:   int32(set.SetNumber),
			ExerciseId:  set.ExerciseID,
			TargetReps:  int32(set.TargetReps),
			ActualReps:  int32(set.ActualReps),
			Weight:      set.Weight,
			FormScore:   set.FormScore,
			Rpe:         set.RPE,
			CameraAngle: set.CameraAngle,
			Reps:        pbReps,
			Version:     set.Version,
		}
	}

	rawErrors := session.Errors()
	pbErrors := make([]*workoutexecutionv1message.ErrorLog, len(rawErrors))
	for i, errItem := range rawErrors {
		pbErrors[i] = &workoutexecutionv1message.ErrorLog{
			ErrorCode:  errItem.ErrorCode,
			Severity:   errItem.Severity,
			Timestamp:  timestamppb.New(errItem.Timestamp),
			SetNumber:  int32(errItem.SetNumber),
			RepNumber:  int32(errItem.RepNumber),
			ExerciseId: errItem.ExerciseID,
		}
	}

	var scheduledAt, startedAt, endedAt *timestamppb.Timestamp
	if session.ScheduledAt() != nil {
		scheduledAt = timestamppb.New(*session.ScheduledAt())
	}
	if session.StartedAt() != nil {
		startedAt = timestamppb.New(*session.StartedAt())
	}
	if session.EndedAt() != nil {
		endedAt = timestamppb.New(*session.EndedAt())
	}

	var avgRPE *float32
	if summary.AverageRPE > 0 {
		avgRPE = &summary.AverageRPE
	}

	return &workoutexecutionv1message.GetWorkoutSessionDetailResponse{
		RetryAllowed:     h.getSessionDetailQuery.RetryAllowed(ctx, session),
		SessionId:        session.ID(),
		UserId:           session.UserID(),
		PlanId:           session.PlanID(),
		Status:           session.Status().String(),
		ScheduledAt:      scheduledAt,
		StartedAt:        startedAt,
		EndedAt:          endedAt,
		TotalSets:        int32(summary.TotalSets),
		TotalVolume:      summary.TotalVolume,
		AverageFormScore: summary.AverageFormScore,
		AverageRpe:       avgRPE,
		Sets:             pbSets,
		Errors:           pbErrors,
	}, nil
}

func (h *GRPCHandler) AdminGetPersonalRecords(ctx context.Context, req *workoutexecutionv1message.AdminGetPersonalRecordsRequest) (*workoutexecutionv1message.AdminGetPersonalRecordsResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	userID := req.GetUserId()
	if userID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "user_id is required for admin lookup")
	}

	records, err := h.getPRsQuery.Handle(ctx, userID, req.GetExerciseIds())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch user PRs: %v", err)
	}

	pbRecords := make([]*workoutexecutionv1message.PersonalRecord, len(records))
	for i, r := range records {
		pbRecords[i] = &workoutexecutionv1message.PersonalRecord{
			ExerciseId: r.ExerciseID(),
			OneRepMax:  r.OneRepMax(),
			Weight:     r.Weight(),
			Reps:       int32(r.Reps()),
			AchievedAt: timestamppb.New(r.AchievedAt()),
		}
	}

	return &workoutexecutionv1message.AdminGetPersonalRecordsResponse{
		Records: pbRecords,
	}, nil
}

func (h *GRPCHandler) AdminGetWorkoutHistory(ctx context.Context, req *workoutexecutionv1message.AdminGetWorkoutHistoryRequest) (*workoutexecutionv1message.AdminGetWorkoutHistoryResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	userID := req.GetUserId()
	if userID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "user_id is required for admin lookup")
	}

	sessions, err := h.getHistoryQuery.Handle(ctx, userID, int(req.GetLimit()), int(req.GetOffset()))
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch user workout history: %v", err)
	}

	pbSessions := make([]*workoutexecutionv1message.WorkoutSessionSummary, len(sessions))
	for i, s := range sessions {
		summary := s.CalculateSummary()
		var sessionDate time.Time
		if s.StartedAt() != nil {
			sessionDate = *s.StartedAt()
		} else {
			sessionDate = s.CreatedAt()
		}

		pbSessions[i] = &workoutexecutionv1message.WorkoutSessionSummary{
			SessionId:        s.ID(),
			Date:             timestamppb.New(sessionDate),
			TotalSets:        int32(summary.TotalSets),
			TotalVolume:      summary.TotalVolume,
			AverageFormScore: summary.AverageFormScore,
		}
	}

	return &workoutexecutionv1message.AdminGetWorkoutHistoryResponse{
		Sessions: pbSessions,
	}, nil
}

// AdminGetTrainingStats returns workout counts per exercise and daily session counts by status.
func (h *GRPCHandler) AdminGetTrainingStats(
	ctx context.Context, req *workoutexecutionv1message.AdminGetTrainingStatsRequest,
) (*workoutexecutionv1message.AdminGetTrainingStatsResponse, error) {
	if _, err := requireAdmin(ctx); err != nil {
		return nil, err
	}

	stats, err := h.getTrainingStatsQuery.Handle(ctx, int(req.GetRangeDays()))
	switch {
	case errors.Is(err, apperror.ErrInvalidInput):
		return nil, toGRPCError("get training statistics", err)
	case errors.Is(err, context.Canceled):
		return nil, status.FromContextError(context.Canceled).Err()
	case errors.Is(err, context.DeadlineExceeded):
		slog.WarnContext(ctx, "training statistics read timed out", "error", err)
		return nil, status.FromContextError(context.DeadlineExceeded).Err()
	case err != nil:
		slog.ErrorContext(ctx, "training statistics read failed", "error", err)
		return nil, status.Error(codes.Internal, "could not read training statistics")
	}

	res := &workoutexecutionv1message.AdminGetTrainingStatsResponse{
		GeneratedAt:  timestamppb.New(stats.GeneratedAt),
		TopExercises: make([]*workoutexecutionv1message.TrainingExerciseStats, 0, len(stats.TopExercises)),
		Days:         make([]*workoutexecutionv1message.TrainingDayStats, 0, len(stats.Days)),
	}
	for _, exercise := range stats.TopExercises {
		res.TopExercises = append(res.TopExercises, &workoutexecutionv1message.TrainingExerciseStats{
			ExerciseId: exercise.ExerciseID, WorkoutCount: exercise.WorkoutCount,
		})
	}
	for _, day := range stats.Days {
		res.Days = append(res.Days, &workoutexecutionv1message.TrainingDayStats{
			Date: day.Date, Completed: day.Completed, Aborted: day.Aborted,
			Anomalous: day.Anomalous, InProgress: day.InProgress,
		})
	}
	return res, nil
}

// GetTrainingProgress returns the caller's weekly sessions, sets per muscle,
// strength trends and lifetime totals.
func (h *GRPCHandler) GetTrainingProgress(
	ctx context.Context, req *workoutexecutionv1message.GetTrainingProgressRequest,
) (*workoutexecutionv1message.GetTrainingProgressResponse, error) {
	userID, err := extractUserID(ctx)
	if err != nil {
		return nil, err
	}

	progress, err := h.getTrainingProgressQuery.Handle(ctx, userID, int(req.GetWeeks()))
	switch {
	case errors.Is(err, apperror.ErrInvalidInput):
		return nil, toGRPCError("get training progress", err)
	case errors.Is(err, context.Canceled):
		return nil, status.FromContextError(context.Canceled).Err()
	case errors.Is(err, context.DeadlineExceeded):
		slog.WarnContext(ctx, "training progress read timed out", "error", err)
		return nil, status.FromContextError(context.DeadlineExceeded).Err()
	case errors.Is(err, apperror.ErrUserProfileUnavailable):
		slog.WarnContext(ctx, "training progress time zone unavailable", "error", err)
		return nil, status.Error(codes.Unavailable, "could not read the profile time zone")
	case err != nil:
		slog.ErrorContext(ctx, "training progress read failed", "error", err)
		return nil, status.Error(codes.Internal, "could not read training progress")
	}

	res := &workoutexecutionv1message.GetTrainingProgressResponse{
		Weeks:                      make([]*workoutexecutionv1message.TrainingProgressWeek, 0, len(progress.Weeks)),
		Strength:                   make([]*workoutexecutionv1message.ExerciseStrengthTrend, 0, len(progress.Strength)),
		LifetimeSessions:           progress.LifetimeSessions,
		LifetimeVolumeKg:           progress.LifetimeVolumeKg,
		ExerciseDetailsUnavailable: progress.ExerciseDetailsUnavailable,
	}
	for _, week := range progress.Weeks {
		pbWeek := &workoutexecutionv1message.TrainingProgressWeek{
			WeekStart: week.WeekStart, Sessions: week.Sessions, Sets: week.Sets, Minutes: week.Minutes,
			MuscleSets: make([]*workoutexecutionv1message.MuscleGroupSets, 0, len(week.MuscleSets)),
		}
		for _, muscle := range week.MuscleSets {
			pbWeek.MuscleSets = append(pbWeek.MuscleSets, &workoutexecutionv1message.MuscleGroupSets{
				MuscleGroup: muscle.MuscleGroup, Sets: muscle.Sets,
			})
		}
		res.Weeks = append(res.Weeks, pbWeek)
	}
	for _, exercise := range progress.Strength {
		trend := &workoutexecutionv1message.ExerciseStrengthTrend{
			ExerciseId: exercise.ExerciseID,
			Points:     make([]*workoutexecutionv1message.StrengthPoint, 0, len(exercise.Points)),
		}
		for _, point := range exercise.Points {
			trend.Points = append(trend.Points, &workoutexecutionv1message.StrengthPoint{
				WeekStart: point.WeekStart, BestEstimatedOneRepMaxKg: point.BestOneRepMaxKg,
			})
		}
		res.Strength = append(res.Strength, trend)
	}
	return res, nil
}

// GetPresignedUploadURL generates a presigned URL allowing the Client to upload files directly to Cloud Storage.
func (h *GRPCHandler) GetPresignedUploadURL(ctx context.Context, req *workoutexecutionv1message.GetPresignedUploadURLRequest) (*workoutexecutionv1message.GetPresignedUploadURLResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	if req == nil || req.GetFileName() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "file_name is required")
	}

	res, err := h.getPresignedUploadURLQuery.Handle(ctx, query.GetPresignedUploadURLQuery{
		FileName:    req.GetFileName(),
		ContentType: req.GetContentType(),
	})
	if err != nil {
		return nil, toGRPCError("GetPresignedUploadURL failed", err)
	}

	return &workoutexecutionv1message.GetPresignedUploadURLResponse{
		UploadUrl: res.UploadURL,
		FileUrl:   res.FileURL,
		FileName:  res.FileName,
	}, nil
}

// UpdateMotionSpecification updates motion specification files/rules for an exercise.
func (h *GRPCHandler) UpdateMotionSpecification(ctx context.Context, req *workoutexecutionv1message.UpdateMotionSpecificationRequest) (*workoutexecutionv1message.UpdateMotionSpecificationResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	if req == nil || req.GetExerciseId() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "exercise_id is required")
	}

	spec, err := h.updateMotionSpecHandler.Handle(ctx, command.UpdateMotionSpecificationCommand{
		ExerciseID:             req.GetExerciseId(),
		OnnxPoseURL:            req.GetOnnxPoseUrl(),
		OnnxReidURL:            req.GetOnnxReidUrl(),
		LocalRulesURL:          req.GetLocalRulesUrl(),
		DialogueEngineURL:      req.GetDialogueEngineUrl(),
		RecommendedCameraAngle: req.GetRecommendedCameraAngle(),
	})
	if err != nil {
		return nil, toGRPCError("UpdateMotionSpecification failed", err)
	}

	return &workoutexecutionv1message.UpdateMotionSpecificationResponse{
		ExerciseId: spec.ExerciseID(),
		UpdatedAt:  timestamppb.New(spec.UpdatedAt()),
		IsReady:    spec.IsComplete(),
	}, nil
}

// PatchMotionSpecificationAsset updates partial JSON contents of pose rules or dialogue config on S3.
func (h *GRPCHandler) PatchMotionSpecificationAsset(ctx context.Context, req *workoutexecutionv1message.PatchMotionSpecificationAssetRequest) (*workoutexecutionv1message.PatchMotionSpecificationAssetResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	if req == nil || req.GetExerciseId() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "exercise_id is required")
	}

	assetTypeStr := req.GetAssetType().String()

	res, err := h.patchMotionSpecAssetHandler.Handle(ctx, command.PatchMotionSpecificationAssetCommand{
		ExerciseID: req.GetExerciseId(),
		AssetType:  assetTypeStr,
		PatchJSON:  req.GetPatchJson(),
		DeleteKeys: req.GetDeleteKeys(),
	})
	if err != nil {
		return nil, toGRPCError("PatchMotionSpecificationAsset failed", err)
	}

	return &workoutexecutionv1message.PatchMotionSpecificationAssetResponse{
		ExerciseId: res.ExerciseID,
		AssetType:  req.GetAssetType(),
		FileUrl:    res.FileURL,
		UpdatedAt:  timestamppb.New(res.Spec.UpdatedAt()),
	}, nil
}

// DeleteMotionSpecification deletes a MotionSpecification.
func (h *GRPCHandler) DeleteMotionSpecification(ctx context.Context, req *workoutexecutionv1message.DeleteMotionSpecificationRequest) (*workoutexecutionv1message.DeleteMotionSpecificationResponse, error) {
	if _, err := requireAdminOrCoach(ctx); err != nil {
		return nil, err
	}

	if req == nil || req.GetExerciseId() == "" {
		return nil, status.Errorf(codes.InvalidArgument, "exercise_id is required")
	}

	err := h.deleteMotionSpecHandler.Handle(ctx, command.DeleteMotionSpecificationCommand{
		ExerciseID: req.GetExerciseId(),
	})
	if err != nil {
		return nil, toGRPCError("DeleteMotionSpecification failed", err)
	}

	return &workoutexecutionv1message.DeleteMotionSpecificationResponse{
		ExerciseId: req.GetExerciseId(),
		Success:    true,
	}, nil
}

// motionSpecPage reads the one-based page number sent as page_token; empty means the first page.
func motionSpecPage(token string) (int, error) {
	if token == "" {
		return 1, nil
	}
	page, err := strconv.ParseInt(token, 10, 32)
	if err != nil || page < 1 {
		return 0, status.Error(codes.InvalidArgument, "invalid motion specification page token")
	}
	return int(page), nil
}

// motionSpecPageToken encodes the next page number; 0 (no next page) becomes an empty token.
func motionSpecPageToken(page int) string {
	if page == 0 {
		return ""
	}
	return strconv.Itoa(page)
}

// ListMotionSpecifications lists configured MotionSpecifications with pagination.
func (h *GRPCHandler) ListMotionSpecifications(ctx context.Context, req *workoutexecutionv1message.ListMotionSpecificationsRequest) (*workoutexecutionv1message.ListMotionSpecificationsResponse, error) {
	page, err := motionSpecPage(req.GetPageToken())
	if err != nil {
		return nil, err
	}

	res, err := h.listMotionSpecsQuery.Handle(ctx, query.ListMotionSpecificationsQuery{
		Page:     page,
		PageSize: int(req.GetPageSize()),
	})
	if err != nil {
		return nil, toGRPCError("ListMotionSpecifications failed", err)
	}

	pbList := make([]*workoutexecutionv1message.GetMotionSpecificationResponse, len(res.Items))
	for i, s := range res.Items {
		pbList[i] = &workoutexecutionv1message.GetMotionSpecificationResponse{
			ExerciseId:             s.ExerciseID(),
			ExerciseName:           s.ExerciseName(),
			OnnxPoseUrl:            s.OnnxPoseURL(),
			OnnxReidUrl:            s.OnnxReidURL(),
			LocalRulesUrl:          s.LocalRulesURL(),
			DialogueEngineUrl:      s.DialogueEngineURL(),
			RecommendedCameraAngle: s.RecommendedCameraAngle(),
		}
	}

	return &workoutexecutionv1message.ListMotionSpecificationsResponse{
		MotionSpecifications: pbList,
		TotalCount:           int32(res.TotalCount),
		NextPageToken:        motionSpecPageToken(res.NextPage),
	}, nil
}

// SearchMotionSpecifications searches configured MotionSpecifications by exercise name.
func (h *GRPCHandler) SearchMotionSpecifications(ctx context.Context, req *workoutexecutionv1message.SearchMotionSpecificationsRequest) (*workoutexecutionv1message.SearchMotionSpecificationsResponse, error) {
	page, err := motionSpecPage(req.GetPageToken())
	if err != nil {
		return nil, err
	}

	res, err := h.searchMotionSpecsQuery.Handle(ctx, query.SearchMotionSpecificationsQuery{
		Keyword:  req.GetKeyword(),
		Page:     page,
		PageSize: int(req.GetPageSize()),
	})
	if err != nil {
		return nil, toGRPCError("SearchMotionSpecifications failed", err)
	}

	pbList := make([]*workoutexecutionv1message.GetMotionSpecificationResponse, len(res.Items))
	for i, s := range res.Items {
		pbList[i] = &workoutexecutionv1message.GetMotionSpecificationResponse{
			ExerciseId:             s.ExerciseID(),
			ExerciseName:           s.ExerciseName(),
			OnnxPoseUrl:            s.OnnxPoseURL(),
			OnnxReidUrl:            s.OnnxReidURL(),
			LocalRulesUrl:          s.LocalRulesURL(),
			DialogueEngineUrl:      s.DialogueEngineURL(),
			RecommendedCameraAngle: s.RecommendedCameraAngle(),
		}
	}

	return &workoutexecutionv1message.SearchMotionSpecificationsResponse{
		MotionSpecifications: pbList,
		TotalCount:           int32(res.TotalCount),
		NextPageToken:        motionSpecPageToken(res.NextPage),
	}, nil
}

// GetMotionSpecificationStats returns aggregate counts for motion specifications.
func (h *GRPCHandler) GetMotionSpecificationStats(ctx context.Context, req *workoutexecutionv1message.GetMotionSpecificationStatsRequest) (*workoutexecutionv1message.GetMotionSpecificationStatsResponse, error) {
	res, err := h.getMotionSpecStatsQuery.Handle(ctx)
	if err != nil {
		return nil, toGRPCError("GetMotionSpecificationStats failed", err)
	}

	return &workoutexecutionv1message.GetMotionSpecificationStatsResponse{
		TotalExercises:   int32(res.TotalExercises),
		ActivePoseRules:  int32(res.ActivePoseRules),
		ActiveVoiceFiles: int32(res.ActiveVoiceFiles),
		ReadyAiSpecs:     int32(res.ReadyAiSpecs),
	}, nil
}

// parseTimestampOrNow parses an RFC3339 string into a Protobuf Timestamp, defaulting to Now() if empty or invalid.
func parseTimestampOrNow(timeStr string) *timestamppb.Timestamp {
	if timeStr != "" {
		if t, err := time.Parse(time.RFC3339, timeStr); err == nil {
			return timestamppb.New(t)
		}
	}
	return timestamppb.Now()
}

// toGRPCError maps known domain and application errors to the appropriate
// gRPC status code. Unknown errors fall back to codes.Internal.
func toGRPCError(msg string, err error) error {
	switch {
	// 404 Not Found
	case errors.Is(err, derror.ErrWorkoutSessionNotFound),
		errors.Is(err, apperror.ErrDailyPlanNotFound),
		errors.Is(err, derror.ErrMotionSpecNotFound),
		errors.Is(err, derror.ErrPersonalRecordNotFound):
		return status.Errorf(codes.NotFound, "%s: %v", msg, err)
	case errors.Is(err, apperror.ErrDailyPlanUnavailable):
		return status.Errorf(codes.Unavailable, "%s: %v", msg, err)
	case errors.Is(err, apperror.ErrPlanAlreadyUsed):
		return status.Errorf(codes.AlreadyExists, "%s: %v", msg, err)

	// 400 Bad Request / Invalid Argument
	case errors.Is(err, apperror.ErrInvalidInput),
		errors.Is(err, derror.ErrInvalidInput),
		errors.Is(err, derror.ErrInvalidSetNumber),
		errors.Is(err, derror.ErrInvalidRepsOrWeight),
		errors.Is(err, derror.ErrInvalidROM):
		return status.Errorf(codes.InvalidArgument, "%s: %v", msg, err)

	case errors.Is(err, derror.ErrSetVersionConflict):
		return status.Errorf(codes.Aborted, "%s: %v", msg, err)

	// 403 Forbidden / Permission Denied
	case errors.Is(err, derror.ErrForbidden):
		return status.Errorf(codes.PermissionDenied, "%s: %v", msg, err)

	// 409 Failed Precondition — session lifecycle violations
	case errors.Is(err, derror.ErrSessionNotInProgress),
		errors.Is(err, derror.ErrSessionAlreadyCompleted),
		errors.Is(err, derror.ErrSessionAlreadyAborted),
		errors.Is(err, derror.ErrActiveSessionAlreadyExists),
		errors.Is(err, derror.ErrAnomalousSessionTimeout),
		errors.Is(err, derror.ErrSessionAlreadyShared),
		errors.Is(err, derror.ErrSessionNotCompleted):
		return status.Errorf(codes.FailedPrecondition, "%s: %v", msg, err)

	// 400 Overload confirmation required — client must explicitly confirm
	case errors.Is(err, derror.ErrOverloadConfirmationRequired):
		return status.Errorf(codes.FailedPrecondition, "%s: %v", msg, err)

	// 500 Internal — infrastructure / unknown errors
	default:
		return status.Errorf(codes.Internal, "%s: %v", msg, err)
	}
}

// StreamSoloMatchTracking handles bi-directional gRPC streaming for solo challenge tracking.
func (h *GRPCHandler) StreamSoloMatchTracking(
	stream workoutexecutionv1service.WorkoutExecutionService_StreamSoloMatchTrackingServer,
) error {
	return runSoloMatchTrackingLoop(stream.Context(), stream, h.soloTrackingService, grpcStreamErrorFactory{})
}

// --- ConnectRPC Adapter ---

type ConnectWorkoutExecutionHandler struct {
	grpcHandler *GRPCHandler
}

var _ workoutexecutionv1serviceconnect.WorkoutExecutionServiceHandler = (*ConnectWorkoutExecutionHandler)(nil)
var _ workoutexecutionv1serviceconnect.AdminWorkoutExecutionServiceHandler = (*ConnectWorkoutExecutionHandler)(nil)

func NewConnectWorkoutExecutionHandler(grpcHandler *GRPCHandler) *ConnectWorkoutExecutionHandler {
	return &ConnectWorkoutExecutionHandler{grpcHandler: grpcHandler}
}

func (c *ConnectWorkoutExecutionHandler) StartWorkoutSession(ctx context.Context, req *workoutexecutionv1message.StartWorkoutSessionRequest) (*workoutexecutionv1message.StartWorkoutSessionResponse, error) {
	res, err := c.grpcHandler.StartWorkoutSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) StartScheduledWorkoutSession(ctx context.Context, req *workoutexecutionv1message.StartScheduledWorkoutSessionRequest) (*workoutexecutionv1message.StartScheduledWorkoutSessionResponse, error) {
	res, err := c.grpcHandler.StartScheduledWorkoutSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) LogWorkoutSet(ctx context.Context, req *workoutexecutionv1message.LogWorkoutSetRequest) (*workoutexecutionv1message.LogWorkoutSetResponse, error) {
	res, err := c.grpcHandler.LogWorkoutSet(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) LogWorkoutSetVersioned(
	ctx context.Context,
	req *workoutexecutionv1message.LogWorkoutSetVersionedRequest,
) (*workoutexecutionv1message.LogWorkoutSetVersionedResponse, error) {
	return c.grpcHandler.LogWorkoutSetVersioned(ctx, req)
}

func (c *ConnectWorkoutExecutionHandler) CompleteWorkoutSession(ctx context.Context, req *workoutexecutionv1message.CompleteWorkoutSessionRequest) (*workoutexecutionv1message.CompleteWorkoutSessionResponse, error) {
	res, err := c.grpcHandler.CompleteWorkoutSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) ShareWorkoutSession(ctx context.Context, req *workoutexecutionv1message.ShareWorkoutSessionRequest) (*workoutexecutionv1message.ShareWorkoutSessionResponse, error) {
	res, err := c.grpcHandler.ShareWorkoutSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) AbortWorkoutSession(ctx context.Context, req *workoutexecutionv1message.AbortWorkoutSessionRequest) (*workoutexecutionv1message.AbortWorkoutSessionResponse, error) {
	res, err := c.grpcHandler.AbortWorkoutSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetActiveWorkoutSession(ctx context.Context, req *workoutexecutionv1message.GetActiveWorkoutSessionRequest) (*workoutexecutionv1message.GetActiveWorkoutSessionResponse, error) {
	return c.grpcHandler.GetActiveWorkoutSession(ctx, req)
}

func (c *ConnectWorkoutExecutionHandler) SyncWorkoutLogs(ctx context.Context, req *workoutexecutionv1message.SyncWorkoutLogsRequest) (*workoutexecutionv1message.SyncWorkoutLogsResponse, error) {
	res, err := c.grpcHandler.SyncWorkoutLogs(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetMotionSpecification(ctx context.Context, req *workoutexecutionv1message.GetMotionSpecificationRequest) (*workoutexecutionv1message.GetMotionSpecificationResponse, error) {
	res, err := c.grpcHandler.GetMotionSpecification(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetPersonalRecords(ctx context.Context, req *workoutexecutionv1message.GetPersonalRecordsRequest) (*workoutexecutionv1message.GetPersonalRecordsResponse, error) {
	res, err := c.grpcHandler.GetPersonalRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetWorkoutSessionErrors(ctx context.Context, req *workoutexecutionv1message.GetWorkoutSessionErrorsRequest) (*workoutexecutionv1message.GetWorkoutSessionErrorsResponse, error) {
	res, err := c.grpcHandler.GetWorkoutSessionErrors(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetWorkoutHistory(ctx context.Context, req *workoutexecutionv1message.GetWorkoutHistoryRequest) (*workoutexecutionv1message.GetWorkoutHistoryResponse, error) {
	res, err := c.grpcHandler.GetWorkoutHistory(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetWorkoutSessionDetail(ctx context.Context, req *workoutexecutionv1message.GetWorkoutSessionDetailRequest) (*workoutexecutionv1message.GetWorkoutSessionDetailResponse, error) {
	res, err := c.grpcHandler.GetWorkoutSessionDetail(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

// Admin Methods
func (c *ConnectWorkoutExecutionHandler) AdminGetPersonalRecords(ctx context.Context, req *workoutexecutionv1message.AdminGetPersonalRecordsRequest) (*workoutexecutionv1message.AdminGetPersonalRecordsResponse, error) {
	res, err := c.grpcHandler.AdminGetPersonalRecords(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) AdminGetWorkoutHistory(ctx context.Context, req *workoutexecutionv1message.AdminGetWorkoutHistoryRequest) (*workoutexecutionv1message.AdminGetWorkoutHistoryResponse, error) {
	res, err := c.grpcHandler.AdminGetWorkoutHistory(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) AdminGetTrainingStats(
	ctx context.Context, req *workoutexecutionv1message.AdminGetTrainingStatsRequest,
) (*workoutexecutionv1message.AdminGetTrainingStatsResponse, error) {
	res, err := c.grpcHandler.AdminGetTrainingStats(ctx, req)
	return res, middleware.ToConnectError(err)
}

func (c *ConnectWorkoutExecutionHandler) GetTrainingProgress(
	ctx context.Context, req *workoutexecutionv1message.GetTrainingProgressRequest,
) (*workoutexecutionv1message.GetTrainingProgressResponse, error) {
	res, err := c.grpcHandler.GetTrainingProgress(ctx, req)
	return res, middleware.ToConnectError(err)
}

func (c *ConnectWorkoutExecutionHandler) UpdateMotionSpecification(ctx context.Context, req *workoutexecutionv1message.UpdateMotionSpecificationRequest) (*workoutexecutionv1message.UpdateMotionSpecificationResponse, error) {
	res, err := c.grpcHandler.UpdateMotionSpecification(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) DeleteMotionSpecification(ctx context.Context, req *workoutexecutionv1message.DeleteMotionSpecificationRequest) (*workoutexecutionv1message.DeleteMotionSpecificationResponse, error) {
	res, err := c.grpcHandler.DeleteMotionSpecification(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) ListMotionSpecifications(ctx context.Context, req *workoutexecutionv1message.ListMotionSpecificationsRequest) (*workoutexecutionv1message.ListMotionSpecificationsResponse, error) {
	res, err := c.grpcHandler.ListMotionSpecifications(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetPresignedUploadURL(ctx context.Context, req *workoutexecutionv1message.GetPresignedUploadURLRequest) (*workoutexecutionv1message.GetPresignedUploadURLResponse, error) {
	res, err := c.grpcHandler.GetPresignedUploadURL(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) PatchMotionSpecificationAsset(ctx context.Context, req *workoutexecutionv1message.PatchMotionSpecificationAssetRequest) (*workoutexecutionv1message.PatchMotionSpecificationAssetResponse, error) {
	res, err := c.grpcHandler.PatchMotionSpecificationAsset(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) SearchMotionSpecifications(ctx context.Context, req *workoutexecutionv1message.SearchMotionSpecificationsRequest) (*workoutexecutionv1message.SearchMotionSpecificationsResponse, error) {
	res, err := c.grpcHandler.SearchMotionSpecifications(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) GetMotionSpecificationStats(ctx context.Context, req *workoutexecutionv1message.GetMotionSpecificationStatsRequest) (*workoutexecutionv1message.GetMotionSpecificationStatsResponse, error) {
	res, err := c.grpcHandler.GetMotionSpecificationStats(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectWorkoutExecutionHandler) StreamSoloMatchTracking(
	ctx context.Context,
	stream workoutexecutionv1serviceconnect.WorkoutExecutionServiceStreamSoloMatchTrackingServerStream,

) error {
	adapter := &connectSoloStreamAdapter{ctx: ctx, stream: stream}
	return runSoloMatchTrackingLoop(ctx, adapter, c.grpcHandler.soloTrackingService, connectStreamErrorFactory{})
}

func mapParticipantStatusToProto(status string) workoutexecutionv1message.ParticipantStreamStatus {
	switch status {
	case "ACTIVE":
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_ACTIVE
	case "SPECTATING":
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_SPECTATING
	case "COMPLETED":
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_COMPLETED
	case "WAITING":
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_WAITING
	case "DISCONNECTED":
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_DISCONNECTED
	default:
		return workoutexecutionv1message.ParticipantStreamStatus_PARTICIPANT_STREAM_STATUS_UNSPECIFIED
	}
}

func toDomainChallengeType(t workoutexecutionv1message.SoloChallengeType) vo.ChallengeType {
	switch t {
	case workoutexecutionv1message.SoloChallengeType_SOLO_CHALLENGE_TYPE_DURATION:
		return vo.ChallengeTypeDuration
	case workoutexecutionv1message.SoloChallengeType_SOLO_CHALLENGE_TYPE_REPS:
		return vo.ChallengeTypeReps
	default:
		return vo.ChallengeTypeReps
	}
}
