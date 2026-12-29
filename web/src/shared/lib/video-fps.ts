/**
 * 视频帧率档位与模型选项展示文案的唯一权威单源：
 * 收敛全站 `fpsBandForFps`、`FPS_BAND_LABELS`、`THINKING_LABELS` 等多处重复定义。
 */

type VideoFpsBand = "le30" | "le60" | "le120";

const VIDEO_FPS_BANDS: readonly VideoFpsBand[] = ["le30", "le60", "le120"];
const VALID_FPS_BAND_SET: ReadonlySet<string> = new Set<string>(VIDEO_FPS_BANDS);

export const FPS_BAND_LABELS: Record<VideoFpsBand, string> = {
    le30: "≤30fps",
    le60: "≤60fps",
    le120: "≤120fps",
};

export const VIDEO_FPS_BAND_OPTIONS: ReadonlyArray<{ label: string; value: VideoFpsBand }> = VIDEO_FPS_BANDS.map(
    (value) => ({ label: FPS_BAND_LABELS[value], value }),
);

export const THINKING_LABELS: Record<string, string> = {
    off: "关闭 (off)",
    minimal: "极简 (minimal)",
    low: "低 (low)",
    medium: "中 (medium)",
    high: "高 (high)",
    max: "最高 (max)",
};

export function isVideoFpsBand(value: string): value is VideoFpsBand {
    return VALID_FPS_BAND_SET.has(value);
}

/** 将具体输出帧率归类到计费与能力合同统一档位。 */
export function fpsBandForFps(fps: number): VideoFpsBand {
    if (fps <= 30) return "le30";
    if (fps <= 60) return "le60";
    return "le120";
}

/** 解析明确的正整数帧率值（如 `"24"`/`"60"`），档位字符串或非法值返回 `undefined`。 */
export function parseExplicitFps(raw: unknown): number | undefined {
    const text = String(raw ?? "").trim();
    if (!/^\d+$/.test(text)) return undefined;
    const value = Number(text);
    return Number.isSafeInteger(value) && value > 0 ? value : undefined;
}

/** 从帧率或档位字符串解析对应的帧率档位。 */
export function resolveFpsBand(raw: unknown): VideoFpsBand | undefined {
    const text = String(raw ?? "").trim();
    if (!text) return undefined;
    if (isVideoFpsBand(text)) return text;
    const fps = parseExplicitFps(text);
    return fps !== undefined ? fpsBandForFps(fps) : undefined;
}

/** 将用户帧率设置（档位或显式数值）统一转换为报价请求所需的 `{ fps?, fpsBand? }`。 */
export function resolveFpsAndBand(raw: unknown): { fps?: number; fpsBand?: VideoFpsBand } {
    const text = String(raw ?? "").trim();
    if (!text) return {};
    if (isVideoFpsBand(text)) return { fpsBand: text };
    const fps = parseExplicitFps(text);
    if (fps !== undefined) {
        return { fps, fpsBand: fpsBandForFps(fps) };
    }
    return {};
}
