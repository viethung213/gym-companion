package middleware

import (
	"context"
	"crypto/rsa"
	"errors"
	"fmt"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2/options"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
)

const (
	// DefaultJWTIssuer is the expected JWT iss claim matching Auth Service's default.
	DefaultJWTIssuer = "fitai-app"
	// DefaultJWTAudience is the expected JWT aud claim matching Auth Service's default.
	DefaultJWTAudience = "gym-companion-api"
)

type jwtValidatorOptions struct {
	issuer   string
	audience string
}

// JWTValidatorOption configures a JWTValidator instance.
type JWTValidatorOption interface {
	apply(*jwtValidatorOptions)
}

type jwtValidatorOptionFunc func(*jwtValidatorOptions)

func (f jwtValidatorOptionFunc) apply(o *jwtValidatorOptions) {
	f(o)
}

// WithJWTIssuer sets the expected JWT issuer (iss) claim.
func WithJWTIssuer(issuer string) JWTValidatorOption {
	return jwtValidatorOptionFunc(func(o *jwtValidatorOptions) {
		o.issuer = issuer
	})
}

// WithJWTAudience sets the expected JWT audience (aud) claim.
func WithJWTAudience(audience string) JWTValidatorOption {
	return jwtValidatorOptionFunc(func(o *jwtValidatorOptions) {
		o.audience = audience
	})
}

// JWTValidator validates incoming public JWTs using RSA public keys.
type JWTValidator struct {
	keyProvider KeyProvider
	issuer      string
	audience    string
}

// NewJWTValidator initializes a JWT validator backed by a KeyProvider.
// Key caching and TTL-based rotation are delegated directly to KeyProvider.
func NewJWTValidator(kp KeyProvider, opts ...JWTValidatorOption) *JWTValidator {
	cfg := jwtValidatorOptions{
		issuer:   DefaultJWTIssuer,
		audience: DefaultJWTAudience,
	}
	for _, opt := range opts {
		if opt != nil {
			opt.apply(&cfg)
		}
	}

	return &JWTValidator{
		keyProvider: kp,
		issuer:      cfg.issuer,
		audience:    cfg.audience,
	}
}

// Verify extracts and verifies user claims from Authorization header.
func (v *JWTValidator) Verify(ctx context.Context, authHeader string) (userID, role string, err error) {
	if authHeader == "" {
		return "", "", errors.New("missing authorization header")
	}

	parts := strings.Split(authHeader, " ")
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", "", errors.New("invalid authorization format (expected Bearer <token>)")
	}

	parserOpts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}),
		jwt.WithExpirationRequired(),
	}
	if v.issuer != "" {
		parserOpts = append(parserOpts, jwt.WithIssuer(v.issuer))
	}
	if v.audience != "" {
		parserOpts = append(parserOpts, jwt.WithAudience(v.audience))
	}

	tokenStr := parts[1]
	token, err := jwt.Parse(tokenStr, func(token *jwt.Token) (any, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}

		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("missing kid in token header")
		}

		return v.getPublicKey(ctx, kid)
	}, parserOpts...)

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
	sub = strings.TrimSpace(sub)
	if sub == "" {
		return "", "", errors.New("missing subject claim")
	}

	roleVal, _ := claims["role"].(string)
	if roleVal == "" {
		roleVal = "Member"
	}

	return sub, roleVal, nil
}

func (v *JWTValidator) getPublicKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	if v.keyProvider == nil {
		return nil, errors.New("jwt key provider is not configured")
	}

	key, err := v.keyProvider.GetPublicKey(ctx, kid)
	if err != nil {
		return nil, fmt.Errorf("fetch public key: %w", err)
	}

	return key, nil
}

// IsAuthRequired checks the compiled protobuf annotations to see if the method requires BearerAuth.
// It is 100% dynamically driven by Proto OpenAPI annotations as the Single Source of Truth (SSOT).
func IsAuthRequired(fullMethod string) bool {
	clean := strings.TrimPrefix(fullMethod, "/")
	parts := strings.Split(clean, "/")
	if len(parts) != 2 {
		return true // Default to secure if malformed
	}

	protoName := parts[0] + "." + parts[1]
	desc, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(protoName))
	if err != nil {
		return true // Default to secure if descriptor not found
	}

	methodDesc, ok := desc.(protoreflect.MethodDescriptor)
	if !ok {
		return true
	}

	opts := methodDesc.Options()
	if !proto.HasExtension(opts, options.E_Openapiv2Operation) {
		return true // Default to secure
	}

	ext := proto.GetExtension(opts, options.E_Openapiv2Operation)
	op, ok := ext.(*options.Operation)
	if !ok || op == nil || op.Security == nil {
		return true
	}

	if len(op.Security) == 0 {
		return false // Public bypass explicitly set as security: {}
	}

	for _, req := range op.Security {
		if req == nil || len(req.SecurityRequirement) == 0 {
			return false // Public bypass
		}
	}

	return true
}
