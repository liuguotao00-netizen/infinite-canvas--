import { Eye, Minimize2 } from "lucide-react";

import { CANVAS_DOCK_HOVER_CLASS, CANVAS_GLASS_FROSTED_CLASS, canvasDockSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type CanvasFocusModeBarProps = {
    active: boolean;
    onExit: () => void;
    shortcutHint?: string;
};

/**
 * 专注模式顶部居中悬浮胶囊：
 * 隐藏周边面板后仅保留极简状态指示与退出入口（Shift+Mod+F / Esc）。
 */
export function CanvasFocusModeBar({ active, onExit, shortcutHint = "Shift+Mod+F / Esc" }: CanvasFocusModeBarProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];

    if (!active) return null;

    return (
        <div
            role="status"
            aria-label="专注模式已开启"
            data-canvas-no-zoom
            className={`fixed left-1/2 top-4 z-40 flex -translate-x-1/2 items-center gap-2.5 rounded-full border px-3.5 py-1.5 text-xs ${CANVAS_GLASS_FROSTED_CLASS}`}
            style={canvasDockSurface(colorTheme)}
        >
            <span className="inline-flex items-center gap-1.5 font-medium" style={{ color: theme.node.text }}>
                <Eye className="size-3.5" />
                专注模式
            </span>
            <span
                className="h-3 w-px"
                style={{ background: theme.toolbar.border }}
                aria-hidden="true"
            />
            <button
                type="button"
                onClick={onExit}
                className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ${CANVAS_DOCK_HOVER_CLASS}`}
                style={{ color: theme.node.text }}
            >
                <Minimize2 className="size-3.5" />
                <span>退出专注</span>
                <span className="text-[11px] opacity-65">({shortcutHint})</span>
            </button>
        </div>
    );
}
