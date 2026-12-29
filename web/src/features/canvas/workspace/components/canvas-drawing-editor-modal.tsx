import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { Button } from "antd";
import { Loader2, PenTool, Save, X } from "lucide-react";

import { loadCanvasDrawing } from "@/features/canvas/lib/canvas-drawing-storage";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { Position } from "@/shared/types/canvas";
import type {
    CanvasDrawingEditorHandle,
    CanvasDrawingSaveResult,
} from "./canvas-drawing-excalidraw-editor";

const LazyCanvasDrawingExcalidrawEditor = lazy(() =>
    import("./canvas-drawing-excalidraw-editor").then((mod) => ({
        default: mod.CanvasDrawingExcalidrawEditor,
    })),
);

export type CanvasDrawingModalTarget =
    | {
          mode: "create";
          drawingId: string;
          position: Position;
          title: string;
      }
    | {
          mode: "edit";
          nodeId: string;
          drawingId: string;
          revision: number;
          title: string;
          fallbackSnapshot?: unknown;
      }
    | {
          mode: "derive";
          sourceNodeId: string;
          drawingId: string;
          title: string;
          initialSnapshot: unknown;
      };

type CanvasDrawingEditorModalProps = {
    open: boolean;
    projectId: string;
    target: CanvasDrawingModalTarget | null;
    onClose: () => void;
    onSave: (target: CanvasDrawingModalTarget, result: CanvasDrawingSaveResult) => Promise<void>;
    onSavingChange?: (saving: boolean) => void;
};

type DrawingModalStatus = "loading" | "ready" | "saving" | "saved" | "error";

const STATUS_LABELS: Record<DrawingModalStatus, string> = {
    loading: "画板加载中…",
    ready: "可自由绘制，关闭时自动保存",
    saving: "正在保存草图…",
    saved: "已保存至画布",
    error: "保存失败，请重试",
};

/**
 * 全屏 Excalidraw 涂鸦草图画板弹窗：
 * - 通过 `React.lazy` 懒加载编辑器并在布局稳定后挂载，避免指针坐标偏移；
 * - 顶部 48px 极简工具栏（标题、状态、保存、关闭），关闭前自动触发保存；
 * - 捕获阶段拦截 Escape，保存期间禁止提前退出。
 */
export function CanvasDrawingEditorModal({
    open,
    projectId,
    target,
    onClose,
    onSave,
    onSavingChange,
}: CanvasDrawingEditorModalProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";

    const editorRef = useRef<CanvasDrawingEditorHandle | null>(null);
    const savingRef = useRef(false);
    const readyRef = useRef(false);

    const [stageMounted, setStageMounted] = useState(false);
    const [initialSnapshot, setInitialSnapshot] = useState<unknown>(null);
    const [snapshotLoaded, setSnapshotLoaded] = useState(false);
    const [status, setStatus] = useState<DrawingModalStatus>("loading");
    const [errorMessage, setErrorMessage] = useState("");

    const updateSaving = useCallback(
        (next: boolean) => {
            savingRef.current = next;
            onSavingChange?.(next);
        },
        [onSavingChange],
    );

    // 等待弹窗入场布局稳定后再挂载 Excalidraw 画布，避免首帧容器尺寸未定引发坐标偏移。
    useEffect(() => {
        if (!open || !target) {
            setStageMounted(false);
            setSnapshotLoaded(false);
            setInitialSnapshot(null);
            setStatus("loading");
            setErrorMessage("");
            readyRef.current = false;
            return;
        }
        let cancelled = false;
        let frame2 = 0;
        const frame1 = window.requestAnimationFrame(() => {
            frame2 = window.requestAnimationFrame(() => {
                if (!cancelled) setStageMounted(true);
            });
        });
        return () => {
            cancelled = true;
            window.cancelAnimationFrame(frame1);
            if (frame2) window.cancelAnimationFrame(frame2);
        };
    }, [open, target]);

    // 根据打开模式加载本地持久快照或底图初始快照。
    useEffect(() => {
        if (!open || !target) return;
        let cancelled = false;
        setSnapshotLoaded(false);
        setStatus("loading");
        setErrorMessage("");

        if (target.mode === "create") {
            setInitialSnapshot(null);
            setSnapshotLoaded(true);
            return;
        }
        if (target.mode === "derive") {
            setInitialSnapshot(target.initialSnapshot);
            setSnapshotLoaded(true);
            return;
        }

        void loadCanvasDrawing(projectId, target.drawingId)
            .then((record) => {
                if (cancelled) return;
                setInitialSnapshot(record?.snapshot ?? target.fallbackSnapshot ?? null);
                setSnapshotLoaded(true);
            })
            .catch(() => {
                if (cancelled) return;
                setInitialSnapshot(target.fallbackSnapshot ?? null);
                setSnapshotLoaded(true);
            });

        return () => {
            cancelled = true;
        };
    }, [open, projectId, target]);

    const handleSave = useCallback(
        async (closeAfter: boolean) => {
            if (!target || savingRef.current) return;
            const handle = editorRef.current;
            if (!handle) {
                if (closeAfter) onClose();
                return;
            }
            updateSaving(true);
            setStatus("saving");
            setErrorMessage("");
            try {
                const result = await handle.createSave();
                await onSave(target, result);
                setStatus("saved");
                if (closeAfter) onClose();
            } catch (error) {
                const message = error instanceof Error && error.message ? error.message : "保存涂鸦草图失败";
                setStatus("error");
                setErrorMessage(message);
            } finally {
                updateSaving(false);
            }
        },
        [onClose, onSave, target, updateSaving],
    );

    const handleCloseRequest = useCallback(() => {
        if (savingRef.current) return;
        if (!readyRef.current || !editorRef.current) {
            onClose();
            return;
        }
        void handleSave(true);
    }, [handleSave, onClose]);

    useEffect(() => {
        if (!open || !target) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            handleCloseRequest();
        };
        window.addEventListener("keydown", onKeyDown, true);
        return () => window.removeEventListener("keydown", onKeyDown, true);
    }, [handleCloseRequest, open, target]);

    if (!open || !target) return null;

    const borderColor = theme.toolbar.border;
    const canMountEditor = stageMounted && snapshotLoaded;

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center p-3 backdrop-blur-xs"
            style={{
                background: isDark
                    ? `color-mix(in srgb, ${theme.canvas.background} 76%, transparent)`
                    : `color-mix(in srgb, ${theme.node.activeStroke} 46%, transparent)`,
            }}
            data-canvas-no-zoom
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label={target.title || "涂鸦草图画板"}
                className={`flex size-full flex-col overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: theme.toolbar.panel,
                    borderColor,
                    color: theme.node.text,
                }}
            >
                <header
                    className="flex h-12 shrink-0 items-center justify-between gap-3 border-b px-4"
                    style={{ borderColor }}
                >
                    <div className="flex min-w-0 items-center gap-2.5">
                        <span
                            className="grid size-7 shrink-0 place-items-center rounded-lg"
                            style={{ background: theme.node.fill, color: theme.node.text }}
                            aria-hidden="true"
                        >
                            <PenTool className="size-3.5" strokeWidth={1.8} />
                        </span>
                        <h2 className="m-0 truncate text-[13px] font-semibold leading-5" style={{ color: theme.node.text }}>
                            {target.title || "涂鸦草图"}
                        </h2>
                        <span
                            className="truncate text-[12px] leading-4"
                            style={{ color: status === "error" ? "#ef4444" : theme.node.muted }}
                        >
                            {errorMessage || STATUS_LABELS[status]}
                        </span>
                    </div>

                    <div className="flex shrink-0 items-center gap-2">
                        <Button
                            type="primary"
                            size="small"
                            loading={status === "saving"}
                            disabled={!canMountEditor}
                            icon={<Save className="size-3.5" />}
                            onClick={() => void handleSave(false)}
                        >
                            保存
                        </Button>
                        <button
                            type="button"
                            aria-label="保存并关闭画板"
                            title="保存并关闭"
                            disabled={status === "saving"}
                            onClick={handleCloseRequest}
                            className="grid size-8 cursor-pointer place-items-center rounded-lg transition-opacity hover:opacity-75 disabled:cursor-not-allowed disabled:opacity-40"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-4" />
                        </button>
                    </div>
                </header>

                <div className="relative min-h-0 flex-1" style={{ background: theme.node.fill }}>
                    {canMountEditor ? (
                        <Suspense
                            fallback={
                                <div className="flex size-full items-center justify-center gap-2 text-[13px]" style={{ color: theme.node.muted }}>
                                    <Loader2 className="size-4 animate-spin" />
                                    <span>正在加载 Excalidraw 画板…</span>
                                </div>
                            }
                        >
                            <LazyCanvasDrawingExcalidrawEditor
                                key={`${target.drawingId}:${target.mode}`}
                                ref={editorRef}
                                snapshot={initialSnapshot}
                                colorTheme={colorTheme}
                                onReady={() => {
                                    readyRef.current = true;
                                    setStatus((current) => (current === "loading" ? "ready" : current));
                                }}
                            />
                        </Suspense>
                    ) : (
                        <div className="flex size-full items-center justify-center gap-2 text-[13px]" style={{ color: theme.node.muted }}>
                            <Loader2 className="size-4 animate-spin" />
                            <span>正在准备草图场景…</span>
                        </div>
                    )}
                </div>
            </div>
        </div>
    );
}
