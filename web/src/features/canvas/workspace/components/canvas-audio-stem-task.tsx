import { useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronUp, CircleAlert, LoaderCircle, LocateFixed, RotateCcw, Square, X } from "lucide-react";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { AudioStemTask } from "../../media/domain/audio-stem";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

const PHASE_LABELS = { reading: "读取音频", model: "准备分离模型", inference: "分离音轨", saving: "保存结果" };
const OUTPUT_LABELS = { both: "人声 + 伴奏", vocals: "人声", instrumental: "伴奏" };

export function CanvasAudioStemTask({
    task,
    onCancel,
    onRetry,
    onDismiss,
    onView,
}: {
    task: AudioStemTask;
    onCancel: () => void;
    onRetry: () => void;
    onDismiss: () => void;
    onView: (nodeId: string) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("audio-stem-task");
    const [collapsed, setCollapsed] = useState(false);

    useEffect(() => {
        setCollapsed(false);
    }, [task.id, task.status]);

    const cancelling = task.status === "cancelling";
    const running = task.status === "running" || cancelling;
    const succeeded = task.status === "succeeded";
    const failed = task.status === "failed";
    let title = "分离已取消";
    let Icon = Square;
    if (running) {
        title = cancelling ? "正在停止分离" : "音频后台分离中";
        Icon = LoaderCircle;
    } else if (succeeded) {
        title = "音轨已准备好";
        Icon = CheckCircle2;
    } else if (failed) {
        title = "分离未完成";
        Icon = CircleAlert;
    }
    const indeterminate = running && task.progress.percent === 0;
    const phase = PHASE_LABELS[task.progress.phase];

    return (
        <section
            data-canvas-no-drag
            data-canvas-no-zoom
            data-canvas-wheel-scroll
            className="pointer-events-auto absolute bottom-24 left-4 w-[min(360px,calc(100%-32px))] rounded-2xl border text-sm shadow-xl"
            style={{ zIndex: overlayLayer.zIndex, background: theme.node.panel, borderColor: theme.node.stroke, color: theme.node.text }}
            data-status={task.status}
            aria-label="音频分离任务"
            onPointerDownCapture={overlayLayer.activate}
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <header className="flex items-center gap-2.5 px-4 pb-1.5 pt-2.5">
                <span className="grid size-9 shrink-0 place-items-center rounded-xl" style={{ background: theme.toolbar.activeBg, color: succeeded ? "#16a34a" : failed ? "#ef4444" : theme.node.text }}>
                    <Icon className={`size-[18px] ${running ? "motion-safe:animate-spin" : ""}`} aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                    <h3 role="status" aria-live="polite" className="text-sm font-semibold leading-snug">
                        {title}
                    </h3>
                    <p className="mt-0.5 truncate text-xs opacity-60" title={task.title}>
                        {task.title}
                    </p>
                </div>
                <button
                    type="button"
                    className="grid size-8 shrink-0 place-items-center rounded-lg opacity-70 transition-opacity hover:bg-accent hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                    onClick={() => setCollapsed((value) => !value)}
                    aria-expanded={!collapsed}
                    aria-controls={collapsed ? undefined : "audio-stem-task-body"}
                    aria-label={collapsed ? "展开分离进度" : "收起分离进度"}
                >
                    {collapsed ? <ChevronUp className="size-4" aria-hidden="true" /> : <ChevronDown className="size-4" aria-hidden="true" />}
                </button>
                {!running ? (
                    <button
                        type="button"
                        className="grid size-8 shrink-0 place-items-center rounded-lg opacity-70 transition-opacity hover:bg-accent hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                        aria-label="关闭分离任务提示"
                        onClick={onDismiss}
                    >
                        <X className="size-4" aria-hidden="true" />
                    </button>
                ) : null}
            </header>
            {!collapsed ? (
                <div id="audio-stem-task-body" className="px-4 pb-1">
                    {running ? (
                        <>
                            <div className="flex justify-between gap-3 text-xs opacity-65">
                                <span>{phase}</span>
                                <span className="tabular-nums">{indeterminate ? "处理中…" : `${task.progress.percent}%`}</span>
                            </div>
                            <div
                                className="my-2.5 h-1 overflow-hidden rounded-full"
                                style={{ background: theme.toolbar.activeBg }}
                                role="progressbar"
                                aria-label={`${phase}阶段进度`}
                                aria-valuemin={0}
                                aria-valuemax={100}
                                aria-valuenow={indeterminate ? undefined : task.progress.percent}
                            >
                                {indeterminate ? (
                                    <span className="block h-full w-1/3 rounded-full motion-safe:animate-pulse" style={{ background: theme.node.activeStroke }} />
                                ) : (
                                    <span
                                        className="block h-full w-full origin-left rounded-full transition-transform duration-150"
                                        style={{ transform: `scaleX(${Math.max(0, Math.min(1, task.progress.percent / 100))})`, background: theme.node.activeStroke }}
                                    />
                                )}
                            </div>
                            <p className="mb-3 text-xs leading-relaxed opacity-65">可继续编辑画布，请保持本页打开。</p>
                        </>
                    ) : (
                        <p className="mb-3 text-xs leading-relaxed opacity-65" role={failed ? "alert" : undefined}>
                            {task.detail}
                        </p>
                    )}
                    <footer className="flex min-h-12 items-center justify-between gap-2 border-t" style={{ borderColor: theme.node.stroke }}>
                        <span className="text-xs opacity-60">{OUTPUT_LABELS[task.selection]}</span>
                        <div className="flex items-center gap-1.5">
                            {task.resultIds.length ? (
                                <button
                                    type="button"
                                    className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent focus-visible:outline focus-visible:outline-2"
                                    onClick={() => onView(task.resultIds[0])}
                                >
                                    <LocateFixed className="size-3.5" aria-hidden="true" />
                                    查看结果
                                </button>
                            ) : null}
                            {running ? (
                                <button
                                    type="button"
                                    className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent focus-visible:outline focus-visible:outline-2 disabled:opacity-55"
                                    onClick={onCancel}
                                    disabled={cancelling}
                                >
                                    <Square className="size-3" aria-hidden="true" />
                                    {cancelling ? "取消中…" : "取消"}
                                </button>
                            ) : null}
                            {!running && !succeeded ? (
                                <button
                                    type="button"
                                    className="inline-flex h-9 items-center gap-1.5 rounded-lg px-2 text-xs transition-colors hover:bg-accent focus-visible:outline focus-visible:outline-2"
                                    onClick={onRetry}
                                >
                                    <RotateCcw className="size-3.5" aria-hidden="true" />
                                    重试
                                </button>
                            ) : null}
                        </div>
                    </footer>
                </div>
            ) : (
                <div className="flex min-h-11 items-center justify-between gap-2 px-4">
                    <span className="truncate text-xs opacity-60">{running ? phase : OUTPUT_LABELS[task.selection]}</span>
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
