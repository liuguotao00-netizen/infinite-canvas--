package service

import (
	admindto "mfncanvas/internal/modules/admin/dto"

	gorm "gorm.io/gorm"

	"errors"
	adminrepo "mfncanvas/internal/modules/admin/repository"

	adminrepository "mfncanvas/internal/modules/admin/repository"

	kernel "mfncanvas/internal/platform/kernel"
	"strings"
	"time"
)

func ListPrompts(store *gorm.DB, q kernel.Query) (admindto.PromptList, error) {
	items, total, err := adminrepository.NewStore(store).ListPrompts(q)
	if err != nil {
		return admindto.PromptList{}, err
	}
	tags, err := adminrepository.NewStore(store).ListPromptTags(q)
	if err != nil {
		return admindto.PromptList{}, err
	}
	categories := ListPromptCategories(store)
	return admindto.PromptList{Items: items, Tags: tags, Categories: categories, Total: int(total)}, nil
}

func ListPromptCategories(store *gorm.DB) []admindto.PromptCategory {
	categories, _ := adminrepository.NewStore(store).ListPromptCategories()
	return categories
}

func CreatePromptCategory(store *gorm.DB, item admindto.PromptCategory) (admindto.PromptCategory, error) {
	item.Name = strings.TrimSpace(item.Name)
	item.Category = strings.TrimSpace(item.Category)
	item.ParentID = strings.TrimSpace(item.ParentID)
	if item.Name == "" {
		return item, errors.New("请输入分类名称")
	}
	if item.Category == "" {
		item.Category = item.Name
	}
	if item.Category == "全部" || strings.EqualFold(item.Category, "all") {
		return item, errors.New("该分类名称不可用")
	}
	if _, exists := adminrepository.NewStore(store).PromptCategoryByCode(item.Category); exists {
		return item, errors.New("分类已存在")
	}

	level := 1
	if item.ParentID != "" {
		parent, ok := adminrepository.NewStore(store).PromptCategoryByCode(item.ParentID)
		if !ok {
			return item, errors.New("父分类不存在")
		}
		if parent.Level >= adminrepo.MaxPromptCategoryLevel {
			return item, errors.New("分类最多支持 3 级")
		}
		level = parent.Level + 1
	}
	item.Level = level
	item.UpdatedAt = time.Now().Format(time.RFC3339)
	return adminrepository.NewStore(store).SavePromptCategory(item)
}

func DeletePromptCategory(store *gorm.DB, category string) error {
	category = strings.TrimSpace(category)
	if category == "" {
		return errors.New("分类编码不能为空")
	}
	if _, ok := adminrepository.NewStore(store).PromptCategoryByCode(category); !ok {
		return errors.New("分类不存在")
	}
	return adminrepository.NewStore(store).DeletePromptCategoryTree(category)
}

func SavePrompt(store *gorm.DB, item admindto.Prompt) (admindto.Prompt, error) {
	now := time.Now().Format(time.RFC3339)
	item.Category = strings.TrimSpace(item.Category)
	if item.Category == "" {
		return item, errors.New("请选择分类")
	}
	if _, ok := adminrepository.NewStore(store).PromptCategoryByCode(item.Category); !ok {
		return item, errors.New("分类不存在，请先创建分类")
	}
	if item.ID == "" {
		item.ID = kernel.PrefixedID("prompt")
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	item.GithubURL = ""
	return adminrepository.NewStore(store).SavePrompt(item)
}

func DeletePrompt(store *gorm.DB, id string) error {
	return adminrepository.NewStore(store).DeletePrompt(id)
}

func DeletePrompts(store *gorm.DB, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return adminrepository.NewStore(store).DeletePrompts(ids)
}
