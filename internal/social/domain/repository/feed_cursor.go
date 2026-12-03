package repository

import (
	"strings"
	"time"
)

// FeedCursor uses both fields of the database sort to retain ties across pages.
func FeedCursor(at time.Time, id string) string {
	return at.UTC().Format(time.RFC3339Nano) + "~" + id
}

func ParseFeedCursor(cursor string) (time.Time, string, error) {
	at, id, _ := strings.Cut(cursor, "~")
	timestamp, err := time.Parse(time.RFC3339Nano, at)
	return timestamp, id, err
}
