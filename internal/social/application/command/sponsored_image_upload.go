package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
	"github.com/viethung213/gym-companion/internal/social/domain/repository"
)

// coverImageTypes maps the accepted cover image types to their file extension.
var coverImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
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
	ext, ok := coverImageTypes[contentType]
	if !ok {
		return "", "", fmt.Errorf("%w: cover image must be JPEG, PNG or WebP", derror.ErrInvalidSponsoredContent)
	}
	key := "sponsored/" + userID + "/" + uuid.NewString() + ext
	return h.signer.PresignImageUpload(ctx, key, contentType)
}
