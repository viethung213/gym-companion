package vo

// BadgeDefinition represents a system achievement definition.
type BadgeDefinition struct {
	Code        string
	Name        string
	Description string
	Category    string // "STREAK", "LEVEL", "WORKOUT", "PR", "NUTRITION"
	IconURL     string
}

var (
	//nolint:gochecknoglobals // Read-only master badge catalog.
	masterBadgeCatalog = []BadgeDefinition{
		{
			Code:        "FIRST_WORKOUT",
			Name:        "First Workout",
			Description: "Complete your very first gym workout",
			Category:    "WORKOUT",
			IconURL:     "/assets/badges/first_workout.svg",
		},
		{
			Code:        "STREAK_7",
			Name:        "7-Day Warrior",
			Description: "Maintain a 7-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_7.svg",
		},
		{
			Code:        "STREAK_14",
			Name:        "2-Week Consistency",
			Description: "Maintain a 14-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_14.svg",
		},
		{
			Code:        "STREAK_30",
			Name:        "Iron Discipline",
			Description: "Maintain a 30-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_30.svg",
		},
		{
			Code:        "STREAK_50",
			Name:        "Unstoppable Habit",
			Description: "Maintain a 50-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_50.svg",
		},
		{
			Code:        "STREAK_100",
			Name:        "100-Day Legend",
			Description: "Maintain a 100-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_100.svg",
		},
		{
			Code:        "STREAK_365",
			Name:        "Discipline Titan",
			Description: "Maintain a full 365-day discipline streak",
			Category:    "STREAK",
			IconURL:     "/assets/badges/streak_365.svg",
		},
		{
			Code:        "LEVEL_10",
			Name:        "Rising Rookie",
			Description: "Reach lifetime Level 10",
			Category:    "LEVEL",
			IconURL:     "/assets/badges/level_10.svg",
		},
		{
			Code:        "LEVEL_25",
			Name:        "Dedicated Athlete",
			Description: "Reach lifetime Level 25",
			Category:    "LEVEL",
			IconURL:     "/assets/badges/level_25.svg",
		},
		{
			Code:        "LEVEL_50",
			Name:        "Fitness Master",
			Description: "Reach lifetime Level 50",
			Category:    "LEVEL",
			IconURL:     "/assets/badges/level_50.svg",
		},
		{
			Code:        "LEVEL_100",
			Name:        "Peak Physique",
			Description: "Reach maximum lifetime Level 100",
			Category:    "LEVEL",
			IconURL:     "/assets/badges/level_100.svg",
		},
		{
			Code:        "PR_BREAKER",
			Name:        "Limit Breaker",
			Description: "Set a new Personal Record (PR) during a workout",
			Category:    "PR",
			IconURL:     "/assets/badges/pr_breaker.svg",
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
