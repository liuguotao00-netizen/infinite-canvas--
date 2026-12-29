package service

import (
	"strings"
	"testing"

	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/testutil/testdb"
)

func TestAvailableAgentSkillCatalogAndReadFile(t *testing.T) {
	store := testdb.OpenTestDB(t)

	sysEnabled, err := SaveSystemAgentSkill(store, usersdto.AgentSkill{
		Name:        "电影分镜系统技能",
		Description: "用于镜头拆解与构图",
		Content:     "# 电影分镜主手册",
		Enabled:     true,
		Files: []usersdto.AgentSkillFile{
			{Path: "cards/lighting.md", Kind: usersdto.AgentSkillFileKindFile, Content: "三点布光参考"},
		},
	})
	if err != nil {
		t.Fatalf("SaveSystemAgentSkill(enabled) failed: %v", err)
	}
	sysDisabled, err := SaveSystemAgentSkill(store, usersdto.AgentSkill{
		Name:    "停用系统技能",
		Content: "# 停用内容",
		Enabled: false,
	})
	if err != nil {
		t.Fatalf("SaveSystemAgentSkill(disabled) failed: %v", err)
	}

	userA, err := saveAgentSkill(store, usersdto.AgentSkill{
		Name:        "用户A私人风格",
		Description: "胶片颗粒质感",
		Content:     "# 用户A主文档",
		Enabled:     true,
	}, usersdto.AgentSkillSourceUser, "user-a")
	if err != nil {
		t.Fatalf("saveAgentSkill(user-a) failed: %v", err)
	}
	userB, err := saveAgentSkill(store, usersdto.AgentSkill{
		Name:    "用户B私人风格",
		Content: "# 用户B主文档",
		Enabled: true,
	}, usersdto.AgentSkillSourceUser, "user-b")
	if err != nil {
		t.Fatalf("saveAgentSkill(user-b) failed: %v", err)
	}

	catalog, filePaths, err := ListAvailableAgentSkillCatalog(store, "user-a")
	if err != nil {
		t.Fatalf("ListAvailableAgentSkillCatalog failed: %v", err)
	}
	ids := map[string]bool{}
	for _, item := range catalog {
		ids[item.ID] = true
	}
	if !ids[sysEnabled.ID] || !ids[userA.ID] {
		t.Fatalf("可用目录应包含已启用系统技能与本人技能: %+v", ids)
	}
	if ids[sysDisabled.ID] || ids[userB.ID] {
		t.Fatalf("可用目录不应包含停用技能或他人私有技能: %+v", ids)
	}
	if paths := filePaths[sysEnabled.ID]; len(paths) != 1 || paths[0] != "cards/lighting.md" {
		t.Fatalf("批量附属文件路径索引异常: %+v", paths)
	}

	// 系统技能默认空路径与 SKILL.md 均返回主正文。
	mainDoc, err := ReadAvailableAgentSkillFile(store, "user-a", sysEnabled.ID, "")
	if err != nil || mainDoc.Path != "SKILL.md" || mainDoc.Content != "# 电影分镜主手册" {
		t.Fatalf("读取系统技能默认主文档失败: %+v err=%v", mainDoc, err)
	}
	cardDoc, err := ReadAvailableAgentSkillFile(store, "user-a", sysEnabled.ID, "cards/lighting.md")
	if err != nil || cardDoc.Content != "三点布光参考" {
		t.Fatalf("读取系统技能附属文件失败: %+v err=%v", cardDoc, err)
	}

	// 用户自定义技能支持读取主文档；不存在的附属文件明确报「Skill 文件不存在」。
	userMain, err := ReadAvailableAgentSkillFile(store, "user-a", userA.ID, "SKILL.md")
	if err != nil || userMain.Content != "# 用户A主文档" {
		t.Fatalf("读取用户技能 SKILL.md 失败: %+v err=%v", userMain, err)
	}
	if _, err := ReadAvailableAgentSkillFile(store, "user-a", userA.ID, "cards/missing.md"); err == nil || !strings.Contains(err.Error(), "Skill 文件不存在") {
		t.Fatalf("用户技能缺少附属文件应返回 Skill 文件不存在，实际: %v", err)
	}

	// 越权与未启用拦截。
	if _, err := ReadAvailableAgentSkillFile(store, "user-a", userB.ID, "SKILL.md"); err == nil {
		t.Fatal("不应允许跨用户读取他人私有技能")
	}
	if _, err := ReadAvailableAgentSkillFile(store, "user-a", sysDisabled.ID, "SKILL.md"); err == nil {
		t.Fatal("不应允许读取已停用的系统技能")
	}
}
