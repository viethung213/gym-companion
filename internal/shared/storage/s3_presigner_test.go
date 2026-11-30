package storage

import (
	"context"
	"errors"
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

func TestScopedPresigner_EnforcesPrefix(t *testing.T) {
	base := NewS3Presigner(&S3Config{
		Bucket:    "assets",
		Region:    "us-east-1",
		AccessKey: "AK",
		SecretKey: "SK",
		Endpoint:  "https://proj.supabase.co/storage/v1/s3",
	})

	tests := []struct {
		name       string
		prefix     string
		giveKey    string
		wantPublic string
		wantErr    bool
	}{
		{
			name:       "profile image",
			prefix:     "profile",
			giveKey:    "u1/a.jpg",
			wantPublic: "https://proj.supabase.co/storage/v1/object/public/assets/profile/u1/a.jpg",
		},
		{
			name:       "social image with slashes trimmed",
			prefix:     "/social/",
			giveKey:    "/u2/b.webp",
			wantPublic: "https://proj.supabase.co/storage/v1/object/public/assets/social/u2/b.webp",
		},
		{
			name:    "rejects traversal",
			prefix:  "profile",
			giveKey: "../social/u1/a.jpg",
			wantErr: true,
		},
		{
			name:    "rejects nested traversal",
			prefix:  "profile",
			giveKey: "u1/../u2/a.jpg",
			wantErr: true,
		},
		{
			name:    "rejects empty key",
			prefix:  "profile",
			giveKey: "   ",
			wantErr: true,
		},
		{
			name:    "rejects empty prefix",
			prefix:  "/",
			giveKey: "u1/a.jpg",
			wantErr: true,
		},
		{
			name:    "rejects backslash",
			prefix:  "profile",
			giveKey: `u1\a.jpg`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scoped := base.WithPrefix(tt.prefix)
			upload, public, err := scoped.PresignImageUpload(context.Background(), tt.giveKey, "image/jpeg")
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidObjectKey) {
					t.Fatalf("got err = %v, want ErrInvalidObjectKey", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if public != tt.wantPublic {
				t.Errorf("got public = %q, want %q", public, tt.wantPublic)
			}
			u, parseErr := url.Parse(upload)
			if parseErr != nil || u.Query().Get("X-Amz-Signature") == "" {
				t.Errorf("got upload = %q, want signed URL", upload)
			}
		})
	}
}
