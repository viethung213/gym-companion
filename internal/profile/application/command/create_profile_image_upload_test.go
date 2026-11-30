package command_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/profile/application/command"
	"github.com/viethung213/gym-companion/internal/profile/domain/derror"
)

type fakeImageSigner struct {
	keys []string
	err  error
}

func (f *fakeImageSigner) PresignImageUpload(_ context.Context, key, _ string) (string, string, error) {
	if f.err != nil {
		return "", "", f.err
	}
	f.keys = append(f.keys, key)
	return "https://storage.example.com/upload/profile/" + key + "?sig=1",
		"https://cdn.example.com/profile/" + key, nil
}

func TestCreateProfileImageUploadHandler_ValidRequests(t *testing.T) {
	tests := []struct {
		name       string
		giveType   string
		wantSuffix string
	}{
		{
			name:       "jpeg",
			giveType:   "image/jpeg",
			wantSuffix: ".jpg",
		},
		{
			name:       "png",
			giveType:   "image/png",
			wantSuffix: ".png",
		},
		{
			name:       "webp",
			giveType:   "image/webp",
			wantSuffix: ".webp",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signer := &fakeImageSigner{}
			h := command.NewCreateProfileImageUploadHandler(signer)

			res, err := h.Handle(context.Background(), command.CreateProfileImageUploadCommand{
				UserID:      "user-01",
				FileName:    "../../etc/passwd.png",
				ContentType: tt.giveType,
			})
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if len(signer.keys) != 1 {
				t.Fatalf("got %d signed keys, want 1", len(signer.keys))
			}
			key := signer.keys[0]
			if !strings.HasPrefix(key, "user-01/") || !strings.HasSuffix(key, tt.wantSuffix) || strings.Contains(key, "..") {
				t.Errorf("got key = %q, want user-01/<uuid>%s without traversal", key, tt.wantSuffix)
			}
			if strings.Count(key, "/") != 1 {
				t.Errorf("got key = %q, want single userId directory level", key)
			}
			if !strings.Contains(res.UploadURL, key) || !strings.HasSuffix(res.PublicURL, "/profile/"+key) {
				t.Errorf("got urls = (%q, %q), want to contain key %q", res.UploadURL, res.PublicURL, key)
			}
		})
	}
}

func TestCreateProfileImageUploadHandler_RejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name     string
		giveType string
	}{
		{name: "unsupported gif", giveType: "image/gif"},
		{name: "unsupported pdf", giveType: "application/pdf"},
		{name: "empty content type", giveType: ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			signer := &fakeImageSigner{}
			h := command.NewCreateProfileImageUploadHandler(signer)

			_, err := h.Handle(context.Background(), command.CreateProfileImageUploadCommand{
				UserID:      "user-01",
				ContentType: tt.giveType,
			})
			if !errors.Is(err, derror.ErrInvalidImageContentType) {
				t.Fatalf("got err = %v, want %v", err, derror.ErrInvalidImageContentType)
			}
			if len(signer.keys) != 0 {
				t.Errorf("got %d signed keys, want 0", len(signer.keys))
			}
		})
	}
}

func TestCreateProfileImageUploadHandler_PropagatesSignerError(t *testing.T) {
	signerErr := errors.New("s3 unavailable")
	h := command.NewCreateProfileImageUploadHandler(&fakeImageSigner{err: signerErr})

	_, err := h.Handle(context.Background(), command.CreateProfileImageUploadCommand{
		UserID:      "user-01",
		ContentType: "image/jpeg",
	})
	if !errors.Is(err, signerErr) {
		t.Fatalf("got err = %v, want wrapped %v", err, signerErr)
	}
}
