package tools

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

func TestSearchFrozenSkillPoolChineseBigramsAndRanking(t *testing.T) {
	pool := []agentdto.SkillCatalogEntry{
		{
			ID:          "s-desc",
			Name:        "通用视觉工作流",
			Description: "包含赛博朋克角色分镜的配色参考",
			Source:      "system",
		},
		{
			ID:          "s-name",
			Name:        "电影分镜导演",
			Description: "拆解镜头语言",
			Source:      "system",
		},
		{
			ID:          "s-card",
			Name:        "全流程制片",
			Description: "制片方法论",
			Source:      "system",
			FilePaths:   []string{"SKILL.md", "cards/分镜设计.md", "scripts/tests/ignore.md"},
		},
	}

	res := searchFrozenSkillPool(pool, "分镜设计", 8)
	if res["ok"] != true || res["total"] != 3 {
		t.Fatalf("应命中 3 条技能: %+v", res)
	}
	skills, _ := res["skills"].([]map[string]any)
	if len(skills) != 3 {
		t.Fatalf("skills 列表长度异常: %+v", skills)
	}
	// 卡片 slug 4分权重最高，其次名称 3分，再其次描述 2分。
	if skills[0]["skillId"] != "s-card" || skills[0]["recommendedPath"] != "cards/分镜设计.md" {
		t.Fatalf("卡片命中应排首位并推荐卡片路径: %+v", skills[0])
	}
	if skills[1]["skillId"] != "s-name" || skills[1]["recommendedPath"] != "SKILL.md" {
		t.Fatalf("名称命中应排第二: %+v", skills[1])
	}
	// scripts/tests/ 下的测试文件应被过滤，SKILL.md 保留在首位。
	files, _ := skills[0]["files"].([]string)
	if len(files) != 2 || files[0] != "SKILL.md" || files[1] != "cards/分镜设计.md" {
		t.Fatalf("附属文件过滤或排序错误: %+v", files)
	}
}

func TestSearchFrozenSkillPoolSingleHanEmptyQueryAndBudget(t *testing.T) {
	manyFiles := make([]string, 0, 50)
	for i := 0; i < 50; i++ {
		manyFiles = append(manyFiles, fmt.Sprintf("cards/card-%02d.md", i))
	}
	longDesc := strings.Repeat("这是很长的中文技能描述内容", 20) + "关键词光影布光说明" + strings.Repeat("尾部补充文字", 20)
	pool := []agentdto.SkillCatalogEntry{
		{ID: "s-1", Name: "灯光布光", Description: longDesc, Source: "user", FilePaths: manyFiles},
	}

	// 单汉字可检索。
	single := searchFrozenSkillPool(pool, "光", 8)
	if single["total"] != 1 {
		t.Fatalf("单汉字检索应命中: %+v", single)
	}
	items := single["skills"].([]map[string]any)
	snippet, _ := items[0]["snippet"].(string)
	if !utf8.ValidString(snippet) || !strings.Contains(snippet, "光") {
		t.Fatalf("片段截取必须 UTF-8 合法且覆盖命中词: %q", snippet)
	}
	files := items[0]["files"].([]string)
	// SKILL.md + 最多 40 张卡片预算 = 41。
	if len(files) != skillSearchCardBudget+1 {
		t.Fatalf("卡片预算裁剪应为 %d，实际 %d", skillSearchCardBudget+1, len(files))
	}

	// 空关键词返回全量（受 limit 约束）。
	empty := searchFrozenSkillPool(pool, "   ", 8)
	if empty["total"] != 1 {
		t.Fatalf("空关键词应列出冻结池技能: %+v", empty)
	}
}
