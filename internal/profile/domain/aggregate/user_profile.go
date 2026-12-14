package aggregate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
	"github.com/viethung213/gym-companion/internal/profile/domain/entity"
	"github.com/viethung213/gym-companion/internal/profile/domain/event"
	"github.com/viethung213/gym-companion/internal/profile/domain/service"
	"github.com/viethung213/gym-companion/internal/profile/domain/vo"
)

// DefaultAvatarURL is the fallback avatar image URL used when user profile omits an avatar.
const DefaultAvatarURL = "https://lqhhwimtzrcrmyfhlizv.supabase.co/storage/v1/object/public/" +
	"gym-companion-assets/avatar_default/male/avatar-vo-tri-loopy-cute.jpg"

type UserProfile struct {
	userID                string
	fullName              string
	avatarURL             string
	biologicalMetrics     vo.BiologicalMetrics
	experienceLevel       string
	goals                 []string
	preferredWorkoutTimes []string
	availableEquipment    []vo.Equipment
	preferredMuscleGroups []vo.MuscleGroup
	coachStyle            string
	targetWeightKg        float64
	targetBodyFatPercent  float64
	injuries              []*entity.Injury
	periodicMetrics       []vo.PeriodicMetric
	completionRate        float64
	aiCoachActivated      bool
	timezone              vo.Timezone
	preferredLocale       string
	onboardingFinishedAt  time.Time
	createdAt             time.Time
	updatedAt             time.Time

	domainEvents []any
}

func NewUserProfile(
	userID string,
	bio vo.BiologicalMetrics,
	experienceLevel string,
	goals []string,
	preferredWorkoutTimes []string,
	availableEquipment []vo.Equipment,
	preferredMuscleGroups []vo.MuscleGroup,
	coachStyle string,
	targetWeightKg float64,
	targetBodyFatPercent float64,
	injuries []*entity.Injury,
) (*UserProfile, error) {
	if userID == "" {
		return nil, errors.New("user_id required")
	}
	if err := validateTraining(availableEquipment, preferredMuscleGroups); err != nil {
		return nil, err
	}
	if err := validateWorkoutTimes(preferredWorkoutTimes); err != nil {
		return nil, err
	}

	now := time.Now()
	calc := service.NewCompletionCalculator()
	result := calc.Calculate(
		bio,
		experienceLevel,
		goals,
		preferredWorkoutTimes,
		availableEquipment,
		preferredMuscleGroups,
		coachStyle,
		targetWeightKg,
		injuries,
	)

	periodicMetrics := make([]vo.PeriodicMetric, 0)
	if bio.WeightKg() > 0 {
		initialMetric, err := vo.NewPeriodicMetric(uuid.NewString(), bio.WeightKg(), 0, "", now)
		if err == nil {
			periodicMetrics = append(periodicMetrics, initialMetric)
		}
	}

	copiedGoals := copyStringSlice(goals)
	copiedTimes := copyStringSlice(preferredWorkoutTimes)
	copiedEquip := copySlice(availableEquipment)
	copiedMuscles := copySlice(preferredMuscleGroups)
	copiedInjuries := copyInjurySlice(injuries)

	p := &UserProfile{
		userID:                userID,
		avatarURL:             DefaultAvatarURL,
		biologicalMetrics:     bio,
		experienceLevel:       experienceLevel,
		goals:                 copiedGoals,
		preferredWorkoutTimes: copiedTimes,
		availableEquipment:    copiedEquip,
		preferredMuscleGroups: copiedMuscles,
		coachStyle:            coachStyle,
		targetWeightKg:        targetWeightKg,
		targetBodyFatPercent:  targetBodyFatPercent,
		injuries:              copiedInjuries,
		periodicMetrics:       periodicMetrics,
		completionRate:        result.CompletionRate,
		aiCoachActivated:      result.AICoachActivated,
		createdAt:             now,
		updatedAt:             now,
		domainEvents:          make([]any, 0),
	}

	// ProfileCompleted waits for FinishOnboarding: a new profile has not finished onboarding.
	p.RecordEvent(event.NewProfileUpdatedEvent(userID, bio, p.goals, result.CompletionRate, now,
		changedFields(&profileState{}, p.state())))

	return p, nil
}

// NewBlankUserProfile creates an empty profile: every field unset, nothing assumed.
func NewBlankUserProfile(userID string, now time.Time) (*UserProfile, error) {
	if userID == "" {
		return nil, errors.New("user_id required")
	}
	return &UserProfile{
		userID:       userID,
		avatarURL:    DefaultAvatarURL,
		createdAt:    now,
		updatedAt:    now,
		domainEvents: make([]any, 0),
	}, nil
}

func ReconstituteUserProfile(
	userID string,
	bio vo.BiologicalMetrics,
	experienceLevel string,
	goals []string,
	preferredWorkoutTimes []string,
	availableEquipment []vo.Equipment,
	preferredMuscleGroups []vo.MuscleGroup,
	coachStyle string,
	targetWeightKg float64,
	targetBodyFatPercent float64,
	injuries []*entity.Injury,
	periodicMetrics []vo.PeriodicMetric,
	completionRate float64,
	aiCoachActivated bool,
	createdAt time.Time,
	updatedAt time.Time,
) *UserProfile {
	return &UserProfile{
		userID:                userID,
		biologicalMetrics:     bio,
		experienceLevel:       experienceLevel,
		goals:                 copyStringSlice(goals),
		preferredWorkoutTimes: copyStringSlice(preferredWorkoutTimes),
		availableEquipment:    copySlice(availableEquipment),
		preferredMuscleGroups: copySlice(preferredMuscleGroups),
		coachStyle:            coachStyle,
		targetWeightKg:        targetWeightKg,
		targetBodyFatPercent:  targetBodyFatPercent,
		injuries:              copyInjurySlice(injuries),
		periodicMetrics:       copyPeriodicMetricSlice(periodicMetrics),
		completionRate:        completionRate,
		aiCoachActivated:      aiCoachActivated,
		createdAt:             createdAt,
		updatedAt:             updatedAt,
		domainEvents:          make([]any, 0),
	}
}

func (p *UserProfile) UserID() string    { return p.userID }
func (p *UserProfile) FullName() string  { return p.fullName }
func (p *UserProfile) AvatarURL() string { return p.avatarURL }
func (p *UserProfile) SetIdentity(fullName, avatarURL string) {
	if fullName != "" {
		p.fullName = fullName
	}
	url := strings.TrimSpace(avatarURL)
	if url == "" {
		url = DefaultAvatarURL
	}
	p.avatarURL = url
}

func (p *UserProfile) UpdateIdentity(fullName, avatarURL *string) error {
	if fullName == nil && avatarURL == nil {
		return derror.ErrEmptyIdentityUpdate
	}

	hasChange := false
	if fullName != nil {
		name := strings.TrimSpace(*fullName)
		if len(name) > 100 {
			return derror.ErrInvalidFullName
		}
		if name != "" && name != p.fullName {
			p.fullName = name
			hasChange = true
		}
	}

	if avatarURL != nil {
		url := strings.TrimSpace(*avatarURL)
		if url == "" {
			url = DefaultAvatarURL
		}
		if url != p.avatarURL {
			p.avatarURL = url
			hasChange = true
		}
	}

	if !hasChange {
		return nil
	}

	p.updatedAt = time.Now()
	p.RecordEvent(event.NewUserIdentityUpdatedEvent(p.userID, p.fullName, p.avatarURL, p.updatedAt))
	return nil
}
func (p *UserProfile) BiologicalMetrics() vo.BiologicalMetrics { return p.biologicalMetrics }
func (p *UserProfile) ExperienceLevel() string                 { return p.experienceLevel }
func (p *UserProfile) Goals() []string                         { return copyStringSlice(p.goals) }
func (p *UserProfile) PreferredWorkoutTimes() []string {
	return copyStringSlice(p.preferredWorkoutTimes)
}
func (p *UserProfile) AvailableEquipment() []vo.Equipment { return copySlice(p.availableEquipment) }
func (p *UserProfile) PreferredMuscleGroups() []vo.MuscleGroup {
	return copySlice(p.preferredMuscleGroups)
}
func (p *UserProfile) CoachStyle() string            { return p.coachStyle }
func (p *UserProfile) TargetWeightKg() float64       { return p.targetWeightKg }
func (p *UserProfile) TargetBodyFatPercent() float64 { return p.targetBodyFatPercent }
func (p *UserProfile) Injuries() []*entity.Injury    { return copyInjurySlice(p.injuries) }
func (p *UserProfile) PeriodicMetrics() []vo.PeriodicMetric {
	return copyPeriodicMetricSlice(p.periodicMetrics)
}
func (p *UserProfile) CompletionRate() float64 { return p.completionRate }
func (p *UserProfile) AICoachActivated() bool  { return p.aiCoachActivated }
func (p *UserProfile) CreatedAt() time.Time    { return p.createdAt }
func (p *UserProfile) UpdatedAt() time.Time    { return p.updatedAt }

// Timezone returns the athlete's IANA zone; slot times are wall clock in it.
func (p *UserProfile) Timezone() vo.Timezone {
	if p.timezone == "" {
		return vo.DefaultTimezone
	}
	return p.timezone
}

// SetTimezone records the athlete's zone, parsed by vo.ParseTimezone.
// The zero value keeps the current zone, so an update that omits it changes nothing.
func (p *UserProfile) SetTimezone(tz vo.Timezone) {
	if tz != "" {
		p.timezone = tz
	}
}

// PreferredLocale returns the athlete's preferred language ("en" or "vi"), defaulting to "en".
func (p *UserProfile) PreferredLocale() string {
	if p.preferredLocale == "vi" {
		return "vi"
	}
	return "en"
}

// SetPreferredLocale updates the athlete's preferred language when a supported locale is given.
// An empty string keeps the current locale unchanged.
func (p *UserProfile) SetPreferredLocale(locale string) {
	switch strings.ToLower(strings.TrimSpace(locale)) {
	case "vi", "vi-vn":
		p.preferredLocale = "vi"
	case "en", "en-us", "en-gb":
		p.preferredLocale = "en"
	}
}

// Field codes reported by MissingFields.
const (
	FieldGoal            = "goal"
	FieldExperienceLevel = "experience_level"
	FieldWorkoutTimes    = "workout_times"
	FieldEquipment       = "equipment"
	FieldWeight          = "weight"
	FieldHeight          = "height"
	FieldDateOfBirth     = "date_of_birth"
	FieldGender          = "gender"
)

// MissingFields lists what a complete profile still lacks. A complete profile
// starts both the roadmap and the daily menu: coaching plans from the training
// fields and bodyweight, nutrition computes calories from the body data, the
// goal and the weekly sessions.
func (p *UserProfile) MissingFields() []string {
	var missing []string
	bio := p.biologicalMetrics
	if len(p.goals) == 0 {
		missing = append(missing, FieldGoal)
	}
	if p.experienceLevel == "" {
		missing = append(missing, FieldExperienceLevel)
	}
	if len(p.preferredWorkoutTimes) == 0 {
		missing = append(missing, FieldWorkoutTimes)
	}
	if len(p.availableEquipment) == 0 {
		missing = append(missing, FieldEquipment)
	}
	if bio.WeightKg() <= 0 {
		missing = append(missing, FieldWeight)
	}
	if bio.HeightCm() <= 0 {
		missing = append(missing, FieldHeight)
	}
	if bio.Age() <= 0 {
		missing = append(missing, FieldDateOfBirth)
	}
	if bio.Gender() == "" {
		missing = append(missing, FieldGender)
	}
	return missing
}

// OnboardingFinishedAt is when the athlete finished (or skipped) onboarding; zero before.
func (p *UserProfile) OnboardingFinishedAt() time.Time { return p.onboardingFinishedAt }

// RestoreOnboardingFinishedAt sets the stored value when the profile is loaded.
func (p *UserProfile) RestoreOnboardingFinishedAt(t time.Time) { p.onboardingFinishedAt = t }

// FinishOnboarding records that the athlete left onboarding, once. A profile
// complete at that moment gets ProfileCompleted, which starts the plan and the menu.
func (p *UserProfile) FinishOnboarding(now time.Time) {
	if !p.onboardingFinishedAt.IsZero() {
		return
	}
	p.onboardingFinishedAt = now
	p.updatedAt = now
	if len(p.MissingFields()) == 0 {
		p.recordCompleted()
	}
}

func (p *UserProfile) recordCompleted() {
	p.RecordEvent(event.NewProfileCompletedEvent(
		p.userID, p.biologicalMetrics, p.goals, p.injuries, p.preferredWorkoutTimes, p.updatedAt,
	))
}

// validateTraining rejects unknown equipment or muscle group codes, which may
// reach the aggregate from stored JSONB or callers.
// MaxWorkoutSlotsPerWeek caps the weekly slots an athlete may select. The coach
// schedules one session per slot: up to six training sessions (BR-AC-01), the
// rest active recovery. Must match coaching roadmap.MaxSlotsPerWeek.
const MaxWorkoutSlotsPerWeek = 10

// validateWorkoutTimes rejects more than MaxWorkoutSlotsPerWeek distinct slots.
func validateWorkoutTimes(times []string) error {
	distinct := make(map[string]struct{}, len(times))
	for _, t := range times {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			distinct[t] = struct{}{}
		}
	}
	if len(distinct) > MaxWorkoutSlotsPerWeek {
		return fmt.Errorf("%w: %d selected, at most %d", derror.ErrTooManyWorkoutSlots, len(distinct), MaxWorkoutSlotsPerWeek)
	}
	return nil
}

func validateTraining(equipment []vo.Equipment, muscles []vo.MuscleGroup) error {
	for _, e := range equipment {
		if !e.Valid() {
			return fmt.Errorf("%w: unknown equipment %q", derror.ErrInvalidTaxonomy, e)
		}
	}
	for _, m := range muscles {
		if !m.Valid() {
			return fmt.Errorf("%w: unknown muscle group %q", derror.ErrInvalidTaxonomy, m)
		}
	}
	return nil
}

func copySlice[T any](s []T) []T {
	if s == nil {
		return nil
	}
	c := make([]T, len(s))
	copy(c, s)
	return c
}

func copyStringSlice(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	res := make([]string, len(s))
	copy(res, s)
	return res
}

func copyInjurySlice(injuries []*entity.Injury) []*entity.Injury {
	if len(injuries) == 0 {
		return nil
	}
	res := make([]*entity.Injury, len(injuries))
	for i, inj := range injuries {
		if inj != nil {
			res[i] = inj.Clone()
		}
	}
	return res
}

func copyPeriodicMetricSlice(metrics []vo.PeriodicMetric) []vo.PeriodicMetric {
	if len(metrics) == 0 {
		return nil
	}
	res := make([]vo.PeriodicMetric, len(metrics))
	copy(res, metrics)
	return res
}

func (p *UserProfile) PopEvents() []any {
	events := p.domainEvents
	p.domainEvents = make([]any, 0)
	return events
}

func (p *UserProfile) RecordEvent(event any) {
	p.domainEvents = append(p.domainEvents, event)
}

func (p *UserProfile) UpdateProfile(
	bio vo.BiologicalMetrics,
	experienceLevel string,
	goals []string,
	preferredWorkoutTimes []string,
	availableEquipment []vo.Equipment,
	preferredMuscleGroups []vo.MuscleGroup,
	coachStyle string,
	targetWeightKg float64,
	targetBodyFatPercent float64,
	bodyFatPercent ...float64,
) error {
	if err := validateTraining(availableEquipment, preferredMuscleGroups); err != nil {
		return err
	}
	// Only a changed selection is checked, so writes that pass the stored slots
	// through (e.g. logging body metrics) keep working for older profiles.
	if !slices.Equal(preferredWorkoutTimes, p.preferredWorkoutTimes) {
		if err := validateWorkoutTimes(preferredWorkoutTimes); err != nil {
			return err
		}
	}

	prev := p.state()

	hasBodyFat := len(bodyFatPercent) > 0 && bodyFatPercent[0] > 0
	if bio.WeightKg() > 0 || bio.HeightCm() > 0 || !bio.DateOfBirth().IsZero() || bio.Gender() != "" || hasBodyFat {
		w := bio.WeightKg()
		if w <= 0 {
			w = p.biologicalMetrics.WeightKg()
		}
		h := bio.HeightCm()
		if h <= 0 {
			h = p.biologicalMetrics.HeightCm()
		}
		dob := bio.DateOfBirth()
		if dob.IsZero() {
			dob = p.biologicalMetrics.DateOfBirth()
		}
		g := bio.Gender()
		if g == "" {
			g = p.biologicalMetrics.Gender()
		}
		if dob.IsZero() {
			age := bio.Age()
			if age <= 0 {
				age = p.biologicalMetrics.Age()
			}
			newBio, err := vo.NewBiologicalMetrics(w, h, age, g)
			if err == nil {
				p.biologicalMetrics = newBio
			}
		} else {
			newBio, err := vo.NewBiologicalMetricsWithDOB(w, h, dob, g)
			if err == nil {
				p.biologicalMetrics = newBio
			}
		}

		bf := float64(0)
		if hasBodyFat {
			bf = bodyFatPercent[0]
		}

		if len(p.periodicMetrics) > 0 {
			latestIdx := len(p.periodicMetrics) - 1
			latest := p.periodicMetrics[latestIdx]
			if bf <= 0 {
				bf = latest.BodyFatPercent()
			}
			updatedMetric, err := vo.NewPeriodicMetric(
				latest.ID(),
				w,
				bf,
				latest.ProgressPhotoURL(),
				latest.LoggedAt(),
			)
			if err == nil {
				p.periodicMetrics[latestIdx] = updatedMetric
			}
		} else if w > 0 {
			newMetric, err := vo.NewPeriodicMetric(
				uuid.New().String(),
				w,
				bf,
				"",
				time.Now(),
			)
			if err == nil {
				p.periodicMetrics = append(p.periodicMetrics, newMetric)
			}
		}
	}

	if experienceLevel != "" {
		p.experienceLevel = experienceLevel
	}
	if len(goals) > 0 {
		p.goals = copyStringSlice(goals)
	}
	if len(preferredWorkoutTimes) > 0 {
		p.preferredWorkoutTimes = copyStringSlice(preferredWorkoutTimes)
	}
	if len(availableEquipment) > 0 {
		p.availableEquipment = copySlice(availableEquipment)
	}
	if len(preferredMuscleGroups) > 0 {
		p.preferredMuscleGroups = copySlice(preferredMuscleGroups)
	}
	if coachStyle != "" {
		p.coachStyle = coachStyle
	}
	if targetWeightKg > 0 {
		p.targetWeightKg = targetWeightKg
	}
	if targetBodyFatPercent > 0 {
		p.targetBodyFatPercent = targetBodyFatPercent
	}
	p.recordUpdate(prev)
	return nil
}

// recordUpdate stamps the change, recomputes completion and records ProfileUpdated (with the
// changed fields), plus ProfileCompleted when a finished onboarding has just become ready for a
// roadmap.
func (p *UserProfile) recordUpdate(prev *profileState) {
	p.updatedAt = time.Now()

	calc := service.NewCompletionCalculator()
	result := calc.Calculate(
		p.biologicalMetrics,
		p.experienceLevel,
		p.goals,
		p.preferredWorkoutTimes,
		p.availableEquipment,
		p.preferredMuscleGroups,
		p.coachStyle,
		p.targetWeightKg,
		p.injuries,
	)
	p.completionRate = result.CompletionRate
	p.aiCoachActivated = result.AICoachActivated

	p.RecordEvent(event.NewProfileUpdatedEvent(p.userID, p.biologicalMetrics, p.goals, result.CompletionRate,
		p.updatedAt, changedFields(prev, p.state())).WithPreferredLocale(p.PreferredLocale()))

	if !p.onboardingFinishedAt.IsZero() && !prev.complete && len(p.MissingFields()) == 0 {
		p.recordCompleted()
	}
}

// ReplaceWorkoutSlot swaps the weekly slot from for to, keeping the order of the others;
// an empty to removes it. Slots match in canonical form ("wed:17:30-19:00").
func (p *UserProfile) ReplaceWorkoutSlot(from, to string) error {
	key, ok := canonicalWorkoutSlot(from)
	if !ok {
		return fmt.Errorf("%w: %q", derror.ErrWorkoutSlotNotFound, from)
	}
	target := ""
	if to != "" {
		if target, ok = canonicalWorkoutSlot(to); !ok {
			return fmt.Errorf("%w: %q", derror.ErrInvalidWorkoutSlot, to)
		}
	}

	at := -1
	for i, t := range p.preferredWorkoutTimes {
		c, _ := canonicalWorkoutSlot(t)
		switch {
		case target != "" && c == target:
			return fmt.Errorf("%w: %s", derror.ErrDuplicateWorkoutSlot, target)
		case c == key && at < 0:
			at = i
		}
	}
	if at < 0 {
		return fmt.Errorf("%w: %s", derror.ErrWorkoutSlotNotFound, key)
	}

	next := copyStringSlice(p.preferredWorkoutTimes)
	if target == "" {
		if len(next) <= 1 {
			return derror.ErrLastWorkoutSlot
		}
		next = slices.Delete(next, at, at+1)
	} else {
		next[at] = target
	}
	if err := validateWorkoutTimes(next); err != nil {
		return err
	}

	prev := p.state()
	p.preferredWorkoutTimes = next
	p.recordUpdate(prev)
	return nil
}

// workoutDay returns the short day code of a day name, short name or number (0 or 7 = Sunday).
func workoutDay(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "mon", "monday", "1":
		return "mon", true
	case "tue", "tuesday", "2":
		return "tue", true
	case "wed", "wednesday", "3":
		return "wed", true
	case "thu", "thursday", "4":
		return "thu", true
	case "fri", "friday", "5":
		return "fri", true
	case "sat", "saturday", "6":
		return "sat", true
	case "sun", "sunday", "0", "7":
		return "sun", true
	default:
		return "", false
	}
}

// canonicalWorkoutSlot reads "wed:17:30-19:00" or "WED 17:30-19:00" (end optional) the way
// coaching does, and renders it as "wed:17:30-19:00".
func canonicalWorkoutSlot(s string) (string, bool) {
	s = strings.TrimSpace(s)
	day, rng, found := strings.Cut(s, ":")
	if _, ok := workoutDay(day); !found || !ok {
		fields := strings.Fields(s)
		if len(fields) != 2 {
			return "", false
		}
		day, rng = fields[0], fields[1]
	}
	code, ok := workoutDay(day)
	if !ok {
		return "", false
	}
	start, end, hasEnd := strings.Cut(strings.TrimSpace(rng), "-")
	start, end = strings.TrimSpace(start), strings.TrimSpace(end)
	if _, err := time.Parse("15:04", start); err != nil {
		return "", false
	}
	if !hasEnd {
		return code + ":" + start, true
	}
	if _, err := time.Parse("15:04", end); err != nil {
		return "", false
	}
	return code + ":" + start + "-" + end, true
}

//nolint:gocritic // heavy value object passed by value
func (p *UserProfile) AddPeriodicMetric(metric vo.PeriodicMetric) {
	p.periodicMetrics = append(p.periodicMetrics, metric)
	p.updatedAt = time.Now()
}

func (p *UserProfile) AddInjury(injury *entity.Injury) error {
	for _, existing := range p.injuries {
		if existing.SameLocation(injury) && !existing.IsRecovered() {
			return derror.ErrInjuryAlreadyActive
		}
	}
	injCopy := injury.Clone()
	p.injuries = append(p.injuries, injCopy)
	p.updatedAt = time.Now()
	p.RecordEvent(event.NewInjuryReportedEvent(p.userID, injCopy))
	return nil
}

func (p *UserProfile) RecoverInjury(injuryID string, recoveredAt time.Time) error {
	var target *entity.Injury
	for _, inj := range p.injuries {
		if inj.ID() == injuryID {
			target = inj
			break
		}
	}
	if target == nil {
		return derror.ErrInjuryNotFound
	}

	err := target.Recover(recoveredAt)
	if err != nil {
		return err
	}
	p.updatedAt = time.Now()
	p.RecordEvent(event.NewInjuryRecoveredEvent(p.userID, target, recoveredAt))
	return nil
}
