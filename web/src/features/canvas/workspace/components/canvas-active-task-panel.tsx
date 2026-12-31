import { useEffect, useMemo, useRef, useState } from "react";
import { App } from "antd";
import { ArrowUpRight, ChevronDown, Loader2, Square, X } from "lucide-react";

import {
    CANVAS_DOCK_HOVER_CLASS,
    CANVAS_GLASS_FROSTED_CLASS,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import { deleteGenerationTask } from "@/shared/api/generation-task/generation-task";
import { HIDE_TASK_FROM_HISTORY_CONTENT, HIDE_TASK_FROM_HISTORY_TITLE } from "@/shared/lib/generation-history-hide";
import { ensureGenerationHistoryTombstonesLoaded, isGenerationHistoryTombstoned, writeGenerationHistoryTombstones } from "@/shared/lib/generation-history-tombstones";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { setCanvasAgentHoverHighlight } from "../shared/canvas-agent-hover-highlight";
import {
    canCancelGenerationTask,
    formatTaskBillingSummary,
    formatTaskElapsed,
    generationTaskNodeTitle,
    generationTaskStageLabel,
    generationTaskStatusLabel,
    resolveGenerationTaskNodeId,
} from "./canvas-active-task-panel-utils";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

function taskProgressValue(task: GenerationTask): number | undefined {
    if (typeof task.progress !== "number" || !Number.isFinite(task.progress)) return undefined;
    return Math.max(0, Math.min(100, Math.round(task.progress)));
}

/** 柔和靛蓝扩散状态点：运行中带舒缓扩散波纹，排队中静默淡靛蓝点，原节点已移除为淡灰点。 */
function TaskRippleDot({
    state,
    coreColor,
    rippleColor,
    mutedColor,
    boxClass = "size-3.5",
}: {
    state: "running" | "queued" | "removed";
    coreColor: string;
    rippleColor: string;
    mutedColor: string;
    boxClass?: string;
}) {
    if (state === "removed") {
        return (
            <span className={`relative inline-flex ${boxClass} shrink-0 items-center justify-center`} aria-hidden="true">
                <span className="size-1.5 rounded-full" style={{ background: mutedColor }} />
            </span>
        );
    }
    return (
        <span className={`relative inline-flex ${boxClass} shrink-0 items-center justify-center`} aria-hidden="true">
            {state === "running" ? (
                <span
                    className="canvas-status-ripple absolute size-1.5 rounded-full"
                    style={{ background: rippleColor }}
                />
            ) : null}
            <span
                className="relative size-1.5 rounded-full"
                style={{
                    background: coreColor,
                    opacity: state === "queued" ? 0.45 : 1,
                }}
            />
        </span>
    );
}

/** 画布右上角「进行中任务」克制微条与任务清单：支持悬停高亮节点、点击飞镜定位、直接取消任务、实时耗时与预扣积分展示。 */
export function CanvasActiveTaskPanel({
    tasks,
    nodes,
    onFocusNode,
    onCancelTask,
    onHidden,
    embedded = false,
}: {
    tasks: GenerationTask[];
    nodes: CanvasNodeData[];
    onFocusNode: (nodeId: string) => void;
    onCancelTask?: (task: GenerationTask) => Promise<void> | void;
    onHidden?: (taskId: string) => void;
    /** 嵌入画布右上角统一状态条时由外层控制锚点定位与层级。 */
    embedded?: boolean;
}) {
    const { message, modal } = App.useApp();
    const colorTheme = useThemeStore((state) => state.theme);
    const creditsEnabled = useConfigStore((state) => state.publicSettings?.features?.creditsEnabled !== false);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("active-task-panel");
    const dark = colorTheme === "dark";
    const [open, setOpen] = useState(false);
    const [tombstonesReady, setTombstonesReady] = useState(false);
    const [nowMs, setNowMs] = useState(() => Date.now());
    const [cancellingIds, setCancellingIds] = useState<ReadonlySet<string>>(() => new Set());
    const rootRef = useRef<HTMLDivElement>(null);
    const visibleTasks = useMemo(
        () => (tombstonesReady ? tasks.filter((task) => !isGenerationHistoryTombstoned([task.id])) : tasks),
        [tasks, tombstonesReady],
    );

    const triggerBorder = open
        ? (dark ? "rgba(255,255,255,.16)" : "rgba(24,24,27,.16)")
        : (dark ? "rgba(255,255,255,.09)" : "rgba(24,24,27,.09)");
    const triggerBg = open
        ? (dark ? "rgba(20,20,23,.96)" : "rgba(255,255,255,.96)")
        : (dark ? "rgba(22,22,26,.92)" : "rgba(255,255,255,.88)");
    const triggerShadow = dark ? "0 1px 3px rgba(0,0,0,.32)" : "0 1px 2px rgba(15,15,20,.045)";
    const popoverStyle = {
        background: dark ? "rgba(20,20,23,.96)" : "rgba(255,255,255,.96)",
        borderColor: dark ? "rgba(255,255,255,.09)" : "rgba(24,24,27,.09)",
        boxShadow: dark ? "0 16px 40px rgba(0,0,0,.56)" : "0 12px 32px rgba(15,15,20,.09), 0 1px 2px rgba(15,15,20,.04)",
        color: theme.node.text,
    };
    const indigoCore = dark ? "#818cf8" : "#4f46e5";
    const indigoRipple = dark ? "rgba(129,140,248,.55)" : "rgba(99,102,241,.48)";

    useEffect(() => {
        let cancelled = false;
        void ensureGenerationHistoryTombstonesLoaded().then(() => {
            if (!cancelled) setTombstonesReady(true);
        });
        return () => {
            cancelled = true;
        };
    }, []);

    useEffect(() => {
        if (!open) {
            setCanvasAgentHoverHighlight(null);
            return;
        }
        const closeOnOutside = (event: PointerEvent) => {
            if (rootRef.current?.contains(event.target as Node)) return;
            setOpen(false);
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            setOpen(false);
        };
        document.addEventListener("pointerdown", closeOnOutside, true);
        document.addEventListener("keydown", closeOnEscape, true);
        return () => {
            document.removeEventListener("pointerdown", closeOnOutside, true);
            document.removeEventListener("keydown", closeOnEscape, true);
            setCanvasAgentHoverHighlight(null);
        };
    }, [open]);

    useEffect(() => {
        if (!visibleTasks.length) setOpen(false);
    }, [visibleTasks.length]);

    useEffect(() => {
        if (!open || !visibleTasks.length) return;
        setNowMs(Date.now());
        const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [open, visibleTasks.length]);

    const cancelTask = (task: GenerationTask) => {
        if (!onCancelTask || !canCancelGenerationTask(task) || cancellingIds.has(task.id)) return;
        setCanvasAgentHoverHighlight(null);
        modal.confirm({
            title: "取消正在进行的任务？",
            content: "已提交到上游的任务会尝试中止；如确认未提交上游将自动退还预扣积分。",
            okText: "确认取消任务",
            cancelText: "继续等待",
            okButtonProps: { danger: true },
            onOk: async () => {
                setCancellingIds((prev) => new Set(prev).add(task.id));
                try {
                    await onCancelTask(task);
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "取消任务失败");
                    throw error;
                } finally {
                    setCancellingIds((prev) => {
                        const next = new Set(prev);
                        next.delete(task.id);
                        return next;
                    });
                }
            },
        });
    };

    const hideTask = (task: GenerationTask) => {
        setCanvasAgentHoverHighlight(null);
        modal.confirm({
            title: HIDE_TASK_FROM_HISTORY_TITLE,
            content: HIDE_TASK_FROM_HISTORY_CONTENT,
            okText: "从历史移除",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: async () => {
                await writeGenerationHistoryTombstones([task.id]);
                try {
                    await deleteGenerationTask(task.id);
                    onHidden?.(task.id);
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "从历史移除任务失败");
                    throw error;
                }
            },
        });
    };

    const locateTaskNode = (task: GenerationTask) => {
        const nodeId = resolveGenerationTaskNodeId(task, nodes);
        setCanvasAgentHoverHighlight(null);
        if (!nodeId) {
            message.warning("未找到该任务关联的画布节点");
            return;
        }
        onFocusNode(nodeId);
        setOpen(false);
    };

    if (!visibleTasks.length) return null;

    const singleProgress = visibleTasks.length === 1 ? taskProgressValue(visibleTasks[0]) : undefined;
    const triggerLabel =
        visibleTasks.length === 1 && singleProgress !== undefined
            ? `生成中 · ${singleProgress}%`
            : `${visibleTasks.length} 个任务进行中`;

    return (
        <div
            ref={rootRef}
            className={embedded ? "pointer-events-auto" : "pointer-events-auto absolute right-4 top-16"}
            style={embedded ? undefined : { zIndex: overlayLayer.zIndex }}
            data-canvas-no-zoom
            onPointerDownCapture={embedded ? undefined : overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div role="group" aria-label="当前画布生成任务">
                <button
                    type="button"
                    className={`inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-colors ${CANVAS_GLASS_FROSTED_CLASS} ${CANVAS_DOCK_HOVER_CLASS}`}
                    style={{
                        background: triggerBg,
                        borderColor: triggerBorder,
                        boxShadow: triggerShadow,
                        color: theme.node.text,
                    }}
                    aria-expanded={open}
                    aria-label={`${visibleTasks.length} 个进行中任务`}
                    onClick={() => setOpen((value) => !value)}
                >
                    <TaskRippleDot
                        state="running"
                        coreColor={indigoCore}
                        rippleColor={indigoRipple}
                        mutedColor={theme.node.faint}
                        boxClass="size-2.5"
                    />
                    <span className="tabular-nums">{triggerLabel}</span>
                    <ChevronDown
                        className={`size-3 shrink-0 transition-transform duration-150 ${open ? "rotate-180" : ""}`}
                        strokeWidth={1.75}
                        style={{ color: theme.node.faint }}
                        aria-hidden="true"
                    />
                </button>
            </div>
            {open ? (
                <div
                    className={`absolute right-0 top-full mt-1.5 w-[min(320px,calc(100vw-2rem))] overflow-hidden rounded-xl border p-1 text-xs ${CANVAS_GLASS_FROSTED_CLASS}`}
                    style={popoverStyle}
                >
                    <ul className="!m-0 max-h-72 list-none overflow-y-auto !p-0" aria-label="进行中任务列表">
                        {visibleTasks.map((task) => {
                            const nodeId = resolveGenerationTaskNodeId(task, nodes);
                            const title = generationTaskNodeTitle(task, nodes, nodeId);
                            const statusLabel = generationTaskStatusLabel(task.status);
                            const stageLabel = generationTaskStageLabel(task);
                            const elapsed = formatTaskElapsed(task.startedAt, task.createdAt, nowMs);
                            const billingSummary = creditsEnabled ? formatTaskBillingSummary(task.billing) : "";
                            const subMeta = [stageLabel, elapsed, billingSummary].filter(Boolean).join(" · ");
                            const progress = taskProgressValue(task);
                            const running = task.status === "running" || task.status === "stopping";
                            const canCancel = Boolean(onCancelTask && canCancelGenerationTask(task));
                            const cancelling = cancellingIds.has(task.id);
                            const rightLabel = !nodeId
                                ? "已移除"
                                : progress !== undefined && running
                                  ? `${progress}%`
                                  : statusLabel || "进行中";
                            return (
                                <li
                                    key={task.id}
                                    className={`group/task-row relative flex min-h-9 items-center rounded-lg py-1 transition-colors ${nodeId ? CANVAS_DOCK_HOVER_CLASS : ""}`}
                                    onMouseEnter={() => {
                                        if (nodeId) setCanvasAgentHoverHighlight(nodeId);
                                    }}
                                    onMouseLeave={() => setCanvasAgentHoverHighlight(null)}
                                >
                                    <button
                                        type="button"
                                        className={`flex min-h-7 min-w-0 flex-1 items-center gap-2.5 rounded-lg px-2.5 text-left outline-none ${
                                            nodeId ? "cursor-pointer" : "cursor-default opacity-50"
                                        }`}
                                        style={{ color: theme.node.text }}
                                        onClick={() => locateTaskNode(task)}
                                        title={nodeId ? `定位到：${title}` : "原节点已从画布移除"}
                                        disabled={!nodeId}
                                    >
                                        <TaskRippleDot
                                            state={!nodeId ? "removed" : running ? "running" : "queued"}
                                            coreColor={indigoCore}
                                            rippleColor={indigoRipple}
                                            mutedColor={theme.node.faint}
                                        />
                                        <span className="min-w-0 flex-1">
                                            <span className="block truncate text-[13px] font-medium leading-tight">{title}</span>
                                            {subMeta ? (
                                                <span
                                                    className="mt-0.5 block truncate tabular-nums text-[11px] leading-tight"
                                                    style={{ color: theme.node.muted }}
                                                >
                                                    {subMeta}
                                                </span>
                                            ) : null}
                                        </span>
                                        <span
                                            className="shrink-0 tabular-nums text-xs group-hover/task-row:hidden group-focus-within/task-row:hidden"
                                            style={{ color: theme.node.muted }}
                                        >
                                            {rightLabel}
                                        </span>
                                        {nodeId ? (
                                            <span
                                                className="hidden size-6 shrink-0 place-items-center rounded-md group-hover/task-row:grid group-focus-within/task-row:grid"
                                                style={{ color: theme.node.muted }}
                                                aria-hidden="true"
                                            >
                                                <ArrowUpRight className="size-3.5" strokeWidth={1.75} />
                                            </span>
                                        ) : null}
                                    </button>
                                    {canCancel ? (
                                        <button
                                            type="button"
                                            className={`mr-0.5 hidden size-6 shrink-0 cursor-pointer place-items-center rounded-md outline-none group-hover/task-row:grid group-focus-within/task-row:grid ${CANVAS_DOCK_HOVER_CLASS}`}
                                            style={{ color: dark ? "#f87171" : "#dc2626" }}
                                            aria-label="取消任务"
                                            title="取消任务"
                                            disabled={cancelling}
                                            onClick={(event) => {
                                                event.stopPropagation();
                                                cancelTask(task);
                                            }}
                                        >
                                            {cancelling ? (
                                                <Loader2 className="size-3 animate-spin" aria-hidden="true" />
                                            ) : (
                                                <Square className="size-3 fill-current" strokeWidth={1.75} aria-hidden="true" />
                                            )}
                                        </button>
                                    ) : null}
                                    <button
                                        type="button"
                                        className={`mr-1 hidden size-6 shrink-0 cursor-pointer place-items-center rounded-md outline-none group-hover/task-row:grid group-focus-within/task-row:grid ${CANVAS_DOCK_HOVER_CLASS}`}
                                        style={{ color: theme.node.muted }}
                                        aria-label="从历史移除"
                                        title="从历史移除"
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            hideTask(task);
                                        }}
                                    >
                                        <X className="size-3.5" strokeWidth={1.75} aria-hidden="true" />
                                    </button>
                                    {running && progress === undefined ? (
                                        <span
                                            aria-hidden="true"
                                            className="pointer-events-none absolute inset-x-2.5 bottom-0 h-[2px] overflow-hidden rounded-full"
                                            style={{ background: dark ? "rgba(129,140,248,.16)" : "rgba(79,70,229,.12)" }}
                                        >
                                            <span
                                                className="block h-full w-1/3 animate-pulse rounded-full"
                                                style={{ background: indigoCore }}
                                            />
                                        </span>
                                    ) : null}
                                </li>
                            );
                        })}
                    </ul>
                </div>
            ) : null}
        </div>
    );
}
