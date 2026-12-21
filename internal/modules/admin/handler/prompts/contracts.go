package prompts

// HTTP 边界保留原始字段与序列化约定，不携带持久化标签。
type PromptList struct {
	Items      []Prompt         `json:"items"`
	Tags       []string         `json:"tags"`
	Categories []PromptCategory `json:"categories"`
	Total      int              `json:"total"`
}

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

type PromptCategory struct {
	Category  string `json:"category"`
	Name      string `json:"name"`
	ParentID  string `json:"parentId"`
	Level     int    `json:"level"`
	SortOrder int    `json:"sortOrder"`
	UpdatedAt string `json:"updatedAt"`
}
