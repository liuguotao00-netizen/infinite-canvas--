import type { ChannelAPIFormat } from "@/features/admin";

export type ChannelVendorCategory = "official" | "gateway" | "custom";
type ChannelVendorAuthMode = "apikey" | "aksk" | "none" | "bridge";
export type ChannelModelCapability = "text" | "image" | "video" | "audio";

export type ChannelVendorPreset = {
    id: string;
    name: string;
    category: ChannelVendorCategory;
    description: string;
    baseUrl: string;
    apiFormat: ChannelAPIFormat;
    authMode: ChannelVendorAuthMode;
    keyPlaceholder?: string;
    akLabel?: string;
    skLabel?: string;
    supportsFetchModels: boolean;
    defaultProtocols: Partial<Record<ChannelModelCapability, string>>;
};

/**
 * 新建渠道向导的提供商目录（官方直连 / 聚合网关 / 自定义）。
 * 同时承载鉴权输入形态、是否支持拉取 /models 以及官方推荐模型与默认协议映射。
 */
export const CHANNEL_VENDOR_PRESETS: ReadonlyArray<ChannelVendorPreset> = [
    {
        id: "openai",
        name: "OpenAI 官方",
        category: "official",
        description: "GPT 对话 · GPT Image · Sora 视频 · 语音",
        baseUrl: "https://api.openai.com/v1",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-proj-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "chat-completion", image: "openai-image", video: "newapi", audio: "openai-audio" },
    },
    {
        id: "volcengine",
        name: "火山方舟官方",
        category: "official",
        description: "Seedream 5.x 生图 · Seedance 2.5 视频 · 豆包对话",
        baseUrl: "https://ark.cn-beijing.volces.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "填写火山方舟 API Key（Bearer）",
        supportsFetchModels: false,
        defaultProtocols: { text: "chat-completion", image: "volcengine-ark-image", video: "volcengine-ark-seedance-25", audio: "volcengine-ark-audio" },
    },
    {
        id: "dashscope",
        name: "阿里百炼 DashScope",
        category: "official",
        description: "Qwen-Image · Wan 3.0 视频 · 通义千问",
        baseUrl: "https://dashscope.aliyuncs.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-...",
        supportsFetchModels: false,
        defaultProtocols: { text: "dashscope-qwen-native", image: "dashscope-qwen-image", video: "dashscope-wan3-video" },
    },
    {
        id: "gemini",
        name: "Google Gemini 官方",
        category: "official",
        description: "Gemini 对话 · Gemini Image · Veo 视频",
        baseUrl: "https://generativelanguage.googleapis.com",
        apiFormat: "gemini",
        authMode: "apikey",
        keyPlaceholder: "AIzaSy...",
        supportsFetchModels: true,
        defaultProtocols: { text: "gemini-generate-content", image: "gemini-image", video: "gemini-veo" },
    },
    {
        id: "claude",
        name: "Anthropic Claude 官方",
        category: "official",
        description: "Claude Messages 原生协议（含扩展思考）",
        baseUrl: "https://api.anthropic.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-ant-...",
        supportsFetchModels: false,
        defaultProtocols: { text: "claude-api" },
    },
    {
        id: "jimeng",
        name: "火山即梦官方",
        category: "official",
        description: "即梦生图 · 即梦视频（火山 V4 双密钥签名）",
        baseUrl: "https://visual.volcengineapi.com",
        apiFormat: "openai",
        authMode: "aksk",
        akLabel: "Access Key ID",
        skLabel: "Secret Access Key",
        supportsFetchModels: false,
        defaultProtocols: { image: "volcengine-jimeng-image", video: "volcengine-jimeng-video" },
    },
    {
        id: "minimax",
        name: "MiniMax 官方",
        category: "official",
        description: "H3 生图 · 海螺 V2/H3 视频 · 语音合成",
        baseUrl: "https://api.minimax.cn",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "MiniMax API Key（国际站可改 api.minimax.io）",
        supportsFetchModels: false,
        defaultProtocols: { text: "minimax-text-native", image: "minimax-h3-image", video: "minimax-video", audio: "minimax-speech" },
    },
    {
        id: "kling",
        name: "可灵 Kling 官方",
        category: "official",
        description: "可灵 4.0 视频 · 图生视频 · 可灵生图",
        baseUrl: "https://api.klingai.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "可灵开放平台 Bearer Token",
        supportsFetchModels: false,
        defaultProtocols: { image: "kling-image", video: "kling-video" },
    },
    {
        id: "vidu",
        name: "生数 Vidu 官方",
        category: "official",
        description: "文生视频 · 图生视频 · 多主体参考视频",
        baseUrl: "https://api.vidu.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "Vidu API Key（自动 Token 鉴权）",
        supportsFetchModels: false,
        defaultProtocols: { video: "vidu-video" },
    },
    {
        id: "deepseek",
        name: "DeepSeek 官方",
        category: "official",
        description: "DeepSeek-V3 · DeepSeek-R1 深度推理",
        baseUrl: "https://api.deepseek.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "deepseek-chat" },
    },
    {
        id: "zhipu",
        name: "智谱清言官方",
        category: "official",
        description: "GLM-4 对话 · CogView 生图 · CogVideoX 视频",
        baseUrl: "https://open.bigmodel.cn/api/paas",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "智谱开放平台 API Key",
        supportsFetchModels: false,
        defaultProtocols: { text: "zhipu-glm-chat", image: "zhipu-cogview", video: "zhipu-cogvideox" },
    },
    {
        id: "kimi",
        name: "Kimi / Moonshot 官方",
        category: "official",
        description: "Kimi 长上下文对话 · 支持拉取 /v1/models",
        baseUrl: "https://api.moonshot.cn",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "kimi-chat" },
    },
    {
        id: "flux",
        name: "Black Forest Labs (FLUX)",
        category: "official",
        description: "FLUX Pro 1.1 / Ultra 生图（自动 x-key 鉴权）",
        baseUrl: "https://api.bfl.ai",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "BFL API Key",
        supportsFetchModels: false,
        defaultProtocols: { image: "bfl-flux" },
    },
    {
        id: "runway",
        name: "Runway 官方",
        category: "official",
        description: "Gen-3 / Gen-4 图生与文生视频（自动版本头）",
        baseUrl: "https://api.dev.runwayml.com",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "Runway API Secret",
        supportsFetchModels: false,
        defaultProtocols: { image: "runway-image", video: "runway-video" },
    },
    {
        id: "grok",
        name: "xAI Grok 官方",
        category: "official",
        description: "Grok 对话 · Aurora 生图 · Grok 视频",
        baseUrl: "https://api.x.ai",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "xai-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "xai-grok-chat", image: "grok-image", video: "xai-video" },
    },
    {
        id: "hunyuan",
        name: "腾讯混元官方",
        category: "official",
        description: "混元生图 · 混元视频（腾讯云 TC3 双密钥签名）",
        baseUrl: "https://hunyuan.tencentcloudapi.com",
        apiFormat: "openai",
        authMode: "aksk",
        akLabel: "SecretId",
        skLabel: "SecretKey",
        supportsFetchModels: false,
        defaultProtocols: { image: "tencent-hunyuan-image", video: "tencent-hunyuan-video" },
    },
    // 聚合网关
    {
        id: "openrouter",
        name: "OpenRouter 网关",
        category: "gateway",
        description: "聚合全球主流模型 · 支持拉取 /v1/models",
        baseUrl: "https://openrouter.ai/api",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-or-v1-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "openrouter-chat", image: "openai-image" },
    },
    {
        id: "siliconflow",
        name: "硅基流动 SiliconFlow",
        category: "gateway",
        description: "国内高速开源与商业聚合 · 支持拉取 /v1/models",
        baseUrl: "https://api.siliconflow.cn",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "siliconflow-chat", image: "openai-image" },
    },
    {
        id: "newapi",
        name: "NewAPI / OneAPI 聚合站",
        category: "gateway",
        description: "兼容自有中转网关 · 支持同步模型目录",
        baseUrl: "",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "sk-...",
        supportsFetchModels: true,
        defaultProtocols: { text: "newapi-chat", image: "openai-image", video: "newapi-channel-1", audio: "openai-audio" },
    },
    {
        id: "fal",
        name: "fal.ai 队列网关",
        category: "gateway",
        description: "海量图片与视频队列模型（自动 Key 鉴权）",
        baseUrl: "https://queue.fal.run",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "fal.ai Key",
        supportsFetchModels: false,
        defaultProtocols: { image: "fal-queue-image", video: "fal-queue-video" },
    },
    {
        id: "ollama",
        name: "Ollama 本地推理",
        category: "gateway",
        description: "本机/内网模型服务 · 免密钥直连",
        baseUrl: "http://127.0.0.1:11434",
        apiFormat: "openai",
        authMode: "none",
        supportsFetchModels: true,
        defaultProtocols: { text: "ollama-chat" },
    },
    {
        id: "comfyui",
        name: "ComfyUI 工作流",
        category: "gateway",
        description: "绑定系统 Comfy Bridge 安全执行本地或云端工作流",
        baseUrl: "http://127.0.0.1:8188",
        apiFormat: "openai",
        authMode: "bridge",
        supportsFetchModels: false,
        defaultProtocols: { video: "autodl-comfyui" },
    },
    // 自定义
    {
        id: "custom",
        name: "自定义渠道",
        category: "custom",
        description: "手动填写任意 OpenAI / Gemini / 私有网关地址与凭据",
        baseUrl: "",
        apiFormat: "openai",
        authMode: "apikey",
        keyPlaceholder: "可选：留空即免密钥创建",
        supportsFetchModels: true,
        defaultProtocols: { text: "chat-completion", image: "openai-image", video: "newapi", audio: "openai-audio" },
    },
];

const VENDOR_KEYWORD_HINTS: ReadonlyArray<{ presetId: string; keywords: string[] }> = [
    { presetId: "dashscope", keywords: ["dashscope", "aliyuncs", "qianwen", "百炼", "通义", "千问", "阿里"] },
    { presetId: "jimeng", keywords: ["visual.volcengineapi.com", "jimeng", "即梦"] },
    { presetId: "volcengine", keywords: ["volces.com", "火山方舟", "豆包"] },
    { presetId: "openai", keywords: ["api.openai.com", "openai"] },
    { presetId: "gemini", keywords: ["googleapis.com", "gemini"] },
    { presetId: "claude", keywords: ["anthropic", "claude"] },
    { presetId: "minimax", keywords: ["minimax", "海螺"] },
    { presetId: "kling", keywords: ["kling", "可灵"] },
    { presetId: "vidu", keywords: ["vidu", "生数"] },
    { presetId: "deepseek", keywords: ["deepseek"] },
    { presetId: "zhipu", keywords: ["bigmodel.cn", "zhipu", "智谱"] },
    { presetId: "kimi", keywords: ["moonshot", "kimi"] },
    { presetId: "flux", keywords: ["bfl.ai", "black forest"] },
    { presetId: "runway", keywords: ["runway"] },
    { presetId: "grok", keywords: ["api.x.ai", "grok", "xai"] },
    { presetId: "hunyuan", keywords: ["hunyuan", "混元"] },
    { presetId: "openrouter", keywords: ["openrouter"] },
    { presetId: "siliconflow", keywords: ["siliconflow", "硅基"] },
    { presetId: "fal", keywords: ["fal.run", "fal.ai"] },
    { presetId: "newapi", keywords: ["newapi", "oneapi"] },
];

/** 根据已有渠道的 baseUrl 或名称反推最匹配的提供商预设（未命中时回退到 custom）。 */
export function matchVendorPresetForChannel(baseUrl?: string, name?: string): ChannelVendorPreset {
    const u = String(baseUrl || "").trim().toLowerCase();
    const n = String(name || "").trim().toLowerCase();
    for (const preset of CHANNEL_VENDOR_PRESETS) {
        if (preset.id === "custom" || !preset.baseUrl || !u) continue;
        try {
            const presetUrl = new URL(preset.baseUrl);
            const hostWithPort = presetUrl.host.toLowerCase();
            if (hostWithPort && u.includes(hostWithPort)) return preset;
        } catch {
            // ignore
        }
    }
    const combined = `${u} ${n}`;
    for (const hint of VENDOR_KEYWORD_HINTS) {
        if (hint.keywords.some((kw) => combined.includes(kw))) {
            const found = CHANNEL_VENDOR_PRESETS.find((item) => item.id === hint.presetId);
            if (found) return found;
        }
    }
    return CHANNEL_VENDOR_PRESETS[CHANNEL_VENDOR_PRESETS.length - 1];
}

/** 根据模型 ID、提供商预设与渠道地址，自动推断模型能力与默认调用协议。 */
export function inferVendorModelDefault(
    modelId: string,
    vendor?: ChannelVendorPreset,
    baseUrl?: string,
): { capability: ChannelModelCapability; protocol: string } {
    const lower = modelId.toLowerCase();
    const lowerUrl = String(baseUrl || "").toLowerCase();
    const isDedicatedVideoFamily = /(seedance|veo|sora|vidu|hailuo|cogvideo|pixverse|pika|luma)/i.test(lower);
    const hasVideoTransition = /(i2v|t2v|img2video|image2video|image-to-video|text2video|video)/i.test(lower);
    const hasImageToken =
        /(image|imagen|wanx|seedream|flux|cogview|dall-e|midjourney|\bmj\b|recraft|ideogram|firefly|stable-image|kolors)/i.test(
            lower,
        );

    let capability: ChannelModelCapability = "text";
    if (isDedicatedVideoFamily) {
        capability = "video";
    } else if (hasImageToken && !hasVideoTransition) {
        capability = "image";
    } else if (/(video|t2v|i2v|runway|gen-?[34]|\bwan[23]|\bkling)/i.test(lower)) {
        capability = "video";
    } else if (/(tts|speech|audio|voice|cosyvoice|whisper)/i.test(lower)) {
        capability = "audio";
    }

    const fallbackProtocols: Record<ChannelModelCapability, string> = {
        text: "chat-completion",
        image: "openai-image",
        video: "newapi",
        audio: "openai-audio",
    };

    if (lowerUrl.includes("qianwenaiapi.com")) {
        if (capability === "image") return { capability, protocol: "qianwenai-maas-image" };
        if (capability === "text") return { capability, protocol: "chat-completion" };
    }
    if (lowerUrl.includes("/compatible-mode") && capability === "text") {
        return { capability, protocol: "chat-completion" };
    }

    const protocol = vendor?.defaultProtocols[capability] || fallbackProtocols[capability];
    return { capability, protocol };
}
