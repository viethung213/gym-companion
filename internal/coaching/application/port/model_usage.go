package port

import (
	"context"
	"time"
)

type ModelTokens struct {
	Input  int64
	Output int64
}

type ModelUsage struct {
	StartedAt time.Time
	Model     string
	Feature   string
	Tokens    *ModelTokens
}

type ModelUsageRow struct {
	Day            string
	Model          string
	Feature        string
	Calls          int64
	CallsWithUsage int64
	InputTokens    int64
	OutputTokens   int64
}

type ModelUsageRecorder interface {
	RecordModelUsage(context.Context, ModelUsage) error
}

type ModelUsageReader interface {
	ListModelUsage(context.Context, time.Time, int) ([]ModelUsageRow, error)
}
