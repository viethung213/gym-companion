package command

import (
	"context"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/social/application/port"
	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

// CreatePostImageUploadHandler lets a signed-in user upload a photo for a post
// straight to storage. The object key is chosen here, never from the file name.
type CreatePostImageUploadHandler struct {
	signer port.ImageUploadSigner
}

func NewCreatePostImageUploadHandler(signer port.ImageUploadSigner) *CreatePostImageUploadHandler {
	return &CreatePostImageUploadHandler{signer: signer}
}

func (h *CreatePostImageUploadHandler) Handle(
	ctx context.Context, userID, contentType string,
) (uploadURL, publicURL string, err error) {
	ext, ok := imageExt(contentType)
	if !ok {
		return "", "", derror.ErrInvalidImageType
	}
	key := "posts/" + userID + "/" + uuid.NewString() + ext
	return h.signer.PresignImageUpload(ctx, key, contentType)
}
