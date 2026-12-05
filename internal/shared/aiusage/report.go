package aiusage

import (
	"context"
	"errors"
	"time"
)

var ErrRange = errors.New("range_days must be 7 or 30")

type Report struct {
	reader Reader
	now    func() time.Time
}

func NewReport(reader Reader, now func() time.Time) *Report {
	return &Report{reader: reader, now: now}
}

func (r *Report) Handle(ctx context.Context, days int) ([]Row, error) {
	if days != 7 && days != 30 {
		return nil, ErrRange
	}
	return r.reader.ListModelUsage(ctx, r.now(), days)
}
