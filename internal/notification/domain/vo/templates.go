package vo

import "strings"

type localizedTemplate struct {
	titleEN string
	bodyEN  string
	titleVI string
	bodyVI  string
}

//nolint:gochecknoglobals // Read-only notification i18n template catalog.
var notificationTemplates = map[string]localizedTemplate{
	"notif.badge_unlocked": {
		titleEN: "New Badge Unlocked!",
		bodyEN:  "Congratulations! You earned the {badgeName} badge.",
		titleVI: "Mở khóa huy hiệu mới!",
		bodyVI:  "Chúc mừng! Bạn vừa đạt được huy hiệu {badgeName}.",
	},
	"notif.level_up": {
		titleEN: "Level Up!",
		bodyEN:  "Awesome work! You reached Level {level}.",
		titleVI: "Thăng cấp!",
		bodyVI:  "Tuyệt vời! Bạn đã đạt Cấp độ {level}.",
	},
	"notif.streak_milestone": {
		titleEN: "Streak Milestone Reached!",
		bodyEN:  "You have maintained a {days}-day training streak!",
		titleVI: "Cột mốc chuỗi ngày tập!",
		bodyVI:  "Bạn đã duy trì chuỗi tập luyện liên tục {days} ngày!",
	},
	"notif.workout_reminder": {
		titleEN: "Time to Work Out!",
		bodyEN:  "Your scheduled workout starts soon. Let's crush it!",
		titleVI: "Đến giờ tập luyện rồi!",
		bodyVI:  "Buổi tập theo lịch của bạn sắp bắt đầu. Cùng cố gắng nhé!",
	},
	"notif.meal_reminder": {
		titleEN: "Meal Reminder",
		bodyEN:  "Don't forget to log your {mealType} to stay on track.",
		titleVI: "Nhắc nhở bữa ăn",
		bodyVI:  "Đừng quên ghi lại bữa {mealType} để bám sát mục tiêu nhé.",
	},
	"notif.post_reaction": {
		titleEN: "New Reaction",
		bodyEN:  "{actorName} reacted to your post.",
		titleVI: "Lượt tương tác mới",
		bodyVI:  "{actorName} đã bày tỏ cảm xúc với bài viết của bạn.",
	},
	"notif.post_comment": {
		titleEN: "New Comment",
		bodyEN:  "{actorName} commented on your post.",
		titleVI: "Bình luận mới",
		bodyVI:  "{actorName} đã bình luận về bài viết của bạn.",
	},
	"notif.new_follower": {
		titleEN: "New Follower",
		bodyEN:  "{actorName} started following you.",
		titleVI: "Người theo dõi mới",
		bodyVI:  "{actorName} đã bắt đầu theo dõi bạn.",
	},
	"notif.solo_match_started": {
		titleEN: "1v1 Match Started!",
		bodyEN:  "Your solo match for {exerciseName} is live now.",
		titleVI: "Trận đấu 1v1 bắt đầu!",
		bodyVI:  "Trận đấu bài tập {exerciseName} của bạn đã bắt đầu.",
	},
	"notif.solo_match_completed": {
		titleEN: "1v1 Match Finished",
		bodyEN:  "Check out the final result of your {exerciseName} match!",
		titleVI: "Trận đấu 1v1 đã kết thúc",
		bodyVI:  "Xem ngay kết quả trận đấu bài tập {exerciseName} của bạn!",
	},
}

// RenderTemplate renders a notification's title and body in the requested
// locale ("en" or "vi") by interpolating {key} placeholders from data.
func RenderTemplate(templateKey, locale string, data map[string]string) (title, body string, ok bool) {
	tpl, exists := notificationTemplates[templateKey]
	if !exists {
		return "", "", false
	}

	title, body = tpl.titleEN, tpl.bodyEN
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(locale)), "vi") {
		title, body = tpl.titleVI, tpl.bodyVI
	}

	for k, v := range data {
		placeholder := "{" + k + "}"
		title = strings.ReplaceAll(title, placeholder, v)
		body = strings.ReplaceAll(body, placeholder, v)
	}
	return title, body, true
}
