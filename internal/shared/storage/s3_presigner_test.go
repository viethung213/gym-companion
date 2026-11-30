package storage

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestS3Presigner_SignsPutAndBuildsPublicURL(t *testing.T) {
	p := NewS3Presigner(&S3Config{
		Bucket: "assets", Region: "us-east-1", AccessKey: "AK", SecretKey: "SK",
		Endpoint: "https://proj.supabase.co/storage/v1/s3",
	})
	upload, public, err := p.PresignImageUpload(context.Background(), "sponsored/u1/a.webp", "image/webp")
	if err != nil {
		t.Fatal(err)
	}
	if public != "https://proj.supabase.co/storage/v1/object/public/assets/sponsored/u1/a.webp" {
		t.Errorf("public = %s", public)
	}
	u, err := url.Parse(upload)
	if err != nil || !strings.Contains(u.Path, "/assets/sponsored/u1/a.webp") || u.Query().Get("X-Amz-Signature") == "" {
		t.Errorf("upload = %s, want a signed PUT URL for the key", upload)
	}
}

func TestS3ConfigFromEnv_SupabaseForcesRegion(t *testing.T) {
	t.Setenv("AWS_S3_BUCKET", "")
	t.Setenv("AWS_S3_ENDPOINT", "https://proj.supabase.co/storage/v1/s3")
	t.Setenv("AWS_REGION", "ap-southeast-1")
	cfg := S3ConfigFromEnv()
	if cfg.Bucket != "gym-companion-assets" || cfg.Region != "us-east-1" {
		t.Errorf("cfg = %+v", cfg)
	}
}
