/**
 * Agent 工具元信息字典（纯静态元数据，无业务/视图状态依赖）：
 * 供管理端工具配置页（features/admin）与画布工具展示（features/canvas）共同复用。
 */

type CanvasAgentToolCategory = "read" | "write" | "media" | "vision" | "control";

type CanvasAgentToolPresentation = {
    category: CanvasAgentToolCategory;
    title: string;
    runningLabel: string;
    failureLabel: string;
    /** 面向用户的简短操作说明，不复用给模型的约束性提示词。 */
    description: string;
};

const LABELS: Record<string, { title: string; running: string; category: CanvasAgentToolCategory; description: string }> = {
    present_choices: { title: "选择题", running: "正在准备选项", category: "control", description: "向用户展示结构化选择并收集回答。" },
    get_canvas_summary: { title: "画布摘要", running: "正在读取画布", category: "read", description: "读取当前画布摘要、节点、连线、配置和任务状态。" },
    get_selected_nodes: { title: "选中节点", running: "正在读取选中节点", category: "read", description: "读取当前选中的画布节点。" },
    query_canvas_nodes: { title: "查询节点", running: "正在查找画布节点", category: "read", description: "按节点类型、关键词或定位条件查询画布节点。" },
    get_node: { title: "读取节点", running: "正在读取节点", category: "read", description: "读取指定节点的详细信息。" },
    get_upstream_nodes: { title: "上游节点", running: "正在读取上游节点", category: "read", description: "读取指定节点的直接上游节点。" },
    get_downstream_nodes: { title: "下游节点", running: "正在读取下游节点", category: "read", description: "读取指定节点的直接下游节点。" },
    get_connected_nodes: { title: "关联节点", running: "正在读取关联节点", category: "read", description: "读取指定节点直接关联的上下游节点。" },
    get_generation_config: { title: "生成配置", running: "正在读取生成配置", category: "read", description: "读取当前生成模型、规格与预算设置。" },
    list_models: { title: "模型目录", running: "正在查询可用模型", category: "read", description: "查询当前可用的图片、视频或音频模型。" },
    preflight_media: { title: "媒体预检", running: "正在预检媒体参数", category: "read", description: "生成前检查媒体模型与参数是否合法。" },
    get_generation_task: { title: "任务状态", running: "正在读取任务状态", category: "read", description: "读取指定媒体节点的生成任务状态与回执。" },
    read_skill_file: { title: "读取 Skill", running: "正在读取 Skill 文件", category: "read", description: "读取当前已启用创作技能中的附属文件。" },
    set_agent_state: { title: "保存进度", running: "正在保存创作进度", category: "control", description: "保存当前创作阶段与确认进度。" },
    create_primary_script_node: { title: "主剧本节点", running: "正在创建主剧本节点", category: "write", description: "创建主剧本或总制作稿文本节点。" },
    create_text_node: { title: "文本节点", running: "正在创建文本节点", category: "write", description: "创建剧本、镜头或说明文本节点。" },
    update_text_node: { title: "更新文本", running: "正在更新文本节点", category: "write", description: "更新文本节点的标题或正文。" },
    update_node: { title: "更新节点", running: "正在更新节点", category: "write", description: "更新节点的标题。" },
    delete_node: { title: "删除节点", running: "正在删除节点", category: "write", description: "删除节点及其关联连线。" },
    create_connection: { title: "创建连线", running: "正在创建连线", category: "write", description: "在两个节点之间创建连线。" },
    delete_connection: { title: "删除连线", running: "正在删除连线", category: "write", description: "删除指定连线。" },
    create_group: { title: "创建分组", running: "正在创建分组", category: "write", description: "将多个节点整理到一个分组。" },
    arrange_nodes: { title: "整理节点", running: "正在整理画布", category: "write", description: "整理指定节点或当前画布布局。" },
    apply_canvas_batch: { title: "批量画布修改", running: "正在准备画布修改组", category: "write", description: "成组执行多项画布修改。" },
    generate_image: { title: "生成图片", running: "正在创建图片节点", category: "media", description: "创建图片节点并按设置生成图片。" },
    edit_image: { title: "编辑图片", running: "正在创建图片编辑节点", category: "media", description: "基于图片节点创建编辑任务。" },
    generate_video: { title: "生成视频", running: "正在创建视频节点", category: "media", description: "创建视频节点并按设置生成视频。" },
    generate_audio: { title: "生成音频", running: "正在创建音频节点", category: "media", description: "创建音频节点并按设置生成音频。" },
    get_media_task_status: { title: "媒体任务", running: "正在读取媒体任务", category: "read", description: "读取媒体节点的真实生成状态。" },
    analyze_video: { title: "视频分析", running: "正在分析视频画面", category: "vision", description: "按问题分析视频节点的画面内容。" },
    memory_update: { title: "更新记忆", running: "正在更新长期记忆", category: "control", description: "更新长期记忆或提交记忆修改确认。" },
    memory_search: { title: "检索记忆", running: "正在检索长期记忆", category: "read", description: "按关键词检索长期记忆和历史摘要。" },
    agent_profile_read: { title: "读取长期偏好", running: "正在读取长期偏好", category: "read", description: "读取当前有效的长期偏好。" },
};

export function hasCanvasAgentToolPresentation(name: string): boolean {
    return Boolean(LABELS[name]);
}

export function canvasAgentToolPresentation(name: string): CanvasAgentToolPresentation {
    const item = LABELS[name];
    if (!item) return { category: "write", title: name, runningLabel: "正在执行操作", failureLabel: "操作失败", description: "执行画布工具操作。" };
    return { category: item.category, title: item.title, runningLabel: item.running, failureLabel: item.title + "失败", description: item.description };
}
