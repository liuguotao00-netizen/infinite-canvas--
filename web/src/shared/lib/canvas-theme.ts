export type CanvasColorTheme = "light" | "dark";
export type CanvasBackgroundMode = "dots" | "lines" | "blank";

/** 画布主题：黑白灰中性色，不含暖棕/纸感。 */
export const canvasThemes = {
    light: {
        canvas: {
            background: "#ffffff",
            dot: "rgba(63,63,70,.20)",
            line: "rgba(63,63,70,.10)",
            selectionStroke: "#18181b",
            selectionFill: "rgba(24,24,27,.06)",
        },
        node: {
            label: "#52525b",
            fill: "#f8f9fc",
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
            glass: "rgba(255,255,255,.48)",
            glassBorder: "rgba(255,255,255,.62)",
            border: "#e4e4e7",
            item: "#52525b",
            itemHover: "rgba(0,0,0,.04)",
            activeBg: "#f4f4f5",
            activeText: "#27272a",
        },
    },
    dark: {
        canvas: {
            background: "#09090b",
            dot: "rgba(244,244,245,.20)",
            line: "rgba(244,244,245,.10)",
            selectionStroke: "#fafafa",
            selectionFill: "rgba(250,250,250,.10)",
        },
        node: {
            label: "#d4d4d8",
            fill: "#16161a",
            panel: "#16161a",
            stroke: "rgba(255,255,255,0.10)",
            activeStroke: "#fafafa",
            placeholder: "#a1a1aa",
            text: "#f4f4f5",
            muted: "#a1a1aa",
            faint: "#71717a",
        },
        toolbar: {
            panel: "rgba(22,22,26,.96)",
            glass: "rgba(22,22,26,.82)",
            glassBorder: "rgba(255,255,255,.12)",
            border: "rgba(255,255,255,.08)",
            item: "#d4d4d8",
            itemHover: "rgba(255,255,255,.06)",
            activeBg: "#3f3f46",
            activeText: "#f4f4f5",
        },
    },
} as const;

export type CanvasTheme = (typeof canvasThemes)[CanvasColorTheme];

/** 保留 ID，供可选 SVG 滤镜；默认磨砂材质不再叠加位移折射 */
export const CANVAS_LIQUID_GLASS_FILTER_ID = "canvas-liquid-glass";

/** 画布浮层磨砂背景（配合 globals `.canvas-glass-material`） */
export const CANVAS_GLASS_BACKDROP_CLASS = "canvas-glass-material";

/** 与主材质相同链；节点紧凑浮层可用此类名单独调低模糊 */
export const CANVAS_GLASS_FROSTED_CLASS = "canvas-glass-compact";

/** 左侧导航 / 底部工具条共用外壳（配合 canvasDockSurface） */
export const CANVAS_FLOATING_DOCK_SHELL_CLASS = `rounded-full border p-1 ${CANVAS_GLASS_FROSTED_CLASS}`;

/** 浮层 dock 共用轻量悬停反馈。 */
export const CANVAS_DOCK_HOVER_CLASS = "transition-colors duration-150 hover:bg-[rgb(24_24_27/0.055)] dark:hover:bg-[rgb(255_255_255/0.08)] motion-reduce:transition-none [.no-motion_&]:transition-none";

/** 底部/左侧紧凑控件按钮：30px 圆形、tonal hover、细线图标 */
export const CANVAS_DOCK_BUTTON_CLASS = `grid h-[30px] w-[30px] shrink-0 place-items-center rounded-full [&_svg]:stroke-[1.75] ${CANVAS_DOCK_HOVER_CLASS}`;

function glassElevationShadow(colorTheme: CanvasColorTheme) {
    return colorTheme === "dark" ? "0 12px 40px rgba(0,0,0,.28)" : "0 6px 28px rgba(15,15,20,.07)";
}

export function canvasDockActiveStyle(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return { background: theme.node.activeStroke, color: theme.node.panel };
}

/** 仅用于紧凑导航和文字工具条，不改变通用面板和助手浮层。 */
function compactChrome(colorTheme: CanvasColorTheme) {
    const dark = colorTheme === "dark";
    return {
        borderColor: dark ? "rgba(255,255,255,.13)" : "rgba(24,24,27,.10)",
        boxShadow: dark ? "0 2px 8px rgba(0,0,0,.22)" : "0 2px 8px rgba(24,24,27,.07)",
    };
}

/** 底部 / 左侧导航比文字工具条更透。 */
export function canvasDockSurface(colorTheme: CanvasColorTheme) {
    return {
        ...compactChrome(colorTheme),
        background: `${canvasAmbientColorMask(colorTheme)} ${colorTheme === "dark" ? "rgba(22,22,26,.82)" : "rgba(255,255,255,.76)"}`,
        color: canvasThemes[colorTheme].toolbar.item,
    };
}

/** 菜单 / 弹层内联样式（需配合 CANVAS_GLASS_BACKDROP_CLASS） */
function canvasGlassChrome(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        background: `${canvasAmbientColorMask(colorTheme)} ${theme.toolbar.glass}`,
        borderColor: theme.toolbar.glassBorder,
    };
}

export function canvasGlassSurface(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        ...canvasGlassChrome(colorTheme),
        color: theme.toolbar.item,
        boxShadow: glassElevationShadow(colorTheme),
    };
}

export function canvasGlassPanelSurface(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        ...canvasGlassChrome(colorTheme),
        color: theme.node.text,
        boxShadow: glassElevationShadow(colorTheme),
    };
}

/** antd Popover 等内联容器 */
export function canvasGlassOverlayStyle(colorTheme: CanvasColorTheme) {
    return {
        ...canvasGlassChrome(colorTheme),
        backdropFilter: "blur(28px) saturate(1.12)",
    };
}

/** 画布全屏/停靠 Agent 面板与浮层共用的柔和彩色氛围遮罩（克制范围 + 柔和微光，浅/深色自适应）。 */
export function canvasAmbientColorMask(colorTheme: CanvasColorTheme): string {
    return colorTheme === "dark"
        ? [
              "radial-gradient(52% 44% at 14% 8%, rgba(99, 102, 241, 0.08) 0%, transparent 68%)",
              "radial-gradient(48% 40% at 86% 14%, rgba(56, 189, 248, 0.065) 0%, transparent 68%)",
              "radial-gradient(50% 36% at 50% 96%, rgba(236, 72, 153, 0.055) 0%, transparent 68%)",
          ].join(", ")
        : [
              "radial-gradient(52% 44% at 15% 10%, rgba(167, 139, 250, 0.11) 0%, transparent 68%)",
              "radial-gradient(48% 40% at 85% 14%, rgba(125, 211, 252, 0.11) 0%, transparent 68%)",
              "radial-gradient(50% 36% at 50% 96%, rgba(251, 182, 206, 0.095) 0%, transparent 68%)",
          ].join(", ");
}

/** 节点工具条 / 分组菜单 */
export function canvasGlassFrostedSurface(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        ...compactChrome(colorTheme),
        background: `${canvasAmbientColorMask(colorTheme)} ${colorTheme === "dark" ? "rgba(22,22,26,.94)" : "rgba(255,255,255,.92)"}`,
        color: theme.node.text,
        "--canvas-tool-hover": theme.toolbar.itemHover,
    };
}

type CanvasNodeChipTone = {
    color: string;
    background: string;
    borderColor: string;
    hoverBackground: string;
    hoverBorderColor: string;
};

const NODE_CHIP_TONES: Record<"image" | "video" | "audio" | "text" | "other", Record<CanvasColorTheme, CanvasNodeChipTone>> = {
    image: {
        light: {
            color: "#1d4ed8",
            background: "rgba(37, 99, 235, 0.09)",
            borderColor: "rgba(37, 99, 235, 0.24)",
            hoverBackground: "rgba(37, 99, 235, 0.15)",
            hoverBorderColor: "rgba(37, 99, 235, 0.44)",
        },
        dark: {
            color: "#93c5fd",
            background: "rgba(96, 165, 250, 0.14)",
            borderColor: "rgba(96, 165, 250, 0.28)",
            hoverBackground: "rgba(96, 165, 250, 0.22)",
            hoverBorderColor: "rgba(96, 165, 250, 0.48)",
        },
    },
    video: {
        light: {
            color: "#6d28d9",
            background: "rgba(124, 58, 237, 0.09)",
            borderColor: "rgba(124, 58, 237, 0.24)",
            hoverBackground: "rgba(124, 58, 237, 0.15)",
            hoverBorderColor: "rgba(124, 58, 237, 0.44)",
        },
        dark: {
            color: "#c4b5fd",
            background: "rgba(167, 139, 250, 0.15)",
            borderColor: "rgba(167, 139, 250, 0.3)",
            hoverBackground: "rgba(167, 139, 250, 0.23)",
            hoverBorderColor: "rgba(167, 139, 250, 0.5)",
        },
    },
    audio: {
        light: {
            color: "#b45309",
            background: "rgba(217, 119, 6, 0.09)",
            borderColor: "rgba(217, 119, 6, 0.26)",
            hoverBackground: "rgba(217, 119, 6, 0.16)",
            hoverBorderColor: "rgba(217, 119, 6, 0.46)",
        },
        dark: {
            color: "#fcd34d",
            background: "rgba(251, 191, 36, 0.14)",
            borderColor: "rgba(251, 191, 36, 0.28)",
            hoverBackground: "rgba(251, 191, 36, 0.22)",
            hoverBorderColor: "rgba(251, 191, 36, 0.48)",
        },
    },
    text: {
        light: {
            color: "#0f766e",
            background: "rgba(13, 148, 136, 0.09)",
            borderColor: "rgba(13, 148, 136, 0.24)",
            hoverBackground: "rgba(13, 148, 136, 0.15)",
            hoverBorderColor: "rgba(13, 148, 136, 0.44)",
        },
        dark: {
            color: "#5eead4",
            background: "rgba(45, 212, 191, 0.13)",
            borderColor: "rgba(45, 212, 191, 0.28)",
            hoverBackground: "rgba(45, 212, 191, 0.21)",
            hoverBorderColor: "rgba(45, 212, 191, 0.48)",
        },
    },
    other: {
        light: {
            color: "#475569",
            background: "rgba(100, 116, 139, 0.09)",
            borderColor: "rgba(100, 116, 139, 0.24)",
            hoverBackground: "rgba(100, 116, 139, 0.16)",
            hoverBorderColor: "rgba(100, 116, 139, 0.42)",
        },
        dark: {
            color: "#cbd5e1",
            background: "rgba(148, 163, 184, 0.14)",
            borderColor: "rgba(148, 163, 184, 0.28)",
            hoverBackground: "rgba(148, 163, 184, 0.22)",
            hoverBorderColor: "rgba(148, 163, 184, 0.46)",
        },
    },
};

/** 节点芯片语义色表（单源维护，供输入框/气泡 @ 引用芯片与对话定位芯片统一使用）。 */
export function canvasNodeChipTone(kind: string | undefined, colorTheme: CanvasColorTheme): CanvasNodeChipTone {
    const normalized = (kind || "").toLowerCase();
    if (normalized === "image" || normalized === "panorama") return NODE_CHIP_TONES.image[colorTheme];
    if (normalized === "video") return NODE_CHIP_TONES.video[colorTheme];
    if (normalized === "audio") return NODE_CHIP_TONES.audio[colorTheme];
    if (normalized === "text") return NODE_CHIP_TONES.text[colorTheme];
    return NODE_CHIP_TONES.other[colorTheme];
}