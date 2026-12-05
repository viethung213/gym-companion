package aiusage

import (
	"context"
	"time"
)

type Tokens struct {
	Input  int64
	Output int64
}

type Call struct {
	StartedAt time.Time
	Model     string
	Feature   string
	Tokens    *Tokens
}

type Row struct {
	Day            string
	Model          string
	Feature        string
	Calls          int64
	CallsWithUsage int64
	InputTokens    int64
	OutputTokens   int64
}

type Recorder interface {
	RecordModelUsage(context.Context, Call) error
}

type Reader interface {
	ListModelUsage(context.Context, time.Time, int) ([]Row, error)
}

type featureKey struct{}

func WithFeature(ctx context.Context, feature string) context.Context {
	return context.WithValue(ctx, featureKey{}, feature)
}

func Feature(ctx context.Context, fallback string) string {
	if feature, ok := ctx.Value(featureKey{}).(string); ok && feature != "" {
		return feature
	}
	return fallback
}
