//go:build unit

package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	"github.com/viethung213/gym-companion/internal/auth/domain/event"
	"github.com/viethung213/gym-companion/internal/auth/domain/vo"
)

func TestSendOTPHandler(t *testing.T) {
	ctx := context.Background()
	otpRepo := newMockOTPRepo()
	hasher := &mockHasher{}
	eventRecorder := &mockEventRecorder{}
	txMgr := &mockTxManager{}

	handler := NewSendOTPHandler(otpRepo, hasher, eventRecorder, txMgr)

	// Test 1: Send OTP Success
	res, err := handler.Handle(ctx, SendOTPCommand{
		Identifier: "0912345678",
		Purpose:    "register",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Success || res.OTPToken == "" {
		t.Fatalf("expected success and valid otp token, got %+v", res)
	}
	if len(eventRecorder.events) != 1 {
		t.Fatalf("expected 1 outbox event recorded, got %d", len(eventRecorder.events))
	}
	otpEv, ok := eventRecorder.events[0].(event.OTPSentEvent)
	if !ok {
		t.Fatalf("expected OTPSentEvent, got %T", eventRecorder.events[0])
	}
	if len(otpEv.Code) != 6 {
		t.Fatalf("expected 6-digit otp code, got %s", otpEv.Code)
	}

	// Test 2: Cooldown error on immediate resend
	_, err = handler.Handle(ctx, SendOTPCommand{
		Identifier: "0912345678",
		Purpose:    "register",
	})
	if err == nil || err != derror.ErrOTPResendCooldown {
		t.Fatalf("expected ErrOTPResendCooldown, got %v", err)
	}

	// Test 3: Empty identifier validation
	_, err = handler.Handle(ctx, SendOTPCommand{
		Identifier: "",
		Purpose:    "register",
	})
	if err == nil {
		t.Fatalf("expected error on empty identifier")
	}

	// Test 4: Resend OTP after cooldown succeeds and invalidates previous active OTP
	prevOTP, err := otpRepo.FindByID(ctx, res.OTPToken)
	if err != nil {
		t.Fatalf("failed to find previous otp: %v", err)
	}
	// Reconstitute with resendAvailableAt in the past to simulate cooldown elapsed
	pastTime := time.Now().Add(-2 * time.Minute)
	expiredCooldownOTP := entity.ReconstituteOTP(
		prevOTP.ID(),
		prevOTP.Identifier(),
		prevOTP.OTPHash(),
		prevOTP.Purpose(),
		prevOTP.Attempts(),
		prevOTP.MaxAttempts(),
		pastTime.Add(5*time.Minute),
		pastTime, // resendAvailableAt in the past
		false,
		pastTime,
		nil,
		"",
	)
	_ = otpRepo.Update(ctx, expiredCooldownOTP)

	res2, err := handler.Handle(ctx, SendOTPCommand{
		Identifier: "0912345678",
		Purpose:    "register",
	})
	if err != nil {
		t.Fatalf("expected resend after cooldown to succeed, got %v", err)
	}
	if !res2.Success || res2.OTPToken == res.OTPToken {
		t.Fatalf("expected new otp token, got %v", res2.OTPToken)
	}

	// Verify previous OTP was invalidated (is_used = true)
	updatedPrevOTP, _ := otpRepo.FindByID(ctx, res.OTPToken)
	if !updatedPrevOTP.IsUsed() {
		t.Fatalf("expected previous active OTP to be marked as used/invalidated, but was still unused")
	}

	// Verify new OTP is active (is_used = false)
	newOTP, _ := otpRepo.FindByID(ctx, res2.OTPToken)
	if newOTP.IsUsed() {
		t.Fatalf("expected new OTP to be active (is_used = false)")
	}
}

func TestVerifyOTPHandler(t *testing.T) {
	ctx := context.Background()
	otpRepo := newMockOTPRepo()
	resetTokenRepo := newMockPasswordResetTokenRepo()
	userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
	hasher := &mockHasher{}

	// Seed user
	user := aggregate.RegisterUser(
		"user-1",
		"Test User",
		aggregate.NewIdentity("ident-1", "email", "user@example.com", "hashed_pass", nil, time.Now(), time.Now()),
		"",
	)
	_ = userRepo.Create(ctx, user)

	handler := NewVerifyOTPHandler(otpRepo, resetTokenRepo, userRepo, hasher, &mockTxManager{})

	// Seed OTP
	hashedCode, _ := hasher.Hash("123456")
	otp := entity.NewOTP("token-1", "user@example.com", hashedCode, "reset_password", 5*time.Minute, 1*time.Minute, 5)
	_ = otpRepo.Save(ctx, otp)

	// Test 1: Verify with incorrect code
	_, err := handler.Handle(ctx, VerifyOTPCommand{
		OTPToken: "token-1",
		Code:     "000000",
	})
	if err != derror.ErrOTPInvalidCode {
		t.Fatalf("expected ErrOTPInvalidCode, got %v", err)
	}

	// Test 2: Verify with correct code for reset_password (should generate reset_token)
	res, err := handler.Handle(ctx, VerifyOTPCommand{
		OTPToken: "token-1",
		Code:     "123456",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Valid || res.ResetToken == "" {
		t.Fatalf("expected valid status and reset_token, got %+v", res)
	}
	if _, err := resetTokenRepo.FindByToken(ctx, res.ResetToken); err != derror.ErrNotFound {
		t.Fatalf("expected plaintext reset token not to be stored, got err=%v", err)
	}
	stored, err := resetTokenRepo.FindByToken(ctx, hashResetToken(res.ResetToken))
	if err != nil {
		t.Fatalf("expected hashed reset token to be stored, got err=%v", err)
	}
	if stored.UserID() != user.ID() {
		t.Fatalf("got stored userID %q, want %q", stored.UserID(), user.ID())
	}

	// Test 3: Reusing already used OTP fails
	_, err = handler.Handle(ctx, VerifyOTPCommand{
		OTPToken: "token-1",
		Code:     "123456",
	})
	if err != derror.ErrOTPAlreadyUsed {
		t.Fatalf("expected ErrOTPAlreadyUsed, got %v", err)
	}
}

func TestRegistrationSharesCanonicalOTPIdentifier(t *testing.T) {
	ctx := context.Background()
	otpRepo := newMockOTPRepo()
	users := &mockUserRepo{users: make(map[string]*aggregate.User)}
	hasher := &mockHasher{}
	events := &mockEventRecorder{}
	tx := &mockTxManager{}
	send := NewSendOTPHandler(otpRepo, hasher, events, tx)
	verify := NewVerifyOTPHandler(otpRepo, newMockPasswordResetTokenRepo(), users, hasher, tx)
	register := NewRegisterHandler(users, hasher, events, tx).WithOTPRepository(otpRepo)

	for _, input := range []struct{ raw, canonical string }{
		{"  NewUser@Example.COM  ", "newuser@example.com"},
		{" 0912345678 ", "+84912345678"},
	} {
		started, err := send.Handle(ctx, SendOTPCommand{Identifier: input.raw, Purpose: "register"})
		if err != nil {
			t.Fatal(err)
		}
		event, ok := events.events[len(events.events)-1].(event.OTPSentEvent)
		if !ok {
			t.Fatal("expected OTP notification event")
		}
		if event.Identifier != input.canonical {
			t.Errorf("OTP identifier = %q, want %q", event.Identifier, input.canonical)
		}
		_, err = send.Handle(ctx, SendOTPCommand{Identifier: input.canonical, Purpose: "register"})
		if !errors.Is(err, derror.ErrOTPResendCooldown) {
			t.Errorf("canonical resend must share cooldown, got %v", err)
		}
		verified, err := verify.Handle(ctx, VerifyOTPCommand{OTPToken: started.OTPToken, Code: event.Code})
		if err != nil {
			t.Fatal(err)
		}
		_, err = register.Handle(ctx, RegisterCommand{
			Identifier: input.raw, OTPProof: verified.RegistrationProof, Password: "password123",
			FullName: "New User", Gender: "MALE", DateOfBirth: "1995-05-15",
		})
		if err != nil {
			t.Errorf("register using canonical OTP proof for %q: %v", input.raw, err)
		}
	}
}

func TestRegisterHandler(t *testing.T) {
	ctx := context.Background()
	userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
	hasher := &mockHasher{}
	eventRecorder := &mockEventRecorder{}
	txMgr := &mockTxManager{}

	handler := NewRegisterHandler(userRepo, hasher, eventRecorder, txMgr)

	// Test 1: Successful email registration
	res, err := handler.Provision(ctx, RegisterCommand{
		Identifier:  "newuser@example.com",
		Password:    "password123",
		FullName:    "New User",
		Gender:      "MALE",
		DateOfBirth: "1995-05-15",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.Message == "" {
		t.Fatalf("expected success message, got empty")
	}

	// Check domain event was recorded with full metadata
	if len(eventRecorder.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(eventRecorder.events))
	}
	ev, ok := eventRecorder.events[0].(event.UserRegisteredEvent)
	if !ok {
		t.Fatalf("expected UserRegisteredEvent, got %T", eventRecorder.events[0])
	}
	if ev.Gender != "MALE" || ev.DateOfBirth != "1995-05-15" || ev.Identifier != "newuser@example.com" || ev.IdentityType != "email" {
		t.Fatalf("event metadata mismatch: %+v", ev)
	}
	if ev.AvatarURL != aggregate.DefaultAvatarURL {
		t.Fatalf("expected default avatar url, got %s", ev.AvatarURL)
	}

	// Test 1b: Successful phone registration (auto-detected and normalized to +84...)
	eventRecorder.events = nil
	resPhone, err := handler.Provision(ctx, RegisterCommand{
		Identifier:  "0912345678",
		Password:    "password123",
		FullName:    "Phone User",
		Gender:      "FEMALE",
		DateOfBirth: "2000-01-01",
	})
	if err != nil {
		t.Fatalf("unexpected error on phone register: %v", err)
	}
	if resPhone.Message == "" {
		t.Fatalf("expected success message")
	}
	if len(eventRecorder.events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(eventRecorder.events))
	}
	evPhone, ok := eventRecorder.events[0].(event.UserRegisteredEvent)
	if !ok {
		t.Fatalf("expected UserRegisteredEvent, got %T", eventRecorder.events[0])
	}
	if evPhone.IdentityType != "phone" || evPhone.Identifier != "+84912345678" {
		t.Fatalf("expected phone identity +84912345678, got %+v", evPhone)
	}

	// Test 2: Conflict error on duplicate email
	_, err = handler.Provision(ctx, RegisterCommand{
		Identifier: "newuser@example.com",
		Password:   "password123",
		FullName:   "Duplicate",
	})
	if err != derror.ErrConflict {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Test 3: Password too short
	_, err = handler.Provision(ctx, RegisterCommand{
		Identifier: "another@example.com",
		Password:   "short",
	})
	if err == nil {
		t.Fatalf("expected error for short password")
	}
}

func TestCredentialsLoginHandler(t *testing.T) {
	ctx := context.Background()
	userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
	hasher := &mockHasher{}
	keyRepo := &mockKeyRepo{
		keys: []*port.JWKRecord{
			{ID: "key-1", Status: port.KeyStatusActive},
		},
	}
	tokenService := mockTokenService{}
	sessionRepo := &mockSessionRepo{sessions: make(map[string]*port.SessionRecord)}

	// Seed user
	user := aggregate.RegisterUser(
		"user-cred-1",
		"Cred User",
		aggregate.NewIdentity("ident-cred", "email", "cred@example.com", "hashed_password123", nil, time.Now(), time.Now()),
		"",
	)
	_ = userRepo.Create(ctx, user)

	handler := NewCredentialsLoginHandler(userRepo, hasher, keyRepo, tokenService, sessionRepo)

	// Test 1: Successful login
	res, err := handler.Handle(ctx, CredentialsLoginCommand{
		Identifier: "cred@example.com",
		Password:   "password123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.AccessToken != "mock-access-token" || res.RefreshToken == "" {
		t.Fatalf("invalid tokens returned: %+v", res)
	}

	// Test 2: Invalid password
	_, err = handler.Handle(ctx, CredentialsLoginCommand{
		Identifier: "cred@example.com",
		Password:   "wrong-password",
	})
	if err != derror.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Test 3: Non-existent user
	_, err = handler.Handle(ctx, CredentialsLoginCommand{
		Identifier: "nonexistent@example.com",
		Password:   "password123",
	})
	if err != derror.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Test 4: Locked user login fails with ErrUserLocked
	_ = user.Lock()
	_ = userRepo.Update(ctx, user)
	_, err = handler.Handle(ctx, CredentialsLoginCommand{
		Identifier: "cred@example.com",
		Password:   "password123",
	})
	if err != derror.ErrUserLocked {
		t.Fatalf("expected ErrUserLocked, got %v", err)
	}

	// Test 5: Suspended user login fails with ErrUserSuspended
	user.Suspend()
	_ = userRepo.Update(ctx, user)
	_, err = handler.Handle(ctx, CredentialsLoginCommand{
		Identifier: "cred@example.com",
		Password:   "password123",
	})
	if err != derror.ErrUserSuspended {
		t.Fatalf("expected ErrUserSuspended, got %v", err)
	}
}

func TestChangePasswordHandler(t *testing.T) {
	ctx := context.Background()
	userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
	sessionRepo := &mockSessionRepo{sessions: make(map[string]*port.SessionRecord)}
	keyRepo := &mockKeyRepo{
		keys: []*port.JWKRecord{{ID: "key-1", Status: port.KeyStatusActive}},
	}
	tokenServ := mockTokenService{}
	hasher := &mockHasher{}
	txMgr := &mockTxManager{}

	user := aggregate.RegisterUser(
		"user-cp",
		"CP User",
		aggregate.NewIdentity("ident-cp", "email", "cp@example.com", "hashed_oldpass123", nil, time.Now(), time.Now()),
		"",
	)
	_ = userRepo.Create(ctx, user)

	// Seed existing sessions for user-cp and another user
	_ = sessionRepo.Save(ctx, "old-session-1", "user-cp", time.Now().Add(time.Hour))
	_ = sessionRepo.Save(ctx, "old-session-2", "user-cp", time.Now().Add(time.Hour))
	_ = sessionRepo.Save(ctx, "other-user-session", "user-other", time.Now().Add(time.Hour))

	handler := NewChangePasswordHandler(userRepo, hasher, sessionRepo, keyRepo, tokenServ, txMgr)

	// Test 1: Password mismatch
	_, err := handler.Handle(ctx, ChangePasswordCommand{
		UserID:          "user-cp",
		OldPassword:     "oldpass123",
		NewPassword:     "newpass123",
		ConfirmPassword: "differentpass",
	})
	if err == nil {
		t.Fatalf("expected error on password mismatch")
	}

	// Test 2: Wrong old password
	_, err = handler.Handle(ctx, ChangePasswordCommand{
		UserID:          "user-cp",
		OldPassword:     "wrongoldpass",
		NewPassword:     "newpass123",
		ConfirmPassword: "newpass123",
	})
	if err != derror.ErrUnauthorized {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	// Test 3: Success revokes all prior sessions and issues fresh tokens
	res, err := handler.Handle(ctx, ChangePasswordCommand{
		UserID:          "user-cp",
		OldPassword:     "oldpass123",
		NewPassword:     "newpass123",
		ConfirmPassword: "newpass123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success")
	}
	if res.AccessToken == "" || res.RefreshToken == "" {
		t.Fatalf("expected new access and refresh tokens, got %+v", res)
	}
	if _, err := sessionRepo.FindByToken(ctx, "old-session-1"); err == nil {
		t.Fatalf("expected old-session-1 to be revoked")
	}
	if _, err := sessionRepo.FindByToken(ctx, "old-session-2"); err == nil {
		t.Fatalf("expected old-session-2 to be revoked")
	}
	newSess, err := sessionRepo.FindByToken(ctx, res.RefreshToken)
	if err != nil {
		t.Fatalf("expected new refresh token session to be saved, got err=%v", err)
	}
	if newSess.UserID != "user-cp" {
		t.Fatalf("got new session userID %q, want %q", newSess.UserID, "user-cp")
	}
	if _, err := sessionRepo.FindByToken(ctx, "other-user-session"); err != nil {
		t.Fatalf("expected other user's session to remain intact, got err=%v", err)
	}
}

func TestChangePasswordHandler_NonActiveUserRejected(t *testing.T) {
	ctx := context.Background()
	role, err := vo.NewRole(vo.RoleUser)
	if err != nil {
		t.Fatalf("new role: %v", err)
	}

	tests := []struct {
		name string
		give string
		want error
	}{
		{name: "locked user", give: aggregate.UserStatusLocked, want: derror.ErrUserLocked},
		{name: "suspended user", give: aggregate.UserStatusSuspended, want: derror.ErrUserSuspended},
		{name: "inactive user", give: aggregate.UserStatusInactive, want: derror.ErrUnauthorized},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
			sessionRepo := &mockSessionRepo{sessions: make(map[string]*port.SessionRecord)}
			keyRepo := &mockKeyRepo{
				keys: []*port.JWKRecord{{ID: "key-1", Status: port.KeyStatusActive}},
			}
			tokenServ := mockTokenService{}
			hasher := &mockHasher{}
			txMgr := &mockTxManager{}

			now := time.Now()
			ident := aggregate.NewIdentity(
				"ident-1",
				"email",
				"user@example.com",
				"hashed_oldpass123",
				nil,
				now,
				now,
			)
			user := aggregate.NewUser("user-1", "Blocked User", role, tt.give, ident, now, now)
			_ = userRepo.Create(ctx, user)

			handler := NewChangePasswordHandler(
				userRepo, hasher, sessionRepo, keyRepo, tokenServ, txMgr,
			)

			res, err := handler.Handle(ctx, ChangePasswordCommand{
				UserID:          "user-1",
				OldPassword:     "oldpass123",
				NewPassword:     "newpass123",
				ConfirmPassword: "newpass123",
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("got error %v, want %v", err, tt.want)
			}
			if res != nil {
				t.Fatalf("got result %+v, want nil", res)
			}
			if got := len(sessionRepo.sessions); got != 0 {
				t.Fatalf("got %d saved sessions, want 0", got)
			}
			if got := user.Identity().CredentialData(); got != "hashed_oldpass123" {
				t.Fatalf("got credential %q, want unchanged %q", got, "hashed_oldpass123")
			}
		})
	}
}

func TestResetPasswordHandler(t *testing.T) {
	ctx := context.Background()
	userRepo := &mockUserRepo{users: make(map[string]*aggregate.User)}
	resetTokenRepo := newMockPasswordResetTokenRepo()
	sessionRepo := &mockSessionRepo{sessions: make(map[string]*port.SessionRecord)}
	hasher := &mockHasher{}
	txMgr := &mockTxManager{}

	user := aggregate.RegisterUser(
		"user-rp",
		"RP User",
		aggregate.NewIdentity("ident-rp", "email", "rp@example.com", "hashed_old", nil, time.Now(), time.Now()),
		"",
	)
	_ = userRepo.Create(ctx, user)

	// Seed active sessions for user-rp and another user
	_ = sessionRepo.Save(ctx, "rp-session-1", "user-rp", time.Now().Add(time.Hour))
	_ = sessionRepo.Save(ctx, "rp-session-2", "user-rp", time.Now().Add(time.Hour))
	_ = sessionRepo.Save(ctx, "other-user-session", "user-other", time.Now().Add(time.Hour))

	// Seed hashed reset token (plaintext token is only held by the client)
	token := entity.NewPasswordResetToken(hashResetToken("valid-reset-token"), "user-rp", 15*time.Minute)
	_ = resetTokenRepo.Save(ctx, token)

	handler := NewResetPasswordHandler(resetTokenRepo, userRepo, sessionRepo, hasher, txMgr)

	// Test 0: Submitting stored hash directly must fail (handler hashes input before lookup)
	if _, err := handler.Handle(ctx, ResetPasswordCommand{
		ResetToken:      hashResetToken("valid-reset-token"),
		NewPassword:     "brandnewpass123",
		ConfirmPassword: "brandnewpass123",
	}); err == nil {
		t.Fatalf("expected error when submitting token hash instead of raw token, got nil")
	}

	// Test 1: Reset password success revokes all sessions for the user
	res, err := handler.Handle(ctx, ResetPasswordCommand{
		ResetToken:      "valid-reset-token",
		NewPassword:     "brandnewpass123",
		ConfirmPassword: "brandnewpass123",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success")
	}
	if _, err := sessionRepo.FindByToken(ctx, "rp-session-1"); err == nil {
		t.Fatalf("expected rp-session-1 to be revoked after password reset")
	}
	if _, err := sessionRepo.FindByToken(ctx, "rp-session-2"); err == nil {
		t.Fatalf("expected rp-session-2 to be revoked after password reset")
	}
	if _, err := sessionRepo.FindByToken(ctx, "other-user-session"); err != nil {
		t.Fatalf("expected other user's session to remain intact, got err=%v", err)
	}

	// Test 2: Token cannot be reused
	_, err = handler.Handle(ctx, ResetPasswordCommand{
		ResetToken:      "valid-reset-token",
		NewPassword:     "brandnewpass123",
		ConfirmPassword: "brandnewpass123",
	})
	if err != derror.ErrResetTokenAlreadyUsed {
		t.Fatalf("expected ErrResetTokenAlreadyUsed, got %v", err)
	}

	// Test 3: Transaction failure when user update fails
	failToken := entity.NewPasswordResetToken(hashResetToken("fail-tx-token"), "user-rp", 15*time.Minute)
	_ = resetTokenRepo.Save(ctx, failToken)
	userRepo.updateErr = errors.New("db write failure")

	_, err = handler.Handle(ctx, ResetPasswordCommand{
		ResetToken:      "fail-tx-token",
		NewPassword:     "brandnewpass123",
		ConfirmPassword: "brandnewpass123",
	})
	if err == nil {
		t.Fatalf("expected error when transaction fails, got nil")
	}
}
