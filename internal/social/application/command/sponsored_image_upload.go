package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

// coverImageExt is the file extension of an accepted image type.
func coverImageExt(contentType string) (string, bool) {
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

// CreateSponsoredImageUploadHandler lets any signed-in user upload an image
// (an ad's cover or a post photo) straight to storage. The object key is chosen
// here, never from the file name.
type CreateSponsoredImageUploadHandler struct {
	signer port.ImageUploadSigner
}

func NewCreateSponsoredImageUploadHandler(signer port.ImageUploadSigner) *CreateSponsoredImageUploadHandler {
	return &CreateSponsoredImageUploadHandler{signer: signer}
}

func (h *CreateSponsoredImageUploadHandler) Handle(
	ctx context.Context, userID, _ string, contentType string,
) (uploadURL, publicURL string, err error) {
	ext, ok := coverImageExt(contentType)
	if !ok {
		return "", "", fmt.Errorf("%w: image must be JPEG, PNG or WebP", derror.ErrInvalidSponsoredContent)
	}
	key := userID + "/" + uuid.NewString() + ext
	return h.signer.PresignImageUpload(ctx, key, contentType)
}
