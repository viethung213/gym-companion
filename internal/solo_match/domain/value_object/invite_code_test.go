package valueobject_test

import (
	"strings"
	"testing"

	valueobject "github.com/viethung213/gym-companion/internal/solo_match/domain/value_object"
)

func TestNewInviteCode_FormatAndAlphabet(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c := valueobject.NewInviteCode().String()
		if len(c) != 8 || strings.ContainsAny(c, "01OI") {
			t.Fatalf("bad code %q", c)
		}
		if _, err := valueobject.ParseInviteCode(c); err != nil {
			t.Fatalf("generated code %q does not parse: %v", c, err)
		}
		seen[c] = true
	}
	if len(seen) < 195 {
		t.Fatalf("codes repeat too often: %d unique of 200", len(seen))
	}
}

func TestParseInviteCode(t *testing.T) {
	got, err := valueobject.ParseInviteCode("  k7q2m9xa ")
	if err != nil || got.String() != "K7Q2M9XA" {
		t.Fatalf("got %q err %v", got, err)
	}
	for _, bad := range []string{"", "K7Q2M9X", "K7Q2M9XAB", "K7Q2M9X0", "K7Q2M9XO", "K7Q2M9X1", "K7Q2M9XI", "K7Q2M9X-"} {
		if _, err := valueobject.ParseInviteCode(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
