package grpc

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestMotionSpecPage(t *testing.T) {
	for token, want := range map[string]int{"": 1, "1": 1, "7": 7} {
		got, err := motionSpecPage(token)
		if err != nil || got != want {
			t.Errorf("motionSpecPage(%q) = %d, %v; want %d", token, got, err, want)
		}
	}
	for _, token := range []string{"0", "-1", "abc", "99999999999"} {
		if _, err := motionSpecPage(token); status.Code(err) != codes.InvalidArgument {
			t.Errorf("motionSpecPage(%q) error = %v, want InvalidArgument", token, err)
		}
	}
}

func TestMotionSpecPageToken(t *testing.T) {
	if got := motionSpecPageToken(0); got != "" {
		t.Errorf("motionSpecPageToken(0) = %q, want empty", got)
	}
	if got := motionSpecPageToken(3); got != "3" {
		t.Errorf("motionSpecPageToken(3) = %q, want %q", got, "3")
	}
}
