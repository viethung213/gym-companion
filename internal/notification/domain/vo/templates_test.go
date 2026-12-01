//go:build unit

package vo

import "testing"

func TestRenderTemplate(t *testing.T) {
	t.Parallel()

	titleEN, bodyEN, ok := RenderTemplate("notif.badge_unlocked", "en", map[string]string{
		"badgeName": "First Workout",
	})
	if !ok || titleEN != "New Badge Unlocked!" || bodyEN != "Congratulations! You earned the First Workout badge." {
		t.Fatalf("en render = (%q, %q, %v)", titleEN, bodyEN, ok)
	}

	titleVI, bodyVI, ok := RenderTemplate("notif.badge_unlocked", "vi", map[string]string{
		"badgeName": "Buổi tập đầu tiên",
	})
	if !ok || titleVI != "Mở khóa huy hiệu mới!" || bodyVI != "Chúc mừng! Bạn vừa đạt được huy hiệu Buổi tập đầu tiên." {
		t.Fatalf("vi render = (%q, %q, %v)", titleVI, bodyVI, ok)
	}

	if _, _, ok := RenderTemplate("notif.unknown", "vi", nil); ok {
		t.Error("expected unknown template to return ok=false")
	}
}
