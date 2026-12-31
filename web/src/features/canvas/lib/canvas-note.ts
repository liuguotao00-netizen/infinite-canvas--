import {
    CanvasNodeType,
    type CanvasGroupAccentColor,
    type CanvasNodeData,
    type CanvasNodeOfType,
} from "@/shared/types/canvas";

/** 便笺默认语义配色（暖黄纸感）。 */
export const DEFAULT_NOTE_ACCENT_COLOR: CanvasGroupAccentColor = "amber";

/** 便笺默认字号（px）。 */
export const DEFAULT_NOTE_FONT_SIZE = 15;

/** 便笺工具条 4 档字号选项（小 / 中 / 大 / 标题）。 */
export const CANVAS_NOTE_FONT_SIZE_OPTIONS: ReadonlyArray<{ label: string; value: number }> = [
    { label: "小", value: 13 },
    { label: "中", value: 15 },
    { label: "大", value: 18 },
    { label: "标题", value: 22 },
];

/** 便笺 7 色语义顺序（暖黄置首，方便默认批注）。 */
export const CANVAS_NOTE_ACCENT_ORDER: readonly CanvasGroupAccentColor[] = [
    "amber",
    "green",
    "blue",
    "rose",
    "violet",
    "teal",
    "slate",
];

type CanvasNotePalette = {
    surface: string;
    headerBg: string;
    border: string;
    accentBar: string;
    text: string;
    muted: string;
    dot: string;
    label: string;
};

const CANVAS_NOTE_PALETTES: Record<CanvasGroupAccentColor, { label: string; dot: string; light: Omit<CanvasNotePalette, "label" | "dot">; dark: Omit<CanvasNotePalette, "label" | "dot"> }> = {
    amber: {
        label: "暖黄",
        dot: "#eab308",
        light: {
            surface: "#fef9db",
            headerBg: "rgba(217, 119, 6, 0.08)",
            border: "rgba(180, 130, 20, 0.28)",
            accentBar: "#eab308",
            text: "#3f3210",
            muted: "#8a7128",
        },
        dark: {
            surface: "#2d2817",
            headerBg: "rgba(250, 204, 21, 0.10)",
            border: "rgba(250, 204, 21, 0.26)",
            accentBar: "#facc15",
            text: "#fef3c7",
            muted: "#cbb575",
        },
    },
    green: {
        label: "薄荷",
        dot: "#22c55e",
        light: {
            surface: "#ecfdf3",
            headerBg: "rgba(22, 163, 74, 0.08)",
            border: "rgba(22, 163, 74, 0.25)",
            accentBar: "#22c55e",
            text: "#143523",
            muted: "#4d7c60",
        },
        dark: {
            surface: "#172920",
            headerBg: "rgba(74, 222, 128, 0.10)",
            border: "rgba(74, 222, 128, 0.24)",
            accentBar: "#4ade80",
            text: "#dcfce7",
            muted: "#86b89a",
        },
    },
    blue: {
        label: "雾蓝",
        dot: "#3b82f6",
        light: {
            surface: "#eff6ff",
            headerBg: "rgba(37, 99, 235, 0.08)",
            border: "rgba(59, 130, 246, 0.26)",
            accentBar: "#3b82f6",
            text: "#172c54",
            muted: "#5472a8",
        },
        dark: {
            surface: "#182336",
            headerBg: "rgba(96, 165, 250, 0.11)",
            border: "rgba(96, 165, 250, 0.26)",
            accentBar: "#60a5fa",
            text: "#dbeafe",
            muted: "#8eaad6",
        },
    },
    rose: {
        label: "浅粉",
        dot: "#f43f5e",
        light: {
            surface: "#fff1f3",
            headerBg: "rgba(225, 29, 72, 0.08)",
            border: "rgba(244, 63, 94, 0.25)",
            accentBar: "#f43f5e",
            text: "#4c1524",
            muted: "#9d5367",
        },
        dark: {
            surface: "#2d1a21",
            headerBg: "rgba(251, 113, 133, 0.11)",
            border: "rgba(251, 113, 133, 0.26)",
            accentBar: "#fb7185",
            text: "#ffe4e6",
            muted: "#ce919f",
        },
    },
    violet: {
        label: "丁香",
        dot: "#8b5cf6",
        light: {
            surface: "#f5f3ff",
            headerBg: "rgba(124, 58, 237, 0.08)",
            border: "rgba(139, 92, 246, 0.25)",
            accentBar: "#8b5cf6",
            text: "#2e1a59",
            muted: "#725ba5",
        },
        dark: {
            surface: "#231d35",
            headerBg: "rgba(167, 139, 250, 0.11)",
            border: "rgba(167, 139, 250, 0.26)",
            accentBar: "#a78bfa",
            text: "#ede9fe",
            muted: "#aba0cc",
        },
    },
    teal: {
        label: "青色",
        dot: "#14b8a6",
        light: {
            surface: "#f0fdfa",
            headerBg: "rgba(13, 148, 136, 0.08)",
            border: "rgba(20, 184, 166, 0.25)",
            accentBar: "#14b8a6",
            text: "#123836",
            muted: "#4d7d7a",
        },
        dark: {
            surface: "#152a29",
            headerBg: "rgba(45, 212, 191, 0.10)",
            border: "rgba(45, 212, 191, 0.25)",
            accentBar: "#2dd4bf",
            text: "#ccfbf1",
            muted: "#84b9b3",
        },
    },
    slate: {
        label: "极简灰",
        dot: "#64748b",
        light: {
            surface: "#f4f4f5",
            headerBg: "rgba(82, 82, 91, 0.07)",
            border: "rgba(113, 113, 122, 0.24)",
            accentBar: "#71717a",
            text: "#27272a",
            muted: "#71717a",
        },
        dark: {
            surface: "#232327",
            headerBg: "rgba(161, 161, 170, 0.10)",
            border: "rgba(161, 161, 170, 0.24)",
            accentBar: "#a1a1aa",
            text: "#f4f4f5",
            muted: "#a1a1aa",
        },
    },
};

/** 规范化便笺配色（缺失或非法时回退暖黄 amber）。 */
export function normalizeNoteAccentColor(color?: CanvasGroupAccentColor | string): CanvasGroupAccentColor {
    if (color && color in CANVAS_NOTE_PALETTES) {
        return color as CanvasGroupAccentColor;
    }
    return DEFAULT_NOTE_ACCENT_COLOR;
}

/** 规范化便笺字号（夹在 11..64px 之间）。 */
export function normalizeNoteFontSize(fontSize?: number): number {
    if (typeof fontSize !== "number" || !Number.isFinite(fontSize) || fontSize <= 0) {
        return DEFAULT_NOTE_FONT_SIZE;
    }
    return Math.max(11, Math.min(64, Math.round(fontSize)));
}

/** 解析便笺在浅/深色主题下的纸感视觉令牌。 */
export function resolveCanvasNotePalette(
    accentColor: CanvasGroupAccentColor | undefined,
    mode: "light" | "dark",
): CanvasNotePalette {
    const key = normalizeNoteAccentColor(accentColor);
    const entry = CANVAS_NOTE_PALETTES[key];
    return {
        label: entry.label,
        dot: entry.dot,
        ...(mode === "dark" ? entry.dark : entry.light),
    };
}

/**
 * 将便笺节点无损原地升级为可连线、可参与生成的普通文本节点：
 * - 保留节点 ID、坐标、标题（若未手动改名则由「便笺」转为「文本」）、正文与字号；
 * - 尺寸平滑扩展至不小于文本节点默认 340×240，清理便笺专属 accentColor。
 */
export function convertNoteToTextNode(node: CanvasNodeData): CanvasNodeOfType<CanvasNodeType.Text> {
    const nextTitle = !node.metadata?.manualTitle && (!node.title || node.title === "便笺") ? "文本" : node.title;
    const { accentColor: _removedAccent, ...restMeta } = node.metadata ?? {};
    return {
        ...node,
        type: CanvasNodeType.Text,
        title: nextTitle,
        width: Math.max(node.width, 340),
        height: Math.max(node.height, 240),
        metadata: {
            ...restMeta,
            status: "idle",
            content: typeof node.metadata?.content === "string" ? node.metadata.content : "",
            fontSize: normalizeNoteFontSize(node.metadata?.fontSize),
        },
    };
}
