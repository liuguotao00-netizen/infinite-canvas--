package service

import (
	"errors"

	usersdto "mfncanvas/internal/modules/users/dto"
	"path"
	"strings"
	"unicode/utf8"
)

const (
	MaxAgentSkillContentLength = 20000
	MaxAgentSkillPathLength    = 191
)

func NormalizeAgentSkillFiles(skillID string, files []usersdto.AgentSkillFile, current string) ([]usersdto.AgentSkillFile, error) {
	result := make([]usersdto.AgentSkillFile, 0, len(files))
	seen := make(map[string]struct{}, len(files))
	for _, input := range files {
		filePath, err := NormalizeAgentSkillPath(input.Path)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(filePath, "SKILL.md") {
			return nil, errors.New("根 SKILL.md 请使用 Skill 内容编辑")
		}
		pathKey := strings.ToLower(filePath)
		if _, exists := seen[pathKey]; exists {
			return nil, errors.New("Skill 文件路径重复：" + filePath)
		}
		seen[pathKey] = struct{}{}
		kind := strings.TrimSpace(input.Kind)
		if kind != usersdto.AgentSkillFileKindFolder && kind != usersdto.AgentSkillFileKindFile {
			return nil, errors.New("Skill 文件类型无效")
		}
		content := input.Content
		if kind == usersdto.AgentSkillFileKindFolder {
			content = ""
		} else {
			ext := strings.ToLower(path.Ext(filePath))
			if ext != ".md" && ext != ".markdown" && ext != ".txt" && ext != ".py" {
				return nil, errors.New("Skill 只支持 Markdown、文本或 Python 文件")
			}
			if utf8.RuneCountInString(content) > MaxAgentSkillContentLength {
				return nil, errors.New("Skill 文件不能超过 20000 字：" + filePath)
			}
		}
		result = append(result, usersdto.AgentSkillFile{SkillID: skillID, Path: filePath, Kind: kind, Content: content, Sort: input.Sort, CreatedAt: current, UpdatedAt: current})
	}
	return result, nil
}

func NormalizeAgentSkillPath(value string) (string, error) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	clean := path.Clean(value)
	if value == "" || clean == "." || strings.ContainsAny(clean, ":\x00") || strings.HasPrefix(clean, "/") || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("Skill 文件路径无效")
	}
	if utf8.RuneCountInString(clean) > MaxAgentSkillPathLength {
		return "", errors.New("Skill 文件路径不能超过 191 字符")
	}
	return clean, nil
}
