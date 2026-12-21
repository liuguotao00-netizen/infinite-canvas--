package initschema

// Prompt 提示词记录。
type Prompt struct {
	ID        string   `json:"id" gorm:"primaryKey"`
	Title     string   `json:"title" gorm:"size:191"`
	CoverURL  string   `json:"coverUrl"`
	Prompt    string   `json:"prompt"`
	Tags      []string `json:"tags" gorm:"serializer:json"`
	Category  string   `json:"category" gorm:"index"`
	GithubURL string   `json:"githubUrl" gorm:"-"`
	Preview   string   `json:"preview"`
	CreatedAt string   `json:"createdAt" gorm:"size:64"`
	UpdatedAt string   `json:"updatedAt" gorm:"size:64"`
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
	Category  string `json:"category" gorm:"primaryKey;size:191"`
	Name      string `json:"name" gorm:"size:191"`
	ParentID  string `json:"parentId" gorm:"index;size:191"`
	Level     int    `json:"level" gorm:"index"`
	SortOrder int    `json:"sortOrder"`
	UpdatedAt string `json:"updatedAt" gorm:"size:64"`
}
