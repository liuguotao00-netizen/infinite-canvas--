/**
 * ComfyUI / RunningHub 工作流可视化映射纯域模型（L1 零 React/DOM）：
 * - 内置 ComfyUI 常见节点类型与输入参数中文语义词典；
 * - 过滤节点连线引用，提取可配置标量输入；
 * - 基于 DAG 拓扑排序计算节点分层坐标，供轻量 SVG 预览直接渲染；
 * - 智能推断前端控件类型、数值区间与画布标准槽位绑定建议。
 */
import type { WorkflowFieldMapping } from "@/shared/lib/workflow-fields";

export type WorkflowControlType =
    | "text"
    | "textarea"
    | "number"
    | "slider"
    | "select"
    | "boolean"
    | "image"
    | "video"
    | "audio";

export type ComfyWorkflowNodeInput = {
    fieldName: string;
    label: string;
    rawValue: unknown;
    controlType: WorkflowControlType;
    fieldType: string;
    suggestedSource: string;
    randomRecommended: boolean;
    min?: number;
    max?: number;
    step?: number;
    options?: string[];
};

type ComfyWorkflowNodeConnection = {
    fieldName: string;
    fromNodeId: string;
    fromSlotIndex: number;
};

export type ParsedComfyWorkflowNode = {
    nodeId: string;
    classType: string;
    title: string;
    chineseName: string;
    inputs: ComfyWorkflowNodeInput[];
    connections: ComfyWorkflowNodeConnection[];
};

type LayeredGraphNode = {
    nodeId: string;
    classType: string;
    chineseName: string;
    layer: number;
    order: number;
    x: number;
    y: number;
    width: number;
    height: number;
    inputCount: number;
};

type LayeredGraphEdge = {
    id: string;
    fromNodeId: string;
    toNodeId: string;
    fieldName: string;
};

type WorkflowGraphLayout = {
    nodes: LayeredGraphNode[];
    edges: LayeredGraphEdge[];
    width: number;
    height: number;
};

/** 45+ 常见 ComfyUI 节点类型中文语义词典。 */
export const COMFY_NODE_CN_DICT: Readonly<Record<string, string>> = {
    KSampler: "K 采样器",
    KSamplerAdvanced: "高级 K 采样器",
    SamplerCustom: "自定义采样器",
    SamplerCustomAdvanced: "高级自定义采样器",
    KSamplerSelect: "采样算法选择",
    BasicScheduler: "基础调度器",
    KarrasScheduler: "Karras 调度器",
    CFGGuider: "CFG 引导器",
    BasicGuider: "基础引导器",
    RandomNoise: "随机噪声",
    CheckpointLoaderSimple: "主模型加载器",
    CheckpointLoader: "主模型加载器",
    UNETLoader: "UNET 扩散模型加载器",
    VAELoader: "VAE 解码器加载",
    CLIPLoader: "CLIP 文本编码器加载",
    DualCLIPLoader: "双 CLIP 编码器加载",
    TripleCLIPLoader: "三 CLIP 编码器加载",
    LoraLoader: "LoRA 微调模型加载器",
    LoraLoaderModelOnly: "LoRA（仅模型）加载器",
    ControlNetLoader: "ControlNet 控制网加载",
    CLIPVisionLoader: "CLIP 视觉编码器加载",
    IPAdapterModelLoader: "IP-Adapter 风格模型加载",
    UpscaleModelLoader: "超分放大模型加载",
    CLIPTextEncode: "文本提示词编码",
    CLIPTextEncodeFlux: "Flux 文本提示词编码",
    CLIPTextEncodeSDXL: "SDXL 文本提示词编码",
    T5TextEncode: "T5 文本提示词编码",
    ConditioningZeroOut: "空条件置零",
    ConditioningCombine: "条件融合",
    FluxGuidance: "Flux 引导强度",
    ModelSamplingSD3: "SD3 采样偏移",
    ModelSamplingFlux: "Flux 采样偏移",
    LoadImage: "加载参考图",
    LoadImageMask: "加载蒙版图",
    LoadVideo: "加载参考视频",
    VHS_LoadVideo: "加载参考视频 (VHS)",
    VHS_LoadVideoPath: "按路径加载视频 (VHS)",
    LoadAudio: "加载参考音频",
    SaveImage: "保存输出图像",
    PreviewImage: "预览输出图像",
    SaveAnimatedWEBP: "保存动图 (WEBP)",
    VHS_VideoCombine: "合成输出视频 (VHS)",
    SaveAudio: "保存输出音频",
    EmptyLatentImage: "空白潜空间画布",
    EmptySD3LatentImage: "SD3 空白潜空间画布",
    EmptyFlux2LatentImage: "Flux 空白潜空间画布",
    EmptyHunyuanLatentVideo: "混元视频空白潜空间",
    VAEDecode: "VAE 图像解码",
    VAEEncode: "VAE 图像编码",
    ControlNetApply: "应用 ControlNet 控制",
    ControlNetApplyAdvanced: "高级 ControlNet 控制",
    ImageScale: "图像缩放",
    ImageScaleBy: "按倍率缩放图像",
    ImageUpscaleWithModel: "AI 模型超分放大",
    LatentUpscale: "潜空间放大",
    LatentUpscaleBy: "潜空间按倍率放大",
};

/** 40+ 常见 ComfyUI 输入参数中文词典。 */
export const COMFY_INPUT_CN_DICT: Readonly<Record<string, string>> = {
    text: "提示词文本",
    prompt: "提示词",
    positive: "正向提示词",
    negative: "负向提示词",
    clip_l: "CLIP-L 提示词",
    t5xxl: "T5-XXL 提示词",
    seed: "随机种子",
    noise_seed: "噪声随机种子",
    steps: "采样步数",
    cfg: "提示词引导系数 (CFG)",
    guidance: "引导强度",
    sampler_name: "采样器算法",
    scheduler: "调度策略",
    denoise: "重绘去噪强度",
    width: "画面宽度",
    height: "画面高度",
    batch_size: "单批生成数量",
    length: "视频帧数",
    frame_rate: "视频帧率",
    fps: "帧率 (FPS)",
    strength: "控制强度",
    strength_model: "LoRA 模型权重",
    strength_clip: "LoRA 文本权重",
    lora_name: "LoRA 模型文件",
    ckpt_name: "主模型文件",
    unet_name: "UNET 模型文件",
    vae_name: "VAE 模型文件",
    clip_name: "CLIP 模型文件",
    clip_name1: "CLIP 编码器 1",
    clip_name2: "CLIP 编码器 2",
    control_net_name: "ControlNet 模型文件",
    image: "输入图像",
    video: "输入视频",
    audio: "输入音频",
    mask: "蒙版图像",
    filename_prefix: "输出文件名前缀",
    upscale_method: "缩放插值算法",
    scale_by: "缩放倍率",
    crop: "裁剪方式",
    shift: "采样偏移 (Shift)",
    max_shift: "最大采样偏移",
    base_shift: "基础采样偏移",
    weight: "参考权重",
    start_percent: "生效起始比例",
    end_percent: "生效结束比例",
    control_after_generate: "生成后种子策略",
    frames: "视频帧数",
    video_frames: "视频帧数",
    start_at_step: "起始采样步",
    end_at_step: "结束采样步",
    clip_skip: "CLIP 跳过层数",
};

/** 已知整数参数名清单（无论原始字面量如何，均默认推断为 INT 且步进为 1）。 */
const KNOWN_COMFY_INT_INPUTS = new Set([
    "seed",
    "noise_seed",
    "steps",
    "width",
    "height",
    "batch_size",
    "frames",
    "frame_rate",
    "video_frames",
    "start_at_step",
    "end_at_step",
    "clip_skip",
]);

/** 判断是否为已知浮点参数名（即使原始 JSON 写为 1 或 7 等整数值，也不误判为 INT）。 */
function isKnownComfyFloatInput(nameLower: string): boolean {
    if (
        nameLower === "cfg" ||
        nameLower === "denoise" ||
        nameLower === "guidance" ||
        nameLower === "weight" ||
        nameLower === "scale" ||
        nameLower === "scale_by" ||
        nameLower === "strength" ||
        nameLower === "shift" ||
        nameLower === "max_shift" ||
        nameLower === "base_shift" ||
        nameLower === "start_percent" ||
        nameLower === "end_percent"
    ) {
        return true;
    }
    return nameLower.startsWith("strength_") || nameLower.startsWith("lora_");
}

/**
 * 将字段类型切换为整数 `INT` 时自动对齐数值约束：
 * - 对默认值（`fieldValue` / `defaultValue`）、`min`、`max` 四舍五入取整；
 * - 若 `min > max` 则把 `max` 对齐为 `min`；
 * - 将缺失、非正或小数 `step` 统一对齐为 `1`。
 */
export function alignWorkflowFieldTypeToInt(field: WorkflowFieldMapping): Partial<WorkflowFieldMapping> {
    const patch: Partial<WorkflowFieldMapping> = { fieldType: "INT" };
    const roundNumeric = (raw: unknown): number | undefined => {
        if (raw === undefined || raw === null || raw === "") return undefined;
        const num = Number(raw);
        return Number.isFinite(num) ? Math.round(num) : undefined;
    };

    const roundedFieldValue = roundNumeric(field.fieldValue);
    if (roundedFieldValue !== undefined) {
        patch.fieldValue = roundedFieldValue;
    }
    const roundedDefaultValue = roundNumeric(field.defaultValue);
    if (roundedDefaultValue !== undefined) {
        patch.defaultValue = roundedDefaultValue;
    }

    const roundedMin = roundNumeric(field.min);
    let roundedMax = roundNumeric(field.max);
    if (roundedMin !== undefined) {
        patch.min = roundedMin;
    }
    if (roundedMax !== undefined) {
        if (roundedMin !== undefined && roundedMax < roundedMin) {
            roundedMax = roundedMin;
        }
        patch.max = roundedMax;
    }

    const rawStep = field.step !== undefined && field.step !== "" ? Number(field.step) : NaN;
    if (!Number.isFinite(rawStep) || rawStep <= 0 || !Number.isInteger(rawStep)) {
        patch.step = 1;
    } else {
        patch.step = rawStep;
    }

    return patch;
}

/** 画布标准槽位绑定选项（与后端 `WorkflowFieldValue` switch 分支对齐）。 */
export const WORKFLOW_SOURCE_OPTIONS: ReadonlyArray<{ value: string; label: string }> = [
    { value: "", label: "自定义参数（用户在画布手动填写）" },
    { value: "prompt", label: "主提示词 (prompt)" },
    { value: "systemPrompt", label: "系统提示词 (systemPrompt)" },
    { value: "referenceImage", label: "参考图 (referenceImage)" },
    { value: "referenceVideo", label: "参考视频 (referenceVideo)" },
    { value: "referenceAudio", label: "参考音频 (referenceAudio)" },
    { value: "mask", label: "蒙版图 (mask)" },
    { value: "size", label: "尺寸规格 (size)" },
    { value: "aspectRatio", label: "画面比例 (aspectRatio)" },
    { value: "width", label: "画面宽度 (width)" },
    { value: "height", label: "画面高度 (height)" },
    { value: "count", label: "生成数量 (count)" },
    { value: "quality", label: "画质档位 (quality)" },
    { value: "videoSeconds", label: "视频时长 (videoSeconds)" },
    { value: "vquality", label: "视频分辨率 (vquality)" },
    { value: "videoGenerateAudio", label: "视频伴音开关 (videoGenerateAudio)" },
    { value: "audioVoice", label: "音频音色 (audioVoice)" },
    { value: "audioSpeed", label: "音频语速 (audioSpeed)" },
];

export const WORKFLOW_CONTROL_OPTIONS: ReadonlyArray<{ value: WorkflowControlType; label: string; fieldType: string }> = [
    { value: "text", label: "单行文本", fieldType: "STRING" },
    { value: "textarea", label: "多行文本", fieldType: "STRING" },
    { value: "number", label: "数字输入", fieldType: "NUMBER" },
    { value: "slider", label: "滑动条", fieldType: "NUMBER" },
    { value: "select", label: "下拉选择", fieldType: "LIST" },
    { value: "boolean", label: "布尔开关", fieldType: "BOOLEAN" },
    { value: "image", label: "图像输入", fieldType: "IMAGE" },
    { value: "video", label: "视频输入", fieldType: "VIDEO" },
    { value: "audio", label: "音频输入", fieldType: "AUDIO" },
];

const COMMON_SAMPLER_OPTIONS = [
    "euler",
    "euler_ancestral",
    "dpmpp_2m",
    "dpmpp_2m_sde",
    "dpmpp_sde",
    "dpmpp_3m_sde",
    "ddim",
    "uni_pc",
];

const COMMON_SCHEDULER_OPTIONS = ["normal", "karras", "exponential", "sgm_uniform", "simple", "ddim_uniform", "beta"];

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

/** 翻译 ComfyUI 节点类型为可读中文名；未命中词典时原样返回类型名。 */
export function translateComfyNodeType(classType: string): string {
    const key = String(classType || "").trim();
    if (!key) return "未知节点";
    return COMFY_NODE_CN_DICT[key] || key;
}

/** 翻译 ComfyUI 输入字段名为可读中文名；未命中词典时返回原字段名。 */
export function translateComfyInputName(fieldName: string): string {
    const key = String(fieldName || "").trim();
    if (!key) return "";
    return COMFY_INPUT_CN_DICT[key] || COMFY_INPUT_CN_DICT[key.toLowerCase()] || key;
}

/**
 * 识别 ComfyUI API JSON 中的节点连线输入：
 * 连线固定表示为 `[upstreamNodeId: string, outputSlotIndex: number]` 二元组。
 */
export function isComfyNodeConnection(value: unknown): value is [string, number] {
    return Array.isArray(value) && value.length === 2 && typeof value[0] === "string" && typeof value[1] === "number";
}

/** 智能推断字段的前端控件类型、后端字段类型、推荐区间与画布标准槽位。 */
export function inferWorkflowFieldControl(
    classType: string,
    fieldName: string,
    rawValue: unknown,
): {
    controlType: WorkflowControlType;
    fieldType: string;
    label: string;
    suggestedSource: string;
    randomRecommended: boolean;
    min?: number;
    max?: number;
    step?: number;
    options?: string[];
} {
    const cls = String(classType || "").trim();
    const clsLower = cls.toLowerCase();
    const name = String(fieldName || "").trim();
    const nameLower = name.toLowerCase();
    const label = translateComfyInputName(name);

    // 1. 媒体加载节点优先识别
    if (nameLower === "mask" || clsLower.includes("mask")) {
        return { controlType: "image", fieldType: "IMAGE", label, suggestedSource: "mask", randomRecommended: false };
    }
    if (nameLower === "image" || (clsLower.includes("loadimage") && typeof rawValue === "string")) {
        return { controlType: "image", fieldType: "IMAGE", label, suggestedSource: "referenceImage", randomRecommended: false };
    }
    if (nameLower === "video" || (clsLower.includes("loadvideo") && nameLower.includes("video"))) {
        return { controlType: "video", fieldType: "VIDEO", label, suggestedSource: "referenceVideo", randomRecommended: false };
    }
    if (nameLower === "audio" || (clsLower.includes("loadaudio") && nameLower.includes("audio"))) {
        return { controlType: "audio", fieldType: "AUDIO", label, suggestedSource: "referenceAudio", randomRecommended: false };
    }

    // 2. 布尔开关
    if (typeof rawValue === "boolean") {
        return { controlType: "boolean", fieldType: "BOOLEAN", label, suggestedSource: "", randomRecommended: false };
    }

    // 3. 常见采样器/调度器下拉枚举
    if (nameLower === "sampler_name") {
        const opts = typeof rawValue === "string" && rawValue && !COMMON_SAMPLER_OPTIONS.includes(rawValue)
            ? [rawValue, ...COMMON_SAMPLER_OPTIONS]
            : [...COMMON_SAMPLER_OPTIONS];
        return { controlType: "select", fieldType: "LIST", label, suggestedSource: "", randomRecommended: false, options: opts };
    }
    if (nameLower === "scheduler") {
        const opts = typeof rawValue === "string" && rawValue && !COMMON_SCHEDULER_OPTIONS.includes(rawValue)
            ? [rawValue, ...COMMON_SCHEDULER_OPTIONS]
            : [...COMMON_SCHEDULER_OPTIONS];
        return { controlType: "select", fieldType: "LIST", label, suggestedSource: "", randomRecommended: false, options: opts };
    }

    // 4. 数值字段（区分种子 / 滑块 / 尺寸 / 整数 / 普通小数）
    if (typeof rawValue === "number") {
        if (nameLower === "seed" || nameLower === "noise_seed" || nameLower.endsWith("_seed")) {
            return {
                controlType: "number",
                fieldType: "INT",
                label,
                suggestedSource: "",
                randomRecommended: true,
                min: 0,
                max: 4294967295,
                step: 1,
            };
        }
        if (nameLower === "denoise" || nameLower === "start_percent" || nameLower === "end_percent") {
            return { controlType: "slider", fieldType: "NUMBER", label, suggestedSource: "", randomRecommended: false, min: 0, max: 1, step: 0.05 };
        }
        if (nameLower === "strength" || nameLower === "strength_model" || nameLower === "strength_clip" || nameLower === "weight" || nameLower.startsWith("strength_") || nameLower.startsWith("lora_")) {
            return { controlType: "slider", fieldType: "NUMBER", label, suggestedSource: "", randomRecommended: false, min: 0, max: 2, step: 0.05 };
        }
        if (nameLower === "cfg" || nameLower === "guidance") {
            return { controlType: "slider", fieldType: "NUMBER", label, suggestedSource: "", randomRecommended: false, min: 1, max: 20, step: 0.5 };
        }
        if (nameLower === "steps") {
            return { controlType: "slider", fieldType: "INT", label, suggestedSource: "", randomRecommended: false, min: 1, max: 100, step: 1 };
        }
        if (nameLower === "width") {
            return { controlType: "number", fieldType: "INT", label, suggestedSource: "width", randomRecommended: false, min: 64, max: 4096, step: 1 };
        }
        if (nameLower === "height") {
            return { controlType: "number", fieldType: "INT", label, suggestedSource: "height", randomRecommended: false, min: 64, max: 4096, step: 1 };
        }
        if (nameLower === "batch_size") {
            return { controlType: "number", fieldType: "INT", label, suggestedSource: "count", randomRecommended: false, min: 1, max: 8, step: 1 };
        }
        const inferAsInt = KNOWN_COMFY_INT_INPUTS.has(nameLower) || (Number.isInteger(rawValue) && !isKnownComfyFloatInput(nameLower));
        if (inferAsInt) {
            return { controlType: "number", fieldType: "INT", label, suggestedSource: "", randomRecommended: false, step: 1 };
        }
        return { controlType: "number", fieldType: "NUMBER", label, suggestedSource: "", randomRecommended: false };
    }

    // 5. 文本 / 提示词
    if (nameLower === "text" || nameLower === "prompt" || nameLower === "clip_l" || nameLower === "t5xxl" || nameLower === "positive") {
        const isTextEncoder = clsLower.includes("textencode") || clsLower.includes("prompt");
        return {
            controlType: "textarea",
            fieldType: "STRING",
            label,
            suggestedSource: isTextEncoder ? "prompt" : "",
            randomRecommended: false,
        };
    }
    if (nameLower === "negative" || (typeof rawValue === "string" && rawValue.length > 60)) {
        return { controlType: "textarea", fieldType: "STRING", label, suggestedSource: "", randomRecommended: false };
    }
    return { controlType: "text", fieldType: "STRING", label, suggestedSource: "", randomRecommended: false };
}

/**
 * 解析 ComfyUI API JSON，提取全部节点的可配置输入并自动过滤节点连线。
 */
export function parseComfyWorkflowNodes(workflowJson: Record<string, unknown> | null | undefined): ParsedComfyWorkflowNode[] {
    if (!isRecord(workflowJson)) return [];
    const nodes: ParsedComfyWorkflowNode[] = [];
    for (const [nodeId, rawNode] of Object.entries(workflowJson)) {
        if (!isRecord(rawNode)) continue;
        const classType = String(rawNode.class_type || rawNode.classType || "").trim();
        if (!classType) continue;
        const meta = isRecord(rawNode._meta) ? rawNode._meta : undefined;
        const rawTitle = typeof meta?.title === "string" ? meta.title.trim() : "";
        const chineseName = translateComfyNodeType(classType);
        const title = rawTitle || chineseName;
        const rawInputs = isRecord(rawNode.inputs) ? rawNode.inputs : {};
        const inputs: ComfyWorkflowNodeInput[] = [];
        const connections: ComfyWorkflowNodeConnection[] = [];

        for (const [fieldName, rawValue] of Object.entries(rawInputs)) {
            if (isComfyNodeConnection(rawValue)) {
                connections.push({
                    fieldName,
                    fromNodeId: rawValue[0],
                    fromSlotIndex: rawValue[1],
                });
                continue;
            }
            if (rawValue === null || rawValue === undefined || isRecord(rawValue) || Array.isArray(rawValue)) {
                continue;
            }
            const inferred = inferWorkflowFieldControl(classType, fieldName, rawValue);
            inputs.push({
                fieldName,
                label: inferred.label,
                rawValue,
                controlType: inferred.controlType,
                fieldType: inferred.fieldType,
                suggestedSource: inferred.suggestedSource,
                randomRecommended: inferred.randomRecommended,
                min: inferred.min,
                max: inferred.max,
                step: inferred.step,
                options: inferred.options,
            });
        }

        nodes.push({
            nodeId,
            classType,
            title,
            chineseName,
            inputs,
            connections,
        });
    }
    return nodes.sort((a, b) => Number(a.nodeId) - Number(b.nodeId) || a.nodeId.localeCompare(b.nodeId));
}

const NODE_CARD_WIDTH = 168;
const NODE_CARD_HEIGHT = 54;
const LAYER_GAP_X = 52;
const LAYER_GAP_Y = 20;
const GRAPH_PADDING = 20;

/**
 * 基于节点连线计算 ComfyUI 工作流 DAG 拓扑分层坐标：
 * - 源头节点位于第 0 层，下游节点按最长上游路径深度向右逐层排列；
 * - 对环或孤立节点做安全兜底，确保总能产出稳定不重叠的 SVG 布局坐标。
 */
export function computeWorkflowGraphLayers(workflowJson: Record<string, unknown> | null | undefined): WorkflowGraphLayout {
    const parsedNodes = parseComfyWorkflowNodes(workflowJson);
    if (!parsedNodes.length) {
        return { nodes: [], edges: [], width: 0, height: 0 };
    }

    const nodeMap = new Map<string, ParsedComfyWorkflowNode>();
    for (const node of parsedNodes) {
        nodeMap.set(node.nodeId, node);
    }

    const outgoing = new Map<string, string[]>();
    const inDegree = new Map<string, number>();
    const edges: LayeredGraphEdge[] = [];

    for (const node of parsedNodes) {
        outgoing.set(node.nodeId, []);
        inDegree.set(node.nodeId, 0);
    }

    for (const node of parsedNodes) {
        for (const conn of node.connections) {
            if (!nodeMap.has(conn.fromNodeId) || conn.fromNodeId === node.nodeId) continue;
            outgoing.get(conn.fromNodeId)!.push(node.nodeId);
            inDegree.set(node.nodeId, (inDegree.get(node.nodeId) || 0) + 1);
            edges.push({
                id: `${conn.fromNodeId}->${node.nodeId}:${conn.fieldName}`,
                fromNodeId: conn.fromNodeId,
                toNodeId: node.nodeId,
                fieldName: conn.fieldName,
            });
        }
    }

    // Kahn 拓扑分层（最长路径层级）
    const layerOf = new Map<string, number>();
    const queue: string[] = [];
    for (const node of parsedNodes) {
        if ((inDegree.get(node.nodeId) || 0) === 0) {
            layerOf.set(node.nodeId, 0);
            queue.push(node.nodeId);
        }
    }

    while (queue.length > 0) {
        const current = queue.shift()!;
        const currentLayer = layerOf.get(current) || 0;
        for (const nextId of outgoing.get(current) || []) {
            const candidateLayer = currentLayer + 1;
            if ((layerOf.get(nextId) || 0) < candidateLayer) {
                layerOf.set(nextId, candidateLayer);
            }
            const nextDeg = (inDegree.get(nextId) || 1) - 1;
            inDegree.set(nextId, nextDeg);
            if (nextDeg === 0) {
                queue.push(nextId);
            }
        }
    }

    // 若存在环，未入队节点归入最后一层之后，避免丢失节点
    const maxResolvedLayer = Math.max(0, ...Array.from(layerOf.values()));
    for (const node of parsedNodes) {
        if (!layerOf.has(node.nodeId)) {
            layerOf.set(node.nodeId, maxResolvedLayer + 1);
        }
    }

    const buckets = new Map<number, ParsedComfyWorkflowNode[]>();
    for (const node of parsedNodes) {
        const layer = layerOf.get(node.nodeId) || 0;
        const list = buckets.get(layer) || [];
        list.push(node);
        buckets.set(layer, list);
    }

    const sortedLayers = Array.from(buckets.keys()).sort((a, b) => a - b);
    const maxColumnSize = Math.max(1, ...Array.from(buckets.values()).map((items) => items.length));
    const totalHeight =
        GRAPH_PADDING * 2 + maxColumnSize * NODE_CARD_HEIGHT + Math.max(0, maxColumnSize - 1) * LAYER_GAP_Y;
    const totalWidth =
        GRAPH_PADDING * 2 + sortedLayers.length * NODE_CARD_WIDTH + Math.max(0, sortedLayers.length - 1) * LAYER_GAP_X;

    const layoutNodes: LayeredGraphNode[] = [];
    for (const layer of sortedLayers) {
        const list = buckets.get(layer) || [];
        const colHeight = list.length * NODE_CARD_HEIGHT + Math.max(0, list.length - 1) * LAYER_GAP_Y;
        const offsetY = Math.max(GRAPH_PADDING, Math.round((totalHeight - colHeight) / 2));
        list.forEach((node, order) => {
            layoutNodes.push({
                nodeId: node.nodeId,
                classType: node.classType,
                chineseName: node.chineseName,
                layer,
                order,
                x: GRAPH_PADDING + layer * (NODE_CARD_WIDTH + LAYER_GAP_X),
                y: offsetY + order * (NODE_CARD_HEIGHT + LAYER_GAP_Y),
                width: NODE_CARD_WIDTH,
                height: NODE_CARD_HEIGHT,
                inputCount: node.inputs.length,
            });
        });
    }

    return {
        nodes: layoutNodes,
        edges,
        width: totalWidth,
        height: totalHeight,
    };
}

/** 将工作流解析出的单个节点输入转为标准 `WorkflowFieldMapping`。 */
export function buildFieldMappingFromInput(
    node: Pick<ParsedComfyWorkflowNode, "nodeId" | "classType">,
    input: ComfyWorkflowNodeInput,
): WorkflowFieldMapping {
    return {
        id: `${node.nodeId}:${input.fieldName}`,
        nodeId: node.nodeId,
        classType: node.classType,
        fieldName: input.fieldName,
        fieldType: input.fieldType,
        label: input.label,
        role: input.controlType,
        source: input.suggestedSource || "",
        fieldValue: input.rawValue,
        enabled: true,
        randomEnabled: input.randomRecommended,
        ...(input.min !== undefined ? { min: input.min } : {}),
        ...(input.max !== undefined ? { max: input.max } : {}),
        ...(input.step !== undefined ? { step: input.step } : {}),
        ...(input.options?.length ? { options: [...input.options] } : {}),
    };
}

/** 根据已保存字段的 `role`/`fieldType`/`options`/`min`/`max` 还原对应的前端控件类型。 */
export function resolveWorkflowFieldControlType(field: WorkflowFieldMapping): WorkflowControlType {
    const role = String(field.role || "").trim().toLowerCase();
    if (
        role === "text" ||
        role === "textarea" ||
        role === "number" ||
        role === "slider" ||
        role === "select" ||
        role === "boolean" ||
        role === "image" ||
        role === "video" ||
        role === "audio"
    ) {
        return role;
    }
    const ft = String(field.fieldType || "").trim().toUpperCase();
    if (ft === "IMAGE") return "image";
    if (ft === "VIDEO") return "video";
    if (ft === "AUDIO") return "audio";
    if (ft === "BOOLEAN" || ft === "BOOL") return "boolean";
    if (ft === "LIST" || (Array.isArray(field.options) && field.options.length > 0)) return "select";
    if (ft === "NUMBER" || ft === "INT" || ft === "FLOAT") {
        if (field.min !== undefined && field.max !== undefined && !field.randomEnabled) {
            return "slider";
        }
        return "number";
    }
    const nameLower = String(field.fieldName || "").toLowerCase();
    if (nameLower === "text" || nameLower === "prompt" || nameLower === "negative") return "textarea";
    return "text";
}
