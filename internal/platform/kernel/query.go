package kernel

const MaxPageSize = 500

// Query 列表筛选和分页参数。
type Query struct {
	UserID       string
	UserIDs      []string // 管理端用户名模糊匹配展开后的 ID 列表
	AccountID    string
	Keyword      string
	Date         string
	ToDate       string
	Tags         []string
	Category     string
	Type         string
	ExcludeTypes []string
	Scene        string
	Status       string
	Provider     string
	Method       string
	Result       string
	Page         int
	PageSize     int
}

func (q *Query) Normalize() {
	if q.Page < 1 {
		q.Page = 1
	}
	if q.PageSize < 1 {
		q.PageSize = 20
	}
	if q.PageSize > MaxPageSize {
		q.PageSize = MaxPageSize
	}
}

func (q *Query) Offset() int {
	return (q.Page - 1) * q.PageSize
}
