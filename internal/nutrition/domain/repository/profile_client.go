package repository

import "context"

// UserBiologicalMetrics chứa dữ liệu sinh trắc học cần thiết để tính TDEE.
type UserBiologicalMetrics struct {
	WeightKg     float64
	HeightCm     float64
	Age          int
	Gender       string   // "MALE", "FEMALE"
	Goals        []string // training goals, primary first (e.g. "FAT_LOSS")
	WorkoutSlots int      // weekly training slots the athlete chose
	// MissingFields lists what the profile still lacks to be complete; a menu
	// is built only for a complete profile.
	MissingFields   []string
	PreferredLocale string // "en" or "vi"
}

// ProfileClient là port để lấy dữ liệu sinh trắc học của người dùng từ Profile module.
// Interface được định nghĩa tại nơi sử dụng (Nutrition domain) theo nguyên tắc Hexagonal Architecture.
type ProfileClient interface {
	// GetBiologicalMetrics lấy chỉ số sinh trắc học của user phục vụ tính toán TDEE.
	// Trả về nil, nil nếu user chưa có profile.
	GetBiologicalMetrics(ctx context.Context, userID string) (*UserBiologicalMetrics, error)
}
