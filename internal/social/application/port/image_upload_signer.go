package port

import "context"

// ImageUploadSigner hands out a short-lived upload URL for one object key, and
// the public URL the object will have once uploaded.
type ImageUploadSigner interface {
	PresignImageUpload(ctx context.Context, key, contentType string) (uploadURL, publicURL string, err error)
}
