import type { CanvasColorGrade } from "@/shared/types/canvas";

export const DEFAULT_COLOR_GRADE: CanvasColorGrade = {
    brightness: 100,
    contrast: 100,
    saturate: 100,
    hueRotate: 0,
};

function clampNumber(value: unknown, min: number, max: number, fallback: number): number {
    if (typeof value !== "number" || !Number.isFinite(value)) return fallback;
    return Math.max(min, Math.min(max, Math.round(value)));
}

export function normalizeColorGrade(value: unknown): CanvasColorGrade {
    const raw = value && typeof value === "object" ? (value as Partial<CanvasColorGrade>) : {};
    return {
        brightness: clampNumber(raw.brightness, 0, 200, DEFAULT_COLOR_GRADE.brightness),
        contrast: clampNumber(raw.contrast, 0, 200, DEFAULT_COLOR_GRADE.contrast),
        saturate: clampNumber(raw.saturate, 0, 200, DEFAULT_COLOR_GRADE.saturate),
        hueRotate: clampNumber(raw.hueRotate, -180, 180, DEFAULT_COLOR_GRADE.hueRotate),
    };
}

export function isNeutralColorGrade(grade: CanvasColorGrade): boolean {
    return (
        grade.brightness === DEFAULT_COLOR_GRADE.brightness &&
        grade.contrast === DEFAULT_COLOR_GRADE.contrast &&
        grade.saturate === DEFAULT_COLOR_GRADE.saturate &&
        grade.hueRotate === DEFAULT_COLOR_GRADE.hueRotate
    );
}

/**
 * 预览（img 的 CSS filter）与生成烘焙（canvas 的 ctx.filter）共用同一表达式，
 * 保证所见即所得。
 */
export function colorGradeCssFilter(grade: CanvasColorGrade): string {
    return `brightness(${grade.brightness}%) contrast(${grade.contrast}%) saturate(${grade.saturate}%) hue-rotate(${grade.hueRotate}deg)`;
}
