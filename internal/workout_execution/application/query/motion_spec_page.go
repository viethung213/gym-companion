package query

const (
	defaultMotionSpecPageSize = 20
	maxMotionSpecPageSize     = 100
)

// motionSpecWindow turns a one-based page and a requested page size into a limit and offset.
func motionSpecWindow(page, pageSize int) (limit, offset int) {
	limit = pageSize
	if limit <= 0 {
		limit = defaultMotionSpecPageSize
	}
	limit = min(limit, maxMotionSpecPageSize)
	return limit, (max(page, 1) - 1) * limit
}

// nextMotionSpecPage returns the page after the one read, or 0 when no rows remain.
func nextMotionSpecPage(page, limit, total int) int {
	page = max(page, 1)
	if page*limit >= total {
		return 0
	}
	return page + 1
}
