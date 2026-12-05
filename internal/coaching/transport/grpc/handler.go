// Package grpc implements the CoachingService gRPC endpoint.
package grpc

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/viethung213/gym-companion/internal/coaching/application/command"
	"github.com/viethung213/gym-companion/internal/coaching/application/port"
	"github.com/viethung213/gym-companion/internal/coaching/application/query"
	"github.com/viethung213/gym-companion/internal/coaching/domain/checkin"
	"github.com/viethung213/gym-companion/internal/coaching/domain/generation"
	"github.com/viethung213/gym-companion/internal/coaching/domain/roadmap"
	pbmsg "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/message"
	pbsvc "github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/service"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/core/coaching/v1/service/coachingv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/genproto/googleapis/type/date"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Server implements pbsvc.CoachingServiceServer.
type Server struct {
	pbsvc.UnimplementedCoachingServiceServer
	initiate     *command.InitiateRoadmapHandler
	regenerate   *command.RegenerateScheduleHandler
	createAdhoc  *command.CreateAdhocSessionHandler
	suggestAdHoc *query.SuggestAdHocSessionHandler
	queries      *query.Handlers
	getCheckIn   *query.GetActiveCheckInHandler
	respondCheck *command.RespondToCheckInHandler

	startGeneration  *command.StartRoadmapGenerationHandler
	getGeneration    *query.GetRoadmapGenerationHandler
	cancelGeneration *command.CancelRoadmapGenerationHandler
	modelUsage       *query.ModelUsageHandler
}

// NewServer wires the gRPC handler.
func NewServer(
	initiate *command.InitiateRoadmapHandler,
	regenerate *command.RegenerateScheduleHandler,
	createAdhoc *command.CreateAdhocSessionHandler,
	queries *query.Handlers,
) *Server {
	return &Server{initiate: initiate, regenerate: regenerate, createAdhoc: createAdhoc, queries: queries}
}

// WithSuggestAdHoc attaches the SuggestAdHocSessionHandler.
func (s *Server) WithSuggestAdHoc(suggestAdHoc *query.SuggestAdHocSessionHandler) *Server {
	s.suggestAdHoc = suggestAdHoc
	return s
}

// WithCheckIns attaches the comeback check-in handlers.
func (s *Server) WithCheckIns(get *query.GetActiveCheckInHandler, respond *command.RespondToCheckInHandler) *Server {
	s.getCheckIn = get
	s.respondCheck = respond
	return s
}

// InitiateRoadmap implements UC-02.1.
func (s *Server) InitiateRoadmap(ctx context.Context, _ *pbmsg.InitiateRoadmapRequest) (*pbmsg.InitiateRoadmapResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	res, err := s.initiate.Handle(ctx, command.InitiateRoadmapCommand{UserID: actor.UserID})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.InitiateRoadmapResponse{Roadmap: toPBRoadmap(res.Roadmap)}, nil
}

// GetActiveRoadmap returns the active roadmap for a user.
func (s *Server) GetActiveRoadmap(ctx context.Context, _ *pbmsg.GetActiveRoadmapRequest) (*pbmsg.GetActiveRoadmapResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	rm, err := s.queries.GetActiveRoadmap(ctx, query.GetActiveRoadmapQuery{UserID: actor.UserID})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.GetActiveRoadmapResponse{Roadmap: toPBRoadmap(rm)}, nil
}

// GetRoadmap returns a specific roadmap.
func (s *Server) GetRoadmap(ctx context.Context, req *pbmsg.GetRoadmapRequest) (*pbmsg.GetRoadmapResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if req.GetRoadmapId() == "" {
		return nil, status.Error(codes.InvalidArgument, "roadmap_id required")
	}

	rm, err := s.queries.GetRoadmap(ctx, query.GetRoadmapQuery{
		UserID: actor.UserID, RoadmapID: req.GetRoadmapId(),
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.GetRoadmapResponse{Roadmap: toPBRoadmap(rm)}, nil
}

// ListRoadmaps returns paginated roadmaps.
func (s *Server) ListRoadmaps(ctx context.Context, req *pbmsg.ListRoadmapsRequest) (*pbmsg.ListRoadmapsResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	rms, err := s.queries.ListRoadmaps(ctx, query.ListRoadmapsQuery{
		UserID: actor.UserID,
		Status: pbStatusToDomain(req.GetStatus()),
		Limit:  int(req.GetPageSize()),
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	resp := &pbmsg.ListRoadmapsResponse{Roadmaps: make([]*pbmsg.Roadmap, 0, len(rms))}
	for _, rm := range rms {
		resp.Roadmaps = append(resp.Roadmaps, toPBRoadmap(rm))
	}

	return resp, nil
}

// GetSessionPlan returns a specific session plan.
func (s *Server) GetSessionPlan(ctx context.Context, req *pbmsg.GetSessionPlanRequest) (*pbmsg.GetSessionPlanResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if req.GetSessionPlanId() == "" {
		return nil, status.Error(codes.InvalidArgument, "session_plan_id required")
	}

	sp, err := s.queries.GetSessionPlan(ctx, query.GetSessionPlanQuery{
		UserID: actor.UserID, SessionPlanID: req.GetSessionPlanId(),
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.GetSessionPlanResponse{SessionPlan: toPBSession(sp)}, nil
}

// RegenerateSchedule triggers UC-02.3.
func (s *Server) RegenerateSchedule(ctx context.Context, req *pbmsg.RegenerateScheduleRequest) (*pbmsg.RegenerateScheduleResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	if utf8.RuneCountInString(req.GetReason()) > roadmap.MaxRegenerationReasonLen {
		return nil, status.Errorf(codes.InvalidArgument, "reason exceeds %d characters", roadmap.MaxRegenerationReasonLen)
	}
	res, err := s.regenerate.Handle(ctx, command.RegenerateScheduleCommand{
		UserID: actor.UserID,
		Reason: req.GetReason(),
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.RegenerateScheduleResponse{Roadmap: toPBRoadmap(res.Roadmap)}, nil
}

// CreateAdhocSessionPlan creates an ad-hoc session plan (Flow 2.1).
func (s *Server) CreateAdhocSessionPlan(
	ctx context.Context,
	req *pbmsg.CreateAdhocSessionPlanRequest,
) (*pbmsg.CreateAdhocSessionPlanResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	res, err := s.createAdhoc.Handle(ctx, command.CreateAdhocSessionCommand{
		UserID:       actor.UserID,
		ExerciseIDs:  req.GetExerciseIds(),
		Prescription: fromPBPrescription(req.GetPrescription()),
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.CreateAdhocSessionPlanResponse{SessionPlan: toPBSession(res.SessionPlan)}, nil
}

// SuggestAdHocSession suggests an ad-hoc workout prescription.
func (s *Server) SuggestAdHocSession(
	ctx context.Context,
	req *pbmsg.SuggestAdHocSessionRequest,
) (*pbmsg.SuggestAdHocSessionResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}

	if s.suggestAdHoc == nil {
		return nil, status.Error(codes.Unimplemented, "suggest adhoc handler not configured")
	}

	hint := port.AdHocHint{}
	if req.GetHint() != nil {
		hint.FreeText = req.GetHint().GetFreeText()
		hint.MuscleGroups = req.GetHint().GetMuscleGroups()
		hint.AvailableEquipment = req.GetHint().GetAvailableEquipment()
		hint.DurationMinutes = int(req.GetHint().GetDurationMinutes())
		hint.IntensityHint = req.GetHint().GetIntensityHint()
	}

	res, err := s.suggestAdHoc.Handle(ctx, &query.SuggestAdHocSessionQuery{
		UserID: actor.UserID,
		Hint:   hint,
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.SuggestAdHocSessionResponse{
		MuscleGroups: res.MuscleGroups,
		Prescription: toPBPrescription(res.Prescription),
		Reasoning:    res.Reasoning,
		EstimatedRpe: res.EstimatedRPE,
	}, nil
}

// GetActiveCheckIn returns the open comeback check-in; the response is empty when none.
func (s *Server) GetActiveCheckIn(ctx context.Context, _ *pbmsg.GetActiveCheckInRequest) (*pbmsg.GetActiveCheckInResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.getCheckIn == nil {
		return nil, status.Error(codes.Unimplemented, "check-in handler not configured")
	}

	view, err := s.getCheckIn.Handle(ctx, actor.UserID)
	if err != nil {
		return nil, mapDomainErr(err)
	}
	if view == nil {
		return &pbmsg.GetActiveCheckInResponse{}, nil
	}

	return &pbmsg.GetActiveCheckInResponse{CheckIn: toPBCheckIn(view)}, nil
}

// RespondToCheckIn answers an open check-in.
func (s *Server) RespondToCheckIn(ctx context.Context, req *pbmsg.RespondToCheckInRequest) (*pbmsg.RespondToCheckInResponse, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "authentication required")
	}
	if s.respondCheck == nil {
		return nil, status.Error(codes.Unimplemented, "check-in handler not configured")
	}
	choice, ok := pbChoiceToDomain(req.GetChoice())
	if !ok {
		return nil, status.Error(codes.InvalidArgument, "choice required")
	}
	var moveTo *time.Weekday
	if req.MoveTo != nil {
		if req.GetMoveTo() < int32(time.Sunday) || req.GetMoveTo() > int32(time.Saturday) {
			return nil, status.Error(codes.InvalidArgument, "move_to must be a weekday, 0 (Sunday) to 6")
		}
		day := time.Weekday(req.GetMoveTo())
		moveTo = &day
	}

	res, err := s.respondCheck.Handle(ctx, command.RespondToCheckInCommand{
		UserID: actor.UserID, CheckInID: req.GetCheckInId(), Choice: choice, MoveTo: moveTo,
	})
	if err != nil {
		return nil, mapDomainErr(err)
	}

	return &pbmsg.RespondToCheckInResponse{EasedSessions: int32(len(res.EasedSessionIDs))}, nil
}

// -------- error mapping --------
func mapDomainErr(err error) error {
	if err == nil {
		return nil
	}

	switch {
	case errors.Is(err, roadmap.ErrRoadmapNotFound),

		errors.Is(err, roadmap.ErrSessionNotFound):
		return status.Error(codes.NotFound, err.Error())

	case errors.Is(err, checkin.ErrNotFound),
		errors.Is(err, generation.ErrNotFound):
		return status.Error(codes.NotFound, err.Error())

	case errors.Is(err, generation.ErrProfileIncomplete):
		return status.Error(codes.FailedPrecondition, err.Error())

	case errors.Is(err, checkin.ErrNotPending),
		errors.Is(err, checkin.ErrSlotGone):
		return status.Error(codes.FailedPrecondition, err.Error())

	case errors.Is(err, checkin.ErrInvalidChoice):
		return status.Error(codes.InvalidArgument, err.Error())

	case errors.Is(err, roadmap.ErrActiveRoadmapExists):
		return status.Error(codes.AlreadyExists, err.Error())

	// Another writer saved the roadmap first: re-read and retry.
	case errors.Is(err, roadmap.ErrRoadmapChanged):
		return status.Error(codes.Aborted, err.Error())

	case errors.Is(err, roadmap.ErrInvalidRoadmap),

		errors.Is(err, roadmap.ErrInvalidStatus),

		errors.Is(err, roadmap.ErrInvalidPhase),

		errors.Is(err, roadmap.ErrInvalidTransition),

		errors.Is(err, roadmap.ErrWeeklyCapExceeded),

		errors.Is(err, roadmap.ErrSessionAlreadyFinal),

		errors.Is(err, roadmap.ErrDateOutsideRoadmap),

		errors.Is(err, command.ErrExerciseExcludedByInjury):
		return status.Error(codes.FailedPrecondition, err.Error())

	case errors.Is(err, command.ErrInvalidAdhocPrescription):
		return status.Error(codes.InvalidArgument, err.Error())

	default:
		return status.Error(codes.Internal, err.Error())
	}
}

// -------- domain -> protobuf mapping --------
func toPBCheckIn(v *query.ActiveCheckInView) *pbmsg.CheckIn {
	info := v.CheckIn.Info()
	pb := &pbmsg.CheckIn{
		CheckInId:      info.ID,
		Kind:           domainCheckInKindToPB(info.Kind),
		SessionsToEase: int32(v.SessionsToEase),
		Slot:           v.Slot,
		CanRemove:      v.CanRemove,
	}
	for _, d := range info.Evidence {
		pb.MissedDates = append(pb.MissedDates, dateToPB(d.Year(), int(d.Month()), d.Day()))
	}
	for _, d := range v.MoveOptions {
		pb.MoveOptions = append(pb.MoveOptions, int32(d))
	}

	return pb
}

func domainCheckInKindToPB(k checkin.Kind) pbmsg.CheckInKind {
	switch k {
	case checkin.KindMissedStreak:
		return pbmsg.CheckInKind_CHECK_IN_KIND_MISSED_STREAK
	case checkin.KindStuckSlot:
		return pbmsg.CheckInKind_CHECK_IN_KIND_STUCK_SLOT
	default:
		return pbmsg.CheckInKind_CHECK_IN_KIND_UNSPECIFIED
	}
}

func pbChoiceToDomain(c pbmsg.CheckInChoice) (checkin.Choice, bool) {
	switch c {
	case pbmsg.CheckInChoice_CHECK_IN_CHOICE_EASE_NEXT_7_DAYS:
		return checkin.ChoiceEaseNext7Days, true
	case pbmsg.CheckInChoice_CHECK_IN_CHOICE_MOVE_SLOT:
		return checkin.ChoiceMoveSlot, true
	case pbmsg.CheckInChoice_CHECK_IN_CHOICE_REMOVE_SLOT:
		return checkin.ChoiceRemoveSlot, true
	case pbmsg.CheckInChoice_CHECK_IN_CHOICE_KEEP:
		return checkin.ChoiceKeep, true
	default:
		return "", false
	}
}

func toPBRoadmap(rm *roadmap.Roadmap) *pbmsg.Roadmap {
	if rm == nil {
		return nil
	}

	info := rm.Info()

	pb := &pbmsg.Roadmap{
		RoadmapId: info.RoadmapID,

		UserId: info.UserID,

		Status: domainStatusToPB(info.Status),

		StartDate: dateToPB(info.StartDate.Year(), int(info.StartDate.Month()), info.StartDate.Day()),

		EndDate: dateToPB(info.EndDate.Year(), int(info.EndDate.Month()), info.EndDate.Day()),
	}

	for _, w := range rm.Weeks() {
		pb.WeekPlans = append(pb.WeekPlans, toPBWeek(w))
	}

	return pb
}

func toPBWeek(w *roadmap.WeekPlan) *pbmsg.WeekPlan {
	if w == nil {
		return nil
	}

	info := w.Info()

	pb := &pbmsg.WeekPlan{
		WeekPlanId: info.WeekPlanID,

		RoadmapId: info.RoadmapID,

		UserId: info.UserID,

		WeekNumber: info.WeekNumber,

		Phase: domainPhaseToPB(info.Phase),

		TargetRpe: info.TargetRPE,

		StartDate: dateToPB(info.StartDate.Year(), int(info.StartDate.Month()), info.StartDate.Day()),

		EndDate: dateToPB(info.EndDate.Year(), int(info.EndDate.Month()), info.EndDate.Day()),

		MuscleSplitType: info.MuscleSplitType,
	}

	for _, d := range w.Days() {
		pb.DayPlans = append(pb.DayPlans, toPBDay(d))
	}

	return pb
}

func toPBDay(d *roadmap.DayPlan) *pbmsg.DayPlan {
	if d == nil {
		return nil
	}

	info := d.Info()

	pb := &pbmsg.DayPlan{
		DayPlanId:     info.DayPlanID,
		WeekPlanId:    info.WeekPlanID,
		RoadmapId:     info.RoadmapID,
		UserId:        info.UserID,
		ScheduledDate: dateToPB(info.ScheduledDate.Year(), int(info.ScheduledDate.Month()), info.ScheduledDate.Day()),
	}

	for _, s := range d.Sessions() {
		pb.SessionPlans = append(pb.SessionPlans, toPBSession(s))
	}

	return pb
}

func toPBSession(s *roadmap.SessionPlan) *pbmsg.SessionPlan {
	if s == nil {
		return nil
	}

	info := s.Info()

	pb := &pbmsg.SessionPlan{
		SessionPlanId:            info.SessionPlanID,
		DayPlanId:                info.DayPlanID,
		WeekPlanId:               info.WeekPlanID,
		RoadmapId:                info.RoadmapID,
		UserId:                   info.UserID,
		ScheduledDate:            dateToPB(info.ScheduledDate.Year(), int(info.ScheduledDate.Month()), info.ScheduledDate.Day()),
		SlotTime:                 info.SlotTime,
		EstimatedDurationMinutes: info.EstimatedDurationMinutes,
		Kind:                     domainKindToPB(info.Kind),
		Status:                   domainSessionStatusToPB(info.Status),
		Source:                   domainSourceToPB(info.Source),
		TargetMuscleGroups:       append([]string(nil), info.TargetMuscleGroups...),
		Prescription:             toPBPrescription(info.Prescription),
		Reasoning:                info.Reasoning,
		GeneratedAt:              timestamppb.New(info.GeneratedAt),
	}

	return pb
}

// fromPBPrescription maps a request prescription; nil when none was sent.
func fromPBPrescription(p *pbmsg.WorkoutPrescription) *roadmap.WorkoutPrescription {
	if p == nil {
		return nil
	}
	lines := func(in []*pbmsg.PrescribedExercise) []roadmap.PrescribedExercise {
		out := make([]roadmap.PrescribedExercise, 0, len(in))
		for _, e := range in {
			out = append(out, roadmap.PrescribedExercise{
				ExerciseID:      e.GetExerciseId(),
				TargetSets:      e.GetTargetSets(),
				TargetReps:      e.GetTargetReps(),
				TargetWeight:    e.GetTargetWeight(),
				DurationSeconds: e.GetDurationSeconds(),
				Notes:           e.GetNotes(),
				RestSetSec:      e.GetRestSetSec(),
				RestExerciseSec: e.GetRestExerciseSec(),
				TargetRPE:       e.GetTargetRpe(),
			})
		}
		return out
	}
	return &roadmap.WorkoutPrescription{
		WarmUps:       lines(p.GetWarmUps()),
		MainExercises: lines(p.GetMainExercises()),
		CoolDowns:     lines(p.GetCoolDowns()),
	}
}

func toPBPrescription(p roadmap.WorkoutPrescription) *pbmsg.WorkoutPrescription {
	out := &pbmsg.WorkoutPrescription{
		WarmUps:       make([]*pbmsg.PrescribedExercise, 0, len(p.WarmUps)),
		MainExercises: make([]*pbmsg.PrescribedExercise, 0, len(p.MainExercises)),
		CoolDowns:     make([]*pbmsg.PrescribedExercise, 0, len(p.CoolDowns)),
	}

	for i := range p.WarmUps {
		out.WarmUps = append(out.WarmUps, toPBExercise(&p.WarmUps[i]))
	}

	for i := range p.MainExercises {
		out.MainExercises = append(out.MainExercises, toPBExercise(&p.MainExercises[i]))
	}

	for i := range p.CoolDowns {
		out.CoolDowns = append(out.CoolDowns, toPBExercise(&p.CoolDowns[i]))
	}

	return out
}

func toPBExercise(e *roadmap.PrescribedExercise) *pbmsg.PrescribedExercise {
	if e == nil {
		return nil
	}

	return &pbmsg.PrescribedExercise{
		ExerciseId:      e.ExerciseID,
		ExerciseName:    e.ExerciseName,
		TargetSets:      e.TargetSets,
		TargetReps:      e.TargetReps,
		TargetWeight:    e.TargetWeight,
		DurationSeconds: e.DurationSeconds,
		Notes:           e.Notes,
		RestSetSec:      e.RestSetSec,
		RestExerciseSec: e.RestExerciseSec,
		TargetRpe:       e.TargetRPE,
	}
}

func dateToPB(y, m, d int) *date.Date {
	return &date.Date{Year: int32(y), Month: int32(m), Day: int32(d)}
}

func domainStatusToPB(s roadmap.Status) pbmsg.RoadmapStatus {
	switch s {
	case roadmap.StatusActive:
		return pbmsg.RoadmapStatus_ROADMAP_STATUS_ACTIVE

	case roadmap.StatusCompleted:
		return pbmsg.RoadmapStatus_ROADMAP_STATUS_COMPLETED

	case roadmap.StatusPlanned:
		return pbmsg.RoadmapStatus_ROADMAP_STATUS_PLANNED

	default:
		return pbmsg.RoadmapStatus_ROADMAP_STATUS_UNSPECIFIED
	}
}

func domainPhaseToPB(p roadmap.Phase) pbmsg.RoadmapPhase {
	switch p {
	case roadmap.PhaseAccumulation:
		return pbmsg.RoadmapPhase_ROADMAP_PHASE_ACCUMULATION

	case roadmap.PhaseOverload:
		return pbmsg.RoadmapPhase_ROADMAP_PHASE_OVERLOAD

	case roadmap.PhasePeak:
		return pbmsg.RoadmapPhase_ROADMAP_PHASE_PEAK

	case roadmap.PhaseDeload:
		return pbmsg.RoadmapPhase_ROADMAP_PHASE_DELOAD

	default:
		return pbmsg.RoadmapPhase_ROADMAP_PHASE_UNSPECIFIED
	}
}

func domainSessionStatusToPB(s roadmap.SessionPlanStatus) pbmsg.SessionPlanStatus {
	switch s {
	case roadmap.SessionPlanStatusPending:
		return pbmsg.SessionPlanStatus_SESSION_PLAN_STATUS_PENDING

	case roadmap.SessionPlanStatusCompleted:
		return pbmsg.SessionPlanStatus_SESSION_PLAN_STATUS_COMPLETED

	case roadmap.SessionPlanStatusSkipped:
		return pbmsg.SessionPlanStatus_SESSION_PLAN_STATUS_SKIPPED

	case roadmap.SessionPlanStatusAborted:
		return pbmsg.SessionPlanStatus_SESSION_PLAN_STATUS_ABORTED

	default:
		return pbmsg.SessionPlanStatus_SESSION_PLAN_STATUS_UNSPECIFIED
	}
}

func pbStatusToDomain(s pbmsg.RoadmapStatus) roadmap.Status {
	switch s {
	case pbmsg.RoadmapStatus_ROADMAP_STATUS_ACTIVE:
		return roadmap.StatusActive

	case pbmsg.RoadmapStatus_ROADMAP_STATUS_COMPLETED:
		return roadmap.StatusCompleted

	case pbmsg.RoadmapStatus_ROADMAP_STATUS_PLANNED:
		return roadmap.StatusPlanned

	default:
		return "" // no filter
	}
}

func domainKindToPB(k roadmap.SessionKind) pbmsg.SessionKind {
	switch k {
	case roadmap.SessionKindTraining:
		return pbmsg.SessionKind_SESSION_KIND_TRAINING
	case roadmap.SessionKindRecovery:
		return pbmsg.SessionKind_SESSION_KIND_RECOVERY
	default:
		return pbmsg.SessionKind_SESSION_KIND_UNSPECIFIED
	}
}

func domainSourceToPB(src roadmap.SessionPlanSource) pbmsg.SessionPlanSource {
	switch src {
	case roadmap.SessionPlanSourceScheduled:
		return pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_COACH_SCHEDULED

	case roadmap.SessionPlanSourceAdHoc:
		return pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_USER_ADHOC

	case roadmap.SessionPlanSourceSoloMatch:
		return pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_SOLO_MATCH

	default:
		return pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_UNSPECIFIED
	}
}

func pbSourceToDomain(src pbmsg.SessionPlanSource) roadmap.SessionPlanSource {
	switch src {
	case pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_COACH_SCHEDULED:
		return roadmap.SessionPlanSourceScheduled

	case pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_USER_ADHOC:
		return roadmap.SessionPlanSourceAdHoc

	case pbmsg.SessionPlanSource_SESSION_PLAN_SOURCE_SOLO_MATCH:
		return roadmap.SessionPlanSourceSoloMatch

	default:
		return ""
	}
}

// --- ConnectRPC Adapter ---

type ConnectCoachingHandler struct {
	server *Server
}

var _ coachingv1serviceconnect.CoachingServiceHandler = (*ConnectCoachingHandler)(nil)

func NewConnectCoachingHandler(server *Server) coachingv1serviceconnect.CoachingServiceHandler {
	return &ConnectCoachingHandler{server: server}
}

func (c *ConnectCoachingHandler) InitiateRoadmap(
	ctx context.Context,
	req *pbmsg.InitiateRoadmapRequest,
) (*pbmsg.InitiateRoadmapResponse, error) {
	res, err := c.server.InitiateRoadmap(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) ListRoadmaps(
	ctx context.Context,
	req *pbmsg.ListRoadmapsRequest,
) (*pbmsg.ListRoadmapsResponse, error) {
	res, err := c.server.ListRoadmaps(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) GetRoadmap(
	ctx context.Context,
	req *pbmsg.GetRoadmapRequest,
) (*pbmsg.GetRoadmapResponse, error) {
	res, err := c.server.GetRoadmap(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) GetActiveRoadmap(
	ctx context.Context,
	req *pbmsg.GetActiveRoadmapRequest,
) (*pbmsg.GetActiveRoadmapResponse, error) {
	res, err := c.server.GetActiveRoadmap(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) GetSessionPlan(
	ctx context.Context,
	req *pbmsg.GetSessionPlanRequest,
) (*pbmsg.GetSessionPlanResponse, error) {
	res, err := c.server.GetSessionPlan(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) RegenerateSchedule(
	ctx context.Context,
	req *pbmsg.RegenerateScheduleRequest,
) (*pbmsg.RegenerateScheduleResponse, error) {
	res, err := c.server.RegenerateSchedule(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) CreateAdhocSessionPlan(
	ctx context.Context,
	req *pbmsg.CreateAdhocSessionPlanRequest,
) (*pbmsg.CreateAdhocSessionPlanResponse, error) {
	res, err := c.server.CreateAdhocSessionPlan(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) SuggestAdHocSession(
	ctx context.Context,
	req *pbmsg.SuggestAdHocSessionRequest,
) (*pbmsg.SuggestAdHocSessionResponse, error) {
	res, err := c.server.SuggestAdHocSession(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) GetActiveCheckIn(
	ctx context.Context,
	req *pbmsg.GetActiveCheckInRequest,
) (*pbmsg.GetActiveCheckInResponse, error) {
	res, err := c.server.GetActiveCheckIn(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) RespondToCheckIn(
	ctx context.Context,
	req *pbmsg.RespondToCheckInRequest,
) (*pbmsg.RespondToCheckInResponse, error) {
	res, err := c.server.RespondToCheckIn(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectCoachingHandler) StartRoadmapGeneration(
	ctx context.Context, req *pbmsg.StartRoadmapGenerationRequest,
) (*pbmsg.StartRoadmapGenerationResponse, error) {
	return c.server.StartRoadmapGeneration(ctx, req)
}

func (c *ConnectCoachingHandler) GetRoadmapGeneration(
	ctx context.Context, req *pbmsg.GetRoadmapGenerationRequest,
) (*pbmsg.GetRoadmapGenerationResponse, error) {
	return c.server.GetRoadmapGeneration(ctx, req)
}

func (c *ConnectCoachingHandler) CancelRoadmapGeneration(
	ctx context.Context, req *pbmsg.CancelRoadmapGenerationRequest,
) (*pbmsg.CancelRoadmapGenerationResponse, error) {
	return c.server.CancelRoadmapGeneration(ctx, req)
}
