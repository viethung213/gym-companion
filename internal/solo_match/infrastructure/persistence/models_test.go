package persistence_test

import (
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/shared/i18n"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/solo_match/domain/entity"
	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
	"github.com/viethung213/gym-companion/internal/solo_match/infrastructure/persistence"
)

func TestModels_Mapping(t *testing.T) {
	now := time.Now().UTC()

	// 1. User Snapshot Model
	snapshot, err := entity.NewUserSnapshot("u_1", "Nguyen Van A", "https://avatar.png", now)
	if err != nil {
		t.Fatalf("NewUserSnapshot err: %v", err)
	}
	modelSnapshot := persistence.FromDomainUserSnapshot(snapshot)
	if modelSnapshot.UserID != "u_1" || modelSnapshot.DisplayName != "Nguyen Van A" {
		t.Errorf("FromDomainUserSnapshot mismatch")
	}
	recoveredSnapshot, err := modelSnapshot.ToDomain()
	if err != nil {
		t.Fatalf("ToDomain snapshot err: %v", err)
	}
	if recoveredSnapshot.UserID() != "u_1" || recoveredSnapshot.DisplayName() != "Nguyen Van A" {
		t.Errorf("recoveredSnapshot mismatch")
	}

	// 2. Participant Model
	part, err := entity.NewMatchParticipant("p_1", "m_1", "u_1")
	if err != nil {
		t.Fatalf("NewMatchParticipant err: %v", err)
	}
	_ = part.RecordResult(25, now)
	modelPart := persistence.FromDomainParticipant(part)
	if modelPart.ID != "p_1" || modelPart.ScoreValue != 25 {
		t.Errorf("FromDomainParticipant mismatch")
	}
	recoveredPart, err := modelPart.ToDomain()
	if err != nil {
		t.Fatalf("ToDomain participant err: %v", err)
	}
	if recoveredPart.ID() != "p_1" || recoveredPart.Score().Value() != 25 {
		t.Errorf("recoveredPart mismatch")
	}

	// 3. Solo Match Model
	part2, _ := entity.NewMatchParticipant("p_2", "m_1", "u_2")
	_ = part2.RecordResult(20, now)

	match, err := aggregate.NewSoloMatchWithSource(
		"m_1", "ex_1", "Push Up", valueobject.ChallengeTypeReps,
		[]*entity.MatchParticipant{part, part2}, valueobject.MatchSourceQueue, now,
	)
	if err != nil {
		t.Fatalf("NewSoloMatch err: %v", err)
	}
	modelMatch := persistence.FromDomainSoloMatch(match)
	if modelMatch.ID != "m_1" || len(modelMatch.Participants) != 2 {
		t.Errorf("FromDomainSoloMatch mismatch")
	}
	recoveredMatch, err := modelMatch.ToDomain(i18n.LocaleEN)
	if err != nil {
		t.Fatalf("ToDomain match err: %v", err)
	}
	if recoveredMatch.ID() != "m_1" || len(recoveredMatch.Participants()) != 2 {
		t.Errorf("recoveredMatch mismatch")
	}

	// 4. System Bot Model
	botModel := persistence.SystemBotModel{
		UserID:          "u_bot_1",
		DifficultyLevel: "INTERMEDIATE",
		IsActive:        true,
		UserSnapshot:    modelSnapshot,
	}
	if botModel.TableName() != "solo_match.system_bots" {
		t.Errorf("SystemBotModel TableName mismatch: %s", botModel.TableName())
	}
	if botModel.UserSnapshot.DisplayName != "Nguyen Van A" {
		t.Errorf("UserSnapshot mapping mismatch")
	}
}

func TestSoloMatchModel_KeepsSource(t *testing.T) {
	p1, _ := entity.NewMatchParticipant("p1", "m1", "u1")
	p2, _ := entity.NewMatchParticipant("p2", "m1", "u2")
	m, err := aggregate.NewSoloMatchWithSource("m1", "ex", "Squat", valueobject.ChallengeTypeReps,
		[]*entity.MatchParticipant{p1, p2}, valueobject.MatchSourceInvite, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	model := persistence.FromDomainSoloMatch(m)
	if model.Source != "INVITE" {
		t.Fatalf("model source = %q", model.Source)
	}
	back, err := model.ToDomain(i18n.LocaleEN)
	if err != nil {
		t.Fatal(err)
	}
	if back.Source() != valueobject.MatchSourceInvite {
		t.Fatalf("domain source = %s", back.Source())
	}
	model.Source = ""
	legacy, err := model.ToDomain(i18n.LocaleEN)
	if err != nil || legacy.Source() != valueobject.MatchSourceQueue {
		t.Fatalf("legacy row: source=%v err=%v", legacy, err)
	}
}
