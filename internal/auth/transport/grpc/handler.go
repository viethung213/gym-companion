package grpc

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/viethung213/gym-companion/internal/auth/application/apperror"
	"github.com/viethung213/gym-companion/internal/auth/application/command"
	"github.com/viethung213/gym-companion/internal/auth/application/query"
	"github.com/viethung213/gym-companion/internal/auth/domain/aggregate"
	"github.com/viethung213/gym-companion/internal/auth/domain/derror"
	"github.com/viethung213/gym-companion/internal/auth/domain/entity"
	authv1message "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/message"
	authv1service "github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/service"
	"github.com/viethung213/gym-companion/internal/gen/go/contracts/generic/auth/v1/service/authv1serviceconnect"
	"github.com/viethung213/gym-companion/internal/shared/middleware"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// GRPCHandler implements the gRPC service server using individual CQRS command and query handlers.
type GRPCHandler struct {
	authv1service.UnimplementedAuthServiceServer
	oauthLoginHandler        *command.OAuthLoginHandler
	logoutHandler            *command.LogoutHandler
	rotateKeysHandler        *command.RotateKeysHandler
	refreshTokenHandler      *command.RefreshTokenHandler
	getJWKSHandler           *query.GetJWKSHandler
	getOAuthLoginURLHandler  *query.GetOAuthLoginURLHandler
	registerHandler          *command.RegisterHandler
	credentialsLoginHandler  *command.CredentialsLoginHandler
	sendOTPHandler           *command.SendOTPHandler
	verifyOTPHandler         *command.VerifyOTPHandler
	changePasswordHandler    *command.ChangePasswordHandler
	resetPasswordHandler     *command.ResetPasswordHandler
	registerBrandHandler     *command.RegisterBrandHandler
	approveBrandHandler      *command.ApproveBrandHandler
	rejectBrandHandler       *command.RejectBrandHandler
	listBrandRequestsHandler *query.ListBrandRequestsHandler
	getMyBrandRequestHandler *query.GetMyBrandRequestHandler
	listUsersHandler         *query.ListUsersHandler
	lockUserHandler          *command.LockUserHandler
	unlockUserHandler        *command.UnlockUserHandler
}

// Compile-time interface verification
var _ authv1service.AuthServiceServer = (*GRPCHandler)(nil)

// NewGRPCHandler creates a new instance of GRPCHandler.
func NewGRPCHandler(
	oauthLoginHandler *command.OAuthLoginHandler,
	logoutHandler *command.LogoutHandler,
	rotateKeysHandler *command.RotateKeysHandler,
	refreshTokenHandler *command.RefreshTokenHandler,
	getJWKSHandler *query.GetJWKSHandler,
	getOAuthLoginURLHandler *query.GetOAuthLoginURLHandler,
	registerHandler *command.RegisterHandler,
	credentialsLoginHandler *command.CredentialsLoginHandler,
	sendOTPHandler *command.SendOTPHandler,
	verifyOTPHandler *command.VerifyOTPHandler,
	changePasswordHandler *command.ChangePasswordHandler,
	resetPasswordHandler *command.ResetPasswordHandler,
	registerBrandHandler *command.RegisterBrandHandler,
	approveBrandHandler *command.ApproveBrandHandler,
	rejectBrandHandler *command.RejectBrandHandler,
	listBrandRequestsHandler *query.ListBrandRequestsHandler,
	getMyBrandRequestHandler *query.GetMyBrandRequestHandler,
	listUsersHandler *query.ListUsersHandler,
	lockUserHandler *command.LockUserHandler,
	unlockUserHandler *command.UnlockUserHandler,
) *GRPCHandler {
	return &GRPCHandler{
		oauthLoginHandler:        oauthLoginHandler,
		logoutHandler:            logoutHandler,
		rotateKeysHandler:        rotateKeysHandler,
		refreshTokenHandler:      refreshTokenHandler,
		getJWKSHandler:           getJWKSHandler,
		getOAuthLoginURLHandler:  getOAuthLoginURLHandler,
		registerHandler:          registerHandler,
		credentialsLoginHandler:  credentialsLoginHandler,
		sendOTPHandler:           sendOTPHandler,
		verifyOTPHandler:         verifyOTPHandler,
		changePasswordHandler:    changePasswordHandler,
		resetPasswordHandler:     resetPasswordHandler,
		registerBrandHandler:     registerBrandHandler,
		approveBrandHandler:      approveBrandHandler,
		rejectBrandHandler:       rejectBrandHandler,
		listBrandRequestsHandler: listBrandRequestsHandler,
		getMyBrandRequestHandler: getMyBrandRequestHandler,
		listUsersHandler:         listUsersHandler,
		lockUserHandler:          lockUserHandler,
		unlockUserHandler:        unlockUserHandler,
	}
}

// RefreshToken authenticates a client via a valid refresh token and issues a new access token.
func (h *GRPCHandler) RefreshToken(
	ctx context.Context,
	req *authv1message.RefreshTokenRequest,
) (*authv1message.RefreshTokenResponse, error) {
	res, err := h.refreshTokenHandler.Handle(ctx, command.RefreshTokenCommand{
		RefreshToken: req.RefreshToken,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUserLocked) {
			return nil, status.Errorf(codes.PermissionDenied, "tài khoản của bạn đã bị khóa, vui lòng liên hệ quản trị viên")
		}
		if errors.Is(err, derror.ErrUserSuspended) {
			return nil, status.Errorf(codes.PermissionDenied, "tài khoản của bạn đã bị tạm đình chỉ, vui lòng liên hệ quản trị viên")
		}
		if errors.Is(err, apperror.ErrUnauthorized) {
			return nil, status.Errorf(codes.Unauthenticated, "invalid or expired refresh token: %v", err)
		}
		return nil, status.Errorf(codes.Internal, "failed to refresh token: %v", err)
	}

	return &authv1message.RefreshTokenResponse{
		AccessToken:  res.AccessToken,
		RefreshToken: res.RefreshToken,
	}, nil
}

// Logout revokes the session associated with the provided refresh token.
func (h *GRPCHandler) Logout(
	ctx context.Context,
	req *authv1message.LogoutRequest,
) (*authv1message.LogoutResponse, error) {
	userID := extractUserID(ctx)

	err := h.logoutHandler.Handle(ctx, command.LogoutCommand{
		RefreshToken: req.RefreshToken,
		UserID:       userID,
	})
	if err != nil {
		if errors.Is(err, apperror.ErrUnauthorized) {
			return &authv1message.LogoutResponse{
				Success: false,
			}, nil
		}
		return nil, status.Errorf(codes.Internal, "failed to logout: %v", err)
	}

	return &authv1message.LogoutResponse{
		Success: true,
	}, nil
}

// GetOAuthLoginURL generates the consent URL for the requested OAuth provider.
func (h *GRPCHandler) GetOAuthLoginURL(
	ctx context.Context,
	req *authv1message.GetOAuthLoginURLRequest,
) (*authv1message.GetOAuthLoginURLResponse, error) {
	url, err := h.getOAuthLoginURLHandler.Handle(ctx, query.GetOAuthLoginURLQuery{
		Provider:    req.Provider,
		RedirectURI: req.RedirectUri,
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to get login url: %v", err)
	}

	return &authv1message.GetOAuthLoginURLResponse{
		LoginUrl: url,
	}, nil
}

// RotateKeys generates a new active JWK pair and archives old ones (Admin only).
func (h *GRPCHandler) RotateKeys(
	ctx context.Context,
	_ *authv1message.RotateKeysRequest,
) (*authv1message.RotateKeysResponse, error) {
	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền xoay khóa ký")
	}

	newKeyID, err := h.rotateKeysHandler.Handle(ctx)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to rotate keys: %v", err)
	}

	return &authv1message.RotateKeysResponse{
		Message: fmt.Sprintf("rotated keys successfully, new key ID: %s", newKeyID),
	}, nil
}

// GetJWKS retrieves all active public keys for JWT verification.
func (h *GRPCHandler) GetJWKS(
	ctx context.Context,
	_ *authv1message.GetJWKSRequest,
) (*authv1message.GetJWKSResponse, error) {
	keys, err := h.getJWKSHandler.Handle(ctx, query.GetJWKSQuery{})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "failed to fetch JWKS: %v", err)
	}

	pbKeys := make([]*authv1message.JWKKey, 0, len(keys))
	for _, k := range keys {
		pbKeys = append(pbKeys, &authv1message.JWKKey{
			Kid: k.Kid,
			Kty: k.Kty,
			Alg: k.Alg,
			Use: k.Use,
			N:   k.N,
			E:   k.E,
		})
	}

	return &authv1message.GetJWKSResponse{
		Keys: pbKeys,
	}, nil
}

// ValidateAccessToken verifies a public user access token (RS256) and returns the user ID and role.
func (h *GRPCHandler) ValidateAccessToken(ctx context.Context, tokenStr string) (string, string, error) {
	if tokenStr == "" {
		return "", "", errors.New("empty access token")
	}

	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("missing kid in token header")
		}
		pemStr, pErr := h.getJWKSHandler.GetPublicKeyPEM(ctx, kid)
		if pErr != nil {
			return nil, pErr
		}
		block, _ := pem.Decode([]byte(pemStr))
		if block == nil {
			return nil, errors.New("failed to decode PEM block for public key")
		}
		pubKey, err := x509.ParsePKIXPublicKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse public key: %w", err)
		}
		rsaPub, ok := pubKey.(*rsa.PublicKey)
		if !ok {
			return nil, errors.New("key is not RSA public key")
		}
		return rsaPub, nil
	})

	if err != nil {
		return "", "", fmt.Errorf("verify jwt: %w", err)
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return "", "", errors.New("invalid token claims")
	}

	sub, _ := claims["sub"].(string)
	if sub == "" {
		sub, _ = claims["userId"].(string)
	}
	roleVal, _ := claims["role"].(string)
	if roleVal == "" {
		roleVal = "Member"
	}

	return sub, roleVal, nil
}

// oauthLoginError maps a web or mobile OAuth login failure to its RPC status.
func oauthLoginError(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, derror.ErrUserLocked):
		return status.Error(codes.PermissionDenied, "tài khoản của bạn đã bị khóa, vui lòng liên hệ quản trị viên")
	case errors.Is(err, derror.ErrUserSuspended):
		return status.Error(codes.PermissionDenied, "tài khoản của bạn đã bị tạm đình chỉ, vui lòng liên hệ quản trị viên")
	case errors.Is(err, derror.ErrOAuthRejected), errors.Is(err, derror.ErrUnauthorized):
		slog.WarnContext(ctx, "oauth login rejected", "error", err)
		return status.Error(codes.Unauthenticated, "sign-in failed; start a new sign-in")
	case errors.Is(err, derror.ErrOAuthProviderUnsupported):
		return status.Error(codes.InvalidArgument, "unsupported sign-in provider")
	case errors.Is(err, derror.ErrOAuthProviderUnavailable):
		slog.ErrorContext(ctx, "oauth provider unavailable", "error", err)
		return status.Error(codes.Unavailable, "sign-in provider is unavailable; try again shortly")
	case errors.Is(err, derror.ErrOAuthEmailUnverified):
		return status.Error(codes.FailedPrecondition, "verify your email with the provider first")
	default:
		slog.ErrorContext(ctx, "oauth login failed", "error", err)
		return status.Error(codes.Internal, "sign-in is temporarily unavailable")
	}
}

// LoginWithOAuth processes OAuth codes for standard authentication.
func (h *GRPCHandler) LoginWithOAuth(
	ctx context.Context,
	req *authv1message.LoginWithOAuthRequest,
) (*authv1message.LoginWithOAuthResponse, error) {
	accessToken, refreshToken, userID, err := h.oauthLoginHandler.Handle(
		ctx,
		command.OAuthLoginCommand{
			Provider:    req.Provider,
			Code:        req.Code,
			RedirectURI: req.RedirectUri,
			State:       req.State,
		},
	)
	if err != nil {
		return nil, oauthLoginError(ctx, err)
	}

	return &authv1message.LoginWithOAuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		UserId:       userID,
	}, nil
}

func (h *GRPCHandler) Register(ctx context.Context, req *authv1message.RegisterRequest) (*authv1message.RegisterResponse, error) {
	return h.registerAccount(ctx, req, h.registerHandler.Handle)
}

// RegisterSystemBot is a bootstrap dependency, not a registered RPC.
func (h *GRPCHandler) RegisterSystemBot(ctx context.Context, req *authv1message.RegisterRequest) (*authv1message.RegisterResponse, error) {
	if h.registerHandler == nil {
		return nil, status.Error(codes.Unimplemented, "registration unavailable")
	}
	return h.registerAccount(ctx, req, h.registerHandler.Provision)
}

func (h *GRPCHandler) RegisterVerified(ctx context.Context, req *authv1message.RegisterVerifiedRequest) (*authv1message.RegisterVerifiedResponse, error) {
	if req.GetRegistration() == nil {
		return nil, status.Error(codes.InvalidArgument, "registration is required")
	}
	response, err := h.Register(ctx, req.GetRegistration())
	if err != nil {
		return nil, err
	}
	return &authv1message.RegisterVerifiedResponse{Message: response.Message}, nil
}

func (h *GRPCHandler) registerAccount(
	ctx context.Context, req *authv1message.RegisterRequest,
	handle func(context.Context, command.RegisterCommand) (*command.RegisterResult, error),
) (*authv1message.RegisterResponse, error) {
	// Gender and date of birth are asked in onboarding; registration may leave them unset.
	var genderStr string
	switch req.Gender {
	case authv1message.Gender_GENDER_UNSPECIFIED:
	case authv1message.Gender_GENDER_MALE:
		genderStr = "MALE"
	case authv1message.Gender_GENDER_FEMALE:
		genderStr = "FEMALE"
	default:
		return nil, status.Errorf(codes.InvalidArgument, "giới tính không hợp lệ: vui lòng chọn nam hoặc nữ")
	}

	if h.registerHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method Register not implemented")
	}

	res, err := handle(ctx, command.RegisterCommand{
		OTPProof:    req.OtpProof,
		Identifier:  req.Identifier,
		Password:    req.Password,
		FullName:    req.FullName,
		Gender:      genderStr,
		DateOfBirth: req.DateOfBirth,
	})
	if err != nil {
		if errors.Is(err, derror.ErrConflict) {
			return nil, status.Errorf(codes.AlreadyExists, "tài khoản đã tồn tại: %v", err)
		}
		return nil, status.Errorf(codes.InvalidArgument, "đăng ký thất bại: %v", err)
	}
	return &authv1message.RegisterResponse{Message: res.Message}, nil
}

// Login authenticates with email/phone and password.
func (h *GRPCHandler) Login(
	ctx context.Context,
	req *authv1message.LoginRequest,
) (*authv1message.LoginResponse, error) {
	if h.credentialsLoginHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method Login not implemented")
	}
	res, err := h.credentialsLoginHandler.Handle(ctx, command.CredentialsLoginCommand{
		Identifier: req.Identifier,
		Password:   req.Password,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUserLocked) {
			return nil, status.Errorf(codes.PermissionDenied, "tài khoản của bạn đã bị khóa, vui lòng liên hệ quản trị viên")
		}
		if errors.Is(err, derror.ErrUserSuspended) {
			return nil, status.Errorf(codes.PermissionDenied, "tài khoản của bạn đã bị tạm đình chỉ, vui lòng liên hệ quản trị viên")
		}
		if errors.Is(err, derror.ErrUnauthorized) {
			return nil, status.Errorf(codes.Unauthenticated, "tài khoản hoặc mật khẩu không chính xác")
		}
		return nil, status.Errorf(codes.Internal, "đăng nhập thất bại: %v", err)
	}
	return &authv1message.LoginResponse{
		AccessToken:  res.AccessToken,
		RefreshToken: res.RefreshToken,
		UserId:       res.UserID,
	}, nil
}

// SendOTP requests generation of an OTP code.
func (h *GRPCHandler) SendOTP(
	ctx context.Context,
	req *authv1message.SendOTPRequest,
) (*authv1message.SendOTPResponse, error) {
	if h.sendOTPHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method SendOTP not implemented")
	}
	res, err := h.sendOTPHandler.Handle(ctx, command.SendOTPCommand{
		Identifier: req.Identifier,
		Purpose:    req.Purpose,
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "gửi OTP thất bại: %v", err)
	}
	return &authv1message.SendOTPResponse{
		Success:          res.Success,
		Message:          res.Message,
		ExpiresInSeconds: res.ExpiresInSeconds,
		OtpToken:         res.OTPToken,
	}, nil
}

// VerifyOTP verifies an OTP code using otp_token.
func (h *GRPCHandler) VerifyOTP(
	ctx context.Context,
	req *authv1message.VerifyOTPRequest,
) (*authv1message.VerifyOTPResponse, error) {
	if h.verifyOTPHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method VerifyOTP not implemented")
	}
	res, err := h.verifyOTPHandler.Handle(ctx, command.VerifyOTPCommand{
		OTPToken: req.OtpToken,
		Code:     req.Code,
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "xác thực OTP thất bại: %v", err)
	}
	return &authv1message.VerifyOTPResponse{
		Valid:             res.Valid,
		ResetToken:        res.ResetToken,
		RegistrationProof: res.RegistrationProof,
		Message:           res.Message,
	}, nil
}

// ChangePassword changes the user password for authenticated clients.
func (h *GRPCHandler) ChangePassword(
	ctx context.Context,
	req *authv1message.ChangePasswordRequest,
) (*authv1message.ChangePasswordResponse, error) {
	if h.changePasswordHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method ChangePassword not implemented")
	}
	userID := extractUserID(ctx)
	res, err := h.changePasswordHandler.Handle(ctx, command.ChangePasswordCommand{
		UserID:          userID,
		OldPassword:     req.OldPassword,
		NewPassword:     req.NewPassword,
		ConfirmPassword: req.ConfirmPassword,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUnauthorized) {
			return nil, status.Errorf(codes.Unauthenticated, "mật khẩu cũ không chính xác")
		}
		return nil, status.Errorf(codes.InvalidArgument, "đổi mật khẩu thất bại: %v", err)
	}
	return &authv1message.ChangePasswordResponse{
		Success: res.Success,
		Message: res.Message,
	}, nil
}

// ResetPassword resets password after OTP verification using a reset_token.
func (h *GRPCHandler) ResetPassword(
	ctx context.Context,
	req *authv1message.ResetPasswordRequest,
) (*authv1message.ResetPasswordResponse, error) {
	if h.resetPasswordHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method ResetPassword not implemented")
	}
	res, err := h.resetPasswordHandler.Handle(ctx, command.ResetPasswordCommand{
		ResetToken:      req.ResetToken,
		NewPassword:     req.NewPassword,
		ConfirmPassword: req.ConfirmPassword,
	})
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "đặt lại mật khẩu thất bại: %v", err)
	}
	return &authv1message.ResetPasswordResponse{
		Success: res.Success,
		Message: res.Message,
	}, nil
}

// GetMyBrandRequest returns the caller's latest brand application, or an empty response if none.
func (h *GRPCHandler) GetMyBrandRequest(
	ctx context.Context,
	_ *authv1message.GetMyBrandRequestRequest,
) (*authv1message.GetMyBrandRequestResponse, error) {
	if h.getMyBrandRequestHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method GetMyBrandRequest not implemented")
	}

	userID := extractUserID(ctx)
	if userID == "" {
		return nil, status.Errorf(codes.Unauthenticated, "yêu cầu đăng nhập")
	}

	req, err := h.getMyBrandRequestHandler.Handle(ctx, userID)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "lấy yêu cầu Brand thất bại: %v", err)
	}
	return &authv1message.GetMyBrandRequestResponse{Request: toProtoBrandRequest(req)}, nil
}

// RegisterBrand submits an upgrade request from an authenticated user to become a Brand.
func (h *GRPCHandler) RegisterBrand(
	ctx context.Context,
	req *authv1message.RegisterBrandRequest,
) (*authv1message.RegisterBrandResponse, error) {
	if h.registerBrandHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method RegisterBrand not implemented")
	}

	userID := extractUserID(ctx)
	if userID == "" {
		return nil, status.Errorf(codes.Unauthenticated, "yêu cầu đăng nhập")
	}

	_, err := h.registerBrandHandler.Handle(ctx, command.RegisterBrandCommand{
		UserID:       userID,
		BrandName:    req.BrandName,
		Description:  req.Description,
		ContactPhone: req.ContactPhone,
		Address:      req.Address,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUnauthorized) {
			return nil, status.Errorf(codes.Unauthenticated, "yêu cầu đăng nhập")
		}
		if errors.Is(err, derror.ErrUserAlreadyBrand) {
			return nil, status.Errorf(codes.FailedPrecondition, "người dùng đã là Brand")
		}
		if errors.Is(err, derror.ErrBrandRequestAlreadyPending) {
			return nil, status.Errorf(codes.AlreadyExists, "bạn đã có một yêu cầu đăng ký Brand đang chờ xét duyệt")
		}
		if errors.Is(err, derror.ErrInvalidBrandRequest) {
			return nil, status.Errorf(codes.InvalidArgument, "thông tin đăng ký Brand không hợp lệ: %v", err)
		}
		return nil, status.Errorf(codes.Internal, "đăng ký Brand thất bại: %v", err)
	}

	return &authv1message.RegisterBrandResponse{
		Success: true,
		Message: "Gửi yêu cầu đăng ký Brand thành công, vui lòng chờ Admin phê duyệt",
	}, nil
}

// ApproveBrand approves a pending brand registration request (Admin only).
func (h *GRPCHandler) ApproveBrand(
	ctx context.Context,
	req *authv1message.ApproveBrandRequest,
) (*authv1message.ApproveBrandResponse, error) {
	if h.approveBrandHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method ApproveBrand not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền phê duyệt")
	}

	err = h.approveBrandHandler.Handle(ctx, command.ApproveBrandCommand{
		AdminID:   actor.UserID,
		RequestID: req.RequestId,
	})
	if err != nil {
		if errors.Is(err, derror.ErrBrandRequestNotFound) {
			return nil, status.Errorf(codes.NotFound, "không tìm thấy yêu cầu đăng ký Brand")
		}
		if errors.Is(err, derror.ErrBrandRequestNotPending) {
			return nil, status.Errorf(codes.FailedPrecondition, "yêu cầu không ở trạng thái chờ duyệt (pending)")
		}
		return nil, status.Errorf(codes.Internal, "phê duyệt yêu cầu thất bại: %v", err)
	}

	return &authv1message.ApproveBrandResponse{
		Success: true,
		Message: "Yêu cầu đăng ký Brand đã được phê duyệt thành công",
	}, nil
}

// RejectBrand rejects a pending brand registration request with a reason (Admin only).
func (h *GRPCHandler) RejectBrand(
	ctx context.Context,
	req *authv1message.RejectBrandRequest,
) (*authv1message.RejectBrandResponse, error) {
	if h.rejectBrandHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method RejectBrand not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền từ chối")
	}

	err = h.rejectBrandHandler.Handle(ctx, command.RejectBrandCommand{
		AdminID:   actor.UserID,
		RequestID: req.RequestId,
		Reason:    req.Reason,
	})
	if err != nil {
		if errors.Is(err, derror.ErrBrandRequestNotFound) {
			return nil, status.Errorf(codes.NotFound, "không tìm thấy yêu cầu đăng ký Brand")
		}
		if errors.Is(err, derror.ErrBrandRequestNotPending) {
			return nil, status.Errorf(codes.FailedPrecondition, "yêu cầu không ở trạng thái chờ duyệt (pending)")
		}
		return nil, status.Errorf(codes.Internal, "từ chối yêu cầu thất bại: %v", err)
	}

	return &authv1message.RejectBrandResponse{
		Success: true,
		Message: "Yêu cầu đăng ký Brand đã bị từ chối",
	}, nil
}

// ListBrandRequests lists brand requests with pagination and status filtering (Admin only).
func (h *GRPCHandler) ListBrandRequests(
	ctx context.Context,
	req *authv1message.ListBrandRequestsRequest,
) (*authv1message.ListBrandRequestsResponse, error) {
	if h.listBrandRequestsHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method ListBrandRequests not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền xem danh sách yêu cầu")
	}

	var statusFilter string
	switch req.Status {
	case authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_PENDING:
		statusFilter = "pending"
	case authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_APPROVED:
		statusFilter = "approved"
	case authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_REJECTED:
		statusFilter = "rejected"
	}

	res, err := h.listBrandRequestsHandler.Handle(ctx, query.ListBrandRequestsQuery{
		Status:   statusFilter,
		Page:     int(req.Page),
		PageSize: int(req.PageSize),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "lấy danh sách yêu cầu thất bại: %v", err)
	}

	protoItems := make([]*authv1message.BrandRequest, len(res.Items))
	for i, item := range res.Items {
		protoItems[i] = toProtoBrandRequest(item)
	}

	return &authv1message.ListBrandRequestsResponse{
		Items:    protoItems,
		Total:    int32(res.Total),
		Page:     int32(res.Page),
		PageSize: int32(res.PageSize),
	}, nil
}

// ListUsers lists users with filtering by role, status, search keyword, and pagination (Admin only).
func (h *GRPCHandler) ListUsers(
	ctx context.Context,
	req *authv1message.ListUsersRequest,
) (*authv1message.ListUsersResponse, error) {
	if h.listUsersHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method ListUsers not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền xem danh sách người dùng")
	}

	res, err := h.listUsersHandler.Handle(ctx, query.ListUsersQuery{
		Role:     req.Role,
		Status:   req.Status,
		Search:   req.Search,
		Page:     int(req.Page),
		PageSize: int(req.PageSize),
	})
	if err != nil {
		return nil, status.Errorf(codes.Internal, "lấy danh sách người dùng thất bại: %v", err)
	}

	protoItems := make([]*authv1message.UserInfo, len(res.Items))
	for i, u := range res.Items {
		protoItems[i] = toProtoUserInfo(u)
	}

	return &authv1message.ListUsersResponse{
		Items:    protoItems,
		Total:    int32(res.Total),
		Page:     int32(res.Page),
		PageSize: int32(res.PageSize),
	}, nil
}

// LockUser locks a user account (Admin only).
func (h *GRPCHandler) LockUser(
	ctx context.Context,
	req *authv1message.LockUserRequest,
) (*authv1message.LockUserResponse, error) {
	if h.lockUserHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method LockUser not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền khóa tài khoản")
	}

	err = h.lockUserHandler.Handle(ctx, command.LockUserCommand{
		AdminID: actor.UserID,
		UserID:  req.UserId,
		Reason:  req.Reason,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUserNotFound) {
			return nil, status.Errorf(codes.NotFound, "không tìm thấy người dùng")
		}
		if errors.Is(err, derror.ErrCannotLockAdmin) {
			return nil, status.Errorf(codes.PermissionDenied, "không thể khóa tài khoản Quản trị viên")
		}
		if errors.Is(err, derror.ErrUserAlreadyLocked) {
			return nil, status.Errorf(codes.FailedPrecondition, "tài khoản người dùng đã ở trạng thái bị khóa")
		}
		return nil, status.Errorf(codes.Internal, "khóa tài khoản thất bại: %v", err)
	}

	return &authv1message.LockUserResponse{
		Success: true,
		Message: "Khóa tài khoản người dùng thành công",
	}, nil
}

// UnlockUser unlocks a user account (Admin only).
func (h *GRPCHandler) UnlockUser(
	ctx context.Context,
	req *authv1message.UnlockUserRequest,
) (*authv1message.UnlockUserResponse, error) {
	if h.unlockUserHandler == nil {
		return nil, status.Errorf(codes.Unimplemented, "method UnlockUser not implemented")
	}

	actor, err := extractActor(ctx)
	if err != nil || !actor.IsAdmin() {
		return nil, status.Errorf(codes.PermissionDenied, "chỉ Quản trị viên (Admin) mới có quyền mở khóa tài khoản")
	}

	err = h.unlockUserHandler.Handle(ctx, command.UnlockUserCommand{
		AdminID: actor.UserID,
		UserID:  req.UserId,
	})
	if err != nil {
		if errors.Is(err, derror.ErrUserNotFound) {
			return nil, status.Errorf(codes.NotFound, "không tìm thấy người dùng")
		}
		if errors.Is(err, derror.ErrUserAlreadyActive) {
			return nil, status.Errorf(codes.FailedPrecondition, "tài khoản người dùng đang ở trạng thái hoạt động")
		}
		return nil, status.Errorf(codes.Internal, "mở khóa tài khoản thất bại: %v", err)
	}

	return &authv1message.UnlockUserResponse{
		Success: true,
		Message: "Mở khóa tài khoản người dùng thành công",
	}, nil
}

func toProtoUserInfo(u *aggregate.User) *authv1message.UserInfo {
	if u == nil {
		return nil
	}
	return &authv1message.UserInfo{
		Id:           u.ID(),
		FullName:     u.FullName(),
		Role:         u.Role(),
		Status:       u.Status(),
		IdentityType: u.Identity().IdentityType(),
		Identifier:   u.Identity().Identifier(),
		CreatedAt:    u.CreatedAt().Format(time.RFC3339),
		UpdatedAt:    u.UpdatedAt().Format(time.RFC3339),
	}
}

func extractUserID(ctx context.Context) string {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil {
		return ""
	}
	return actor.UserID
}

func extractActor(ctx context.Context) (middleware.Actor, error) {
	actor, err := middleware.RequireAuthenticated(ctx)
	if err != nil || actor.UserID == "" {
		return middleware.Actor{}, middleware.ErrUnauthorized
	}
	return actor, nil
}

func toProtoBrandRequest(r *entity.BrandRequest) *authv1message.BrandRequest {
	if r == nil {
		return nil
	}
	var statusEnum authv1message.BrandRequestStatus
	switch r.Status() {
	case entity.BrandRequestStatusPending:
		statusEnum = authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_PENDING
	case entity.BrandRequestStatusApproved:
		statusEnum = authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_APPROVED
	case entity.BrandRequestStatusRejected:
		statusEnum = authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_REJECTED
	default:
		statusEnum = authv1message.BrandRequestStatus_BRAND_REQUEST_STATUS_UNSPECIFIED
	}

	var reviewedAtStr string
	if r.ReviewedAt() != nil {
		reviewedAtStr = r.ReviewedAt().Format(time.RFC3339)
	}

	return &authv1message.BrandRequest{
		Id:              r.ID(),
		UserId:          r.UserID(),
		BrandName:       r.BrandName(),
		Description:     r.Description(),
		ContactPhone:    r.ContactPhone(),
		Address:         r.Address(),
		Status:          statusEnum,
		RejectionReason: r.RejectionReason(),
		ReviewedBy:      r.ReviewedBy(),
		ReviewedAt:      reviewedAtStr,
		CreatedAt:       r.CreatedAt().Format(time.RFC3339),
		UpdatedAt:       r.UpdatedAt().Format(time.RFC3339),
	}
}

// --- ConnectRPC Adapter ---

type ConnectAuthHandler struct {
	authv1serviceconnect.UnimplementedAuthServiceHandler
	grpcHandler *GRPCHandler
}

var _ authv1serviceconnect.AuthServiceHandler = (*ConnectAuthHandler)(nil)

func NewConnectAuthHandler(grpcHandler *GRPCHandler) authv1serviceconnect.AuthServiceHandler {
	return &ConnectAuthHandler{grpcHandler: grpcHandler}
}

func (c *ConnectAuthHandler) RefreshToken(
	ctx context.Context,
	req *authv1message.RefreshTokenRequest,
) (*authv1message.RefreshTokenResponse, error) {
	res, err := c.grpcHandler.RefreshToken(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) Logout(
	ctx context.Context,
	req *authv1message.LogoutRequest,
) (*authv1message.LogoutResponse, error) {
	res, err := c.grpcHandler.Logout(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) GetOAuthLoginURL(
	ctx context.Context,
	req *authv1message.GetOAuthLoginURLRequest,
) (*authv1message.GetOAuthLoginURLResponse, error) {
	res, err := c.grpcHandler.GetOAuthLoginURL(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) RotateKeys(
	ctx context.Context,
	req *authv1message.RotateKeysRequest,
) (*authv1message.RotateKeysResponse, error) {
	res, err := c.grpcHandler.RotateKeys(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) GetJWKS(
	ctx context.Context,
	req *authv1message.GetJWKSRequest,
) (*authv1message.GetJWKSResponse, error) {
	res, err := c.grpcHandler.GetJWKS(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) LoginWithOAuth(
	ctx context.Context,
	req *authv1message.LoginWithOAuthRequest,
) (*authv1message.LoginWithOAuthResponse, error) {
	res, err := c.grpcHandler.LoginWithOAuth(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) Register(
	ctx context.Context,
	req *authv1message.RegisterRequest,
) (*authv1message.RegisterResponse, error) {
	res, err := c.grpcHandler.Register(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) Login(
	ctx context.Context,
	req *authv1message.LoginRequest,
) (*authv1message.LoginResponse, error) {
	res, err := c.grpcHandler.Login(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) SendOTP(
	ctx context.Context,
	req *authv1message.SendOTPRequest,
) (*authv1message.SendOTPResponse, error) {
	res, err := c.grpcHandler.SendOTP(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) VerifyOTP(
	ctx context.Context,
	req *authv1message.VerifyOTPRequest,
) (*authv1message.VerifyOTPResponse, error) {
	res, err := c.grpcHandler.VerifyOTP(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) ChangePassword(
	ctx context.Context,
	req *authv1message.ChangePasswordRequest,
) (*authv1message.ChangePasswordResponse, error) {
	res, err := c.grpcHandler.ChangePassword(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) ResetPassword(
	ctx context.Context,
	req *authv1message.ResetPasswordRequest,
) (*authv1message.ResetPasswordResponse, error) {
	res, err := c.grpcHandler.ResetPassword(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) RegisterBrand(
	ctx context.Context,
	req *authv1message.RegisterBrandRequest,
) (*authv1message.RegisterBrandResponse, error) {
	res, err := c.grpcHandler.RegisterBrand(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) GetMyBrandRequest(
	ctx context.Context,
	req *authv1message.GetMyBrandRequestRequest,
) (*authv1message.GetMyBrandRequestResponse, error) {
	return c.grpcHandler.GetMyBrandRequest(ctx, req)
}

func (c *ConnectAuthHandler) ApproveBrand(
	ctx context.Context,
	req *authv1message.ApproveBrandRequest,
) (*authv1message.ApproveBrandResponse, error) {
	res, err := c.grpcHandler.ApproveBrand(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) RejectBrand(
	ctx context.Context,
	req *authv1message.RejectBrandRequest,
) (*authv1message.RejectBrandResponse, error) {
	res, err := c.grpcHandler.RejectBrand(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) ListBrandRequests(
	ctx context.Context,
	req *authv1message.ListBrandRequestsRequest,
) (*authv1message.ListBrandRequestsResponse, error) {
	res, err := c.grpcHandler.ListBrandRequests(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) ListUsers(
	ctx context.Context,
	req *authv1message.ListUsersRequest,
) (*authv1message.ListUsersResponse, error) {
	res, err := c.grpcHandler.ListUsers(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) LockUser(
	ctx context.Context,
	req *authv1message.LockUserRequest,
) (*authv1message.LockUserResponse, error) {
	res, err := c.grpcHandler.LockUser(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) UnlockUser(
	ctx context.Context,
	req *authv1message.UnlockUserRequest,
) (*authv1message.UnlockUserResponse, error) {
	res, err := c.grpcHandler.UnlockUser(ctx, req)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *ConnectAuthHandler) RegisterVerified(ctx context.Context, req *authv1message.RegisterVerifiedRequest) (*authv1message.RegisterVerifiedResponse, error) {
	return c.grpcHandler.RegisterVerified(ctx, req)
}

func (h *GRPCHandler) GetMobileOAuthLoginURL(ctx context.Context, req *authv1message.GetMobileOAuthLoginURLRequest) (*authv1message.GetMobileOAuthLoginURLResponse, error) {
	if h.getOAuthLoginURLHandler == nil {
		return nil, status.Error(codes.Unimplemented, "mobile oauth unavailable")
	}
	loginURL, state, err := h.getOAuthLoginURLHandler.HandleMobile(ctx, req.Provider, req.CodeChallenge, req.ReturnUri)
	if err != nil {
		return nil, status.Error(codes.FailedPrecondition, "mobile oauth is not configured or the request is invalid")
	}
	return &authv1message.GetMobileOAuthLoginURLResponse{LoginUrl: loginURL, State: state}, nil
}

func (h *GRPCHandler) LoginWithMobileOAuth(ctx context.Context, req *authv1message.LoginWithMobileOAuthRequest) (*authv1message.LoginWithMobileOAuthResponse, error) {
	if h.oauthLoginHandler == nil {
		return nil, status.Error(codes.Unimplemented, "mobile oauth unavailable")
	}
	access, refresh, userID, err := h.oauthLoginHandler.HandleMobile(ctx, req.Provider, req.Code, req.State, req.CodeVerifier)
	if err != nil {
		return nil, oauthLoginError(ctx, err)
	}
	return &authv1message.LoginWithMobileOAuthResponse{AccessToken: access, RefreshToken: refresh, UserId: userID}, nil
}

func (c *ConnectAuthHandler) GetMobileOAuthLoginURL(ctx context.Context, req *authv1message.GetMobileOAuthLoginURLRequest) (*authv1message.GetMobileOAuthLoginURLResponse, error) {
	return c.grpcHandler.GetMobileOAuthLoginURL(ctx, req)
}

func (c *ConnectAuthHandler) LoginWithMobileOAuth(ctx context.Context, req *authv1message.LoginWithMobileOAuthRequest) (*authv1message.LoginWithMobileOAuthResponse, error) {
	return c.grpcHandler.LoginWithMobileOAuth(ctx, req)
}
