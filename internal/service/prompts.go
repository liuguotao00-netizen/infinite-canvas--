package service

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func ListPrompts(q model.Query) (model.PromptList, error) {
	items, total, err := repository.ListPrompts(q)
	if err != nil {
		return model.PromptList{}, err
	}
	tags, err := repository.ListPromptTags(q)
	if err != nil {
		return model.PromptList{}, err
	}
	categories := ListPromptCategories()
	return model.PromptList{Items: items, Tags: tags, Categories: categories, Total: int(total)}, nil
}

func ListPromptCategories() []model.PromptCategory {
	categories, _ := repository.ListPromptCategories()
	return categories
}

func CreatePromptCategory(item model.PromptCategory) (model.PromptCategory, error) {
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
	if _, exists := repository.PromptCategoryByCode(item.Category); exists {
		return item, errors.New("分类已存在")
	}

	level := 1
	if item.ParentID != "" {
		parent, ok := repository.PromptCategoryByCode(item.ParentID)
		if !ok {
			return item, errors.New("父分类不存在")
		}
		if parent.Level >= repository.MaxPromptCategoryLevel {
			return item, errors.New("分类最多支持 3 级")
		}
		level = parent.Level + 1
	}
	item.Level = level
	item.UpdatedAt = time.Now().Format(time.RFC3339)
	return repository.SavePromptCategory(item)
}

func DeletePromptCategory(category string) error {
	category = strings.TrimSpace(category)
	if category == "" {
		return errors.New("分类编码不能为空")
	}
	if _, ok := repository.PromptCategoryByCode(category); !ok {
		return errors.New("分类不存在")
	}
	return repository.DeletePromptCategoryTree(category)
}

func SavePrompt(item model.Prompt) (model.Prompt, error) {
	now := time.Now().Format(time.RFC3339)
	item.Category = strings.TrimSpace(item.Category)
	if item.Category == "" {
		return item, errors.New("请选择分类")
	}
	if _, ok := repository.PromptCategoryByCode(item.Category); !ok {
		return item, errors.New("分类不存在，请先创建分类")
	}
	if item.ID == "" {
		item.ID = newID("prompt")
		item.CreatedAt = now
	}
	item.UpdatedAt = now
	item.GithubURL = ""
	return repository.SavePrompt(item)
}

func DeletePrompt(id string) error {
	return repository.DeletePrompt(id)
}

func DeletePrompts(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return repository.DeletePrompts(ids)
}
