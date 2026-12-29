import { FileImage, Film, Music2, UploadCloud } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes, type CanvasColorTheme } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type CanvasFileDropOverlayProps = {
    active: boolean;
    colorTheme?: CanvasColorTheme;
};

/**
 * 全屏拖拽文件上传引导蒙层：
 * 仅在外部本地文件拖入画布边界时出现，`pointer-events-none` 不截获原生 drop 事件。
 */
export function CanvasFileDropOverlay({ active, colorTheme: suppliedTheme }: CanvasFileDropOverlayProps) {
    const storeTheme = useThemeStore((state) => state.theme);
    const colorTheme = suppliedTheme ?? storeTheme;
    const dark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];

    if (!active) return null;

    const surfaceBg = dark ? "rgba(18, 18, 22, 0.78)" : "rgba(248, 250, 252, 0.80)";
    const cardBg = dark ? "rgba(32, 32, 38, 0.84)" : "rgba(255, 255, 255, 0.88)";
    const ringColor = dark ? "rgba(255, 255, 255, 0.24)" : "rgba(24, 24, 27, 0.20)";
    const gridColor = dark ? "rgba(255, 255, 255, 0.06)" : "rgba(24, 24, 27, 0.06)";

    return (
        <div
            data-canvas-no-zoom
            data-canvas-file-drop-overlay
            aria-live="polite"
            className={`pointer-events-none absolute inset-3 z-[75] grid place-items-center overflow-hidden rounded-3xl border transition-opacity duration-150 ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                background: surfaceBg,
                borderColor: ringColor,
                color: theme.node.text,
                boxShadow: dark
                    ? "inset 0 0 0 1px rgba(255,255,255,0.08), 0 30px 90px rgba(0,0,0,0.45)"
                    : "inset 0 0 0 1px rgba(24,24,27,0.05), 0 24px 80px rgba(15,15,20,0.14)",
            }}
        >
            <div
                aria-hidden="true"
                className="absolute inset-0"
                style={{
                    backgroundImage: `linear-gradient(${gridColor} 1px, transparent 1px), linear-gradient(90deg, ${gridColor} 1px, transparent 1px)`,
                    backgroundSize: "32px 32px",
                }}
            />
            <div className="relative flex w-[min(460px,calc(100vw-48px))] flex-col items-center px-8 py-10 text-center">
                <div className="relative mb-8 h-32 w-44">
                    <div
                        className="absolute inset-0 -translate-x-5 translate-y-2.5 -rotate-6 rounded-2xl border backdrop-blur-xl"
                        style={{ background: cardBg, borderColor: theme.toolbar.border }}
                    />
                    <div
                        className="absolute inset-0 translate-x-5 translate-y-2.5 rotate-6 rounded-2xl border backdrop-blur-xl"
                        style={{ background: cardBg, borderColor: theme.toolbar.border }}
                    />
                    <div
                        className="absolute inset-0 grid -translate-y-2 scale-[1.03] place-items-center rounded-2xl border shadow-2xl"
                        style={{
                            background: theme.node.panel,
                            borderColor: ringColor,
                        }}
                    >
                        <UploadCloud className="size-10" style={{ color: theme.node.activeStroke }} />
                    </div>
                </div>
                <h2 className="text-xl font-semibold tracking-tight">松开鼠标导入到画布</h2>
                <p className="mt-2 text-sm leading-6" style={{ color: theme.node.muted }}>
                    支持直接拖入单个或多个本地媒体文件，将在松手位置自动创建节点
                </p>
                <div className="mt-6 flex flex-wrap items-center justify-center gap-2 text-xs font-medium" style={{ color: theme.node.muted }}>
                    <span
                        className="inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5"
                        style={{ borderColor: theme.toolbar.border, background: cardBg }}
                    >
                        <FileImage className="size-3.5" />
                        图片
                    </span>
                    <span
                        className="inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5"
                        style={{ borderColor: theme.toolbar.border, background: cardBg }}
                    >
                        <Film className="size-3.5" />
                        视频
                    </span>
                    <span
                        className="inline-flex items-center gap-1.5 rounded-full border px-3 py-1.5"
                        style={{ borderColor: theme.toolbar.border, background: cardBg }}
                    >
                        <Music2 className="size-3.5" />
                        音频
                    </span>
                </div>
            </div>
        </div>
    );
}
