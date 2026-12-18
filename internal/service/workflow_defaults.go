package service

import (
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// EnsureDefaultOfficialCreativeWorkflows 写入官方工作流种子（固定 ID，仅首次）。
func EnsureDefaultOfficialCreativeWorkflows() error {
	initialized, err := repository.CreativeWorkflowsOfficialInitialized()
	if err != nil || initialized {
		return err
	}
	current := now()
	items := defaultOfficialCreativeWorkflows(current)
	return repository.InitializeOfficialCreativeWorkflows(items, current)
}

func defaultOfficialCreativeWorkflows(current string) []model.CreativeWorkflow {
	return []model.CreativeWorkflow{
		{
			ID:          model.OfficialWorkflowEcommercePoster,
			Catalog:     model.WorkflowCatalogOfficial,
			Enabled:     true,
			Sort:        1,
			Name:        "电商海报生成",
			Category:    "电商海报",
			Description: "固定海报构图、商业摄影质感和营销文案结构，只替换产品与卖点。",
			Data:        officialEcommercePosterDataJSON,
			CreatedAt:   current,
			UpdatedAt:   current,
		},
		{
			ID:          model.OfficialWorkflowXiaohongshuSeries,
			Catalog:     model.WorkflowCatalogOfficial,
			Enabled:     true,
			Sort:        2,
			Name:        "小红书文章配图组",
			Category:    "多图创作",
			Description: "根据文章主题和内容生成多张风格统一的封面、步骤、要点和总结配图。",
			Data:        officialXiaohongshuSeriesDataJSON,
			CreatedAt:   current,
			UpdatedAt:   current,
		},
	}
}

const officialEcommercePosterDataJSON = `{"mode":"single_image","variables":[{"id":"product_name","key":"product_name","label":"产品名称","type":"text","required":true,"defaultValue":"","options":[]},{"id":"selling_points","key":"selling_points","label":"核心卖点","type":"textarea","required":true,"defaultValue":"","options":[]},{"id":"campaign","key":"campaign","label":"活动信息","type":"text","required":false,"defaultValue":"","options":[]}],"config":{"systemPrompt":"","promptTemplate":"为 {{product_name}} 生成一张高端电商海报。\n核心卖点：{{selling_points}}\n活动信息：{{campaign}}\n要求：主体清晰、构图高级、商品有强烈质感，画面适合社交媒体和电商首图。","negativePrompt":"","count":"1"},"seriesConfig":{"targetCount":"4","promptInstruction":"围绕同一主题拆分成封面图、核心信息图、场景图和总结图；每张图需要画面重点不同但视觉风格一致。","reviewRequired":true,"concurrency":"3"}}`

const officialXiaohongshuSeriesDataJSON = `{"mode":"multi_image_series","variables":[{"id":"article_topic","key":"article_topic","label":"文章主题","type":"text","required":true,"defaultValue":"","options":[]},{"id":"article_content","key":"article_content","label":"文章内容","type":"textarea","required":true,"defaultValue":"","options":[]},{"id":"visual_style","key":"visual_style","label":"视觉风格","type":"text","required":false,"defaultValue":"","options":[]}],"config":{"systemPrompt":"","promptTemplate":"为小红书/公众号文章《{{article_topic}}》生成系列配图。\n文章内容：{{article_content}}\n视觉风格：{{visual_style}}\n要求：画面适合移动端阅读，主题连贯，每张图表达一个清晰信息点。","negativePrompt":"","count":"1"},"seriesConfig":{"targetCount":"6","promptInstruction":"拆成封面图、问题/痛点图、核心步骤图、细节说明图、对比/案例图和总结图；每张图都需要独立完整的图片提示词。","reviewRequired":true,"concurrency":"3"}}`
