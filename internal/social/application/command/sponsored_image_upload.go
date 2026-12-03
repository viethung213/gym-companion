package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
)

// imageExt is the file extension of an accepted image type (ad covers, post photos).
func imageExt(contentType string) (string, bool) {
	switch contentType {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	}
	return "", false
}

// CreateSponsoredImageUploadHandler lets a partner upload an ad's cover image
// straight to storage. The object key is chosen here, never from the file name.
type CreateSponsoredImageUploadHandler struct {
	signer port.ImageUploadSigner
	users  repository.UserSnapshotRepository
}

func NewCreateSponsoredImageUploadHandler(
	signer port.ImageUploadSigner, users repository.UserSnapshotRepository,
) *CreateSponsoredImageUploadHandler {
	return &CreateSponsoredImageUploadHandler{signer: signer, users: users}
}

func (h *CreateSponsoredImageUploadHandler) Handle(
	ctx context.Context, userID, _ string, contentType string,
) (uploadURL, publicURL string, err error) {
	if _, _, err := brand(ctx, h.users, userID); err != nil {
		return "", "", err
	}
	ext, ok := imageExt(contentType)
	if !ok {
		return "", "", fmt.Errorf("%w: cover image must be JPEG, PNG or WebP", derror.ErrInvalidSponsoredContent)
	}
	key := userID + "/" + uuid.NewString() + ext
	return h.signer.PresignImageUpload(ctx, key, contentType)
}
