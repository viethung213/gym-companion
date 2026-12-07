package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/viethung213/gym-companion/internal/notification/application/command"
	"github.com/viethung213/gym-companion/internal/notification/application/port"
	"github.com/viethung213/gym-companion/internal/notification/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/notification/domain/repository"
	"github.com/viethung213/gym-companion/internal/notification/domain/vo"
	"github.com/viethung213/gym-companion/internal/shared/i18n"
)

const (
	profileUpdatedEventType   = "contracts.supporting.profile.v1.event.ProfileUpdated"
	badgeUnlockedEventType    = "contracts.supporting.gamification.v1.badgeUnlocked"
	badgeNotificationTemplate = "notif.badge_unlocked"
)

type externalEventData struct {
	UserID          string  `json:"userId"`
	PreferredLocale string  `json:"preferredLocale"`
	Title           string  `json:"title"`
	Message         string  `json:"message"`
	Body            string  `json:"body"`
	MealName        string  `json:"mealName"`
	MealType        string  `json:"mealType"`
	WorkoutName     string  `json:"workoutName"`
	ExerciseID      string  `json:"exerciseId"`
	OneRepMax       float32 `json:"oneRepMax"`
	Weight          float32 `json:"weight"`
	Reps            int32   `json:"reps"`
	CheckInID       string  `json:"checkInId"`
	Kind            string  `json:"kind"`
	BadgeCode       string  `json:"badgeCode"`
	BadgeName       string  `json:"badgeName"`
	// GenerationID identifies a roadmap generation, so the app shows one toast
	// per outcome whether the push or its own polling sees it first.
	GenerationID string `json:"generationId"`
}

type ExternalEventRule struct {
	DefaultTitle string
	DefaultBody  string
	Formatter    func(data *externalEventData) (title, body string, dataMap map[string]string)
}

func (r ExternalEventRule) Format(data *externalEventData) (title, body string, dataMap map[string]string) {
	if r.Formatter != nil {
		title, body, dataMap = r.Formatter(data)
	}
	if title == "" {
		if data != nil && data.Title != "" {
			title = data.Title
		} else {
			title = r.DefaultTitle
		}
	}
	if body == "" {
		switch {
		case data != nil && data.Body != "":
			body = data.Body
		case data != nil && data.Message != "":
			body = data.Message
		default:
			body = r.DefaultBody
		}
	}
	if dataMap == nil {
		dataMap = make(map[string]string)
	}
	return title, body, dataMap
}

// ExternalEventHandler handles domain events published by external services (e.g. workout_execution, nutrition, coaching).
type ExternalEventHandler struct {
	sendNotificationHandler *command.SendNotificationHandler
	outboxLogRepo           port.OutboxLogRepository
	settingRepo             repository.SettingRepository
	rules                   map[string]ExternalEventRule
}

// WithSettingRepo attaches the SettingRepository so ProfileUpdated events sync preferred_locale.
func (h *ExternalEventHandler) WithSettingRepo(repo repository.SettingRepository) *ExternalEventHandler {
	h.settingRepo = repo
	return h
}

func NewExternalEventHandler(
	sendNotificationHandler *command.SendNotificationHandler,
	outboxLogRepo port.OutboxLogRepository,
) *ExternalEventHandler {
	handler := &ExternalEventHandler{
		sendNotificationHandler: sendNotificationHandler,
		outboxLogRepo:           outboxLogRepo,
		rules:                   make(map[string]ExternalEventRule),
	}

	handler.registerDefaultRules()
	return handler
}

func (h *ExternalEventHandler) registerDefaultRules() {
	h.RegisterRule(badgeUnlockedEventType, ExternalEventRule{
		Formatter: func(data *externalEventData) (string, string, map[string]string) {
			metadata := map[string]string{
				"badgeCode":   data.BadgeCode,
				"badgeName":   data.BadgeName,
				"templateKey": badgeNotificationTemplate,
				"url":         "/profile/badges",
			}
			title, body, _ := vo.RenderTemplate(badgeNotificationTemplate, data.PreferredLocale, metadata)
			return title, body, metadata
		},
	})

	// ==========================================
	// 1. SERVICE: WORKOUT EXECUTION
	// ==========================================
	prRule := ExternalEventRule{
		DefaultTitle: "Kỷ lục cá nhân mới! 🏆",
		DefaultBody:  "Chúc mừng bạn vừa xác lập một kỷ lục cá nhân (PR) mới!",
		Formatter: func(data *externalEventData) (string, string, map[string]string) {
			title := "Kỷ lục cá nhân mới! 🏆"
			body := "Chúc mừng bạn vừa xác lập một kỷ lục cá nhân (PR) mới!"
			switch {
			case data.Weight > 0 && data.Reps > 0 && data.OneRepMax > 0:
				body = fmt.Sprintf("Chúc mừng bạn vừa đạt PR mới: %.1f kg x %d reps (1RM ước tính: %.1f kg)!", data.Weight, data.Reps, data.OneRepMax)
			case data.Weight > 0 && data.Reps > 0:
				body = fmt.Sprintf("Chúc mừng bạn vừa đạt PR mới: %.1f kg x %d reps!", data.Weight, data.Reps)
			case data.OneRepMax > 0:
				body = fmt.Sprintf("Chúc mừng bạn vừa đạt mức 1RM kỷ lục mới: %.1f kg!", data.OneRepMax)
			case data.Body != "":
				body = data.Body
			case data.Message != "":
				body = data.Message
			}

			if data.Title != "" {
				title = data.Title
			}

			m := make(map[string]string)
			if data.ExerciseID != "" {
				m["exerciseId"] = data.ExerciseID
			}
			if data.OneRepMax > 0 {
				m["oneRepMax"] = fmt.Sprintf("%.1f", data.OneRepMax)
			}
			if data.Weight > 0 {
				m["weight"] = fmt.Sprintf("%.1f", data.Weight)
			}
			if data.Reps > 0 {
				m["reps"] = strconv.Itoa(int(data.Reps))
			}
			return title, body, m
		},
	}
	h.RegisterRule("contracts.core.workout_execution.v1.event.NewPersonalRecordAchieved", prRule)

	// ==========================================
	// 2. SERVICE: NUTRITION
	// ==========================================
	mealRule := ExternalEventRule{
		DefaultTitle: "Nhắc nhở bữa ăn 🥗",
		DefaultBody:  "Sắp đến giờ ăn theo lịch dinh dưỡng (trước 30 phút). Nhớ chuẩn bị bữa ăn nhé!",
		Formatter: func(data *externalEventData) (string, string, map[string]string) {
			title := "Nhắc nhở bữa ăn 🥗"
			body := "Sắp đến giờ ăn theo lịch dinh dưỡng (trước 30 phút). Nhớ chuẩn bị bữa ăn nhé!"
			switch {
			case data.MealName != "":
				title = "Nhắc nhở bữa ăn 🥗: " + data.MealName
				if data.MealType != "" {
					body = fmt.Sprintf("Sắp đến giờ ăn %s (%s). Nhớ chuẩn bị bữa ăn nhé!", data.MealName, data.MealType)
				} else {
					body = fmt.Sprintf("Sắp đến giờ ăn %s. Nhớ chuẩn bị bữa ăn nhé!", data.MealName)
				}
			case data.Body != "":
				body = data.Body
			case data.Message != "":
				body = data.Message
			}

			if data.Title != "" {
				title = data.Title
			}

			m := make(map[string]string)
			if data.MealName != "" {
				m["mealName"] = data.MealName
			}
			if data.MealType != "" {
				m["mealType"] = data.MealType
			}
			return title, body, m
		},
	}
	h.RegisterRule("contracts.core.nutrition.v1.event.UpcomingMealReminder", mealRule)

	// ==========================================
	// 3. SERVICE: COACHING
	// ==========================================
	coachingRule := ExternalEventRule{
		DefaultTitle: "Nhắc nhở buổi tập ⏰",
		DefaultBody:  "Sắp đến giờ tập luyện theo lịch HLV (trước 1 tiếng). Chuẩn bị sẵn sàng nhé!",
		Formatter: func(data *externalEventData) (string, string, map[string]string) {
			title := "Nhắc nhở buổi tập ⏰"
			body := "Sắp đến giờ tập luyện theo lịch HLV (trước 1 tiếng). Chuẩn bị sẵn sàng nhé!"
			switch {
			case data.WorkoutName != "":
				title = "Nhắc nhở buổi tập ⏰: " + data.WorkoutName
				body = fmt.Sprintf("Sắp đến giờ tập %s. Chuẩn bị sẵn sàng nhé!", data.WorkoutName)
			case data.Body != "":
				body = data.Body
			case data.Message != "":
				body = data.Message
			}

			if data.Title != "" {
				title = data.Title
			}

			m := make(map[string]string)
			if data.WorkoutName != "" {
				m["workoutName"] = data.WorkoutName
			}
			return title, body, m
		},
	}
	h.RegisterRule("contracts.core.coaching.v1.event.UpcomingWorkoutReminder", coachingRule)

	// A roadmap generation finished: the app refreshes and shows the outcome.
	roadmapRule := func(title, body, url string) ExternalEventRule {
		return ExternalEventRule{
			DefaultTitle: title,
			DefaultBody:  body,
			Formatter: func(data *externalEventData) (string, string, map[string]string) {
				return title, body, map[string]string{"generationId": data.GenerationID, "url": url}
			},
		}
	}
	h.RegisterRule("contracts.core.coaching.v1.event.RoadmapInitiated",
		roadmapRule("Your training plan is ready", "Open it to see this week's sessions.", "/roadmap"))
	h.RegisterRule("contracts.core.coaching.v1.event.RoadmapGenerationFailed",
		roadmapRule("We couldn't create your plan", "Tap to try again.", "/home"))

	const checkInTitle = "Your coach has a message for you 💬"
	const checkInBody = "Tap to see how we can get you back on track."
	h.RegisterRule("contracts.core.coaching.v1.event.CheckInProposed", ExternalEventRule{
		DefaultTitle: checkInTitle,
		DefaultBody:  checkInBody,
		Formatter: func(data *externalEventData) (string, string, map[string]string) {
			return checkInTitle, checkInBody, map[string]string{
				"checkInId": data.CheckInID,
				"kind":      data.Kind,
				"url":       "/home",
			}
		},
	})
}

// RegisterRule allows easily registering event rules for new external services in the future.
func (h *ExternalEventHandler) RegisterRule(eventType string, rule ExternalEventRule) {
	h.rules[eventType] = rule
}

func (h *ExternalEventHandler) CanHandle(eventType string) bool {
	if eventType == profileUpdatedEventType {
		return h.settingRepo != nil
	}
	_, ok := h.rules[eventType]
	return ok
}

func (h *ExternalEventHandler) Handle(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
) error {
	logRec, err := h.Claim(ctx, env, msgValue)
	if err != nil {
		return err
	}
	if logRec == nil {
		return nil
	}
	return h.DispatchClaimed(ctx, env, msgValue, logRec)
}

// Claim validates the external event and atomically locks it in outbox_log as PROCESSING.
// Returns (nil, nil) if the event is ignored or already processed/in-flight.
func (h *ExternalEventHandler) Claim(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
) (*port.OutboxLogRecord, error) {
	if env.Type == profileUpdatedEventType {
		return h.claimProfileUpdated(ctx, env, msgValue)
	}
	if _, ok := h.rules[env.Type]; !ok {
		return nil, nil
	}
	if env.ID == "" {
		return nil, fmt.Errorf("cloudevent missing required event id for type: %s", env.Type)
	}
	if h.outboxLogRepo == nil {
		return nil, errors.New("outbox log repository is required for external event handler")
	}

	var payload externalEventData
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		slog.ErrorContext(ctx, "Unmarshal CloudEvent data failed", slog.String("event_type", env.Type), slog.Any("error", err))
		return nil, err
	}

	if payload.UserID == "" {
		return nil, nil
	}
	if env.Type == badgeUnlockedEventType && (payload.BadgeCode == "" || payload.BadgeName == "") {
		return nil, nil
	}

	logRec, logErr := h.outboxLogRepo.LogProcessed(ctx, env.ID, env.Type, payload.UserID, msgValue)
	if logErr != nil {
		return nil, fmt.Errorf("claim notification outbox log: %w", logErr)
	}
	if logRec == nil {
		slog.DebugContext(ctx, "Duplicate event already recorded in outbox_log, skipping", slog.String("event_type", env.Type), slog.String("event_id", env.ID))
		return nil, nil
	}
	return logRec, nil
}

// DispatchClaimed dispatches an already-claimed external event and persists its outcome to outbox_log.
func (h *ExternalEventHandler) DispatchClaimed(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
	logRec *port.OutboxLogRecord,
) error {
	if env.Type == profileUpdatedEventType {
		return h.dispatchProfileUpdated(ctx, env, msgValue, logRec)
	}
	rule, ok := h.rules[env.Type]
	if !ok {
		return nil
	}

	var payload externalEventData
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		slog.ErrorContext(ctx, "Unmarshal CloudEvent data failed", slog.String("event_type", env.Type), slog.Any("error", err))
		return err
	}

	if payload.UserID == "" {
		return nil
	}
	if env.Type == badgeUnlockedEventType && (payload.BadgeCode == "" || payload.BadgeName == "") {
		return nil
	}

	if env.Type == badgeUnlockedEventType && h.settingRepo != nil {
		if setting, err := h.settingRepo.GetByUserID(ctx, payload.UserID); err == nil && setting != nil {
			payload.PreferredLocale = setting.PreferredLocale()
		}
	}
	title, body, dataMap := rule.Format(&payload)
	dataMap["eventId"] = env.ID
	dataMap["eventType"] = env.Type
	dataMap["source"] = env.Source

	slog.InfoContext(ctx, "Targeted Event matched for user, dispatching notification",
		slog.String("event_type", env.Type),
		slog.String("user_id", payload.UserID),
	)

	var sendErr error
	if h.sendNotificationHandler != nil {
		dispatchCtx, cancel := context.WithTimeout(ctx, defaultDispatchTimeout)
		target := port.NotificationTarget{
			Scope:  port.ScopeDirect,
			UserID: payload.UserID,
		}
		resp, nErr := h.sendNotificationHandler.Handle(dispatchCtx, &command.SendNotificationCommand{
			Target:  target,
			EventID: env.ID,
			Title:   title,
			Body:    body,
			Data:    dataMap,
		})
		cancel()

		inAppSucceeded := false
		if resp != nil {
			for _, ch := range resp.Dispatched {
				if ch == "IN_APP" {
					inAppSucceeded = true
					break
				}
			}
		}

		if inAppSucceeded {
			if nErr != nil {
				slog.WarnContext(ctx, "External event push dispatch failed, but in-app saved successfully",
					slog.String("event_id", env.ID),
					slog.String("event_type", env.Type),
					slog.Any("error", nErr),
				)
			}
			sendErr = nil
		} else {
			sendErr = nErr
		}
	}

	if sendErr != nil {
		slog.ErrorContext(ctx, "Error sending notification for event", slog.String("event_id", env.ID), slog.Any("error", sendErr))
	}

	status := "SUCCESS"
	errMsg := ""
	retryCount := 0
	var nextRetryAt time.Time

	if sendErr != nil {
		errMsg = sendErr.Error()
		currentRetry := 0
		if logRec != nil {
			currentRetry = logRec.RetryCount
		}
		retryCount, status, nextRetryAt = calculateRetryProgression(currentRetry)
		if status == "DEAD_LETTER" {
			slog.ErrorContext(ctx, "External event reached max retry attempts (3), moved to DEAD_LETTER",
				slog.String("event_id", env.ID),
				slog.String("event_type", env.Type),
				slog.Int("attempts", retryCount),
				slog.Any("error", sendErr),
			)
		} else {
			slog.WarnContext(ctx, "External event dispatch failed, scheduled for retry",
				slog.String("event_id", env.ID),
				slog.String("event_type", env.Type),
				slog.Int("attempt", retryCount),
				slog.Time("next_retry_at", nextRetryAt),
				slog.Any("error", sendErr),
			)
		}
	}

	if saveErr := saveLogWithRetry(ctx, h.outboxLogRepo, &port.OutboxLogRecord{
		EventID:      env.ID,
		EventType:    env.Type,
		Payload:      msgValue,
		PartitionKey: payload.UserID,
		Status:       status,
		ErrorMessage: errMsg,
		RetryCount:   retryCount,
		NextRetryAt:  nextRetryAt,
	}); saveErr != nil {
		if sendErr == nil {
			return fmt.Errorf("save notification outbox log: %w", saveErr)
		}
		slog.ErrorContext(ctx, "SaveLog error after notification send failure",
			slog.String("event_id", env.ID),
			slog.String("event_type", env.Type),
			slog.Any("error", saveErr),
		)
	}

	return sendErr
}

func (h *ExternalEventHandler) claimProfileUpdated(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
) (*port.OutboxLogRecord, error) {
	if h.settingRepo == nil || env.ID == "" || h.outboxLogRepo == nil {
		return nil, nil
	}
	var payload externalEventData
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		return nil, fmt.Errorf("unmarshal ProfileUpdated payload: %w", err)
	}
	if payload.UserID == "" || payload.PreferredLocale == "" {
		return nil, nil
	}

	logRec, logErr := h.outboxLogRepo.LogProcessed(ctx, env.ID, env.Type, payload.UserID, msgValue)
	if logErr != nil {
		return nil, fmt.Errorf("claim notification outbox log: %w", logErr)
	}
	return logRec, nil
}

func (h *ExternalEventHandler) dispatchProfileUpdated(
	ctx context.Context,
	env *cloudEventEnvelope,
	msgValue []byte,
	logRec *port.OutboxLogRecord,
) error {
	if h.settingRepo == nil || env.ID == "" || h.outboxLogRepo == nil {
		return nil
	}
	var payload externalEventData
	if err := json.Unmarshal(env.Data, &payload); err != nil {
		return fmt.Errorf("unmarshal ProfileUpdated payload: %w", err)
	}
	if payload.UserID == "" || payload.PreferredLocale == "" {
		return nil
	}

	var syncErr error
	setting, err := h.settingRepo.GetByUserID(ctx, payload.UserID)
	if err != nil {
		syncErr = fmt.Errorf("load notification setting for locale sync: %w", err)
	} else {
		if setting == nil {
			setting, err = aggregate.NewDefaultSetting(payload.UserID)
			if err != nil {
				syncErr = fmt.Errorf("create default notification setting: %w", err)
			}
		}
		if syncErr == nil {
			normalized := i18n.Normalize(payload.PreferredLocale).String()
			if setting.PreferredLocale() != normalized {
				setting.SetPreferredLocale(normalized)
				if err := h.settingRepo.Save(ctx, setting); err != nil {
					syncErr = fmt.Errorf("save synced preferred_locale: %w", err)
				} else {
					slog.InfoContext(ctx, "Synced notification preferred_locale from ProfileUpdated",
						slog.String("user_id", payload.UserID),
						slog.String("locale", normalized),
					)
				}
			}
		}
	}

	status := "SUCCESS"
	errMsg := ""
	retryCount := 0
	var nextRetryAt time.Time
	if syncErr != nil {
		errMsg = syncErr.Error()
		currentRetry := 0
		if logRec != nil {
			currentRetry = logRec.RetryCount
		}
		retryCount, status, nextRetryAt = calculateRetryProgression(currentRetry)
	}

	if saveErr := saveLogWithRetry(ctx, h.outboxLogRepo, &port.OutboxLogRecord{
		EventID:      env.ID,
		EventType:    env.Type,
		Payload:      msgValue,
		PartitionKey: payload.UserID,
		Status:       status,
		ErrorMessage: errMsg,
		RetryCount:   retryCount,
		NextRetryAt:  nextRetryAt,
	}); saveErr != nil {
		if syncErr == nil {
			return fmt.Errorf("save notification outbox log: %w", saveErr)
		}
		slog.ErrorContext(ctx, "SaveLog error after ProfileUpdated sync failure",
			slog.String("event_id", env.ID),
			slog.Any("error", saveErr),
		)
	}
	return syncErr
}
