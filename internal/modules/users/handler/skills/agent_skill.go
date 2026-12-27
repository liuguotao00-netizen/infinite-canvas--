package skills

import (
	usersdto "mfncanvas/internal/modules/users/dto"
	"mfncanvas/internal/platform/httpx"
	"net/http"
)

// AgentSkills 公开列出启用的系统技能。
func (endpoints Endpoints) AgentSkills(w http.ResponseWriter, _ *http.Request) {
	items, err := endpoints.AgentSkillUseCases.ListEnabledSystemAgentSkills()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// AgentSkillFile 读取启用系统技能的单个文件。
func (endpoints Endpoints) AgentSkillFile(w http.ResponseWriter, r *http.Request, id string) {
	item, err := endpoints.AgentSkillUseCases.ReadEnabledSystemAgentSkillFile(id, r.URL.Query().Get("path"))
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, item)
}

// UserAgentSkills 列出当前用户可用/自建技能。
func (endpoints Endpoints) UserAgentSkills(w http.ResponseWriter, r *http.Request) {
	items, err := endpoints.AgentSkillUseCases.ListCurrentUserAgentSkills(r.Context())
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// SaveUserAgentSkill 保存当前用户的技能（强制归属当前用户，不接受客户端伪造 owner）。
func (endpoints Endpoints) SaveUserAgentSkill(w http.ResponseWriter, r *http.Request) {
	var item usersdto.AgentSkill
	if err := httpx.DecodeJSON(w, r, &item); err != nil {
		return
	}
	saved, err := endpoints.AgentSkillUseCases.SaveCurrentUserAgentSkill(r.Context(), item)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, saved)
}

// DeleteUserAgentSkill 删除当前用户技能。
func (endpoints Endpoints) DeleteUserAgentSkill(w http.ResponseWriter, r *http.Request, id string) {
	if err := endpoints.AgentSkillUseCases.DeleteCurrentUserAgentSkill(r.Context(), id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}

// AdminAgentSkills 管理端列出全部系统技能。
func (endpoints Endpoints) AdminAgentSkills(w http.ResponseWriter, _ *http.Request) {
	items, err := endpoints.AgentSkillUseCases.ListSystemAgentSkills()
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// AdminAgentSkillFiles 管理端查看系统技能附件列表。
func (endpoints Endpoints) AdminAgentSkillFiles(w http.ResponseWriter, _ *http.Request, id string) {
	items, err := endpoints.AgentSkillUseCases.ListSystemAgentSkillFiles(id)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, items)
}

// AdminSaveAgentSkill 管理端保存系统技能。
func (endpoints Endpoints) AdminSaveAgentSkill(w http.ResponseWriter, r *http.Request) {
	var item usersdto.AgentSkill
	if err := httpx.DecodeJSON(w, r, &item); err != nil {
		return
	}
	saved, err := endpoints.AgentSkillUseCases.SaveSystemAgentSkill(item)
	if err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, saved)
}

// AdminDeleteAgentSkill 管理端删除系统技能。
func (endpoints Endpoints) AdminDeleteAgentSkill(w http.ResponseWriter, _ *http.Request, id string) {
	if err := endpoints.AgentSkillUseCases.DeleteSystemAgentSkill(id); err != nil {
		httpx.FailError(w, err)
		return
	}
	httpx.OK(w, true)
}
