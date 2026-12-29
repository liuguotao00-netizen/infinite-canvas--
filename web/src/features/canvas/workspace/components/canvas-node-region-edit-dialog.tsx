import { useEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent, type ReactNode } from "react";
import { Modal, Tooltip } from "antd";
import { LoaderCircle, Redo2, RotateCcw, Undo2, X } from "lucide-react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { applyModelSelection } from "@/shared/lib/model-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import { buildGenerationConfig } from "../../generation/domain/config";
import {
    minImageEditRegionSide,
    missingRegionReferences,
    moveRegion,
    nextRegionIndex,
    regionFromPoints,
    regionMentionLabel,
    regionMentionToken,
    resizeRegion,
    resolveRegionEditSubmissionStrategy,
    syncRegionPrompt,
    type CanvasImageRegionEditPayload,
    type ImageEditRegion,
    type ImageEditRegionSize,
    type ImageRegionResizeHandle,
} from "../../media/domain/image-region-edit";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasPromptChipInput } from "../shared/canvas-prompt-chip-input";
import "./canvas-studio-modal.css";
import "./canvas-node-region-edit-dialog.css";

type LoadedRegionEditSource = {
    image: HTMLImageElement;
    size: ImageEditRegionSize;
    url: string;
    dispose: () => void;
};

/** 区域编辑画布渲染端口：由组合根 `use-canvas-editor.ts` 注入 `media/adapters/image-region-edit.ts`，严禁 UI 层直引 adapter。 */
export type RegionEditCanvasRenderers = {
    loadSourceImage: (sourceUrl: string, storageKey?: string, signal?: AbortSignal) => Promise<LoadedRegionEditSource>;
    renderAnnotatedImage: (image: HTMLImageElement, regions: readonly ImageEditRegion[]) => string;
    exportMask: (size: ImageEditRegionSize, regions: readonly ImageEditRegion[]) => string;
    renderThumbnail: (image: HTMLImageElement, region: ImageEditRegion, maxEdge?: number) => string;
};

type RegionEditDialogProps = {
    open: boolean;
    node: CanvasNodeData | null;
    config: AiConfig;
    renderers: RegionEditCanvasRenderers;
    onClose: () => void;
    onMissingConfig: () => void;
    onConfirm: (payload: CanvasImageRegionEditPayload) => void | Promise<void>;
};

type Point = { x: number; y: number };

type DragState =
    | { kind: "create"; pointerId: number; start: Point }
    | { kind: "move"; pointerId: number; index: number; origin: Point; initial: ImageEditRegion }
    | { kind: "resize"; pointerId: number; index: number; handle: ImageRegionResizeHandle; initial: ImageEditRegion };

const CORNERS: ImageRegionResizeHandle[] = ["nw", "ne", "sw", "se"];

/** 可视化多框区域标注工作室弹窗：大画幅精密取景框 + 微缩裁切条 + @区域N 提示词同步。 */
export function CanvasNodeRegionEditDialog(props: RegionEditDialogProps) {
    const rawContent = props.node?.metadata?.content || props.node?.metadata?.previewContent || "";
    const storageKey = props.node?.metadata?.storageKey;
    if (!props.open || !props.node || (!rawContent && !storageKey)) return null;
    return (
        <RegionEditDialogBody
            key={`${props.node.id}:${storageKey || ""}:${rawContent}`}
            {...props}
            node={props.node}
            rawContent={rawContent}
            storageKey={storageKey}
        />
    );
}

function isEditableElement(target: EventTarget | null) {
    if (!(target instanceof HTMLElement)) return false;
    return target.tagName === "TEXTAREA" || target.tagName === "INPUT" || target.isContentEditable;
}

function RegionEditDialogBody({
    node,
    rawContent,
    storageKey,
    config,
    renderers,
    onClose,
    onMissingConfig,
    onConfirm,
}: Omit<RegionEditDialogProps, "node"> & { node: CanvasNodeData; rawContent: string; storageKey?: string }) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const surfaceRef = useRef<HTMLDivElement>(null);
    const dragRef = useRef<DragState | null>(null);
    const dragBeforeRef = useRef<ImageEditRegion[] | null>(null);
    const regionsRef = useRef<ImageEditRegion[]>([]);
    const thumbnailCacheRef = useRef(new Map<string, string>());
    const renderersRef = useRef(renderers);
    renderersRef.current = renderers;
    const mountedRef = useRef(true);

    const [source, setSource] = useState<LoadedRegionEditSource | null>(null);
    const [loadError, setLoadError] = useState("");
    const [regions, setRegions] = useState<ImageEditRegion[]>([]);
    const [past, setPast] = useState<ImageEditRegion[][]>([]);
    const [future, setFuture] = useState<ImageEditRegion[][]>([]);
    const [selected, setSelected] = useState<number | null>(null);
    const [focusRequest, setFocusRequest] = useState(0);
    const [draft, setDraft] = useState<Omit<ImageEditRegion, "index"> | null>(null);
    const [dragging, setDragging] = useState(false);
    const [prompt, setPrompt] = useState("");
    const [error, setError] = useState("");
    const [submitting, setSubmitting] = useState(false);
    const [settings, setSettings] = useState<AiConfig>(() => {
        const base = buildGenerationConfig(config, node, "image");
        const model = base.imageModel || base.model;
        return { ...base, model, imageModel: model };
    });

    regionsRef.current = regions;
    const size = source?.size ?? null;

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        let activeLoaded: LoadedRegionEditSource | null = null;
        thumbnailCacheRef.current.clear();
        setSource(null);
        setLoadError("");
        void renderersRef.current
            .loadSourceImage(rawContent, storageKey, controller.signal)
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
                setLoadError(failure instanceof Error && failure.message ? failure.message : "图片读取失败");
            });
        return () => {
            controller.abort();
            activeLoaded?.dispose();
            activeLoaded = null;
        };
    }, [rawContent, storageKey]);

    const applyRegions = (next: ImageEditRegion[], previous: ImageEditRegion[]) => {
        setRegions(next);
        setPrompt((current) => syncRegionPrompt(current, previous, next));
        setError("");
    };

    const commit = (next: ImageEditRegion[], before = regionsRef.current) => {
        setPast((items) => [...items, before]);
        setFuture([]);
        applyRegions(next, before);
    };

    const undo = () => {
        const previous = past.at(-1);
        if (!previous) return;
        setPast((items) => items.slice(0, -1));
        setFuture((items) => [...items, regionsRef.current]);
        applyRegions(previous, regionsRef.current);
        setSelected(null);
    };

    const redo = () => {
        const next = future.at(-1);
        if (!next) return;
        setFuture((items) => items.slice(0, -1));
        setPast((items) => [...items, regionsRef.current]);
        applyRegions(next, regionsRef.current);
        setSelected(null);
    };

    const removeRegion = (index: number) => {
        commit(regionsRef.current.filter((region) => region.index !== index));
        if (selected === index) setSelected(null);
    };

    const requestClose = () => {
        if (submitting) return;
        onClose();
    };

    // capture 阶段拦截 Escape，优先取消当前选框，其次关闭弹窗（提交中不可关闭），同时避免穿透底层画布快捷键。
    const escapeStateRef = useRef({ selected, submitting, requestClose, setSelected });
    escapeStateRef.current = { selected, submitting, requestClose, setSelected };
    useEffect(() => {
        const onWindowKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            if (document.querySelector('[data-canvas-resource-mention-menu="true"], .ant-image-preview-wrap, .ant-image-preview-root')) return;
            event.preventDefault();
            event.stopPropagation();
            const current = escapeStateRef.current;
            if (current.submitting) return;
            if (current.selected !== null) {
                current.setSelected(null);
                return;
            }
            current.requestClose();
        };
        window.addEventListener("keydown", onWindowKeyDown, true);
        return () => window.removeEventListener("keydown", onWindowKeyDown, true);
    }, []);

    // 拖拽中不重绘缩略图，松手后按最终坐标键缓存裁剪。
    const thumbnails = useMemo(() => {
        const result = new Map<number, string>();
        if (!source) return result;
        for (const region of regions) {
            const key = `${region.x},${region.y},${region.width},${region.height}`;
            let url = thumbnailCacheRef.current.get(key);
            if (!url && !dragging) {
                url = renderersRef.current.renderThumbnail(source.image, region);
                if (url) thumbnailCacheRef.current.set(key, url);
            }
            if (url) result.set(region.index, url);
        }
        return result;
    }, [dragging, regions, source]);

    const orderedRegions = useMemo(() => [...regions].sort((a, b) => a.index - b.index), [regions]);
    const mentionReferences = useMemo<CanvasResourceReference[]>(
        () =>
            orderedRegions.map((region) => ({
                id: `region-${region.index}`,
                nodeId: "",
                kind: "image",
                label: regionMentionLabel(region.index),
                title: `${regionMentionLabel(region.index)} · ${region.width}×${region.height}`,
                mentionToken: regionMentionToken(region.index),
                previewUrl: thumbnails.get(region.index),
                active: true,
            })),
        [orderedRegions, thumbnails],
    );

    const activeModel = settings.imageModel || settings.model;
    const activeChannelId = settings.imageChannelId || settings.activeChannelId;
    const capabilities = useMemo(
        () => imageExecutionCapabilities(settings, activeModel, activeChannelId),
        [activeChannelId, activeModel, settings],
    );
    const strategy = useMemo(() => resolveRegionEditSubmissionStrategy(capabilities), [capabilities]);
    const trimmedPrompt = prompt.trim();
    const canSubmit = Boolean(source && size && regions.length && trimmedPrompt && strategy.canSubmit && !submitting);

    const pointAt = (clientX: number, clientY: number): Point => {
        const rect = surfaceRef.current!.getBoundingClientRect();
        return {
            x: ((clientX - rect.left) / Math.max(1, rect.width)) * size!.width,
            y: ((clientY - rect.top) / Math.max(1, rect.height)) * size!.height,
        };
    };

    const beginDrag = (event: ReactPointerEvent<HTMLElement>, state: DragState) => {
        if (event.button !== 0 || dragRef.current || !size || submitting) return;
        event.preventDefault();
        event.stopPropagation();
        surfaceRef.current?.setPointerCapture(event.pointerId);
        surfaceRef.current?.focus({ preventScroll: true });
        dragRef.current = state;
        dragBeforeRef.current = regionsRef.current;
        setDragging(true);
    };

    const onSurfacePointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId || !size) return;
        event.preventDefault();
        const point = pointAt(event.clientX, event.clientY);
        if (drag.kind === "create") {
            setDraft(regionFromPoints(drag.start, point, size));
            return;
        }
        if (drag.kind === "move") {
            const next = moveRegion(drag.initial, point.x - drag.origin.x, point.y - drag.origin.y, size);
            setRegions((current) => current.map((region) => (region.index === drag.index ? next : region)));
            return;
        }
        const resized = resizeRegion(drag.initial, drag.handle, point, size);
        setRegions((current) => current.map((region) => (region.index === drag.index ? resized : region)));
    };

    const finishDrag = (event: ReactPointerEvent<HTMLDivElement>) => {
        const drag = dragRef.current;
        if (!drag || drag.pointerId !== event.pointerId || !size) return;
        dragRef.current = null;
        if (surfaceRef.current?.hasPointerCapture(event.pointerId)) {
            surfaceRef.current.releasePointerCapture(event.pointerId);
        }
        const before = dragBeforeRef.current || regionsRef.current;
        dragBeforeRef.current = null;
        setDragging(false);
        if (drag.kind === "create") {
            const rect = regionFromPoints(drag.start, pointAt(event.clientX, event.clientY), size);
            setDraft(null);
            const min = minImageEditRegionSide(size);
            if (rect.width < min || rect.height < min) {
                setSelected(null);
                return;
            }
            const index = nextRegionIndex(regionsRef.current);
            commit([...regionsRef.current, { index, ...rect }], before);
            setSelected(index);
            setFocusRequest((value) => value + 1);
            return;
        }
        const current = regionsRef.current;
        const movedOrResized = before.some((region, position) => {
            const target = current[position];
            return !target || target.x !== region.x || target.y !== region.y || target.width !== region.width || target.height !== region.height;
        });
        if (movedOrResized) {
            setPast((items) => [...items, before]);
            setFuture([]);
        }
    };

    const onSurfaceKeyDown = (event: ReactKeyboardEvent<HTMLDivElement>) => {
        if (submitting || isEditableElement(event.target)) return;
        const mod = event.metaKey || event.ctrlKey;
        if ((event.key === "Delete" || event.key === "Backspace") && selected !== null) {
            event.preventDefault();
            removeRegion(selected);
        } else if (mod && event.key.toLowerCase() === "z") {
            event.preventDefault();
            if (event.shiftKey) redo();
            else undo();
        }
    };

    const submit = async (promptOverride?: string) => {
        if (!source || !size || submitting) return;
        const effectivePrompt = (promptOverride ?? prompt).trim();
        if (!strategy.canSubmit) {
            setError(strategy.reason || "所选模型不支持参考图编辑");
            return;
        }
        if (!regions.length) {
            setError("请先在图片上框选至少一个区域");
            return;
        }
        if (!effectivePrompt) {
            setError("请写下修改要求，可用 @区域1 指定区域");
            return;
        }
        const missing = missingRegionReferences(effectivePrompt, regions);
        if (missing.length) {
            setError(`提示词引用了不存在的 ${missing.map((index) => regionMentionToken(index)).join("、")}`);
            return;
        }
        let annotatedDataUrl: string;
        let maskDataUrl: string;
        try {
            annotatedDataUrl = renderersRef.current.renderAnnotatedImage(source.image, orderedRegions);
            maskDataUrl = renderersRef.current.exportMask(size, orderedRegions);
        } catch (failure) {
            setError(failure instanceof Error ? failure.message : "区域标注导出失败");
            return;
        }
        setError("");
        setSubmitting(true);
        try {
            await onConfirm({
                prompt: effectivePrompt,
                regions: orderedRegions,
                size,
                annotatedDataUrl,
                maskDataUrl,
                generationConfig: {
                    model: activeModel,
                    imageModel: activeModel,
                    imageChannelId: activeChannelId,
                    size: settings.size,
                    quality: settings.quality,
                    imageResolution: settings.imageResolution,
                    count: settings.count,
                    transparentBackground: settings.transparentBackground,
                    imageParameters: settings.imageParameters,
                },
            });
        } catch (failure) {
            if (mountedRef.current) {
                setError(failure instanceof Error && failure.message ? failure.message : "区域编辑提交失败");
            }
        } finally {
            if (mountedRef.current) setSubmitting(false);
        }
    };

    const percentStyle = (rect: Omit<ImageEditRegion, "index">): CSSProperties =>
        size
            ? {
                  left: `${(rect.x / size.width) * 100}%`,
                  top: `${(rect.y / size.height) * 100}%`,
                  width: `${(rect.width / size.width) * 100}%`,
                  height: `${(rect.height / size.height) * 100}%`,
              }
            : {};

    const alertMessage = error || loadError || (!strategy.canSubmit ? strategy.reason : "");

    return (
        <Modal
            open
            centered
            closable={false}
            keyboard={false}
            mask={{ closable: !submitting }}
            footer={null}
            width="min(1040px, calc(100vw - 48px))"
            className="atelier-modal"
            destroyOnHidden
            onCancel={requestClose}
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
            <div
                data-atelier-theme={colorTheme}
                aria-label="区域标注"
                className="atelier-shell grid h-[min(620px,calc(100dvh-48px))] grid-cols-1 overflow-hidden rounded-2xl md:grid-cols-[minmax(0,1fr)_316px]"
            >
                {/* 左：沉浸式大画幅取景舞台 */}
                <section className="atelier-stage relative flex min-h-0 flex-col items-center justify-center px-8 pb-16 pt-8" aria-label="标注画面">
                    {source && size ? (
                        <div className="rgn-frame relative max-w-full leading-none">
                            <img src={source.url} alt="待标注图片" draggable={false} />
                            <div
                                ref={surfaceRef}
                                role="application"
                                tabIndex={0}
                                aria-label="在图片上拖拽框选需要修改的区域，可框选多个"
                                className="rgn-surface"
                                onPointerDown={(event) => {
                                    if (event.target !== event.currentTarget) return;
                                    setSelected(null);
                                    beginDrag(event, {
                                        kind: "create",
                                        pointerId: event.pointerId,
                                        start: pointAt(event.clientX, event.clientY),
                                    });
                                }}
                                onPointerMove={onSurfacePointerMove}
                                onPointerUp={finishDrag}
                                onPointerCancel={finishDrag}
                                onKeyDown={onSurfaceKeyDown}
                            >
                                {regions.map((region) => {
                                    const active = region.index === selected;
                                    return (
                                        <div
                                            key={region.index}
                                            data-region-index={region.index}
                                            className={`atelier-reticle cursor-move${active ? " is-active" : ""}`}
                                            style={percentStyle(region)}
                                            onPointerDown={(event) => {
                                                setSelected(region.index);
                                                beginDrag(event, {
                                                    kind: "move",
                                                    pointerId: event.pointerId,
                                                    index: region.index,
                                                    origin: pointAt(event.clientX, event.clientY),
                                                    initial: region,
                                                });
                                            }}
                                        >
                                            <span className="atelier-reticle-tag">{String(region.index).padStart(2, "0")}</span>
                                            {CORNERS.map((corner) => (
                                                <span
                                                    key={corner}
                                                    aria-hidden
                                                    data-corner={corner}
                                                    className="atelier-reticle-corner"
                                                    onPointerDown={(event) => {
                                                        setSelected(region.index);
                                                        beginDrag(event, {
                                                            kind: "resize",
                                                            pointerId: event.pointerId,
                                                            index: region.index,
                                                            handle: corner,
                                                            initial: region,
                                                        });
                                                    }}
                                                />
                                            ))}
                                            {active ? (
                                                <button
                                                    type="button"
                                                    aria-label={`删除${regionMentionLabel(region.index)}`}
                                                    className="rgn-box-delete"
                                                    onPointerDown={(event) => event.stopPropagation()}
                                                    onClick={() => removeRegion(region.index)}
                                                >
                                                    <X className="size-3" strokeWidth={2.4} />
                                                </button>
                                            ) : null}
                                        </div>
                                    );
                                })}
                                {draft ? <div className="atelier-reticle is-draft" style={percentStyle(draft)} /> : null}
                            </div>
                        </div>
                    ) : (
                        <p className="m-0 text-xs" style={{ color: "var(--a-muted)" }}>
                            {loadError || "正在读取图片…"}
                        </p>
                    )}

                    {/* 底部极薄光学悬浮 HUD */}
                    <div
                        className="atelier-hud absolute bottom-5 left-1/2 z-10 flex h-8 -translate-x-1/2 items-center gap-0.5 rounded-full px-2 text-xs"
                        role="toolbar"
                        aria-label="区域标注工具"
                    >
                        <DockButton title="撤销 ⌘Z" disabled={!past.length || submitting} onClick={undo}>
                            <Undo2 className="size-3.5" strokeWidth={1.7} />
                        </DockButton>
                        <DockButton title="重做 ⇧⌘Z" disabled={!future.length || submitting} onClick={redo}>
                            <Redo2 className="size-3.5" strokeWidth={1.7} />
                        </DockButton>
                        <DockButton
                            title="清空全部区域"
                            disabled={!regions.length || submitting}
                            onClick={() => {
                                commit([]);
                                setSelected(null);
                            }}
                        >
                            <RotateCcw className="size-3.5" strokeWidth={1.7} />
                        </DockButton>
                        <span aria-hidden="true" className="mx-1 h-3 w-px" style={{ background: "var(--a-hairline-strong)" }} />
                        <span className="whitespace-nowrap px-1.5 tabular-nums" style={{ color: "var(--a-muted)" }} aria-live="polite">
                            {regions.length ? `已标记 ${regions.length} 处` : "在画面上拖拽框选区域"}
                        </span>
                    </div>
                </section>

                {/* 右：无框一体化创作控制面 */}
                <aside className="atelier-panel flex min-h-0 flex-col px-5 pb-5 pt-4">
                    <div className="flex items-center justify-between gap-2">
                        <h2 className="m-0 text-sm font-semibold tracking-tight" style={{ color: "var(--a-text)" }}>
                            区域标注
                        </h2>
                        <button
                            type="button"
                            className="atelier-ghost grid size-7 shrink-0 place-items-center rounded-lg"
                            aria-label="关闭"
                            disabled={submitting}
                            onClick={requestClose}
                        >
                            <X className="size-3.5" strokeWidth={1.75} />
                        </button>
                    </div>

                    {/* 微缩裁切胶片行（无选区时仅轻字提示，彻底去除空态虚线大盒） */}
                    <div className="mt-4 shrink-0">
                        {orderedRegions.length ? (
                            <div className="flex items-start gap-2.5 overflow-x-auto pb-1 pt-1">
                                {orderedRegions.map((region) => {
                                    const label = regionMentionLabel(region.index);
                                    const thumbnail = thumbnails.get(region.index);
                                    const active = region.index === selected;
                                    return (
                                        <div key={region.index} className="rgn-tile relative flex shrink-0 flex-col items-center gap-1">
                                            <button
                                                type="button"
                                                className="relative block size-11 cursor-pointer overflow-hidden rounded-lg border-0 p-0 transition-shadow"
                                                style={{
                                                    background: "var(--a-well)",
                                                    boxShadow: active
                                                        ? "0 0 0 1.5px var(--a-reticle)"
                                                        : "0 0 0 1px var(--a-hairline-strong)",
                                                }}
                                                aria-pressed={active}
                                                aria-label={`选中${label}`}
                                                onClick={() => setSelected(region.index)}
                                            >
                                                {thumbnail ? (
                                                    <img src={thumbnail} alt="" draggable={false} className="size-full object-cover" />
                                                ) : null}
                                                <span className="pointer-events-none absolute bottom-0.5 left-0.5 rounded bg-black/70 px-1 font-mono text-[10px] leading-4 text-white">
                                                    {String(region.index).padStart(2, "0")}
                                                </span>
                                            </button>
                                            <span className="text-[11px] leading-none" style={{ color: active ? "var(--a-text)" : "var(--a-faint)" }}>
                                                {label}
                                            </span>
                                            <button
                                                type="button"
                                                className="rgn-tile-remove"
                                                aria-label={`删除${label}`}
                                                disabled={submitting}
                                                onClick={() => removeRegion(region.index)}
                                            >
                                                <X className="size-2.5" strokeWidth={2.4} />
                                            </button>
                                        </div>
                                    );
                                })}
                            </div>
                        ) : (
                            <p className="m-0 py-1 text-xs" style={{ color: "var(--a-faint)" }}>
                                在左侧画面拖拽框选，自动插入 @区域 引用
                            </p>
                        )}
                    </div>

                    {/* 哑光无硬边提示词编辑槽 */}
                    <div className="atelier-well atelier-well-focus mt-3 flex min-h-0 flex-1 flex-col rounded-xl">
                        <CanvasPromptChipInput
                            value={prompt}
                            references={mentionReferences}
                            mentionMenuTitle="插入已选区域"
                            sendOnEnter={false}
                            focusEndTrigger={focusRequest}
                            readOnly={submitting}
                            onSubmit={(nextValue) => void submit(nextValue)}
                            onChange={(value) => {
                                setPrompt(value);
                                setError("");
                            }}
                            containerClassName="flex min-h-0 flex-1 flex-col"
                            className="rgn-editor-surface h-full min-h-0 w-full flex-1 px-3.5 py-3 text-[13px]"
                            style={{ color: theme.node.text }}
                            placeholder={regions.length ? "描述修改要求，例如：@区域1 换成复古灯笼" : "先在左侧框选区域"}
                            placeholderClassName="!left-3.5 !top-3 !leading-7 opacity-40"
                            ariaLabel="区域修改提示词"
                        />
                        <div className="flex items-center justify-between px-3.5 pb-2.5 text-[11px]" style={{ color: "var(--a-faint)" }}>
                            <span>输入 @ 插入区域</span>
                            <span className="font-mono">⌘ ↵</span>
                        </div>
                    </div>

                    {alertMessage ? (
                        <p role="alert" className="m-0 mt-2.5 text-xs leading-snug" style={{ color: "var(--a-danger)" }}>
                            {alertMessage}
                        </p>
                    ) : null}

                    {/* 底部一体化控台：哑光轻触模型与参数 + 黑白反色主按钮 */}
                    <footer className="atelier-picker-host mt-4 space-y-2">
                        <ModelPicker
                            className="!h-9 !w-full !min-w-0 !justify-start !rounded-xl !text-xs !font-medium"
                            fullWidth
                            config={settings}
                            value={activeModel}
                            channelId={activeChannelId || undefined}
                            capability="image"
                            showSelectedPrice={false}
                            onMissingConfig={onMissingConfig}
                            onChange={(model, channelId) =>
                                setSettings((previous) => {
                                    const patch = applyModelSelection(previous, model, channelId, "image");
                                    const nextChannelId = channelId ?? previous.imageChannelId;
                                    return {
                                        ...previous,
                                        ...patch,
                                        model,
                                        imageModel: model,
                                        imageChannelId: nextChannelId,
                                        activeChannelId: nextChannelId,
                                    };
                                })
                            }
                        />
                        <div className="flex items-center gap-2">
                            <CanvasImageSettingsPopover
                                config={settings}
                                placement="topLeft"
                                countLimit={strategy.maxOutputs > 0 ? strategy.maxOutputs : undefined}
                                buttonClassName="!h-9 !max-w-[180px] !justify-start !rounded-xl !px-3 !text-xs"
                                onConfigChange={(key, value) => setSettings((previous) => ({ ...previous, [key]: value }))}
                            />
                            <button
                                type="button"
                                disabled={!canSubmit}
                                className="atelier-cta flex h-9 flex-1 items-center justify-center gap-1.5 rounded-xl text-xs font-medium"
                                onClick={() => void submit()}
                            >
                                {submitting ? <LoaderCircle className="size-3.5 animate-spin" aria-hidden="true" /> : null}
                                <span>生成</span>
                            </button>
                        </div>
                    </footer>
                </aside>
            </div>
        </Modal>
    );
}

function DockButton({ title, disabled, onClick, children }: { title: string; disabled?: boolean; onClick: () => void; children: ReactNode }) {
    return (
        <Tooltip title={title}>
            <button type="button" className="atelier-ghost grid size-6 place-items-center rounded-full" aria-label={title} disabled={disabled} onClick={onClick}>
                {children}
            </button>
        </Tooltip>
    );
}
