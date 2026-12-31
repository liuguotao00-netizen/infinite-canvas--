package dto

import "time"

const (
	// ResourceReferenceOwnerAPICallLog 表示引用方为 api_call_logs 生成内容快照。
	ResourceReferenceOwnerAPICallLog = "api_call_log"
	// ResourceReferenceOwnerCanvasProject 表示引用方为 canvas_projects 画布文档。
	ResourceReferenceOwnerCanvasProject = "canvas_project"
	// ResourceReferenceOwnerCanvasMediaVersion 表示引用方为 canvas_media_versions 画布媒体版本。
	ResourceReferenceOwnerCanvasMediaVersion = "canvas_media_version"
	// ResourceReferenceOwnerAsset 表示引用方为 assets 用户素材。
	ResourceReferenceOwnerAsset = "asset"
	// ResourceReferenceOwnerCharacterCard 表示引用方为 character_cards 角色卡库。
	ResourceReferenceOwnerCharacterCard = "character_card"
	// ResourceReferenceOwnerProductCard 表示引用方为 product_cards 商品卡库。
	ResourceReferenceOwnerProductCard = "product_card"
	// ResourceReferenceOwnerUserVoice 表示引用方为 user_voices 个人音色库。
	ResourceReferenceOwnerUserVoice = "user_voice"
	// ResourceReferenceOwnerOfficialAsset 表示引用方为 official_assets 官方素材库。
	ResourceReferenceOwnerOfficialAsset = "official_asset"
	// ResourceReferenceOwnerAgentSkill 表示引用方为 agent_skills 技能封面。
	ResourceReferenceOwnerAgentSkill = "agent_skill"
	// ResourceReferenceOwnerUserConfig 表示引用方为 user_configs 生图历史。
	ResourceReferenceOwnerUserConfig = "user_config"
	// ResourceReferenceOwnerWorkflow 表示引用方为 creative_workflows 创作工作流。
	ResourceReferenceOwnerWorkflow = "creative_workflow"
	// ResourceReferenceOwnerTask 表示引用方为 tasks 生成任务。
	ResourceReferenceOwnerTask = "task"
	// ResourceReferenceOwnerImageLog 表示引用方为 image_generation_logs 图片作品历史。
	ResourceReferenceOwnerImageLog = "image_generation_log"
	// ResourceReferenceOwnerVideoLog 表示引用方为 video_generation_logs 视频作品历史。
	ResourceReferenceOwnerVideoLog = "video_generation_log"
	// ResourceReferenceOwnerBridgeArtifact 表示引用方为 bridge_artifacts 跨机中转产物。
	ResourceReferenceOwnerBridgeArtifact = "bridge_artifact"
)

// StorageBlockingReferenceOwnerTypes 返回在存储回收/删除校验中直接阻断删除的业务引用方类型集合。
// 不包含 image_generation_log 与 video_generation_log（作品历史可见性需结合 tasks.user_hidden_at 判定）。
func StorageBlockingReferenceOwnerTypes() []string {
	return []string{
		ResourceReferenceOwnerCanvasProject,
		ResourceReferenceOwnerCanvasMediaVersion,
		ResourceReferenceOwnerTask,
		ResourceReferenceOwnerAsset,
		ResourceReferenceOwnerCharacterCard,
		ResourceReferenceOwnerProductCard,
		ResourceReferenceOwnerUserVoice,
		ResourceReferenceOwnerOfficialAsset,
		ResourceReferenceOwnerAgentSkill,
		ResourceReferenceOwnerUserConfig,
		ResourceReferenceOwnerWorkflow,
		ResourceReferenceOwnerAPICallLog,
		ResourceReferenceOwnerBridgeArtifact,
	}
}

// ResourceReference 表示一条结构化资源引用记录的跨模块契约。
type ResourceReference struct {
	ID         string    `json:"id"`
	ResourceID string    `json:"resourceId"`
	OwnerType  string    `json:"ownerType"`
	OwnerID    string    `json:"ownerId"`
	UserID     string    `json:"userId"`
	CreatedAt  time.Time `json:"createdAt"`
}
