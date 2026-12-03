package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/auth/application/port"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/repository"
)

// OAuthLoginCommand represents the command to log in/register via OAuth callback.
type OAuthLoginCommand struct {
	Provider    string
	Code        string
	RedirectURI string
	State       string
}

// OAuthLoginHandler exchanges OAuth authorization code for tokens and manages user accounts.
type OAuthLoginHandler struct {
	userRepo      repository.UserRepository
	keyRepo       port.KeyRepository
	sessRepo      port.SessionRepository
	tokenServ     port.TokenService
	oauthServ     port.OAuthService
	eventRecorder port.EventRecorder
	txManager     port.TransactionManager
}

// NewOAuthLoginHandler creates a new OAuthLoginHandler instance.
func NewOAuthLoginHandler(
	userRepo repository.UserRepository,
	keyRepo port.KeyRepository,
	sessRepo port.SessionRepository,
	tokenServ port.TokenService,
	oauthServ port.OAuthService,
	eventRecorder port.EventRecorder,
	txManager port.TransactionManager,
) *OAuthLoginHandler {
	return &OAuthLoginHandler{
		userRepo:      userRepo,
		keyRepo:       keyRepo,
		sessRepo:      sessRepo,
		tokenServ:     tokenServ,
		oauthServ:     oauthServ,
		eventRecorder: eventRecorder,
		txManager:     txManager,
	}
}

// Handle executes the OAuth callback exchanging and user linking/creation login flow.
func (h *OAuthLoginHandler) Handle(ctx context.Context, cmd OAuthLoginCommand) (string, string, string, error) {
	// Guard Clause: Only accept supported OAuth providers (Google and Facebook)
	if !aggregate.IsSupportedOAuthProvider(cmd.Provider) {
		return "", "", "", derror.ErrOAuthProviderUnsupported
	}

	// 1. Validate OAuth2 state to prevent CSRF attacks
	if err := h.oauthServ.ValidateState(ctx, cmd.State); err != nil {
		return "", "", "", fmt.Errorf("%w: oauth state validation failed: %w", derror.ErrOAuthRejected, err)
	}

	// 2. Pre-check active signing key BEFORE exchanging code or modifying DB
	activeKey, err := h.keyRepo.GetActiveKey(ctx)
	if err != nil {
		return "", "", "", fmt.Errorf("active signing key not found: %w", err)
	}

	// 3. Exchange OAuth code for User Profile
	profile, err := h.oauthServ.ExchangeCodeForProfile(ctx, cmd.Provider, cmd.Code, cmd.RedirectURI)
	if err != nil {
		return "", "", "", exchangeError(err)
	}

	return h.completeProfileLogin(ctx, cmd.Provider, profile, activeKey)
}

func (h *OAuthLoginHandler) HandleMobile(
	ctx context.Context, provider, code, state, verifier string,
) (string, string, string, error) {
	if !aggregate.IsSupportedOAuthProvider(provider) {
		return "", "", "", derror.ErrOAuthProviderUnsupported
	}
	mobile, ok := h.oauthServ.(port.MobileOAuthService)
	if !ok {
		return "", "", "", fmt.Errorf("mobile oauth unavailable")
	}
	redirectURI, err := mobile.ValidateMobileState(ctx, provider, state, verifier)
	if err != nil {
		return "", "", "", fmt.Errorf("%w: mobile oauth proof: %w", derror.ErrOAuthRejected, err)
	}
	activeKey, err := h.keyRepo.GetActiveKey(ctx)
	if err != nil {
		return "", "", "", fmt.Errorf("active signing key: %w", err)
	}
	profile, err := mobile.ExchangeMobileCodeForProfile(ctx, provider, code, redirectURI, verifier)
	if err != nil {
		return "", "", "", exchangeError(err)
	}
	return h.completeProfileLogin(ctx, provider, profile, activeKey)
}

// exchangeError blames the user only when the provider refused the code.
func exchangeError(err error) error {
	if errors.Is(err, port.ErrOAuthCodeRejected) {
		return fmt.Errorf("%w: oauth exchange: %w", derror.ErrOAuthRejected, err)
	}
	return fmt.Errorf("%w: oauth exchange: %w", derror.ErrOAuthProviderUnavailable, err)
}

func (h *OAuthLoginHandler) completeProfileLogin(
	ctx context.Context, provider string, profile *port.OAuthUserProfile, activeKey *port.JWKRecord,
) (string, string, string, error) {
	if profile == nil || profile.ID == "" {
		return "", "", "", derror.ErrUnauthorized
	}
	// 4. Query user by Social Identity (GoogleID / FacebookID)
	user, err := h.userRepo.FindByIdentity(ctx, provider, profile.ID)
	if err != nil && !errors.Is(err, derror.ErrUserNotFound) {
		return "", "", "", fmt.Errorf("find user by social id: %w", err)
	}

	if user != nil {
		if user.Status() == aggregate.UserStatusLocked {
			return "", "", "", derror.ErrUserLocked
		}
		if user.Status() == aggregate.UserStatusSuspended {
			return "", "", "", derror.ErrUserSuspended
		}
		if user.Status() != aggregate.UserStatusActive {
			return "", "", "", derror.ErrUnauthorized
		}
	}

	var accessToken, refreshTokenStr string
	var expiresAt time.Time

	// 5. Execute User registration/linking, Token generation, and Session saving in a SINGLE Atomic Transaction
	err = h.txManager.WithTransaction(ctx, func(txCtx context.Context) error {
		if user == nil {
			if !profile.EmailVerified {
				return fmt.Errorf("register %s account: %w", provider, derror.ErrOAuthEmailUnverified)
			}
			// Register new user with OAuth identity
			newUserID := uuid.New().String()
			now := time.Now()
			metaJSON, _ := json.Marshal(map[string]string{
				"email": profile.Email,
			})
			socialIdentity := aggregate.NewIdentity(
				uuid.New().String(),
				provider,
				profile.ID,
				"",
				metaJSON,
				now,
				now,
			)

			user = aggregate.RegisterUser(
				newUserID,
				profile.FullName,
				socialIdentity,
				profile.AvatarURL,
			)

			if createErr := h.userRepo.Create(txCtx, user); createErr != nil {
				return fmt.Errorf("save new user: %w", createErr)
			}

			// Record domain events into outbox
			for _, ev := range user.DomainEvents() {
				if pubErr := h.eventRecorder.Write(txCtx, ev); pubErr != nil {
					return fmt.Errorf("dispatch domain event: %w", pubErr)
				}
			}
		}

		// Generate Access Token
		var tokenErr error
		accessToken, _, tokenErr = h.tokenServ.GenerateAccessToken(txCtx, user, activeKey.ID)
		if tokenErr != nil {
			return fmt.Errorf("generate access token: %w", tokenErr)
		}

		// Generate Refresh Token
		refreshTokenStr, expiresAt, tokenErr = h.tokenServ.GenerateRefreshToken(txCtx, user)
		if tokenErr != nil {
			return fmt.Errorf("generate refresh token: %w", tokenErr)
		}

		// Save Session
		if sessErr := h.sessRepo.Save(txCtx, refreshTokenStr, user.ID(), expiresAt); sessErr != nil {
			return fmt.Errorf("save session: %w", sessErr)
		}

		return nil
	})

	if err != nil {
		return "", "", "", err
	}

	if user != nil {
		user.ClearDomainEvents()
	}

	return accessToken, refreshTokenStr, user.ID(), nil
}
