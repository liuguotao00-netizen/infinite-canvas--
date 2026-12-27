import type { CanvasSubtitleEntry, CanvasSubtitleStyle } from "@/shared/types/canvas";

const SUBTITLE_POSITIONS = new Set<string>(["top", "bottom", "center"]);
const SUBTITLE_ANIMATIONS = new Set<string>(["pop", "wipe", "none"]);
const SRT_TIMESTAMP = /(\d{2,}):(\d{2}):(\d{2}),(\d{3})\s*-->\s*(\d{2,}):(\d{2}):(\d{2}),(\d{3})/;

export const DEFAULT_SUBTITLE_STYLE: CanvasSubtitleStyle = {
    fontSize: 18,
    color: "#ffffff",
    position: "bottom",
    highlightEnabled: true,
    highlightBackgroundColor: "#111111",
    highlightTextColor: "#ffd54a",
    highlightPaddingX: 6,
    highlightPaddingY: 2,
    highlightRadius: 4,
    highlightAnimation: "pop",
    maxCharsPerEntry: 35,
    autoResegment: true,
};

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function nonEmptyString(value: unknown): string | undefined {
    return typeof value === "string" && value.trim() ? value.trim() : undefined;
}

function finiteNumber(value: unknown): number | undefined {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}

function positiveInteger(value: unknown): number | undefined {
    const number = finiteNumber(value);
    return number !== undefined && number >= 1 && Number.isSafeInteger(number) ? number : undefined;
}

function boundedNumber(value: unknown, fallback: number, min: number, max: number) {
    const number = finiteNumber(value);
    return number === undefined ? fallback : Math.min(max, Math.max(min, number));
}

function stringValue(value: unknown, fallback: string) {
    return nonEmptyString(value) ?? fallback;
}

/** 字幕条目规范化：丢弃时间非法/空文本，保留合法顺序与原索引，幂等。 */
export function normalizeSubtitleEntries(value: unknown): CanvasSubtitleEntry[] | undefined {
    if (!Array.isArray(value)) return undefined;
    const entries: CanvasSubtitleEntry[] = [];
    for (const [position, item] of value.entries()) {
        if (!isRecord(item)) continue;
        const startMs = finiteNumber(item.startMs);
        const endMs = finiteNumber(item.endMs);
        const text = typeof item.text === "string" ? item.text.trim() : "";
        if (startMs === undefined || startMs < 0 || endMs === undefined || endMs < startMs || !text) continue;
        entries.push({
            index: positiveInteger(item.index) ?? position + 1,
            startMs,
            endMs,
            text,
        });
    }
    return entries.length ? entries : undefined;
}

/** 字幕样式规范化：枚举回退默认、数值边界收敛、保留未知字段（与既有元数据测试一致）。 */
export function normalizeSubtitleStyle(value: unknown): CanvasSubtitleStyle | undefined {
    if (!isRecord(value)) return undefined;
    const position = typeof value.position === "string" && SUBTITLE_POSITIONS.has(value.position)
        ? (value.position as CanvasSubtitleStyle["position"])
        : DEFAULT_SUBTITLE_STYLE.position;
    const highlightAnimation = typeof value.highlightAnimation === "string" && SUBTITLE_ANIMATIONS.has(value.highlightAnimation)
        ? (value.highlightAnimation as CanvasSubtitleStyle["highlightAnimation"])
        : DEFAULT_SUBTITLE_STYLE.highlightAnimation;
    return {
        fontSize: boundedNumber(value.fontSize, DEFAULT_SUBTITLE_STYLE.fontSize, 1, 240),
        color: stringValue(value.color, DEFAULT_SUBTITLE_STYLE.color),
        position,
        highlightEnabled: typeof value.highlightEnabled === "boolean" ? value.highlightEnabled : DEFAULT_SUBTITLE_STYLE.highlightEnabled,
        highlightBackgroundColor: stringValue(value.highlightBackgroundColor, DEFAULT_SUBTITLE_STYLE.highlightBackgroundColor),
        highlightTextColor: stringValue(value.highlightTextColor, DEFAULT_SUBTITLE_STYLE.highlightTextColor),
        highlightPaddingX: boundedNumber(value.highlightPaddingX, DEFAULT_SUBTITLE_STYLE.highlightPaddingX, 0, 256),
        highlightPaddingY: boundedNumber(value.highlightPaddingY, DEFAULT_SUBTITLE_STYLE.highlightPaddingY, 0, 256),
        highlightRadius: boundedNumber(value.highlightRadius, DEFAULT_SUBTITLE_STYLE.highlightRadius, 0, 256),
        highlightAnimation,
        maxCharsPerEntry: Math.round(boundedNumber(value.maxCharsPerEntry, DEFAULT_SUBTITLE_STYLE.maxCharsPerEntry, 20, 60)),
        autoResegment: typeof value.autoResegment === "boolean" ? value.autoResegment : DEFAULT_SUBTITLE_STYLE.autoResegment,
    };
}

function parseTimestamp(match: RegExpMatchArray, offset: number): number | undefined {
    const hours = Number(match[offset]);
    const minutes = Number(match[offset + 1]);
    const seconds = Number(match[offset + 2]);
    const milliseconds = Number(match[offset + 3]);
    if (![hours, minutes, seconds, milliseconds].every(Number.isFinite)) return undefined;
    if (minutes > 59 || seconds > 59) return undefined;
    return hours * 3_600_000 + minutes * 60_000 + seconds * 1000 + milliseconds;
}

/** 解析 SRT：支持 BOM、CRLF、多行字幕与无序号块；非法条目跳过，输出规范化条目。 */
export function parseSrt(content: string): CanvasSubtitleEntry[] {
    const text = content.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n").trim();
    if (!text) return [];
    const entries: CanvasSubtitleEntry[] = [];
    for (const block of text.split(/\n\s*\n/)) {
        const lines = block.split("\n");
        while (lines.length && !lines[0].trim()) lines.shift();
        while (lines.length && !lines[lines.length - 1].trim()) lines.pop();
        if (lines.length < 2) continue;
        let index = entries.length + 1;
        let timestampLineIndex = 0;
        if (/^\d+$/.test(lines[0].trim())) {
            index = Number(lines[0].trim());
            timestampLineIndex = 1;
        }
        if (timestampLineIndex >= lines.length) continue;
        const match = lines[timestampLineIndex].match(SRT_TIMESTAMP);
        if (!match) continue;
        const startMs = parseTimestamp(match, 1);
        const endMs = parseTimestamp(match, 5);
        const textContent = lines.slice(timestampLineIndex + 1).join("\n").trim();
        if (startMs === undefined || endMs === undefined || endMs < startMs || !textContent) continue;
        entries.push({ index, startMs, endMs, text: textContent });
    }
    return entries;
}

function formatSrtTimestamp(ms: number) {
    const safe = Math.max(0, Math.round(Number.isFinite(ms) ? ms : 0));
    const hours = Math.floor(safe / 3_600_000);
    const minutes = Math.floor((safe % 3_600_000) / 60_000);
    const seconds = Math.floor((safe % 60_000) / 1000);
    const milliseconds = safe % 1000;
    return `${String(hours).padStart(2, "0")}:${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")},${String(milliseconds).padStart(3, "0")}`;
}

/** 序列化 SRT：规范化过滤后按顺序重编 1..N，保证下载文件为标准 UTF-8 字幕。 */
export function serializeSrt(entries: readonly CanvasSubtitleEntry[]): string {
    const normalized = normalizeSubtitleEntries(entries);
    if (!normalized?.length) return "";
    return `${normalized.map((entry, position) => `${position + 1}\n${formatSrtTimestamp(entry.startMs)} --> ${formatSrtTimestamp(entry.endMs)}\n${entry.text}`).join("\n\n")}\n`;
}

/** 播放叠加层：按当前播放时间找到唯一激活字幕；无有效数据时返回 undefined，不伪造字幕。 */
export function subtitleActiveEntry(entries: readonly CanvasSubtitleEntry[] | undefined, timeMs: number): CanvasSubtitleEntry | undefined {
    if (!entries?.length || !Number.isFinite(timeMs)) return undefined;
    return entries.find((entry) => entry.text.trim() && timeMs >= entry.startMs && timeMs < entry.endMs);
}

/** 样式映射为叠加层内联样式（无 DOM/React 依赖），样式统一由领域层解释。 */
export function subtitleOverlayStyles(style: CanvasSubtitleStyle) {
    const container: Record<string, string | number> = { left: 0, right: 0, paddingLeft: "4%", paddingRight: "4%" };
    if (style.position === "top") container.top = "6%";
    else if (style.position === "center") {
        container.top = "50%";
        container.transform = "translateY(-50%)";
    } else container.bottom = "8%";
    return {
        container,
        text: {
            fontSize: style.fontSize,
            lineHeight: 1.4,
            color: style.color,
            textShadow: "0 1px 3px rgba(0, 0, 0, 0.9)",
        },
        highlight: {
            backgroundColor: style.highlightBackgroundColor,
            color: style.highlightTextColor,
            borderRadius: style.highlightRadius,
            padding: `${style.highlightPaddingY}px ${style.highlightPaddingX}px`,
        },
    };
}

export function subtitleDownloadFileName(title?: string) {
    const name = (title || "字幕").replace(/[\\/:*?"<>|]+/g, "-").trim() || "字幕";
    return `${name}.srt`;
}
