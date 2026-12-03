package command

import (
	"context"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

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

// CreateImageUploadHandler lets any signed-in user upload an image (a post photo
// or an ad's cover) straight to storage. The object key is chosen here, never
// from the file name.
type CreateImageUploadHandler struct {
	signer port.ImageUploadSigner
}

func NewCreateImageUploadHandler(signer port.ImageUploadSigner) *CreateImageUploadHandler {
	return &CreateImageUploadHandler{signer: signer}
}

func (h *CreateImageUploadHandler) Handle(
	ctx context.Context, userID, contentType string,
) (uploadURL, publicURL string, err error) {
	ext, ok := imageExt(contentType)
	if !ok {
		return "", "", derror.ErrInvalidImageType
	}
	key := userID + "/" + uuid.NewString() + ext
	return h.signer.PresignImageUpload(ctx, key, contentType)
}
