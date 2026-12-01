package vo

import "strings"

// BadgeDefinition represents a system achievement definition with EN/VI localization.
type BadgeDefinition struct {
	Code          string
	Name          string
	NameVI        string
	Description   string
	DescriptionVI string
	Category      string // "STREAK", "LEVEL", "WORKOUT", "PR", "NUTRITION"
	IconURL       string
}

// ResolveName returns the badge display name for locale ("vi" or "en"), falling back to EN.
func (b *BadgeDefinition) ResolveName(locale string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "vi") && b.NameVI != "" {
		return b.NameVI
	}
	return b.Name
}

// ResolveDescription returns the badge description for locale ("vi" or "en"), falling back to EN.
func (b *BadgeDefinition) ResolveDescription(locale string) string {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "vi") && b.DescriptionVI != "" {
		return b.DescriptionVI
	}
	return b.Description
}

var (
	//nolint:gochecknoglobals // Read-only master badge catalog.
	masterBadgeCatalog = []BadgeDefinition{
		{
			Code:          "FIRST_WORKOUT",
			Name:          "First Workout",
			NameVI:        "Buổi tập đầu tiên",
			Description:   "Complete your very first gym workout",
			DescriptionVI: "Hoàn thành buổi tập gym đầu tiên của bạn",
			Category:      "WORKOUT",
			IconURL:       "/assets/badges/first_workout.svg",
		},
		{
			Code:          "STREAK_7",
			Name:          "7-Day Warrior",
			NameVI:        "Chiến binh 7 ngày",
			Description:   "Maintain a 7-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện 7 ngày liên tiếp",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_7.svg",
		},
		{
			Code:          "STREAK_14",
			Name:          "2-Week Consistency",
			NameVI:        "Bền bỉ 2 tuần",
			Description:   "Maintain a 14-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện 14 ngày liên tiếp",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_14.svg",
		},
		{
			Code:          "STREAK_30",
			Name:          "Iron Discipline",
			NameVI:        "Kỷ luật thép",
			Description:   "Maintain a 30-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện 30 ngày liên tiếp",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_30.svg",
		},
		{
			Code:          "STREAK_50",
			Name:          "Unstoppable Habit",
			NameVI:        "Thói quen bất bại",
			Description:   "Maintain a 50-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện 50 ngày liên tiếp",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_50.svg",
		},
		{
			Code:          "STREAK_100",
			Name:          "100-Day Legend",
			NameVI:        "Huyền thoại 100 ngày",
			Description:   "Maintain a 100-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện 100 ngày liên tiếp",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_100.svg",
		},
		{
			Code:          "STREAK_365",
			Name:          "Discipline Titan",
			NameVI:        "Tượng đài kỷ luật",
			Description:   "Maintain a full 365-day discipline streak",
			DescriptionVI: "Duy trì chuỗi kỷ luật tập luyện trọn vẹn 365 ngày",
			Category:      "STREAK",
			IconURL:       "/assets/badges/streak_365.svg",
		},
		{
			Code:          "LEVEL_10",
			Name:          "Rising Rookie",
			NameVI:        "Tân binh triển vọng",
			Description:   "Reach lifetime Level 10",
			DescriptionVI: "Đạt Cấp độ 10 tích lũy",
			Category:      "LEVEL",
			IconURL:       "/assets/badges/level_10.svg",
		},
		{
			Code:          "LEVEL_25",
			Name:          "Dedicated Athlete",
			NameVI:        "Vận động viên tận tâm",
			Description:   "Reach lifetime Level 25",
			DescriptionVI: "Đạt Cấp độ 25 tích lũy",
			Category:      "LEVEL",
			IconURL:       "/assets/badges/level_25.svg",
		},
		{
			Code:          "LEVEL_50",
			Name:          "Fitness Master",
			NameVI:        "Bậc thầy thể hình",
			Description:   "Reach lifetime Level 50",
			DescriptionVI: "Đạt Cấp độ 50 tích lũy",
			Category:      "LEVEL",
			IconURL:       "/assets/badges/level_50.svg",
		},
		{
			Code:          "LEVEL_100",
			Name:          "Peak Physique",
			NameVI:        "Đỉnh cao thể chất",
			Description:   "Reach maximum lifetime Level 100",
			DescriptionVI: "Đạt Cấp độ tối đa 100 tích lũy",
			Category:      "LEVEL",
			IconURL:       "/assets/badges/level_100.svg",
		},
		{
			Code:          "PR_BREAKER",
			Name:          "Limit Breaker",
			NameVI:        "Phá vỡ giới hạn",
			Description:   "Set a new Personal Record (PR) during a workout",
			DescriptionVI: "Thiết lập Kỷ lục Cá nhân (PR) mới trong buổi tập",
			Category:      "PR",
			IconURL:       "/assets/badges/pr_breaker.svg",
		},
	}

	//nolint:gochecknoglobals // Read-only indexed lookup for badge catalog.
	badgeCatalogIndex = func() map[string]BadgeDefinition {
		m := make(map[string]BadgeDefinition, len(masterBadgeCatalog))
		for _, b := range masterBadgeCatalog {
			m[b.Code] = b
		}
		return m
	}()
)

// MasterBadgeCatalog returns a defensive copy of the system achievement badges catalog.
func MasterBadgeCatalog() []BadgeDefinition {
	out := make([]BadgeDefinition, len(masterBadgeCatalog))
	copy(out, masterBadgeCatalog)
	return out
}

// GetBadgeDefinition returns badge metadata for a given badge code in O(1).
func GetBadgeDefinition(code string) (BadgeDefinition, bool) {
	if def, ok := badgeCatalogIndex[code]; ok {
		return def, true
	}
	return BadgeDefinition{
		Code:        code,
		Name:        code,
		Description: "",
		Category:    "GENERAL",
		IconURL:     "",
	}, false
}
