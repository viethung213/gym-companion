package command

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/viethung213/gym-companion/internal/social/domain/derror"
)

func TestPostImageUpload_OnlyImages(t *testing.T) {
	signer := &fakeSigner{}
	h := NewCreatePostImageUploadHandler(signer)
	for _, ct := range []string{"image/gif", "application/pdf", "text/html", ""} {
		if _, _, err := h.Handle(context.Background(), "user-1", ct); !errors.Is(err, derror.ErrInvalidImageType) {
			t.Errorf("%q: err = %v, want ErrInvalidImageType", ct, err)
		}
	}
	if len(signer.keys) != 0 {
		t.Fatal("nothing may be signed for a rejected type")
	}
}

func TestPostImageUpload_KeyIsUnderTheUsersPostsFolder(t *testing.T) {
	signer := &fakeSigner{}
	h := NewCreatePostImageUploadHandler(signer)
	upload, public, err := h.Handle(context.Background(), "user-1", "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	key := signer.keys[0]
	if !strings.HasPrefix(key, "posts/user-1/") || !strings.HasSuffix(key, ".jpg") || strings.Count(key, "/") != 2 {
		t.Errorf("key = %q, want posts/user-1/<random>.jpg", key)
	}
	if !strings.Contains(upload, key) || public != "https://cdn.example.com/"+key {
		t.Errorf("urls = %s, %s", upload, public)
	}
}
