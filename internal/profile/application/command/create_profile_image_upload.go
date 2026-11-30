package command

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/viethung213/gym-companion/internal/profile/application/port"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
)

type CreateProfileImageUploadCommand struct {
	UserID      string
	FileName    string
	ContentType string
}

type CreateProfileImageUploadResult struct {
	UploadURL string
	PublicURL string
}

// CreateProfileImageUploadHandler signs a direct-to-S3 PUT URL for a user's
// profile image. The object key is always server-chosen under <userID>/<uuid><ext>.
type CreateProfileImageUploadHandler struct {
	signer port.ImageUploadSigner
}

func NewCreateProfileImageUploadHandler(signer port.ImageUploadSigner) *CreateProfileImageUploadHandler {
	return &CreateProfileImageUploadHandler{signer: signer}
}

//nolint:gocritic // Command value object passed by value for CQRS pattern consistency
func (h *CreateProfileImageUploadHandler) Handle(
	ctx context.Context,
	cmd CreateProfileImageUploadCommand,
) (*CreateProfileImageUploadResult, error) {
	ext, ok := imageExtension(cmd.ContentType)
	if !ok {
		return nil, derror.ErrInvalidImageContentType
	}

	key := cmd.UserID + "/" + uuid.NewString() + ext
	uploadURL, publicURL, err := h.signer.PresignImageUpload(ctx, key, cmd.ContentType)
	if err != nil {
		return nil, fmt.Errorf("presign profile image upload: %w", err)
	}

	return &CreateProfileImageUploadResult{
		UploadURL: uploadURL,
		PublicURL: publicURL,
	}, nil
}

func imageExtension(contentType string) (string, bool) {
	switch contentType {
	case "image/jpeg":
		return ".jpg", true
	case "image/png":
		return ".png", true
	case "image/webp":
		return ".webp", true
	default:
		return "", false
	}
}
