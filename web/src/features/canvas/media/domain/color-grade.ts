import type { CanvasColorGrade } from "@/shared/types/canvas";

export const DEFAULT_COLOR_GRADE: CanvasColorGrade = {
    brightness: 100,
    contrast: 100,
    saturate: 100,
    hueRotate: 0,
    sepia: 0,
};

type CanvasColorGradePreset = {
    id: string;
    label: string;
    grade: Omit<CanvasColorGrade, "presetId">;
};

/** 影视级轻量调色预设（单源定义，纯 CSS filter 预览与下游烘焙 100% 一致）。 */
export const COLOR_GRADE_PRESETS: readonly CanvasColorGradePreset[] = [
    { id: "neutral", label: "原片", grade: { brightness: 100, contrast: 100, saturate: 100, hueRotate: 0, sepia: 0 } },
    { id: "teal-orange", label: "电影青橙", grade: { brightness: 102, contrast: 118, saturate: 116, hueRotate: -8, sepia: 12 } },
    { id: "warm-film", label: "胶片暖调", grade: { brightness: 104, contrast: 108, saturate: 92, hueRotate: -4, sepia: 28 } },
    { id: "noir-bw", label: "黑白高反差", grade: { brightness: 100, contrast: 138, saturate: 0, hueRotate: 0, sepia: 0 } },
    { id: "fresh-jp", label: "日系清透", grade: { brightness: 110, contrast: 92, saturate: 88, hueRotate: 4, sepia: 6 } },
    { id: "moody-dark", label: "暗调悬疑", grade: { brightness: 86, contrast: 126, saturate: 78, hueRotate: 12, sepia: 8 } },
] as const;

function clampNumber(value: unknown, min: number, max: number, fallback: number): number {
    if (typeof value !== "number" || !Number.isFinite(value)) return fallback;
    return Math.max(min, Math.min(max, Math.round(value)));
}

export function normalizeColorGrade(value: unknown): CanvasColorGrade {
    const raw = value && typeof value === "object" ? (value as Partial<CanvasColorGrade>) : {};
    const sepia = clampNumber(raw.sepia, 0, 100, 0);
    return {
        brightness: clampNumber(raw.brightness, 0, 200, DEFAULT_COLOR_GRADE.brightness),
        contrast: clampNumber(raw.contrast, 0, 200, DEFAULT_COLOR_GRADE.contrast),
        saturate: clampNumber(raw.saturate, 0, 200, DEFAULT_COLOR_GRADE.saturate),
        hueRotate: clampNumber(raw.hueRotate, -180, 180, DEFAULT_COLOR_GRADE.hueRotate),
        ...(sepia > 0 ? { sepia } : {}),
        ...(typeof raw.presetId === "string" && raw.presetId.trim() ? { presetId: raw.presetId.trim() } : {}),
    };
}

export function isNeutralColorGrade(grade: CanvasColorGrade): boolean {
    return (
        grade.brightness === DEFAULT_COLOR_GRADE.brightness &&
        grade.contrast === DEFAULT_COLOR_GRADE.contrast &&
        grade.saturate === DEFAULT_COLOR_GRADE.saturate &&
        grade.hueRotate === DEFAULT_COLOR_GRADE.hueRotate &&
        (grade.sepia ?? 0) === 0
    );
}

/**
 * 预览（img 的 CSS filter）与生成烘焙（canvas 的 ctx.filter）共用同一表达式，
 * 保证所见即所得。
 */
export function colorGradeCssFilter(grade: CanvasColorGrade): string {
    const base = `brightness(${grade.brightness}%) contrast(${grade.contrast}%) saturate(${grade.saturate}%) hue-rotate(${grade.hueRotate}deg)`;
    const sepia = clampNumber(grade.sepia, 0, 100, 0);
    return sepia > 0 ? `${base} sepia(${sepia}%)` : base;
}
