package middleware

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type staticKeyProvider struct {
	pubKey *rsa.PublicKey
}

func (s *staticKeyProvider) GetPublicKey(_ context.Context, _ string) (*rsa.PublicKey, error) {
	if s.pubKey == nil {
		return nil, errors.New("key not found")
	}
	return s.pubKey, nil
}

func TestJWTValidator(t *testing.T) {
	t.Parallel()

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	kp := &staticKeyProvider{pubKey: &privKey.PublicKey}
	val := NewJWTValidator(kp)

	ctx := context.Background()

	t.Run("missing header returns error", func(t *testing.T) {
		_, _, err := val.Verify(ctx, "")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "missing authorization header")
	})

	t.Run("invalid format returns error", func(t *testing.T) {
		_, _, err := val.Verify(ctx, "Basic 123456")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid authorization format")
	})

	t.Run("valid token extracts sub and role", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss":  DefaultJWTIssuer,
			"aud":  DefaultJWTAudience,
			"sub":  "usr-test-123",
			"role": "Trainer",
			"exp":  time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = "kid-static-1"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		sub, role, err := val.Verify(ctx, "Bearer "+tokenStr)
		require.NoError(t, err)
		assert.Equal(t, "usr-test-123", sub)
		assert.Equal(t, "Trainer", role)
	})

	t.Run("missing or empty sub returns error", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss":  DefaultJWTIssuer,
			"aud":  DefaultJWTAudience,
			"sub":  "   ",
			"role": "Trainer",
			"exp":  time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = "kid-static-1"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		_, _, err = val.Verify(ctx, "Bearer "+tokenStr)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "missing subject claim")
	})

	t.Run("wrong issuer returns error", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": "evil-issuer",
			"aud": DefaultJWTAudience,
			"sub": "usr-test-123",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = "kid-static-1"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		_, _, err = val.Verify(ctx, "Bearer "+tokenStr)
		assert.Error(t, err)
	})

	t.Run("wrong audience returns error", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": DefaultJWTIssuer,
			"aud": "other-service",
			"sub": "usr-test-123",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = "kid-static-1"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		_, _, err = val.Verify(ctx, "Bearer "+tokenStr)
		assert.Error(t, err)
	})

	t.Run("missing exp returns error", func(t *testing.T) {
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": DefaultJWTIssuer,
			"aud": DefaultJWTAudience,
			"sub": "usr-test-123",
		})
		token.Header["kid"] = "kid-static-1"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		_, _, err = val.Verify(ctx, "Bearer "+tokenStr)
		assert.Error(t, err)
	})

	t.Run("reflects key rotation and revocation without permanent caching", func(t *testing.T) {
		rotKP := &staticKeyProvider{pubKey: &privKey.PublicKey}
		rotVal := NewJWTValidator(rotKP)

		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": DefaultJWTIssuer,
			"aud": DefaultJWTAudience,
			"sub": "usr-rotate-1",
			"exp": time.Now().Add(time.Hour).Unix(),
		})
		token.Header["kid"] = "kid-rotating"
		tokenStr, err := token.SignedString(privKey)
		require.NoError(t, err)

		// Initially valid
		sub, _, err := rotVal.Verify(ctx, "Bearer "+tokenStr)
		require.NoError(t, err)
		assert.Equal(t, "usr-rotate-1", sub)

		// Revoke key in provider -> validator must reject immediately
		rotKP.pubKey = nil
		_, _, err = rotVal.Verify(ctx, "Bearer "+tokenStr)
		assert.Error(t, err)
	})
}

func TestIsAuthRequired(t *testing.T) {
	t.Parallel()

	// Public bypass defined in Proto OpenAPI contracts: security: {}
	publicRoute := "/contracts.supporting.exercise.v1.service.ExerciseService/SearchExercises"
	assert.False(t, IsAuthRequired(publicRoute), "SearchExercises should not require auth (public bypass)")

	// Protected method requiring BearerAuth
	protectedRoute := "/contracts.core.workout.v1.service.WorkoutService/CreateWorkoutPlan"
	assert.True(t, IsAuthRequired(protectedRoute), "CreateWorkoutPlan should require auth")

	// Unknown or malformed method defaults to secure (true)
	assert.True(t, IsAuthRequired("invalid-route"))
	assert.True(t, IsAuthRequired("/nonexistent.Service/NonExistentMethod"))
}
