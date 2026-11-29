package aggregate

import (
	"time"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/event"
)

// MotionSpecification is the aggregate root holding AI model URLs, pose rules, and audio scripts for an exercise.
type MotionSpecification struct {
	exerciseID             string
	exerciseName           string
	onnxPoseURL            string
	onnxReidURL            string
	localRulesURL          string
	dialogueEngineURL      string
	recommendedCameraAngle string
	isReady                bool
	createdAt              time.Time
	updatedAt              time.Time
	events                 []interface{}
}

// NewDraftMotionSpecification creates an initial draft (is_ready = false) with provided ONNX model URLs.
func NewDraftMotionSpecification(exerciseID, exerciseName, poseURL, reidURL string) *MotionSpecification {
	now := time.Now().UTC()
	if exerciseName == "" {
		exerciseName = exerciseID
	}
	return &MotionSpecification{
		exerciseID:   exerciseID,
		exerciseName: exerciseName,
		onnxPoseURL:  poseURL,
		onnxReidURL:  reidURL,
		isReady:      false,
		createdAt:    now,
		updatedAt:    now,
	}
}

// RestoreMotionSpecification restores a persisted MotionSpecification from its stored fields (used by repository).
func RestoreMotionSpecification(
	exerciseID, exerciseName, onnxPoseURL, onnxReidURL, localRulesURL, dialogueEngineURL string,
	recommendedCameraAngle string,
	isReady bool,
	createdAt, updatedAt time.Time,
) *MotionSpecification {
	return &MotionSpecification{
		exerciseID:             exerciseID,
		exerciseName:           exerciseName,
		onnxPoseURL:            onnxPoseURL,
		onnxReidURL:            onnxReidURL,
		localRulesURL:          localRulesURL,
		dialogueEngineURL:      dialogueEngineURL,
		recommendedCameraAngle: recommendedCameraAngle,
		isReady:                isReady,
		createdAt:              createdAt,
		updatedAt:              updatedAt,
	}
}

// UpdateSpec updates the motion specification details, recomputes is_ready, and records a MotionSpecificationUpdated domain event.
func (m *MotionSpecification) UpdateSpec(
	onnxPoseURL, onnxReidURL, localRulesURL, dialogueEngineURL string,
	recommendedCameraAngle string,
) {
	if onnxPoseURL != "" {
		m.onnxPoseURL = onnxPoseURL
	}
	if onnxReidURL != "" {
		m.onnxReidURL = onnxReidURL
	}
	if localRulesURL != "" {
		m.localRulesURL = localRulesURL
	}
	if dialogueEngineURL != "" {
		m.dialogueEngineURL = dialogueEngineURL
	}
	if recommendedCameraAngle != "" {
		m.recommendedCameraAngle = recommendedCameraAngle
	}
	m.isReady = m.IsComplete()
	m.updatedAt = time.Now().UTC()

	m.events = append(m.events, event.MotionSpecificationUpdated{
		ExerciseID:             m.exerciseID,
		OnnxPoseURL:            m.onnxPoseURL,
		OnnxReidURL:            m.onnxReidURL,
		LocalRulesURL:          m.localRulesURL,
		DialogueEngineURL:      m.dialogueEngineURL,
		RecommendedCameraAngle: m.recommendedCameraAngle,
		IsReady:                m.isReady,
		UpdatedAt:              m.updatedAt,
	})
}

// IsComplete returns true when pose & reid ONNX URLs, local rules URL, and dialogue engine URL are present.
func (m *MotionSpecification) IsComplete() bool {
	return m.onnxPoseURL != "" && m.onnxReidURL != "" && m.localRulesURL != "" && m.dialogueEngineURL != ""
}

// PopEvents returns and clears recorded domain events.
func (m *MotionSpecification) PopEvents() []interface{} {
	evs := m.events
	m.events = nil
	return evs
}

// ExerciseID returns the exercise ID.
func (m *MotionSpecification) ExerciseID() string { return m.exerciseID }

// ExerciseName returns the exercise name.
func (m *MotionSpecification) ExerciseName() string {
	if m.exerciseName != "" {
		return m.exerciseName
	}
	return m.exerciseID
}

// OnnxPoseURL returns the ONNX pose model URL.
func (m *MotionSpecification) OnnxPoseURL() string { return m.onnxPoseURL }

// OnnxReidURL returns the ONNX reid model URL.
func (m *MotionSpecification) OnnxReidURL() string { return m.onnxReidURL }

// LocalRulesURL returns the local rules URL.
func (m *MotionSpecification) LocalRulesURL() string { return m.localRulesURL }

// DialogueEngineURL returns the audio dialogue config S3 URL.
func (m *MotionSpecification) DialogueEngineURL() string { return m.dialogueEngineURL }

// RecommendedCameraAngle returns recommended camera orientation.
func (m *MotionSpecification) RecommendedCameraAngle() string { return m.recommendedCameraAngle }

// IsReady returns whether this specification is fully configured and ready for AI-powered sessions.
func (m *MotionSpecification) IsReady() bool { return m.isReady }

// CreatedAt returns creation timestamp.
func (m *MotionSpecification) CreatedAt() time.Time { return m.createdAt }

// UpdatedAt returns update timestamp.
func (m *MotionSpecification) UpdatedAt() time.Time { return m.updatedAt }
