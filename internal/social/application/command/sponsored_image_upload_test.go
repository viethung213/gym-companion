package command

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

type fakeSigner struct{ keys []string }

func (s *fakeSigner) PresignImageUpload(_ context.Context, key, _ string) (string, string, error) {
	s.keys = append(s.keys, key)
	return "https://storage.example.com/upload/" + key + "?sig=1", "https://cdn.example.com/" + key, nil
}

func uploadHandler() (*CreateSponsoredImageUploadHandler, *fakeSigner) {
	signer := &fakeSigner{}
	return NewCreateSponsoredImageUploadHandler(signer), signer
}

func TestImageUpload_AnyUserCanUpload(t *testing.T) {
	h, signer := uploadHandler()
	if _, _, err := h.Handle(context.Background(), "user-1", "a.png", "image/png"); err != nil {
		t.Fatalf("err = %v, want nil for a regular user", err)
	}
	if len(signer.keys) != 1 || !strings.HasPrefix(signer.keys[0], "user-1/") {
		t.Fatalf("keys = %v, want one key under user-1/", signer.keys)
	}
}

func TestImageUpload_OnlyImages(t *testing.T) {
	h, _ := uploadHandler()
	for _, ct := range []string{"image/gif", "application/pdf", "text/html", ""} {
		if _, _, err := h.Handle(context.Background(), "brand-1", "x", ct); !errors.Is(err, derror.ErrInvalidSponsoredContent) {
			t.Errorf("%q: err = %v, want ErrInvalidSponsoredContent", ct, err)
		}
	}
}

func TestImageUpload_KeyIsTheServersChoice(t *testing.T) {
	h, signer := uploadHandler()
	upload, public, err := h.Handle(context.Background(), "brand-1", "../../etc/passwd.webp", "image/webp")
	if err != nil {
		t.Fatal(err)
	}
	key := signer.keys[0]
	if !strings.HasPrefix(key, "brand-1/") || !strings.HasSuffix(key, ".webp") || strings.Contains(key, "..") || strings.Count(key, "/") != 1 {
		t.Errorf("key = %q, want brand-1/<random>.webp whatever the file name", key)
	}
	if !strings.Contains(upload, key) || public != "https://cdn.example.com/"+key {
		t.Errorf("urls = %s, %s", upload, public)
	}
}
