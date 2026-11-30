package port

import "context"

// ImageUploadSigner signs a short-lived PUT URL for one object key and returns
// the public URL where the uploaded image will be served.
type ImageUploadSigner interface {
	PresignImageUpload(ctx context.Context, key, contentType string) (uploadURL, publicURL string, err error)
}
