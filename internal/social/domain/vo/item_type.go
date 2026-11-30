package vo

type ItemType string

const (
	ItemTypePost            ItemType = "POST"
	ItemTypeWorkoutActivity ItemType = "WORKOUT_ACTIVITY"
	ItemTypeSponsored       ItemType = "SPONSORED"
)

func NewItemType(s string) ItemType {
	switch s {
	case string(ItemTypeWorkoutActivity):
		return ItemTypeWorkoutActivity
	case string(ItemTypeSponsored):
		return ItemTypeSponsored
	}
	return ItemTypePost
}

func (i ItemType) String() string {
	return string(i)
}
