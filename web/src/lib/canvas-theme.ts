export type CanvasColorTheme = "light" | "dark";
export type CanvasBackgroundMode = "dots" | "lines" | "blank";

/** 画布主题：黑白灰中性色，不含暖棕/纸感。 */
export const canvasThemes = {
    light: {
        canvas: {
            background: "#ffffff",
            dot: "rgba(63,63,70,.28)",
            line: "rgba(63,63,70,.12)",
            selectionStroke: "#18181b",
            selectionFill: "rgba(24,24,27,.06)",
        },
        node: {
            label: "#52525b",
            fill: "#f4f4f5",
            panel: "#ffffff",
            stroke: "#e4e4e7",
            activeStroke: "#18181b",
            placeholder: "#a1a1aa",
            text: "#27272a",
            muted: "#71717a",
            faint: "#a1a1aa",
        },
        toolbar: {
            panel: "rgba(255,255,255,.96)",
            border: "#e4e4e7",
            item: "#52525b",
            itemHover: "#f4f4f5",
            activeBg: "#f4f4f5",
            activeText: "#27272a",
        },
    },
    dark: {
        canvas: {
            background: "#09090b",
            dot: "rgba(244,244,245,.24)",
            line: "rgba(244,244,245,.10)",
            selectionStroke: "#fafafa",
            selectionFill: "rgba(250,250,250,.10)",
        },
        node: {
            label: "#d4d4d8",
            fill: "#27272a",
            panel: "#18181b",
            stroke: "#3f3f46",
            activeStroke: "#fafafa",
            placeholder: "#a1a1aa",
            text: "#f4f4f5",
            muted: "#d4d4d8",
            faint: "#71717a",
        },
        toolbar: {
            panel: "rgba(24,24,27,.96)",
            border: "#3f3f46",
            item: "#d4d4d8",
            itemHover: "#27272a",
            activeBg: "#3f3f46",
            activeText: "#f4f4f5",
        },
    },
} as const;

export type CanvasTheme = (typeof canvasThemes)[CanvasColorTheme];
