import { useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronUp, CircleAlert, Layers3, LoaderCircle, LocateFixed, RotateCcw, Square, X } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasImageLayerTask } from "../../media/domain/image-layer-task";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

const STAGE_LABELS = {
    planning: "分析图片结构",
    extract: "拆分图层",
} as const;

/** 画布左下角图层拆分后台任务进度卡片：与音视频后台任务风格一致，支持收起、取消、定位与重试。 */
export function CanvasImageLayerTaskPanel({
    task,
    onCancel,
    onRetry,
    onDismiss,
    onView,
}: {
    task: CanvasImageLayerTask;
    onCancel: () => void;
    onRetry: () => void;
    onDismiss: () => void;
    onView: (nodeId: string) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("image-layer-task");
    const [collapsed, setCollapsed] = useState(false);

    useEffect(() => {
        setCollapsed(false);
    }, [task.id, task.status]);

    const cancelling = task.status === "cancelling";
    const running = task.status === "running" || cancelling;
    const succeeded = task.status === "succeeded";
    const failed = task.status === "failed";
    let title = "图层拆分已取消";
    let StatusIcon = Square;
    if (running) {
        title = cancelling ? "正在取消拆分" : "图层拆分中";
        StatusIcon = LoaderCircle;
    } else if (succeeded) {
        title = "图层拆分完成";
        StatusIcon = CheckCircle2;
    } else if (failed) {
        title = "图层拆分未完成";
        StatusIcon = CircleAlert;
    }
    const progress = Math.max(0, Math.min(100, Math.round(task.progress)));
    const stageLabel = task.stage ? STAGE_LABELS[task.stage] : "图层拆分";

    return (
        <section
            data-canvas-no-drag
            data-canvas-no-zoom
            data-canvas-wheel-scroll
            className="pointer-events-auto absolute bottom-24 left-4 w-[min(360px,calc(100%-32px))] rounded-2xl border text-sm shadow-xl"
            style={{ zIndex: overlayLayer.zIndex, background: theme.node.panel, borderColor: theme.node.stroke, color: theme.node.text }}
            data-status={task.status}
            aria-label="图层拆分任务"
            onPointerDownCapture={overlayLayer.activate}
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <header className="flex items-center gap-2.5 px-4 pb-1.5 pt-2.5">
                <span className="grid size-9 shrink-0 place-items-center rounded-xl" style={{ background: theme.toolbar.activeBg, color: succeeded ? "#16a34a" : failed ? "#ef4444" : theme.node.text }}>
                    <StatusIcon className={`size-[18px] ${running ? "motion-safe:animate-spin" : ""}`} aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                    <h3 role="status" aria-live="polite" className="text-sm font-semibold leading-snug">{title}</h3>
                    <p className="mt-0.5 truncate text-xs opacity-60" title={task.title}>{task.title}</p>
                </div>
                <button
                    type="button"
                    className="grid size-8 shrink-0 place-items-center rounded-lg opacity-70 transition-opacity hover:bg-accent hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                    onClick={() => setCollapsed((value) => !value)}
                    aria-expanded={!collapsed}
                    aria-label={collapsed ? "展开图层拆分进度" : "收起图层拆分进度"}
                >
                    {collapsed ? <ChevronUp className="size-4" aria-hidden="true" /> : <ChevronDown className="size-4" aria-hidden="true" />}
                </button>
                {!running ? (
                    <button
                        type="button"
                        className="grid size-8 shrink-0 place-items-center rounded-lg opacity-70 transition-opacity hover:bg-accent hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                        aria-label="关闭图层拆分提示"
                        onClick={onDismiss}
                    >
                        <X className="size-4" aria-hidden="true" />
                    </button>
                ) : null}
            </header>
            {!collapsed ? (
                <div className="px-4 pb-1">
                    {running ? (
                        <>
                            <div className="flex justify-between gap-3 text-xs opacity-65">
                                <span>{task.detail || stageLabel}</span>
                                <span className="tabular-nums">{progress}%</span>
                            </div>
                            <div className="my-2.5 h-1 overflow-hidden rounded-full" style={{ background: theme.toolbar.activeBg }} role="progressbar" aria-label="图层拆分进度" aria-valuemin={0} aria-valuemax={100} aria-valuenow={progress}>
                                <span className="block h-full w-full origin-left rounded-full transition-transform duration-150" style={{ transform: `scaleX(${progress / 100})`, background: theme.node.activeStroke }} />
                            </div>
                            <p className="mb-3 text-xs leading-relaxed opacity-65">可继续编辑画布，请保持本页打开。</p>
                        </>
                    ) : (
                        <p className="mb-3 text-xs leading-relaxed opacity-65" role={failed ? "alert" : undefined}>{task.detail}</p>
                    )}
                    <footer className="flex min-h-12 items-center justify-between gap-2 border-t" style={{ borderColor: theme.node.stroke }}>
                        <span className="flex items-center gap-1.5 text-xs opacity-60">
                            <Layers3 className="size-3.5" aria-hidden="true" />
                            {stageLabel}
                        </span>
                        <div className="flex items-center gap-1.5">
                            {task.resultIds.length ? (
                                <button type="button" className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent" onClick={() => onView(task.resultIds[0])}>
                                    <LocateFixed className="size-3.5" aria-hidden="true" />
                                    查看结果
                                </button>
                            ) : null}
                            {running ? (
                                <button type="button" className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent disabled:opacity-55" onClick={onCancel} disabled={cancelling}>
                                    <Square className="size-3" aria-hidden="true" />
                                    {cancelling ? "取消中…" : "取消"}
                                </button>
                            ) : null}
                            {!running && !succeeded ? (
                                <button type="button" className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent" onClick={onRetry}>
                                    <RotateCcw className="size-3.5" aria-hidden="true" />
                                    重试
                                </button>
                            ) : null}
                        </div>
                    </footer>
                </div>
            ) : (
                <div className="flex min-h-11 items-center justify-between gap-2 px-4">
                    <span className="truncate text-xs opacity-60">{running ? task.detail || stageLabel : stageLabel}</span>
                    {running ? (
                        <button type="button" className="text-xs underline-offset-2 hover:underline disabled:opacity-55" onClick={onCancel} disabled={cancelling}>
                            {cancelling ? "取消中…" : "取消"}
                        </button>
                    ) : null}
                </div>
            )}
        </section>
    );
}
