package dto

// Prompt 提示词记录。
type Prompt struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	CoverURL  string   `json:"coverUrl"`
	Prompt    string   `json:"prompt"`
	Tags      []string `json:"tags"`
	Category  string   `json:"category"`
	GithubURL string   `json:"githubUrl"`
	Preview   string   `json:"preview"`
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

// PromptList 提示词分页结果。
type PromptList struct {
	Items      []Prompt         `json:"items"`
	Tags       []string         `json:"tags"`
	Categories []PromptCategory `json:"categories"`
	Total      int              `json:"total"`
}

// PromptCategory 提示词分类，支持最多三级树形结构。
type PromptCategory struct {
	Category  string `json:"category"`
	Name      string `json:"name"`
	ParentID  string `json:"parentId"`
	Level     int    `json:"level"`
	SortOrder int    `json:"sortOrder"`
	UpdatedAt string `json:"updatedAt"`
}
