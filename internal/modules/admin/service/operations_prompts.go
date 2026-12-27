package service

import (
	"context"
	"strings"
	"time"

	admindto "mfncanvas/internal/modules/admin/dto"
	adminrepository "mfncanvas/internal/modules/admin/repository"
	"mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"

	gorm "gorm.io/gorm"
)

func ListPrompts(ctx context.Context, store *gorm.DB, q kernel.Query) (admindto.PromptList, error) {
	repo := adminrepository.NewStore(store).WithContext(ctx)
	items, total, err := repo.ListPrompts(q)
	if err != nil {
		return admindto.PromptList{}, err
	}
	tags, err := repo.ListPromptTags(q)
	if err != nil {
		return admindto.PromptList{}, err
	}
	categories, _ := repo.ListPromptCategories()
	return admindto.PromptList{Items: items, Tags: tags, Categories: categories, Total: int(total)}, nil
}

func ListPromptCategories(store *gorm.DB) []admindto.PromptCategory {
	categories, _ := adminrepository.NewStore(store).ListPromptCategories()
	return categories
}

// CreatePromptCategory 在单一事务内校验分类重名、父分类存在性与最大层级后写入并落审计，避免并发竞态。
func CreatePromptCategory(store *gorm.DB, actorID string, item admindto.PromptCategory) (admindto.PromptCategory, error) {
	item.Name = strings.TrimSpace(item.Name)
	item.Category = strings.TrimSpace(item.Category)
	item.ParentID = strings.TrimSpace(item.ParentID)
	if item.Name == "" {
		return item, kernel.BadRequest("请输入分类名称")
	}
	if item.Category == "" {
		item.Category = item.Name
	}
	if item.Category == "全部" || strings.EqualFold(item.Category, "all") {
		return item, kernel.BadRequest("该分类名称不可用")
	}
	item.UpdatedAt = time.Now().Format(time.RFC3339)
	var saved admindto.PromptCategory
	err := store.Transaction(func(tx *gorm.DB) error {
		repo := adminrepository.NewStore(tx)
		if _, exists, checkErr := repo.PromptCategoryByCode(item.Category); checkErr != nil {
			return checkErr
		} else if exists {
			return kernel.Conflict("分类已存在")
		}
		level := 1
		if item.ParentID != "" {
			parent, ok, parentErr := repo.PromptCategoryByCode(item.ParentID)
			if parentErr != nil {
				return parentErr
			}
			if !ok {
				return kernel.NotFound("父分类不存在")
			}
			if parent.Level >= adminrepository.MaxPromptCategoryLevel {
				return kernel.BadRequest("分类最多支持 3 级")
			}
			level = parent.Level + 1
		}
		item.Level = level
		var saveErr error
		if saved, saveErr = repo.CreatePromptCategory(item); saveErr != nil {
			return saveErr
		}
		return audit.AppendAdminAudit(tx, actorID, "prompt_category.create", "prompt_category", saved.Category, "创建提示词分类："+saved.Name, nil)
	})
	return saved, err
}

// DeletePromptCategory 在单一事务内校验分类存在性后级联删除并落审计。
func DeletePromptCategory(store *gorm.DB, actorID, category string) error {
	category = strings.TrimSpace(category)
	if category == "" {
		return kernel.BadRequest("分类编码不能为空")
	}
	return store.Transaction(func(tx *gorm.DB) error {
		repo := adminrepository.NewStore(tx)
		if _, ok, checkErr := repo.PromptCategoryByCode(category); checkErr != nil {
			return checkErr
		} else if !ok {
			return kernel.NotFound("分类不存在")
		}
		if err := repo.DeletePromptCategoryTree(category); err != nil {
			return err
		}
		return audit.AppendAdminAudit(tx, actorID, "prompt_category.delete", "prompt_category", category, "删除提示词分类及其子分类与提示词", nil)
	})
}

// SavePrompt 在单一事务内校验目标分类存在性后保存提示词并落审计。
func SavePrompt(store *gorm.DB, actorID string, item admindto.Prompt) (admindto.Prompt, error) {
	now := time.Now().Format(time.RFC3339)
	item.Category = strings.TrimSpace(item.Category)
	if item.Category == "" {
		return item, kernel.BadRequest("请选择分类")
	}
	action := "prompt.update"
	if item.ID == "" {
		item.ID = kernel.PrefixedID("prompt")
		item.CreatedAt = now
		action = "prompt.create"
	}
	item.UpdatedAt = now
	item.GithubURL = ""
	var saved admindto.Prompt
	err := store.Transaction(func(tx *gorm.DB) error {
		repo := adminrepository.NewStore(tx)
		if _, ok, checkErr := repo.PromptCategoryByCode(item.Category); checkErr != nil {
			return checkErr
		} else if !ok {
			return kernel.BadRequest("分类不存在，请先创建分类")
		}
		var saveErr error
		if saved, saveErr = repo.SavePrompt(item); saveErr != nil {
			return saveErr
		}
		return audit.AppendAdminAudit(tx, actorID, action, "prompt", saved.ID, "保存提示词："+saved.Title, nil)
	})
	return saved, err
}

// DeletePrompt 在单一事务内删除提示词；目标 ID 不存在时返回 404 且不写入虚假审计记录。
func DeletePrompt(store *gorm.DB, actorID, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return kernel.BadRequest("缺少提示词 ID")
	}
	return store.Transaction(func(tx *gorm.DB) error {
		deleted, err := adminrepository.NewStore(tx).DeletePrompt(id)
		if err != nil {
			return err
		}
		if !deleted {
			return kernel.NotFound("提示词不存在")
		}
		return audit.AppendAdminAudit(tx, actorID, "prompt.delete", "prompt", id, "删除提示词", nil)
	})
}

// DeletePrompts 在单一事务内批量删除提示词；实际删除数为 0 时不写入虚假审计。
func DeletePrompts(store *gorm.DB, actorID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return store.Transaction(func(tx *gorm.DB) error {
		affected, err := adminrepository.NewStore(tx).DeletePrompts(ids)
		if err != nil {
			return err
		}
		if affected == 0 {
			return nil
		}
		return audit.AppendAdminAudit(tx, actorID, "prompt.batch_delete", "prompt", "", "批量删除提示词", map[string]any{"ids": ids, "deleted": affected})
	})
}
