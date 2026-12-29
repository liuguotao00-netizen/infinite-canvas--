import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { Button, Input, Modal, Slider, Tooltip } from "antd";
import { Brush, Eraser, Redo2, RotateCcw, Save, Sparkles, Undo2 } from "lucide-react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { catalogModelCostFor, type AiConfig } from "@/shared/lib/model-config-pure";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { applyModelSelection } from "@/shared/lib/model-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type ImageAnnotationMode = "annotation" | "annotationEdit";

type ImageAnnotationLoadedSource = {
    url: string;
    image: HTMLImageElement;
    width: number;
    height: number;
    dataUrl?: string;
    dispose: () => void;
};

export type ImageAnnotationSourceLoader = (
    sourceUrl: string,
    storageKey?: string,
    signal?: AbortSignal,
) => Promise<ImageAnnotationLoadedSource>;

export type ImageAnnotationEditPayload = {
    sourceDataUrl: string;
    annotatedDataUrl: string;
    compositeDataUrl: string;
    prompt: string;
    model: string;
    channelId?: string;
    /** 切换模型时经 applyModelSelection 清洗后的安全配置补丁。 */
    configPatch?: Partial<AiConfig>;
};

export const ANNOTATION_PALETTE = [
    "#ef4444",
    "#f59e0b",
    "#22c55e",
    "#14b8a6",
    "#3b82f6",
    "#a855f7",
    "#ffffff",
    "#111827",
] as const;

export const ANNOTATION_EDIT_DEFAULT_PROMPT =
    "根据第二张参考图中的彩色标注，只修改被标记的区域；第一张图是原图，保持未标记区域、构图、主体和细节完全不变。标注线和标记本身不要出现在最终图片中。请完成自然、无缝的图片编辑。";

export const ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT =
    "根据图片上的彩色涂鸦标注，只修改被标记的区域；保持未标记区域、构图、主体和细节完全不变。涂鸦线条和标记本身不要出现在最终图片中。请完成自然、无缝的图片编辑。";

/**
 * 共享图片模型参考图能力判定（纯函数，仅依赖 shared 层目录能力，严禁反向依赖 features/）：
 * 用于画布与图片工作台统一判断 0 图禁用 / 1 图降级单图合成 / >=2 图无损双图。
 */
export function imageAnnotationReferenceCapabilities(
    config: AiConfig,
    model: string,
    channelId?: string,
): { available: boolean; maxReferenceImages: number } {
    const resolvedChannelId = channelId || config.imageChannelId;
    const cost = catalogModelCostFor(config, model, resolvedChannelId);
    const profile = cost ? catalogImageProfile(config, model, resolvedChannelId) : null;
    if (!cost || !profile) {
        return { available: false, maxReferenceImages: 0 };
    }
    return {
        available: true,
        maxReferenceImages: Math.max(0, Math.floor(Number(profile.references.maxImages || 0))),
    };
}

/**
 * 统一构造标注编辑最终提示词：按模型单/双图模式匹配默认提示词，并保留用户的可选补充要求。
 */
export function resolveAnnotationEditPrompt(rawPrompt: string, singleImageMode: boolean): string {
    const defaultPrompt = singleImageMode
        ? ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT
        : ANNOTATION_EDIT_DEFAULT_PROMPT;
    const otherDefaultPrompt = singleImageMode
        ? ANNOTATION_EDIT_DEFAULT_PROMPT
        : ANNOTATION_EDIT_SINGLE_IMAGE_DEFAULT_PROMPT;
    const trimmed = rawPrompt.trim();
    if (!trimmed) return defaultPrompt;
    if (trimmed.startsWith(defaultPrompt)) return trimmed;
    if (trimmed.startsWith(otherDefaultPrompt)) {
        return `${defaultPrompt}${trimmed.slice(otherDefaultPrompt.length)}`;
    }
    return `${defaultPrompt}\n补充要求：${trimmed}`;
}

type Point = { x: number; y: number };
type Stroke = { color: string; size: number; erase: boolean; points: Point[] };
type StrokeHistory = { past: Stroke[]; future: Stroke[] };

type ImageAnnotationDialogProps = {
    open: boolean;
    mode: ImageAnnotationMode;
    sourceUrl: string;
    storageKey?: string;
    resetKey?: string;
    config: AiConfig;
    initialModel?: string;
    initialChannelId?: string;
    loadImageSource: ImageAnnotationSourceLoader;
    onClose: () => void;
    onMissingConfig?: () => void;
    onSaveAnnotated?: (blob: Blob, width: number, height: number) => void | Promise<void>;
    onSubmitAnnotationEdit?: (payload: ImageAnnotationEditPayload) => void | Promise<void>;
};

/**
 * 跨工作台共享多色自由涂鸦标注 & 按标注改图纯组件：
 * - `mode === "annotation"`：本地离屏合成原图 + 涂鸦层导出 PNG Blob 另存（零算力消耗）；
 * - `mode === "annotationEdit"`：同时导出纯透明彩色标注层 `annotatedDataUrl` 与原图叠加涂鸦合成图 `compositeDataUrl`，
 *   单/多图模型自适应（>=2 图走无损双图，1 图自动降级单图合成，0 图禁用），切换模型自动调用 `applyModelSelection` 清洗旧参数。
 */
export function ImageAnnotationDialog(props: ImageAnnotationDialogProps) {
    if (!props.open || (!props.sourceUrl && !props.storageKey)) return null;
    const instanceKey = props.resetKey ?? `${props.mode}:${props.storageKey || ""}:${props.sourceUrl}`;
    return <ImageAnnotationDialogBody key={instanceKey} {...props} />;
}

function ImageAnnotationDialogBody({
    mode,
    sourceUrl,
    storageKey,
    config,
    initialModel,
    initialChannelId,
    loadImageSource,
    onClose,
    onMissingConfig,
    onSaveAnnotated,
    onSubmitAnnotationEdit,
}: ImageAnnotationDialogProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isEditMode = mode === "annotationEdit";

    const canvasRef = useRef<HTMLCanvasElement>(null);
    /** 离屏历史笔触快照画布：仅在落笔结束/撤销/重做/清空时重绘一次，pointermove 期间零全量重绘。 */
    const baseCanvasRef = useRef<HTMLCanvasElement | null>(null);
    const drawingRef = useRef<Stroke | null>(null);
    const loadImageSourceRef = useRef(loadImageSource);
    loadImageSourceRef.current = loadImageSource;
    const mountedRef = useRef(true);

    const [source, setSource] = useState<ImageAnnotationLoadedSource | null>(null);
    const [loadError, setLoadError] = useState("");
    const [error, setError] = useState("");
    const [tool, setTool] = useState<"brush" | "erase">("brush");
    const [color, setColor] = useState<string>(ANNOTATION_PALETTE[0]);
    const [brushSize, setBrushSize] = useState(18);
    // 合并撤销/重做为单一不可变历史状态，杜绝 React 19 StrictMode 下嵌套 setState 导致双推栈。
    const [history, setHistory] = useState<StrokeHistory>({ past: [], future: [] });
    const [note, setNote] = useState("");
    const [submitting, setSubmitting] = useState(false);

    const strokes = history.past;
    const redoStrokes = history.future;
    const maxBrushSize = useMemo(() => {
        if (!source) return 80;
        const minSide = Math.min(source.width, source.height);
        return Math.max(80, Math.round(minSide * 0.12));
    }, [source]);
    const effectiveBrushSize = Math.min(brushSize, maxBrushSize);

    const [settings, setSettings] = useState<AiConfig>(() => {
        const resolvedModel = initialModel || config.imageModel || config.model;
        const resolvedChannelId = initialChannelId ?? config.imageChannelId ?? config.activeChannelId ?? "";
        return {
            ...config,
            model: resolvedModel,
            imageModel: resolvedModel,
            imageChannelId: resolvedChannelId,
            activeChannelId: resolvedChannelId || config.activeChannelId,
        };
    });
    const [modelSelectionPatch, setModelSelectionPatch] = useState<Partial<AiConfig> | undefined>(undefined);

    const selectedModel = settings.imageModel || settings.model;
    const selectedChannelId = settings.imageChannelId || settings.activeChannelId || "";

    const capabilities = useMemo(
        () => imageAnnotationReferenceCapabilities(settings, selectedModel, selectedChannelId || undefined),
        [selectedChannelId, selectedModel, settings],
    );
    const refEditSupported = !isEditMode || (capabilities.available && capabilities.maxReferenceImages >= 1);
    const isSingleRefMode = isEditMode && capabilities.available && capabilities.maxReferenceImages === 1;
    const capabilityError = isEditMode && !refEditSupported
        ? capabilities.available
            ? "当前模型不支持参考图编辑，请切换支持图生图/编辑的模型"
            : "未找到所选图片模型的能力描述，请切换支持图生图/编辑的模型"
        : "";
    const singleRefNotice = isSingleRefMode
        ? "当前模型仅支持 1 张参考图，提交时将自动合并彩色涂鸦与原图发送"
        : "";

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
            if (baseCanvasRef.current) {
                baseCanvasRef.current.width = 0;
                baseCanvasRef.current.height = 0;
                baseCanvasRef.current = null;
            }
        };
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        let activeLoaded: ImageAnnotationLoadedSource | null = null;
        setSource(null);
        setLoadError("");
        void loadImageSourceRef
            .current(sourceUrl, storageKey, controller.signal)
            .then((loaded) => {
                if (controller.signal.aborted) {
                    loaded.dispose();
                    return;
                }
                activeLoaded = loaded;
                setSource(loaded);
            })
            .catch((failure: unknown) => {
                if (controller.signal.aborted) return;
                setLoadError(failure instanceof Error && failure.message ? failure.message : "图片加载失败");
            });
        return () => {
            controller.abort();
            activeLoaded?.dispose();
            activeLoaded = null;
        };
    }, [sourceUrl, storageKey]);

    // 仅在历史笔触列表变更（落笔结束/撤销/重做/清空）或图片尺寸就绪时重建离屏历史画布并同步到可见层。
    useEffect(() => {
        const visibleCanvas = canvasRef.current;
        if (!source || !visibleCanvas) return;
        const visibleContext = visibleCanvas.getContext("2d");
        if (!visibleContext) return;

        if (!strokes.length) {
            visibleContext.clearRect(0, 0, visibleCanvas.width, visibleCanvas.height);
            const base = baseCanvasRef.current;
            if (base) {
                base.getContext("2d")?.clearRect(0, 0, base.width, base.height);
            }
            return;
        }

        let baseCanvas = baseCanvasRef.current;
        if (!baseCanvas) {
            baseCanvas = document.createElement("canvas");
            baseCanvasRef.current = baseCanvas;
        }
        if (baseCanvas.width !== source.width || baseCanvas.height !== source.height) {
            baseCanvas.width = source.width;
            baseCanvas.height = source.height;
        }
        redrawCanvas(baseCanvas, strokes);
        visibleContext.clearRect(0, 0, visibleCanvas.width, visibleCanvas.height);
        visibleContext.drawImage(baseCanvas, 0, 0);
    }, [source, strokes]);

    const undo = () => {
        setHistory((current) => {
            const last = current.past.at(-1);
            if (!last) return current;
            return {
                past: current.past.slice(0, -1),
                future: [...current.future, last],
            };
        });
    };

    const redo = () => {
        setHistory((current) => {
            const last = current.future.at(-1);
            if (!last) return current;
            return {
                past: [...current.past, last],
                future: current.future.slice(0, -1),
            };
        });
    };

    const requestClose = () => {
        if (submitting) return;
        onClose();
    };

    // capture 阶段拦截 Escape（提交中禁用关窗）并处理 Mod+Z / Shift+Mod+Z 笔触撤销重做。
    const keyStateRef = useRef({ submitting, requestClose, undo, redo });
    keyStateRef.current = { submitting, requestClose, undo, redo };
    useEffect(() => {
        const onWindowKeyDown = (event: KeyboardEvent) => {
            if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                if (!keyStateRef.current.submitting) keyStateRef.current.requestClose();
                return;
            }
            const target = event.target as HTMLElement | null;
            if (target && (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable)) {
                return;
            }
            const mod = event.metaKey || event.ctrlKey;
            if (mod && event.key.toLowerCase() === "z") {
                event.preventDefault();
                event.stopPropagation();
                if (keyStateRef.current.submitting) return;
                if (event.shiftKey) keyStateRef.current.redo();
                else keyStateRef.current.undo();
            }
        };
        window.addEventListener("keydown", onWindowKeyDown, true);
        return () => window.removeEventListener("keydown", onWindowKeyDown, true);
    }, []);

    const startDraw = (event: ReactPointerEvent<HTMLCanvasElement>) => {
        if (event.button !== 0 || submitting) return;
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.setPointerCapture?.(event.pointerId);
        const startPoint = canvasPoint(event.currentTarget, event.clientX, event.clientY);
        const stroke: Stroke = {
            color,
            size: effectiveBrushSize,
            erase: tool === "erase",
            points: [startPoint],
        };
        drawingRef.current = stroke;
        drawStrokeDot(canvasRef.current, stroke, startPoint);
        setError("");
    };

    const moveDraw = (event: ReactPointerEvent<HTMLCanvasElement>) => {
        const stroke = drawingRef.current;
        if (!stroke) return;
        event.preventDefault();
        const prevPoint = stroke.points[stroke.points.length - 1];
        const nextPoint = canvasPoint(event.currentTarget, event.clientX, event.clientY);
        stroke.points.push(nextPoint);
        // 仅增量叠加当前一笔的新增线段，避免 4K 画布在高频 pointermove 时全量重绘所有历史笔触。
        if (prevPoint) {
            drawStrokeSegment(canvasRef.current, stroke, prevPoint, nextPoint);
        }
    };

    const stopDraw = (event: ReactPointerEvent<HTMLCanvasElement>) => {
        const stroke = drawingRef.current;
        if (!stroke) return;
        drawingRef.current = null;
        if (event.currentTarget.hasPointerCapture?.(event.pointerId)) {
            event.currentTarget.releasePointerCapture(event.pointerId);
        }
        setHistory((current) => ({
            past: [...current.past, stroke],
            future: [],
        }));
    };

    const handleModelChange = (model: string, channelId?: string) => {
        const patch = applyModelSelection(settings, model, channelId, "image");
        const nextChannelId = channelId ?? settings.imageChannelId;
        setModelSelectionPatch(patch);
        setSettings((previous) => ({
            ...previous,
            ...patch,
            model,
            imageModel: model,
            imageChannelId: nextChannelId,
            activeChannelId: nextChannelId || previous.activeChannelId,
        }));
        setError("");
    };

    const handleConfirm = async () => {
        const annotationCanvas = canvasRef.current;
        if (!source || !annotationCanvas || !strokes.length || submitting) return;
        if (isEditMode && !refEditSupported) {
            setError(capabilityError);
            return;
        }
        if (!canvasHasPaint(annotationCanvas)) {
            setError("当前标注已被全部擦除，请先绘制有效标注后再提交");
            return;
        }
        setError("");
        setSubmitting(true);
        try {
            if (!isEditMode) {
                const composite = composeAnnotatedCanvas(source, annotationCanvas);
                const blob = await canvasToPngBlob(composite);
                await onSaveAnnotated?.(blob, source.width, source.height);
                return;
            }
            const annotatedDataUrl = annotationCanvas.toDataURL("image/png");
            const compositeDataUrl = composeAnnotatedCanvas(source, annotationCanvas).toDataURL("image/png");
            const sourceDataUrl = source.dataUrl || imageElementToDataUrl(source.image, source.width, source.height);
            const prompt = resolveAnnotationEditPrompt(note, isSingleRefMode);
            await onSubmitAnnotationEdit?.({
                sourceDataUrl,
                annotatedDataUrl,
                compositeDataUrl,
                prompt,
                model: selectedModel,
                ...(selectedChannelId ? { channelId: selectedChannelId } : {}),
                ...(modelSelectionPatch ? { configPatch: modelSelectionPatch } : {}),
            });
        } catch (failure) {
            if (mountedRef.current) {
                setError(failure instanceof Error && failure.message ? failure.message : isEditMode ? "按标注生成提交失败" : "保存标注图片失败");
            }
        } finally {
            if (mountedRef.current) setSubmitting(false);
        }
    };

    const canConfirm = Boolean(source && strokes.length && refEditSupported && !submitting);

    return (
        <Modal
            title={null}
            open
            onCancel={requestClose}
            footer={null}
            width="min(1120px, calc(100vw - 32px))"
            centered
            keyboard={false}
            mask={{ closable: !submitting }}
            destroyOnHidden
            modalRender={(content) => (
                <div
                    data-canvas-no-zoom
                    onPointerDown={(event) => event.stopPropagation()}
                    onWheel={(event) => event.stopPropagation()}
                >
                    {content}
                </div>
            )}
        >
            <div className="flex flex-col gap-3" style={{ color: theme.node.text }}>
                <div
                    className="flex flex-wrap items-center gap-2 rounded-xl border p-2"
                    style={{ borderColor: theme.node.stroke, background: theme.node.panel }}
                >
                    <span className="px-1.5 text-sm font-semibold">{isEditMode ? "标注编辑" : "标注"}</span>
                    <span className="mx-1 h-5 w-px opacity-15" style={{ background: theme.node.text }} />
                    <ToolButton title="画笔" active={tool === "brush"} disabled={submitting} theme={theme} onClick={() => setTool("brush")}>
                        <Brush className="size-4" />
                    </ToolButton>
                    <ToolButton title="橡皮" active={tool === "erase"} disabled={submitting} theme={theme} onClick={() => setTool("erase")}>
                        <Eraser className="size-4" />
                    </ToolButton>
                    <div className="flex items-center gap-1.5 px-1" role="group" aria-label="画笔颜色">
                        {ANNOTATION_PALETTE.map((swatch) => {
                            const selected = color === swatch && tool === "brush";
                            return (
                                <button
                                    key={swatch}
                                    type="button"
                                    aria-label={`颜色 ${swatch}`}
                                    aria-pressed={selected}
                                    disabled={submitting}
                                    className="size-5 rounded-full border-2 transition disabled:cursor-not-allowed disabled:opacity-40"
                                    style={{
                                        background: swatch,
                                        borderColor: selected ? theme.node.activeStroke : "transparent",
                                        boxShadow: swatch === "#ffffff" ? "inset 0 0 0 1px rgba(0, 0, 0, 0.22)" : undefined,
                                    }}
                                    onClick={() => {
                                        setColor(swatch);
                                        setTool("brush");
                                    }}
                                />
                            );
                        })}
                    </div>
                    <div className="flex w-40 items-center gap-2 px-2">
                        <Brush className="size-3.5 opacity-55" />
                        <Slider
                            className="m-0 flex-1"
                            min={3}
                            max={maxBrushSize}
                            value={effectiveBrushSize}
                            disabled={submitting}
                            aria-label="笔刷粗细"
                            onChange={setBrushSize}
                        />
                        <span className="min-w-8 text-right text-[11px] tabular-nums opacity-65">{effectiveBrushSize}</span>
                    </div>
                    <span className="mx-1 h-5 w-px opacity-15" style={{ background: theme.node.text }} />
                    <ToolButton title="撤销 ⌘Z" disabled={!strokes.length || submitting} theme={theme} onClick={undo}>
                        <Undo2 className="size-4" />
                    </ToolButton>
                    <ToolButton title="重做 ⇧⌘Z" disabled={!redoStrokes.length || submitting} theme={theme} onClick={redo}>
                        <Redo2 className="size-4" />
                    </ToolButton>
                    <ToolButton
                        title="清空"
                        disabled={!strokes.length || submitting}
                        theme={theme}
                        onClick={() => setHistory({ past: [], future: [] })}
                    >
                        <RotateCcw className="size-4" />
                    </ToolButton>
                    <span className="min-w-0 flex-1" />
                    <Button
                        type="primary"
                        icon={isEditMode ? <Sparkles className="size-4" /> : <Save className="size-4" />}
                        loading={submitting}
                        disabled={!canConfirm}
                        onClick={() => void handleConfirm()}
                    >
                        {isEditMode ? "按标注生成" : "保存为新节点"}
                    </Button>
                </div>

                <div
                    className="flex min-h-[360px] items-center justify-center overflow-hidden rounded-xl border"
                    style={{ borderColor: theme.node.stroke, background: theme.node.fill }}
                >
                    {source ? (
                        <div className="relative inline-block max-h-[68vh] max-w-full overflow-hidden">
                            <img
                                src={source.url}
                                alt="待标注图片"
                                className="block max-h-[68vh] max-w-full select-none object-contain"
                                draggable={false}
                            />
                            <canvas
                                ref={canvasRef}
                                width={source.width}
                                height={source.height}
                                aria-label="涂鸦标注画布"
                                className="absolute inset-0 h-full w-full cursor-crosshair touch-none"
                                onPointerDown={startDraw}
                                onPointerMove={moveDraw}
                                onPointerUp={stopDraw}
                                onPointerCancel={stopDraw}
                            />
                        </div>
                    ) : (
                        <span className="text-sm opacity-60">{loadError || "正在读取图片…"}</span>
                    )}
                </div>

                {isEditMode ? (
                    <div
                        className="flex flex-col gap-2 rounded-xl border p-2.5"
                        style={{ borderColor: theme.node.stroke, background: theme.node.panel }}
                    >
                        <div className="flex flex-wrap items-center gap-2">
                            <div className="w-56 shrink-0">
                                <ModelPicker
                                    className="!h-9 !w-full !rounded-lg !text-xs"
                                    fullWidth
                                    config={settings}
                                    value={selectedModel}
                                    channelId={selectedChannelId || undefined}
                                    capability="image"
                                    showSelectedPrice={false}
                                    onMissingConfig={onMissingConfig}
                                    onChange={handleModelChange}
                                />
                            </div>
                            <Input
                                className="min-w-[200px] flex-1"
                                value={note}
                                disabled={submitting}
                                placeholder="可选补充说明（留空按彩色标注无缝修改对应区域）"
                                aria-label="补充说明"
                                onChange={(event) => {
                                    setNote(event.target.value);
                                    setError("");
                                }}
                                onPressEnter={() => {
                                    if (canConfirm) void handleConfirm();
                                }}
                            />
                        </div>
                        {capabilityError ? (
                            <p role="alert" className="m-0 text-xs text-red-500">
                                {capabilityError}
                            </p>
                        ) : singleRefNotice ? (
                            <p role="status" className="m-0 text-xs text-amber-600 dark:text-amber-400">
                                {singleRefNotice}
                            </p>
                        ) : null}
                    </div>
                ) : null}

                {error || loadError ? (
                    <p role="alert" className="m-0 text-xs text-red-500">
                        {error || loadError}
                    </p>
                ) : null}
            </div>
        </Modal>
    );
}

function ToolButton({
    title,
    active,
    disabled,
    theme,
    children,
    onClick,
}: {
    title: string;
    active?: boolean;
    disabled?: boolean;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    children: ReactNode;
    onClick: () => void;
}) {
    return (
        <Tooltip title={title}>
            <button
                type="button"
                aria-label={title}
                aria-pressed={active}
                disabled={disabled}
                className="grid size-9 place-items-center rounded-lg transition disabled:cursor-not-allowed disabled:opacity-25"
                style={{
                    background: active ? theme.toolbar.activeBg : "transparent",
                    color: active ? theme.toolbar.activeText : theme.toolbar.item,
                }}
                onClick={onClick}
            >
                {children}
            </button>
        </Tooltip>
    );
}

function composeAnnotatedCanvas(source: ImageAnnotationLoadedSource, annotationCanvas: HTMLCanvasElement): HTMLCanvasElement {
    const composite = document.createElement("canvas");
    composite.width = source.width;
    composite.height = source.height;
    const context = composite.getContext("2d");
    if (!context) throw new Error("无法创建合成画布");
    context.drawImage(source.image, 0, 0, composite.width, composite.height);
    context.drawImage(annotationCanvas, 0, 0);
    return composite;
}

function imageElementToDataUrl(image: HTMLImageElement, width: number, height: number) {
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法导出原图");
    context.drawImage(image, 0, 0, width, height);
    return canvas.toDataURL("image/png");
}

function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
    return new Promise((resolve, reject) => {
        if (typeof canvas.toBlob === "function") {
            canvas.toBlob((blob) => {
                if (blob) {
                    resolve(blob);
                    return;
                }
                try {
                    resolve(dataUrlToPngBlob(canvas.toDataURL("image/png")));
                } catch (error) {
                    reject(error instanceof Error ? error : new Error("合成图片导出失败"));
                }
            }, "image/png");
            return;
        }
        try {
            resolve(dataUrlToPngBlob(canvas.toDataURL("image/png")));
        } catch (error) {
            reject(error instanceof Error ? error : new Error("合成图片导出失败"));
        }
    });
}

function dataUrlToPngBlob(dataUrl: string): Blob {
    const comma = dataUrl.indexOf(",");
    const base64 = comma >= 0 ? dataUrl.slice(comma + 1) : "";
    const binary = base64 ? window.atob(base64) : "";
    const bytes = new Uint8Array(binary.length);
    for (let index = 0; index < binary.length; index += 1) {
        bytes[index] = binary.charCodeAt(index);
    }
    return new Blob([bytes], { type: "image/png" });
}

function canvasPoint(canvas: HTMLCanvasElement, clientX: number, clientY: number): Point {
    const rect = canvas.getBoundingClientRect();
    return {
        x: ((clientX - rect.left) / Math.max(1, rect.width)) * canvas.width,
        y: ((clientY - rect.top) / Math.max(1, rect.height)) * canvas.height,
    };
}

/** 扫描标注层像素 alpha 通道，拦截画完又全部擦净的空透明标注。 */
function canvasHasPaint(canvas: HTMLCanvasElement): boolean {
    if (canvas.width <= 0 || canvas.height <= 0) return false;
    const context = canvas.getContext("2d");
    if (!context || typeof context.getImageData !== "function") {
        // 轻量测试环境 mock 未实现 getImageData 时放行，避免误伤无关单测。
        return true;
    }
    const { data } = context.getImageData(0, 0, canvas.width, canvas.height);
    for (let index = 3; index < data.length; index += 4) {
        if (data[index] > 0) return true;
    }
    return false;
}

function redrawCanvas(canvas: HTMLCanvasElement | null, strokes: Stroke[]) {
    const context = canvas?.getContext("2d");
    if (!canvas || !context) return;
    context.clearRect(0, 0, canvas.width, canvas.height);
    strokes.forEach((stroke) => drawStroke(canvas, stroke));
}

function configureStrokeContext(context: CanvasRenderingContext2D, stroke: Stroke) {
    context.globalCompositeOperation = stroke.erase ? "destination-out" : "source-over";
    context.strokeStyle = stroke.color;
    context.fillStyle = stroke.color;
    context.lineWidth = stroke.size;
    context.lineCap = "round";
    context.lineJoin = "round";
}

function drawStrokeDot(canvas: HTMLCanvasElement | null, stroke: Stroke, point: Point) {
    const context = canvas?.getContext("2d");
    if (!context) return;
    context.save();
    configureStrokeContext(context, stroke);
    context.beginPath();
    context.arc(point.x, point.y, stroke.size / 2, 0, Math.PI * 2);
    context.fill();
    context.restore();
}

function drawStrokeSegment(canvas: HTMLCanvasElement | null, stroke: Stroke, from: Point, to: Point) {
    const context = canvas?.getContext("2d");
    if (!context) return;
    context.save();
    configureStrokeContext(context, stroke);
    context.beginPath();
    context.moveTo(from.x, from.y);
    context.lineTo(to.x, to.y);
    context.stroke();
    context.restore();
}

function drawStroke(canvas: HTMLCanvasElement | null, stroke: Stroke) {
    const context = canvas?.getContext("2d");
    if (!context || !stroke.points.length) return;
    context.save();
    configureStrokeContext(context, stroke);
    const first = stroke.points[0];
    if (stroke.points.length === 1) {
        context.beginPath();
        context.arc(first.x, first.y, stroke.size / 2, 0, Math.PI * 2);
        context.fill();
    } else {
        context.beginPath();
        context.moveTo(first.x, first.y);
        stroke.points.slice(1).forEach((point) => context.lineTo(point.x, point.y));
        context.stroke();
    }
    context.restore();
}
