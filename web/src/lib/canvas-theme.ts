export type CanvasColorTheme = "light" | "dark";
export type CanvasBackgroundMode = "dots" | "lines" | "blank";

/** 画布主题：黑白灰中性色，不含暖棕/纸感。 */
export const canvasThemes = {
    light: {
        canvas: {
            background: "#ffffff",
            dot: "rgba(63,63,70,.48)",
            line: "rgba(63,63,70,.22)",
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
            glass: "rgba(255,255,255,.56)",
            glassBorder: "rgba(228,228,231,.64)",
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
            dot: "rgba(244,244,245,.42)",
            line: "rgba(244,244,245,.20)",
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
            glass: "rgba(24,24,27,.52)",
            glassBorder: "rgba(63,63,70,.6)",
            border: "#3f3f46",
            item: "#d4d4d8",
            itemHover: "#27272a",
            activeBg: "#3f3f46",
            activeText: "#f4f4f5",
        },
    },
} as const;

export type CanvasTheme = (typeof canvasThemes)[CanvasColorTheme];

export const CANVAS_LIQUID_GLASS_FILTER_ID = "canvas-liquid-glass";

/** 液态玻璃：SVG 位移折射 + 模糊/饱和，不支持 url() 时回退到 backdrop-blur-xl saturate-150 */
export const CANVAS_GLASS_BACKDROP_CLASS = "canvas-liquid-refract backdrop-blur-xl saturate-150";

/** 左侧导航 / 底部工具条共用外壳（配合 canvasDockSurface） */
export const CANVAS_FLOATING_DOCK_SHELL_CLASS = `rounded-full border p-1 ${CANVAS_GLASS_BACKDROP_CLASS}`;

/** 浮层 dock 内部按钮的 hover / 激活态（沿用影册 tonal hover） */
export const CANVAS_DOCK_HOVER_CLASS = "transition-colors hover:bg-[rgb(24_24_27/0.085)] dark:hover:bg-[rgb(255_255_255/0.1)]";

/** 底部/左侧紧凑控件按钮：30px 圆形、tonal hover、细线图标 */
export const CANVAS_DOCK_BUTTON_CLASS = `grid h-[30px] w-[30px] shrink-0 place-items-center rounded-full [&_svg]:stroke-[1.75] ${CANVAS_DOCK_HOVER_CLASS}`;

/** 玻璃表面的高光内描边：上沿更亮、下沿和四周更弱，模拟液态玻璃折射的镜面反光 */
function glassInsetHighlight(colorTheme: CanvasColorTheme) {
    return colorTheme === "dark"
        ? "inset 0 1px 0 rgba(255,255,255,.22), inset 0 -1px 0 rgba(255,255,255,.05), inset 0 0 0 1px rgba(255,255,255,.08)"
        : "inset 0 1px 0 rgba(255,255,255,.9), inset 0 -1px 0 rgba(255,255,255,.3), inset 0 0 0 1px rgba(255,255,255,.4)";
}

/** 玻璃表面的斜向光泽渐变层，叠在 toolbar.glass 底色之上 */
function glassSheen(colorTheme: CanvasColorTheme) {
    return colorTheme === "dark"
        ? "linear-gradient(135deg, rgba(255,255,255,.14) 0%, rgba(255,255,255,.02) 34%, rgba(255,255,255,.08) 68%, rgba(255,255,255,.01) 100%)"
        : "linear-gradient(135deg, rgba(255,255,255,.62) 0%, rgba(255,255,255,.14) 34%, rgba(255,255,255,.34) 68%, rgba(255,255,255,.05) 100%)";
}

export function canvasDockActiveStyle(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        background: colorTheme === "dark" ? "rgb(255 255 255 / 0.1)" : "rgb(24 24 27 / 0.085)",
        color: theme.node.text,
    };
}

/** 浮层 dock 使用影册式轻阴影，而非大范围投影 */
export function canvasDockSurface(colorTheme: CanvasColorTheme) {
    return {
        ...canvasGlassSurface(colorTheme),
        boxShadow:
            (colorTheme === "dark" ? "0 1px 2px rgba(0,0,0,.32), 0 2px 8px rgba(0,0,0,.2)" : "0 1px 2px rgba(20,20,32,.08), 0 2px 10px rgba(20,20,32,.06)") +
            ", " +
            glassInsetHighlight(colorTheme),
    };
}

/** 菜单 / 弹层内联样式（需配合 CANVAS_GLASS_BACKDROP_CLASS） */
export function canvasGlassChrome(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        background: theme.toolbar.glass,
        backgroundImage: glassSheen(colorTheme),
        borderColor: theme.toolbar.glassBorder,
    };
}

export function canvasGlassSurface(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        ...canvasGlassChrome(colorTheme),
        color: theme.toolbar.item,
        boxShadow:
            (colorTheme === "dark" ? "0 18px 45px rgba(0,0,0,.32)" : "0 16px 40px rgba(24,24,27,.12)") + ", " + glassInsetHighlight(colorTheme),
    };
}

export function canvasGlassPanelSurface(colorTheme: CanvasColorTheme) {
    const theme = canvasThemes[colorTheme];
    return {
        ...canvasGlassChrome(colorTheme),
        color: theme.node.text,
        boxShadow:
            (colorTheme === "dark" ? "0 18px 54px rgba(0,0,0,.36)" : "0 18px 54px rgba(24,24,27,.14)") + ", " + glassInsetHighlight(colorTheme),
    };
}

/** antd Popover 等内联容器用：半透明底 + 高斯模糊 */
export function canvasGlassOverlayStyle(colorTheme: CanvasColorTheme) {
    return {
        ...canvasGlassChrome(colorTheme),
        backdropFilter: "blur(20px) saturate(1.5)",
    };
}
