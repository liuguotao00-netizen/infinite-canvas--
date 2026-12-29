import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { App } from "antd";
import { AlertCircle, Download, Eye, Loader2, Play, RefreshCw, WandSparkles } from "lucide-react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { downloadGeneratedImage, getProxyUrl, loadCorsSafeImageElement, uploadImage } from "@/shared/media/image-storage";
import { isAbortError } from "@/shared/lib/abort-error";
import {
    CanvasNodeType,
    type CanvasMediaConversionOperation,
    type CanvasMediaConversionState,
    type CanvasNodeData,
    type CanvasNodeMetadata,
} from "@/shared/types/canvas";
import {
    createDefaultMediaConversionState,
    MEDIA_CONVERSION_OPERATIONS,
    mediaConversionSourceFingerprint,
    transformMediaPixels,
} from "../../media/domain/media-conversion";
import type { NodeContentRendererProps } from "./canvas-node-types";

const MAX_LOCAL_CONVERSION_DIMENSION = 1024;

function isLocalOrRelativeUrl(url: string) {
    return url.startsWith("/") || url.startsWith("data:") || url.startsWith("blob:");
}

async function runBrowserImageConversion(
    sourceUrl: string,
    operation: CanvasMediaConversionOperation,
    signal: AbortSignal,
    options?: { edgeSensitivity?: number; maxDimension?: 1024 | 2048 },
): Promise<{ blob: Blob; width: number; height: number }> {
    const safeUrl = isLocalOrRelativeUrl(sourceUrl) ? sourceUrl : getProxyUrl(sourceUrl);
    const image = await loadCorsSafeImageElement(safeUrl, signal);
    const maxDim = options?.maxDimension === 2048 ? 2048 : MAX_LOCAL_CONVERSION_DIMENSION;
    const scale = Math.min(1, maxDim / Math.max(1, image.naturalWidth, image.naturalHeight));
    const width = Math.max(1, Math.round(image.naturalWidth * scale));
    const height = Math.max(1, Math.round(image.naturalHeight * scale));
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext("2d", { willReadFrequently: true });
    if (!ctx) throw new Error("当前浏览器不支持离屏画布图像预处理");
    ctx.drawImage(image, 0, 0, width, height);
    const input = ctx.getImageData(0, 0, width, height);
    const output = transformMediaPixels(input.data, width, height, operation, signal, {
        edgeSensitivity: options?.edgeSensitivity,
    });
    ctx.putImageData(new ImageData(new Uint8ClampedArray(output), width, height), 0, 0);
    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
    canvas.width = 0;
    canvas.height = 0;
    if (!blob) throw new Error("预处理结果编码失败");
    return { blob, width, height };
}

/**
 * 浏览器本地图像预处理节点（零外部模型服务依赖）：
 * - 读取上游图片，在浏览器本地运行灰度 / Canny 边缘 / 白底线稿 / Sobel 素描；
 * - 所有写入统一走 `onUpdateNodeMetadata` 进入标准画布命令流与撤销栈；
 * - 只读分享页或锁定节点禁止改写算法与重算，仅保留结果预览与下载。
 */
export function MediaConversionNodeContent({
    node,
    theme,
    readOnly = false,
    connectedNodes = [],
    onUpdateNodeMetadata,
}: NodeContentRendererProps) {
    const { message } = App.useApp();

    const mediaInputs = useMemo<CanvasNodeData[]>(() => {
        const list: CanvasNodeData[] = [];
        for (const candidate of connectedNodes) {
            if (
                candidate.type !== CanvasNodeType.Image &&
                candidate.type !== CanvasNodeType.Panorama &&
                candidate.type !== CanvasNodeType.MediaConversion
            ) {
                continue;
            }
            if (candidate.metadata?.content || candidate.metadata?.storageKey || candidate.metadata?.previewContent) {
                list.push(candidate);
            }
        }
        return list;
    }, [connectedNodes]);

    const hasMultipleInputs = mediaInputs.length > 1;
    const sourceNode = mediaInputs.length === 1 ? mediaInputs[0]! : null;

    const state = node.metadata?.mediaConversion ?? createDefaultMediaConversionState();
    const currentFingerprint = sourceNode ? mediaConversionSourceFingerprint(sourceNode) : "";
    const isStale = Boolean(
        !hasMultipleInputs &&
            state.status === "completed" &&
            node.metadata?.content &&
            (!currentFingerprint || state.sourceFingerprint !== currentFingerprint),
    );
    const effectiveStatus = isStale ? "stale" : state.status;
    const editable = !readOnly && !node.metadata?.locked && Boolean(onUpdateNodeMetadata);
    const [showSource, setShowSource] = useState(false);
    const [running, setRunning] = useState(false);
    const [downloading, setDownloading] = useState(false);
    const abortRef = useRef<AbortController | null>(null);

    useEffect(() => () => abortRef.current?.abort(), []);

    const sourceResourceId = resourceIdFromStorageKey(sourceNode?.metadata?.storageKey);
    const sourceUrl = sourceResourceId
        ? resourceFileUrl(sourceResourceId, undefined, { proxy: true })
        : sourceNode?.metadata?.content || sourceNode?.metadata?.previewContent || "";

    const resultResourceId = resourceIdFromStorageKey(node.metadata?.storageKey);
    const resultUrl = resultResourceId
        ? resourceFileUrl(resultResourceId, undefined, { proxy: true })
        : node.metadata?.content || "";

    const patchNodeMetadata = useCallback(
        (patch: Partial<CanvasNodeMetadata>, nextConversion?: Partial<CanvasMediaConversionState>) => {
            if (!editable || !onUpdateNodeMetadata) return;
            const currentConv = node.metadata?.mediaConversion ?? createDefaultMediaConversionState();
            onUpdateNodeMetadata(node.id, {
                ...patch,
                ...(nextConversion ? { mediaConversion: { ...currentConv, ...nextConversion } } : {}),
            });
        },
        [editable, node.id, node.metadata?.mediaConversion, onUpdateNodeMetadata],
    );

    const handleOperationChange = (operation: CanvasMediaConversionOperation) => {
        if (!editable) return;
        patchNodeMetadata({}, { operation, status: resultUrl ? "stale" : "idle", errorMessage: undefined });
    };

    const handleRunConversion = async () => {
        if (!editable || hasMultipleInputs || !sourceUrl || !sourceNode || running) return;
        abortRef.current?.abort();
        const controller = new AbortController();
        abortRef.current = controller;
        setRunning(true);
        patchNodeMetadata({}, { status: "processing", errorMessage: undefined });
        try {
            const { blob, width, height } = await runBrowserImageConversion(sourceUrl, state.operation, controller.signal, {
                edgeSensitivity: state.edgeSensitivity,
                maxDimension: state.maxDimension,
            });
            const uploaded = await uploadImage(new File([blob], `${state.operation}-${node.id}.png`, { type: "image/png" }));
            patchNodeMetadata(
                {
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    mimeType: uploaded.mimeType || "image/png",
                    bytes: uploaded.bytes,
                    naturalWidth: uploaded.width || width,
                    naturalHeight: uploaded.height || height,
                    status: "success",
                },
                {
                    status: "completed",
                    sourceNodeId: sourceNode.id,
                    sourceFingerprint: currentFingerprint,
                    resultWidth: uploaded.width || width,
                    resultHeight: uploaded.height || height,
                    errorMessage: undefined,
                    updatedAt: new Date().toISOString(),
                },
            );
            setShowSource(false);
        } catch (error) {
            if (isAbortError(error)) return;
            const reason = error instanceof Error && error.message.trim() ? error.message : "本地图像预处理失败";
            patchNodeMetadata({}, { status: "error", errorMessage: reason, updatedAt: new Date().toISOString() });
            message.error(reason);
        } finally {
            setRunning(false);
        }
    };

    const handleDownloadResult = async () => {
        if (!resultUrl || downloading) return;
        setDownloading(true);
        try {
            const basename = `${(node.title || "图像预处理").trim() || "图像预处理"}-${state.operation}`;
            await downloadGeneratedImage(resultUrl, basename, node.metadata?.mimeType || "image/png");
        } catch (error) {
            message.error(error instanceof Error && error.message.trim() ? error.message : "下载预处理结果失败");
        } finally {
            setDownloading(false);
        }
    };

    if (!sourceUrl && !resultUrl && !hasMultipleInputs) {
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-2 px-4 text-center" style={{ color: theme.node.muted }}>
                <WandSparkles className="size-5 opacity-60" />
                <span className="text-xs">连接一张图片即可本地提取线稿 / 边缘 / 灰度</span>
            </div>
        );
    }

    const activePreview = resultUrl && !showSource ? resultUrl : sourceUrl;

    return (
        <div className="flex h-full w-full flex-col overflow-hidden" style={{ background: theme.node.fill }}>
            <div className="relative min-h-0 flex-1 overflow-hidden bg-black/25">
                {activePreview ? (
                    <img src={activePreview} alt={node.title || "图像预处理"} draggable={false} className="h-full w-full select-none object-contain" />
                ) : hasMultipleInputs ? (
                    <div className="flex h-full w-full flex-col items-center justify-center gap-2 px-4 text-center text-amber-400">
                        <AlertCircle className="size-5" />
                        <span className="text-xs leading-5">当前连接了 {mediaInputs.length} 张上游图片，预处理节点仅支持单一输入，请断开多余连线</span>
                    </div>
                ) : null}

                {resultUrl ? (
                    <div className="absolute right-2 top-2 z-20 flex items-center gap-1.5">
                        <button
                            type="button"
                            aria-label="下载预处理结果"
                            title="下载预处理结果 PNG"
                            disabled={downloading}
                            className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-md bg-black/65 px-2 text-[11px] text-white/90 backdrop-blur transition-colors hover:bg-black/85 disabled:cursor-not-allowed disabled:opacity-50"
                            onMouseDown={(event) => event.stopPropagation()}
                            onClick={(event) => {
                                event.stopPropagation();
                                void handleDownloadResult();
                            }}
                        >
                            {downloading ? <Loader2 className="size-3 animate-spin" /> : <Download className="size-3" />}
                            <span>下载</span>
                        </button>
                        {sourceUrl ? (
                            <button
                                type="button"
                                className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-md bg-black/65 px-2 text-[11px] text-white/90 backdrop-blur transition-colors hover:bg-black/85"
                                onMouseDown={(event) => event.stopPropagation()}
                                onClick={(event) => {
                                    event.stopPropagation();
                                    setShowSource((current) => !current);
                                }}
                            >
                                <Eye className="size-3" />
                                <span>{showSource ? "看结果" : "看原图"}</span>
                            </button>
                        ) : null}
                    </div>
                ) : null}

                {hasMultipleInputs && activePreview ? (
                    <span
                        role="alert"
                        className="pointer-events-none absolute left-2 top-2 z-20 inline-flex items-center gap-1 rounded-md bg-amber-500/90 px-2 py-0.5 text-[11px] font-medium text-white backdrop-blur"
                    >
                        <AlertCircle className="size-3" />
                        <span>仅支持 1 张上游图片（当前 {mediaInputs.length} 张）</span>
                    </span>
                ) : effectiveStatus === "stale" ? (
                    <span className="pointer-events-none absolute left-2 top-2 z-20 inline-flex items-center gap-1 rounded-md bg-amber-500/85 px-2 py-0.5 text-[11px] font-medium text-white backdrop-blur">
                        <AlertCircle className="size-3" />
                        <span>上游已更新，需重新处理</span>
                    </span>
                ) : null}

                {running ? (
                    <div className="absolute inset-0 z-20 flex items-center justify-center gap-2 bg-black/55 text-xs text-white">
                        <Loader2 className="size-4 animate-spin" />
                        <span>本地像素处理中...</span>
                    </div>
                ) : null}
            </div>

            {editable ? (
                <div
                    className="shrink-0 space-y-2 border-t px-2.5 py-2"
                    data-canvas-no-zoom
                    style={{ borderColor: theme.node.stroke }}
                    onWheel={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <div className="grid grid-cols-4 gap-1">
                        {MEDIA_CONVERSION_OPERATIONS.map((item) => {
                            const selected = state.operation === item.id;
                            return (
                                <button
                                    key={item.id}
                                    type="button"
                                    title={item.description}
                                    aria-pressed={selected}
                                    disabled={running}
                                    className="h-6 truncate rounded-md border px-1 text-[11px] transition-colors"
                                    style={{
                                        borderColor: selected ? theme.node.activeStroke : theme.node.stroke,
                                        background: selected ? theme.toolbar.activeBg : "transparent",
                                        color: selected ? theme.toolbar.activeText : theme.node.muted,
                                    }}
                                    onClick={() => handleOperationChange(item.id)}
                                >
                                    {item.label}
                                </button>
                            );
                        })}
                    </div>

                    {(state.operation === "edge-canny" || state.operation === "invert-edge") ? (
                        <label className="flex items-center gap-2 text-[11px]" style={{ color: theme.node.muted }}>
                            <span className="w-11 shrink-0">边缘细节</span>
                            <input
                                type="range"
                                min={1}
                                max={100}
                                disabled={running}
                                value={state.edgeSensitivity ?? 50}
                                className="h-1.5 min-w-0 flex-1 cursor-pointer accent-current"
                                onChange={(event) =>
                                    patchNodeMetadata({}, { edgeSensitivity: Number(event.target.value), status: resultUrl ? "stale" : "idle" })
                                }
                            />
                            <span className="w-7 shrink-0 text-right tabular-nums">{state.edgeSensitivity ?? 50}</span>
                        </label>
                    ) : null}

                    {hasMultipleInputs ? (
                        <div role="alert" className="truncate text-[11px] text-amber-500">
                            预处理节点仅支持连接 1 张上游图片，请断开多余连线后再转换
                        </div>
                    ) : state.errorMessage && effectiveStatus === "error" ? (
                        <div className="truncate text-[11px] text-red-400" title={state.errorMessage}>
                            {state.errorMessage}
                        </div>
                    ) : null}

                    <div className="flex items-center justify-between gap-2">
                        <div className="inline-flex items-center gap-1">
                            {([1024, 2048] as const).map((dim) => {
                                const selected = (state.maxDimension ?? 1024) === dim;
                                return (
                                    <button
                                        key={dim}
                                        type="button"
                                        disabled={running}
                                        aria-pressed={selected}
                                        className="h-6 cursor-pointer rounded border px-1.5 text-[10px] tabular-nums transition-colors"
                                        style={{
                                            borderColor: selected ? theme.node.activeStroke : theme.node.stroke,
                                            background: selected ? theme.toolbar.activeBg : "transparent",
                                            color: selected ? theme.toolbar.activeText : theme.node.muted,
                                        }}
                                        onClick={() => patchNodeMetadata({}, { maxDimension: dim, status: resultUrl ? "stale" : "idle" })}
                                    >
                                        {dim === 1024 ? "1K" : "2K"}
                                    </button>
                                );
                            })}
                        </div>
                        <button
                            type="button"
                            disabled={hasMultipleInputs || !sourceUrl || running}
                            className="inline-flex h-7 shrink-0 items-center gap-1 rounded-md px-2.5 text-[11px] font-medium transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-45"
                            style={{ background: theme.toolbar.activeBg, color: theme.toolbar.activeText }}
                            onClick={() => void handleRunConversion()}
                        >
                            {running ? (
                                <Loader2 className="size-3 animate-spin" />
                            ) : resultUrl ? (
                                <RefreshCw className="size-3" />
                            ) : (
                                <Play className="size-3" />
                            )}
                            <span>{resultUrl ? "重新处理" : "本地转换"}</span>
                        </button>
                    </div>
                </div>
            ) : null}
        </div>
    );
}
