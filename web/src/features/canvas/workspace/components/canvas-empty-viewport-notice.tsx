import { LocateFixed, X } from "lucide-react";

import {
    CANVAS_DOCK_HOVER_CLASS,
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasDockSurface,
    type CanvasColorTheme,
} from "@/shared/lib/canvas-theme";

type CanvasEmptyViewportNoticeProps = {
    colorTheme: CanvasColorTheme;
    onReturnToNearestNode: () => void;
    onDismiss: () => void;
};

/** 当前视口内无节点时的顶部轻浮层提醒：支持一键飞回最近节点或关闭本次提醒。 */
export function CanvasEmptyViewportNotice({
    colorTheme,
    onReturnToNearestNode,
    onDismiss,
}: CanvasEmptyViewportNoticeProps) {
    const surface = canvasDockSurface(colorTheme);
    return (
        <div
            className="pointer-events-auto absolute left-1/2 top-16 z-[45] -translate-x-1/2"
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div
                role="status"
                aria-live="polite"
                className={`flex items-center gap-2 rounded-full border py-1.5 pl-3.5 pr-1.5 text-xs ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={surface}
            >
                <span className="whitespace-nowrap opacity-75">当前视窗没有节点，可快速回到内容区域</span>
                <button
                    type="button"
                    className={`inline-flex h-7 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 text-xs font-medium transition-colors ${CANVAS_DOCK_HOVER_CLASS}`}
                    onClick={onReturnToNearestNode}
                >
                    <LocateFixed className="size-3.5 shrink-0" />
                    <span>返回最近节点</span>
                </button>
                <button
                    type="button"
                    aria-label="关闭提醒"
                    className={`grid size-6 shrink-0 cursor-pointer place-items-center rounded-full opacity-65 transition-opacity hover:opacity-100 ${CANVAS_DOCK_HOVER_CLASS}`}
                    onClick={onDismiss}
                >
                    <X className="size-3.5" />
                </button>
            </div>
        </div>
    );
}
