package query_test

import (
	"context"
	"testing"

	"github.com/viethung213/gym-companion/internal/workout_execution/application/query"
	"github.com/viethung213/gym-companion/internal/workout_execution/domain/aggregate"
)

// pagingMotionRepo records the window each read asks for and reports a fixed total.
type pagingMotionRepo struct {
	mockMotionRepo
	total         int
	limit, offset int
	keyword       string
}

func (r *pagingMotionRepo) List(_ context.Context, limit, offset int) ([]*aggregate.MotionSpecification, int, error) {
	r.limit, r.offset = limit, offset
	return nil, r.total, nil
}

func (r *pagingMotionRepo) Search(_ context.Context, keyword string, limit, offset int) ([]*aggregate.MotionSpecification, int, error) {
	r.keyword, r.limit, r.offset = keyword, limit, offset
	return nil, r.total, nil
}

func TestListMotionSpecificationsPaging(t *testing.T) {
	tests := []struct {
		name                  string
		page, pageSize, total int
		wantLimit, wantOffset int
		wantNextPage          int
	}{
		{name: "defaults to the first page of 20", total: 45, wantLimit: 20, wantOffset: 0, wantNextPage: 2},
		{name: "reads the requested page", page: 2, pageSize: 10, total: 45, wantLimit: 10, wantOffset: 10, wantNextPage: 3},
		{name: "last page has no next page", page: 5, pageSize: 10, total: 45, wantLimit: 10, wantOffset: 40, wantNextPage: 0},
		{name: "exact multiple has no next page", page: 2, pageSize: 10, total: 20, wantLimit: 10, wantOffset: 10, wantNextPage: 0},
		{name: "caps the page size at 100", page: 2, pageSize: 500, total: 450, wantLimit: 100, wantOffset: 100, wantNextPage: 3},
		{name: "empty result has no next page", total: 0, wantLimit: 20, wantOffset: 0, wantNextPage: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &pagingMotionRepo{total: tt.total}
			res, err := query.NewListMotionSpecificationsQueryHandler(repo).Handle(context.Background(),
				query.ListMotionSpecificationsQuery{Page: tt.page, PageSize: tt.pageSize})
			if err != nil {
				t.Fatalf("Handle: %v", err)
			}
			if repo.limit != tt.wantLimit || repo.offset != tt.wantOffset {
				t.Errorf("window = limit %d offset %d, want limit %d offset %d", repo.limit, repo.offset, tt.wantLimit, tt.wantOffset)
			}
			if res.TotalCount != tt.total || res.NextPage != tt.wantNextPage {
				t.Errorf("result = total %d next %d, want total %d next %d", res.TotalCount, res.NextPage, tt.total, tt.wantNextPage)
			}
		})
	}
}

func TestSearchMotionSpecificationsPaging(t *testing.T) {
	repo := &pagingMotionRepo{total: 25}
	res, err := query.NewSearchMotionSpecificationsQueryHandler(repo).Handle(context.Background(),
		query.SearchMotionSpecificationsQuery{Keyword: "squat", Page: 2, PageSize: 10})
	if err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if repo.keyword != "squat" || repo.limit != 10 || repo.offset != 10 {
		t.Errorf("search = %q limit %d offset %d, want %q limit 10 offset 10", repo.keyword, repo.limit, repo.offset, "squat")
	}
	if res.NextPage != 3 {
		t.Errorf("NextPage = %d, want 3", res.NextPage)
	}
}
