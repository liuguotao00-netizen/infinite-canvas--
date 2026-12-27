import { useEffect, useMemo, useRef, useState } from "react";
import { App } from "antd";
import { ChevronDown, ListTodo, LoaderCircle, LocateFixed, X } from "lucide-react";

import {
    CANVAS_DOCK_HOVER_CLASS,
    CANVAS_FLOATING_DOCK_SHELL_CLASS,
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasDockSurface,
    canvasGlassPanelSurface,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import type { GenerationTask } from "@/shared/api/generation-task/generation-task-types";
import { deleteGenerationTask } from "@/shared/api/generation-task/generation-task";
import { HIDE_TASK_FROM_HISTORY_CONTENT, HIDE_TASK_FROM_HISTORY_TITLE } from "@/shared/lib/generation-history-hide";
import { ensureGenerationHistoryTombstonesLoaded, isGenerationHistoryTombstoned, writeGenerationHistoryTombstones } from "@/shared/lib/generation-history-tombstones";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    generationTaskNodeTitle,
    generationTaskStatusLabel,
    generationTaskTypeLabel,
    resolveGenerationTaskNodeId,
} from "./canvas-active-task-panel-utils";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

export function CanvasActiveTaskPanel({
    tasks,
    nodes,
    onFocusNode,
    onHidden,
}: {
    tasks: GenerationTask[];
    nodes: CanvasNodeData[];
    onFocusNode: (nodeId: string) => void;
    onHidden?: (taskId: string) => void;
}) {
    const { message, modal } = App.useApp();
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("active-task-panel");
    const dockStyle = { ...canvasDockSurface(colorTheme), color: theme.node.muted };
    const panelStyle = { ...canvasGlassPanelSurface(colorTheme), border: `1px solid ${theme.toolbar.glassBorder}`, color: theme.node.text };
    const [open, setOpen] = useState(false);
    const [tombstonesReady, setTombstonesReady] = useState(false);
    const rootRef = useRef<HTMLDivElement>(null);
    const visibleTasks = useMemo(
        () => (tombstonesReady ? tasks.filter((task) => !isGenerationHistoryTombstoned([task.id])) : tasks),
        [tasks, tombstonesReady],
    );

    useEffect(() => {
        void ensureGenerationHistoryTombstonesLoaded().then(() => setTombstonesReady(true));
    }, []);

    useEffect(() => {
        if (!open) return;
        const close = (event: PointerEvent) => {
            if (rootRef.current?.contains(event.target as Node)) return;
            setOpen(false);
        };
        document.addEventListener("pointerdown", close, true);
        return () => document.removeEventListener("pointerdown", close, true);
    }, [open]);

    useEffect(() => {
        if (!visibleTasks.length) setOpen(false);
    }, [visibleTasks.length]);

    const hideTask = (task: GenerationTask) => {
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
        if (!nodeId) {
            message.warning("未找到该任务关联的画布节点");
            return;
        }
        onFocusNode(nodeId);
        setOpen(false);
    };

    if (!visibleTasks.length) return null;

    return (
        <div
            ref={rootRef}
            className="pointer-events-auto absolute right-4 top-16"
            style={{ zIndex: overlayLayer.zIndex }}
            data-canvas-no-zoom
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className={`flex h-10 items-center rounded-full border ${CANVAS_FLOATING_DOCK_SHELL_CLASS}`} style={dockStyle} role="group" aria-label="当前画布生成任务">
                <button
                    type="button"
                    className={`flex h-full items-center gap-2 rounded-full px-3 text-xs font-medium ${CANVAS_DOCK_HOVER_CLASS}`}
                    aria-expanded={open}
                    onClick={() => setOpen((value) => !value)}
                >
                    <ListTodo className="size-3.5 shrink-0" strokeWidth={1.75} aria-hidden="true" />
                    <span>{visibleTasks.length} 个进行中任务</span>
                    <ChevronDown className={`size-3 shrink-0 opacity-70 transition-transform duration-150 ${open ? "rotate-180" : ""}`} strokeWidth={1.75} aria-hidden="true" />
                </button>
            </div>
            {open ? (
                <ul
                    className={`mt-2 max-h-96 w-[min(380px,calc(100vw-2rem))] overflow-auto rounded-[var(--r-xl)] p-1.5 text-xs ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={panelStyle}
                    aria-label="进行中任务列表"
                >
                    {visibleTasks.map((task) => {
                        const nodeId = resolveGenerationTaskNodeId(task, nodes);
                        const title = generationTaskNodeTitle(task, nodes, nodeId);
                        const statusLabel = generationTaskStatusLabel(task.status);
                        const typeLabel = generationTaskTypeLabel(task.type);
                        const progress =
                            typeof task.progress === "number" && Number.isFinite(task.progress)
                                ? Math.max(0, Math.min(100, Math.round(task.progress)))
                                : undefined;
                        const running = task.status === "running" || task.status === "queued" || task.status === "stopping";
                        return (
                            <li key={task.id} className="rounded-lg">
                                <div className="flex items-stretch gap-0.5">
                                    <button
                                        type="button"
                                        className={`flex min-w-0 flex-1 items-start gap-2 rounded-lg px-2 py-2 text-left outline-none ${CANVAS_DOCK_HOVER_CLASS}`}
                                        onClick={() => locateTaskNode(task)}
                                        title={nodeId ? `定位到：${title}` : "未关联画布节点"}
                                        disabled={!nodeId}
                                    >
                                        <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg opacity-80" style={{ background: theme.toolbar.activeBg }}>
                                            {running ? (
                                                <LoaderCircle className="size-3.5 motion-safe:animate-spin" aria-hidden="true" />
                                            ) : (
                                                <LocateFixed className="size-3.5" aria-hidden="true" />
                                            )}
                                        </span>
                                        <span className="min-w-0 flex-1">
                                            <span className="block truncate text-[13px] font-medium leading-snug">{title}</span>
                                            <span className="mt-0.5 block truncate text-[11px] leading-snug opacity-60">
                                                {statusLabel || typeLabel}
                                                {statusLabel && typeLabel ? ` · ${typeLabel}` : ""}
                                                {progress !== undefined ? ` · ${progress}%` : ""}
                                            </span>
                                            {progress !== undefined && running ? (
                                                <span
                                                    className="mt-1.5 block h-1 overflow-hidden rounded-full opacity-30"
                                                    style={{ background: theme.node.stroke }}
                                                    aria-hidden="true"
                                                >
                                                    <span className="block h-full rounded-full opacity-90" style={{ width: `${progress}%`, background: theme.node.text }} />
                                                </span>
                                            ) : null}
                                        </span>
                                    </button>
                                    <button
                                        type="button"
                                        className={`grid size-8 shrink-0 place-items-center self-center rounded-lg opacity-50 outline-none transition-opacity hover:opacity-100 ${CANVAS_DOCK_HOVER_CLASS}`}
                                        aria-label="从历史移除"
                                        title="从历史移除"
                                        onClick={(event) => {
                                            event.stopPropagation();
                                            hideTask(task);
                                        }}
                                    >
                                        <X className="size-3.5" aria-hidden="true" />
                                    </button>
                                </div>
                            </li>
                        );
                    })}
                </ul>
            ) : null}
        </div>
    );
}
