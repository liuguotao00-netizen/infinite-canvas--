/** AI 打光编辑器完整参数模型。 */
export type CanvasImageLightingOptions = {
    /** 主光源水平方位角（0° 正前、90° 右侧、180° 正后、270° 左侧）。 */
    azimuth: number;
    /** 主光源垂直俯仰角（-90° 底光 ~ 90° 顶光）。 */
    elevation: number;
    /** 画面整体曝光亮度（0–100，默认 50）。 */
    brightness: number;
    /** 是否叠加主体边缘轮廓光。 */
    rimLight: boolean;
    /** 影视光影风格预设 ID，空串表示不使用预设。 */
    stylePreset: string;
    /** 是否启用智能模式自然语言光影补充描述。 */
    smartMode: boolean;
    /** 主光源色温染色十六进制颜色，`#ffffff` 表示自然白光无染色。 */
    lightColor: string;
};

type LightingPositionPreset = {
    readonly label: string;
    readonly azimuth: number;
    readonly elevation: number;
};

type LightingStylePreset = {
    readonly id: string;
    readonly name: string;
    readonly tagline: string;
    readonly color: string;
    readonly previewImage: string;
    readonly prompt: string;
};

export const DEFAULT_LIGHTING_OPTIONS: CanvasImageLightingOptions = {
    azimuth: 0,
    elevation: 0,
    brightness: 50,
    rimLight: false,
    stylePreset: "",
    smartMode: true,
    lightColor: "#ffffff",
};

/** 6 个标准摄影棚主光源快捷方位。 */
export const LIGHTING_POSITIONS: readonly LightingPositionPreset[] = [
    { label: "左侧", azimuth: 270, elevation: 0 },
    { label: "顶部", azimuth: 0, elevation: 80 },
    { label: "右侧", azimuth: 90, elevation: 0 },
    { label: "前方", azimuth: 0, elevation: 0 },
    { label: "底部", azimuth: 0, elevation: -80 },
    { label: "后方", azimuth: 180, elevation: 0 },
];

/** 8 套影视级光影风格预设：统一采用轻量 WebP 真实光影缩略图（总计 ~52 KB），`color` 仅作加载前底色。 */
export const LIGHTING_STYLE_PRESETS: readonly LightingStylePreset[] = [
    {
        id: "overexposed",
        name: "过曝胶片",
        tagline: "高调柔和日光",
        color: "#d4b896",
        previewImage: "/lighting-presets/overexposed.webp",
        prompt: "overexposed film aesthetic, high-key lighting, washed out highlights, soft diffused light, vintage film look",
    },
    {
        id: "blueBacklight",
        name: "蓝色逆光",
        tagline: "冷蓝轮廓剪影",
        color: "#1a3a5c",
        previewImage: "/lighting-presets/blue-backlight.webp",
        prompt: "dramatic backlighting, blue rim light, cool color temperature, silhouette with colored edges, ethereal atmosphere",
    },
    {
        id: "rembrandt",
        name: "伦勃朗光",
        tagline: "45° 经典明暗",
        color: "#5a3a1a",
        previewImage: "/lighting-presets/rembrandt.webp",
        prompt: "Rembrandt lighting, 45-degree angle key light, dramatic chiaroscuro, painterly shadows, classical portraiture",
    },
    {
        id: "cyberpunk",
        name: "赛博朋克",
        tagline: "青紫霓虹双光",
        color: "#2a0a2a",
        previewImage: "/lighting-presets/cyberpunk.webp",
        prompt: "cyberpunk neon lighting, synthetic glow, futuristic atmosphere, vibrant cyan and magenta neon",
    },
    {
        id: "sunset",
        name: "落日迷幻",
        tagline: "熔金余晖长影",
        color: "#7a3010",
        previewImage: "/lighting-presets/sunset.webp",
        prompt: "golden hour lighting, warm sunset tones, long shadow, romantic atmosphere, Kodachrome colors",
    },
    {
        id: "mysterious",
        name: "神秘暗调",
        tagline: "黑色电影低调",
        color: "#0a0a14",
        previewImage: "/lighting-presets/mysterious.webp",
        prompt: "low-key noir lighting, deep shadows, mysterious mood, film noir style, high contrast cinematic",
    },
    {
        id: "goldenHour",
        name: "黄金时刻",
        tagline: "温暖逆光晕斑",
        color: "#7a5a00",
        previewImage: "/lighting-presets/golden-hour.webp",
        prompt: "golden hour photography, warm soft light, beautiful catchlights, lens flare, magical golden glow",
    },
    {
        id: "nolanGrey",
        name: "诺兰冷灰",
        tagline: "冷峻青灰胶片",
        color: "#1a2a2a",
        previewImage: "/lighting-presets/nolan-grey.webp",
        prompt: "Christopher Nolan cinematography, IMAX quality, desaturated cold palette, teal and grey grading",
    },
];

export const DEFAULT_LIGHTING_PROMPT_TEMPLATE = [
    "{{consistencyPrompt}}",
    "{{presetPrompt}}",
    "{{smartDesc}}",
    "{{lightDirectionPrompt}}",
    "{{brightnessPrompt}}",
    "{{rimLightPrompt}}",
    "{{lightColorPrompt}}",
    "{{lightingMeta}}",
].join(", ");

export const LIGHTING_PROMPT_PLACEHOLDERS: readonly string[] = [
    "{{consistencyPrompt}}",
    "{{presetPrompt}}",
    "{{smartDesc}}",
    "{{lightDirectionPrompt}}",
    "{{brightnessPrompt}}",
    "{{rimLightPrompt}}",
    "{{lightColorPrompt}}",
    "{{lightingMeta}}",
];

const LIGHTING_CONSISTENCY_PROMPT = [
    "this is a lighting-only edit of the reference image: same scene, same people, same action, same clothing, same background, only the lighting changes",
    "the following instructions describe how light falls on the subject, they are not new objects to add to the scene",
    "do not add any lamp, spotlight, light fixture, reflector, softbox, torch, candle, or photography equipment into the image",
    "preserve identity, face, outfit, hairstyle, body pose, and the background layout from the input image",
    "if multiple people are present, preserve the same number of people and their spatial relationship",
    "only change lighting direction, light color, brightness, shadows, contrast, and mood",
].join(", ");

/** 生成 AI 打光结果节点的中文标题摘要。 */
export function buildLightingLabel(options: CanvasImageLightingOptions): string {
    const preset = LIGHTING_STYLE_PRESETS.find((item) => item.id === options.stylePreset);
    const position = LIGHTING_POSITIONS.find((item) => item.azimuth === options.azimuth && item.elevation === options.elevation);
    const parts: string[] = [];
    parts.push(preset?.name || (position ? `主光${position.label}` : `主光 ${options.azimuth}°/${options.elevation}°`));
    if (options.brightness !== 50) parts.push(`亮度 ${options.brightness}%`);
    if (options.rimLight) parts.push("轮廓光");
    if (options.lightColor && options.lightColor.toLowerCase() !== "#ffffff") parts.push(`光色 ${options.lightColor}`);
    return `AI 打光：${parts.join("，")}`;
}

/** 将方位角与俯仰角编译为稳定自然语言光向描述（严禁描述实体灯具以免穿帮）。 */
function buildLightDirectionPrompt(azimuth: number, elevation: number): string {
    const azimuthDegrees = ((azimuth % 360) + 360) % 360;
    if (elevation >= 60) return "strong top-down key light from directly above";
    if (elevation <= -60) return "strong upward uplight from directly below the subject";
    const azimuthName = azimuthDegrees >= 345 || azimuthDegrees <= 15
        ? "coming from the front"
        : azimuthDegrees > 15 && azimuthDegrees < 75
            ? "coming from the front-right at 45 degrees"
            : azimuthDegrees >= 75 && azimuthDegrees <= 105
                ? "coming from the right side, pure side-light"
                : azimuthDegrees > 105 && azimuthDegrees < 165
                    ? "coming from the back-right, creating rim and edge light"
                    : azimuthDegrees >= 165 && azimuthDegrees <= 195
                        ? "coming from directly behind the subject, strong backlight and silhouette"
                        : azimuthDegrees > 195 && azimuthDegrees < 255
                            ? "coming from the back-left, creating rim and edge light"
                            : azimuthDegrees >= 255 && azimuthDegrees <= 285
                                ? "coming from the left side, pure side-light"
                                : "coming from the front-left at 45 degrees";
    const elevationName = elevation >= 30
        ? ", tilted downward from above"
        : elevation <= -30
            ? ", tilted upward from below"
            : "";
    return `main key light ${azimuthName}${elevationName}`;
}

function applyLightingTemplate(template: string, values: Record<string, string>): string {
    return template
        .replace(/\{\{(\w+)\}\}/g, (_match, key: string) => values[key] ?? "")
        .split(",")
        .map((part) => part.trim())
        .filter(Boolean)
        .join(", ");
}

/**
 * 编译最终送入图生图模型的完整打光提示词：
 * 强制保留 `{{consistencyPrompt}}` 主体一致性与防灯具穿帮约束，即使自定义模板遗漏也会自动补齐到开头。
 */
export function buildLightingPrompt(
    options: CanvasImageLightingOptions,
    smartDesc = "",
    promptTemplate = DEFAULT_LIGHTING_PROMPT_TEMPLATE,
): string {
    const presetPrompt = options.stylePreset
        ? LIGHTING_STYLE_PRESETS.find((preset) => preset.id === options.stylePreset)?.prompt ?? ""
        : "";
    const smartDescPrompt = options.smartMode ? smartDesc.trim() : "";
    const brightnessPrompt = options.brightness >= 75
        ? "high-key, bright and well-lit scene, lifted exposure"
        : options.brightness <= 25
            ? "low-key, dim and moody scene, deep shadows, reduced exposure"
            : options.brightness === 50
                ? ""
                : options.brightness > 50
                    ? "slightly brighter exposure"
                    : "slightly darker exposure";
    const rimLightPrompt = options.rimLight ? "add clear rim light and edge highlight along the silhouette" : "";
    const lightColorPrompt = options.lightColor && options.lightColor.toLowerCase() !== "#ffffff"
        ? `key light color temperature tinted toward ${options.lightColor}`
        : "";
    const lightingMeta = `[lighting azimuth:${options.azimuth}° elevation:${options.elevation}° brightness:${options.brightness}%${options.rimLight ? " rim:on" : ""}]`;

    const normalizedTemplate = promptTemplate.trim() || DEFAULT_LIGHTING_PROMPT_TEMPLATE;
    const safeTemplate = normalizedTemplate.includes("{{consistencyPrompt}}")
        ? normalizedTemplate
        : `{{consistencyPrompt}}, ${normalizedTemplate}`;

    return applyLightingTemplate(safeTemplate, {
        consistencyPrompt: LIGHTING_CONSISTENCY_PROMPT,
        presetPrompt,
        smartDesc: smartDescPrompt,
        lightDirectionPrompt: buildLightDirectionPrompt(options.azimuth, options.elevation),
        brightnessPrompt,
        rimLightPrompt,
        lightColorPrompt,
        lightingMeta,
    });
}
