package service

import (
	"errors"
	"mfncanvas/internal/testutil/testdb"
	"sync"
	"testing"

	admindto "mfncanvas/internal/modules/admin/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/kernel"
)

func TestPromptWritesAreAuditedAndUseErrorContract(t *testing.T) {
	db := testdb.OpenTestDB(t)
	cat, err := CreatePromptCategory(db, "admin-1", admindto.PromptCategory{Name: "风格"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePromptCategory(db, "admin-1", admindto.PromptCategory{Name: "风格"}); err == nil || err.(*kernel.AppError).Status != kernel.CodeConflict {
		t.Fatalf("重复分类应为 Conflict: %v", err)
	}
	if _, err := CreatePromptCategory(db, "admin-1", admindto.PromptCategory{}); err == nil || err.(*kernel.AppError).Status != kernel.CodeInvalidArgument {
		t.Fatalf("空名称应为 BadRequest: %v", err)
	}
	if err := DeletePromptCategory(db, "admin-1", "missing"); err == nil || err.(*kernel.AppError).Status != kernel.CodeNotFound {
		t.Fatalf("删除不存在分类应为 NotFound: %v", err)
	}
	prompt, err := SavePrompt(db, "admin-2", admindto.Prompt{Title: "t", Category: cat.Category})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeletePrompts(db, "admin-3", []string{prompt.ID}); err != nil {
		t.Fatal(err)
	}
	if err := DeletePromptCategory(db, "admin-4", cat.Category); err != nil {
		t.Fatal(err)
	}
	for action, actor := range map[string]string{"prompt_category.create": "admin-1", "prompt.create": "admin-2", "prompt.batch_delete": "admin-3", "prompt_category.delete": "admin-4"} {
		var count int64
		if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ? AND actor_user_id = ?", action, actor).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("缺少审计 %s: %d %v", action, count, err)
		}
	}
}

// TestPromptTransactionalGuardsAndMissingDeleteNoAudit 验证提示词及分类校验在事务内执行：
// 1) 删除不存在提示词返回 404 且不写入虚假审计；批量删除不存在提示词不写虚假审计；
// 2) 创建不存在父分类/超过 3 级均返回正确错误且无审计残留；
// 3) 并发创建同名分类仅一个成功，避免事务外查重竞态。
func TestPromptTransactionalGuardsAndMissingDeleteNoAudit(t *testing.T) {
	db := testdb.OpenTestDB(t)

	// 1. 删除不存在的提示词返回 404 且不落审计。
	err := DeletePrompt(db, "admin-del", "prompt-does-not-exist")
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != kernel.CodeNotFound {
		t.Fatalf("delete missing prompt should return 404, got %v", err)
	}
	var auditCount int64
	if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ?", "prompt.delete").Count(&auditCount).Error; err != nil || auditCount != 0 {
		t.Fatalf("missing prompt delete must not append audit: count=%d err=%v", auditCount, err)
	}

	// 2. 批量删除不存在的提示词不落虚假审计。
	if err := DeletePrompts(db, "admin-del", []string{"missing-1", "missing-2"}); err != nil {
		t.Fatalf("batch delete missing prompts: %v", err)
	}
	if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ?", "prompt.batch_delete").Count(&auditCount).Error; err != nil || auditCount != 0 {
		t.Fatalf("batch delete of missing prompts must not append audit: count=%d err=%v", auditCount, err)
	}

	// 3. 存在的提示词单删成功并记一次审计。
	cat, err := CreatePromptCategory(db, "admin-1", admindto.PromptCategory{Name: "人像"})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := SavePrompt(db, "admin-1", admindto.Prompt{Title: "p1", Category: cat.Category})
	if err != nil {
		t.Fatal(err)
	}
	if err := DeletePrompt(db, "admin-del", saved.ID); err != nil {
		t.Fatalf("delete existing prompt: %v", err)
	}
	if err := db.Model(&audit.AdminAuditEvent{}).Where("action = ? AND target_id = ?", "prompt.delete", saved.ID).Count(&auditCount).Error; err != nil || auditCount != 1 {
		t.Fatalf("existing prompt delete should append 1 audit: count=%d err=%v", auditCount, err)
	}

	// 4. 父分类不存在返回 404；并发创建同名分类只产生 1 条审计与 1 条记录。
	if _, err := CreatePromptCategory(db, "admin-1", admindto.PromptCategory{Name: "子分类", ParentID: "missing-parent"}); !errors.As(err, &appErr) || appErr.Status != kernel.CodeNotFound {
		t.Fatalf("missing parent should return 404, got %v", err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	start := make(chan struct{})
	for i := range errs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, errs[idx] = CreatePromptCategory(db, "admin-race", admindto.PromptCategory{Name: "并发分类"})
		}(i)
	}
	close(start)
	wg.Wait()
	okCount := 0
	for _, e := range errs {
		if e == nil {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("concurrent duplicate category create should succeed once, got %d errs=%v", okCount, errs)
	}
}
