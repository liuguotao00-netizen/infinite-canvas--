import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type DragEvent, type HTMLAttributes } from "react";
import { useParams } from "react-router";
import { FileText, Image as ImageIcon, Music2, Plus, Video, X } from "lucide-react";
import { Popover } from "antd";

import { ResourceVideo } from "@/shared/components/media/resource-media";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { reuseCanvasReferenceList } from "@/features/canvas/lib/canvas-render-memo";
import { buildAllCanvasResourceReferences, type CanvasResourceReference } from "../utils/canvas-resource-references";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { useCanvasMediaRuntime } from "./canvas-media-runtime";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";

/** 跨画布节点拖拽到参考芯片时使用的自定义 DataTransfer MIME 类型。 */
export const CANVAS_NODE_DRAG_MIME = "application/x-canvas-node-id";

const IMAGE_FILE_NAME_PATTERN = /\.(png|jpe?g|webp|gif|bmp|avif|svg)$/i;

function isImageFile(file: File): boolean {
    if (file.type && file.type.toLowerCase().startsWith("image/")) return true;
    return IMAGE_FILE_NAME_PATTERN.test(file.name);
}

function hasDataTransferType(dataTransfer: DataTransfer, type: string): boolean {
    return Array.from(dataTransfer.types || []).includes(type);
}

type CanvasNodeReferenceBarProps = {
    nodeId: string;
    connectedNodes: CanvasNodeData[];
    onDisconnect?: (fromNodeId: string, toNodeId: string) => void;
    onStartSelection?: (nodeId: string) => void;
    /** 点击参考卡片时一键向提示词光标处插入 `@引用` 芯片。 */
    onInsertReference?: (reference: CanvasResourceReference) => void;
    movableIds?: ReadonlySet<string>;
    onMove?: (nodeId: string, movedId: string, targetId: string) => void;
    /** 将画布上的其他节点拖放到指定参考芯片时触发，原地替换该参考槽位。 */
    onReplaceReferenceWithNode?: (oldSourceId: string, newSourceId: string) => void;
    /** 将本地图片文件拖放到指定参考芯片时触发，原地替换该参考槽位。 */
    onReplaceReferenceWithFile?: (oldSourceId: string, file: File) => void;
    /** 展示形态：default 用于放大编辑弹窗，peek 用于节点控制栏左上顶沿向左微斜探头卡片。 */
    variant?: "default" | "peek";
};

export function CanvasNodeReferenceBar({
    nodeId,
    connectedNodes,
    onDisconnect,
    onStartSelection,
    onInsertReference,
    movableIds,
    onMove,
    onReplaceReferenceWithNode,
    onReplaceReferenceWithFile,
    variant = "default",
}: CanvasNodeReferenceBarProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isPeek = variant === "peek";
    const prevReferencesRef = useRef<CanvasResourceReference[] | undefined>(undefined);
    const references = useMemo(() => {
        const stable = reuseCanvasReferenceList(prevReferencesRef.current, buildAllCanvasResourceReferences(connectedNodes));
        prevReferencesRef.current = stable;
        return stable;
    }, [connectedNodes]);
    const [drag, setDrag] = useState<{ sourceId: string; targetId?: string } | null>(null);
    const [replaceTargetId, setReplaceTargetId] = useState<string | null>(null);
    const dragType = `application/x-canvas-reference-${nodeId.toLowerCase()}`;
    useSyncExternalStore(subscribeImagePreviews, getImagePreviewRevision, getImagePreviewRevision);

    const canAcceptReplace = (event: DragEvent<HTMLDivElement>) => {
        if (onReplaceReferenceWithNode && hasDataTransferType(event.dataTransfer, CANVAS_NODE_DRAG_MIME)) {
            return true;
        }
        if (
            onReplaceReferenceWithFile &&
            (hasDataTransferType(event.dataTransfer, "Files") || (event.dataTransfer.files && event.dataTransfer.files.length > 0))
        ) {
            return true;
        }
        return false;
    };

    return (
        <div className={isPeek ? "flex items-end gap-2" : "mb-1.5"}>
            <div className={isPeek ? "flex items-end gap-2" : "flex min-h-9 items-center gap-1.5 overflow-x-auto pb-0.5"}>
                {references.map((reference, index) => {
                    const isMovable = Boolean(onMove && movableIds?.has(reference.nodeId));
                    const isReplaceable = Boolean(onReplaceReferenceWithNode || onReplaceReferenceWithFile);
                    const isReplaceHighlighted = replaceTargetId === reference.nodeId;

                    const dragProps: HTMLAttributes<HTMLDivElement> | undefined = isMovable || isReplaceable ? {
                        draggable: isMovable || undefined,
                        className: drag?.sourceId === reference.nodeId
                            ? "opacity-50"
                            : isReplaceHighlighted
                                ? "ring-2 ring-sky-500 ring-offset-1"
                                : drag?.targetId === reference.nodeId
                                    ? "outline-2 -outline-offset-2"
                                    : undefined,
                        onDragStart: isMovable
                            ? (event) => {
                                event.dataTransfer.setData(dragType, reference.nodeId);
                                event.dataTransfer.effectAllowed = "move";
                                setDrag({ sourceId: reference.nodeId });
                            }
                            : undefined,
                        onDragOver(event) {
                            if (isMovable && hasDataTransferType(event.dataTransfer, dragType)) {
                                event.preventDefault();
                                if (drag && drag.targetId !== reference.nodeId) setDrag({ ...drag, targetId: reference.nodeId });
                                return;
                            }
                            if (canAcceptReplace(event)) {
                                event.preventDefault();
                                event.stopPropagation();
                                event.dataTransfer.dropEffect = "copy";
                                if (replaceTargetId !== reference.nodeId) setReplaceTargetId(reference.nodeId);
                            }
                        },
                        onDragLeave(event) {
                            if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return;
                            setDrag((current) => (current?.targetId === reference.nodeId ? { ...current, targetId: undefined } : current));
                            setReplaceTargetId((current) => (current === reference.nodeId ? null : current));
                        },
                        onDragEnd() {
                            setDrag(null);
                            setReplaceTargetId(null);
                        },
                        onDrop(event) {
                            const movedId = event.dataTransfer.getData(dragType);
                            if (movedId && onMove) {
                                event.preventDefault();
                                event.stopPropagation();
                                setDrag(null);
                                setReplaceTargetId(null);
                                if (movedId === reference.nodeId) return;
                                const editor = document.activeElement;
                                if (editor instanceof HTMLElement && editor.isContentEditable && event.currentTarget.closest("[data-canvas-no-zoom]")?.contains(editor)) editor.blur();
                                onMove(nodeId, movedId, reference.nodeId);
                                return;
                            }

                            setReplaceTargetId(null);

                            const draggedNodeId = event.dataTransfer.getData(CANVAS_NODE_DRAG_MIME).trim();
                            if (draggedNodeId && onReplaceReferenceWithNode) {
                                event.preventDefault();
                                event.stopPropagation();
                                if (draggedNodeId === reference.nodeId || draggedNodeId === nodeId) return;
                                onReplaceReferenceWithNode(reference.nodeId, draggedNodeId);
                                return;
                            }

                            if (onReplaceReferenceWithFile && event.dataTransfer.files?.length) {
                                const imageFile = Array.from(event.dataTransfer.files).find(isImageFile);
                                if (!imageFile) return;
                                event.preventDefault();
                                event.stopPropagation();
                                onReplaceReferenceWithFile(reference.nodeId, imageFile);
                            }
                        },
                    } : undefined;

                    return (
                        <ReferenceItem
                            key={reference.id}
                            reference={reference}
                            index={index + 1}
                            isPeek={isPeek}
                            replaceHighlighted={isReplaceHighlighted}
                            onInsert={onInsertReference ? () => onInsertReference(reference) : undefined}
                            onRemove={() => onDisconnect?.(reference.nodeId, nodeId)}
                            dragProps={dragProps}
                        />
                    );
                })}
                <button
                    type="button"
                    className={
                        isPeek
                            ? "mb-0.5 grid size-11 shrink-0 cursor-pointer place-items-center rounded-[12px] border-[1.5px] border-dashed transition-all duration-150 hover:-translate-y-0.5 hover:border-solid"
                            : "grid size-9 shrink-0 cursor-pointer place-items-center rounded-[10px] border border-dashed bg-transparent transition hover:opacity-80"
                    }
                    style={{
                        borderColor: theme.toolbar.border,
                        color: theme.node.muted,
                        ...(isPeek
                            ? {
                                  background: colorTheme === "dark" ? "rgba(24, 24, 27, 0.92)" : "rgba(255, 255, 255, 0.95)",
                                  boxShadow: colorTheme === "dark" ? "0 6px 16px rgba(0, 0, 0, 0.32)" : "0 6px 16px rgba(15, 23, 42, 0.08)",
                              }
                            : undefined),
                    }}
                    title="从画布选择参考节点"
                    onClick={() => onStartSelection?.(nodeId)}
                >
                    <Plus className={isPeek ? "size-4" : "size-3.5"} />
                </button>
            </div>
        </div>
    );
}

function ReferenceItem({
    reference,
    index,
    isPeek,
    replaceHighlighted,
    onInsert,
    onRemove,
    dragProps,
}: {
    reference: CanvasResourceReference;
    index: number;
    isPeek?: boolean;
    replaceHighlighted?: boolean;
    onInsert?: () => void;
    onRemove: () => void;
    dragProps?: HTMLAttributes<HTMLDivElement>;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const projectId = useParams<{ id: string }>().id;
    const Icon = reference.kind === "image" ? ImageIcon : reference.kind === "video" ? Video : reference.kind === "audio" ? Music2 : FileText;
    const isMedia = reference.kind === "image" || reference.kind === "video";
    const rawPreviewUrl = reference.kind === "image" ? previewUrlFor(`canvas-node:${projectId}:${reference.nodeId}`, reference.previewSource) || reference.previewUrl : reference.previewUrl;
    const previewUrl = useResourceAccessUrl(reference.storageKey, rawPreviewUrl, { variant: reference.kind === "video" ? "playback" : "original" });
    return (
        <Popover placement="topLeft" mouseEnterDelay={0.15} content={<ReferencePreview reference={reference} previewUrl={previewUrl} />} arrow={!isMedia} destroyOnHidden={reference.kind === "video" || reference.kind === "audio"} styles={isMedia ? { container: { padding: 0, background: "transparent", boxShadow: "none" } } : undefined}>
            <div
                {...dragProps}
                data-reference-node-id={reference.nodeId}
                data-replace-target={replaceHighlighted ? "true" : undefined}
                role={onInsert ? "button" : undefined}
                tabIndex={onInsert ? 0 : undefined}
                title={onInsert ? `点击插入 @${reference.label}` : reference.title || reference.label}
                aria-label={onInsert ? `插入 @${reference.label}` : reference.title || reference.label}
                onClick={onInsert ? (event) => {
                    event.stopPropagation();
                    onInsert();
                } : undefined}
                onKeyDown={onInsert ? (event) => {
                    if (event.key !== "Enter" && event.key !== " ") return;
                    event.preventDefault();
                    event.stopPropagation();
                    onInsert();
                } : undefined}
                className={
                    isPeek
                        ? `group relative grid size-[52px] shrink-0 -rotate-[6deg] place-items-center rounded-[13px] border-[1.5px] transition-all duration-200 ease-out hover:z-10 hover:-translate-y-1.5 hover:rotate-0 hover:scale-105 ${onInsert ? "cursor-pointer" : ""} [&[draggable=true]]:cursor-grab [&[draggable=true]:active]:opacity-50 ${dragProps?.className ?? ""}`
                        : `group relative grid size-9 shrink-0 place-items-center rounded-[10px] border ${onInsert ? "cursor-pointer" : ""} [&[draggable=true]]:cursor-grab [&[draggable=true]:active]:opacity-50 ${dragProps?.className ?? ""}`
                }
                style={{
                    background: theme.toolbar.activeBg,
                    borderColor: replaceHighlighted
                        ? "#0ea5e9"
                        : isPeek
                          ? colorTheme === "dark"
                              ? "rgba(255, 255, 255, 0.22)"
                              : "rgba(255, 255, 255, 0.96)"
                          : theme.toolbar.border,
                    outlineColor: theme.node.text,
                    ...(isPeek
                        ? {
                              boxShadow: colorTheme === "dark"
                                  ? "0 10px 24px rgba(0, 0, 0, 0.48)"
                                  : "0 8px 20px rgba(15, 23, 42, 0.16)",
                          }
                        : undefined),
                }}
            >
                <span className="grid size-full place-items-center overflow-hidden rounded-[inherit]">
                    {reference.kind === "image" && previewUrl ? (
                        <img src={previewUrl} alt="" draggable={dragProps?.draggable ? false : undefined} className="size-full object-cover" />
                    ) : reference.kind === "video" ? (
                        <CanvasVideoPosterThumb
                            storageKey={previewUrl ? undefined : reference.storageKey}
                            fallbackUrl={previewUrl || reference.previewUrl}
                            alt=""
                            draggable={dragProps?.draggable ? false : undefined}
                            className="size-full object-cover"
                            fallbackIcon={<Icon className="size-4 opacity-65" />}
                        />
                    ) : (
                        <Icon className="size-4 opacity-65" />
                    )}
                </span>
                <span className="pointer-events-none absolute left-1 top-1 grid size-4 place-items-center rounded-full text-[10px] font-semibold leading-none" style={{ background: theme.toolbar.panel, color: theme.node.text }}>{index}</span>
                <button type="button" className="absolute right-0 top-0 grid size-5 place-items-center rounded-full border opacity-0 shadow-sm transition-opacity group-hover:opacity-100 focus-visible:opacity-100" style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border }} aria-label="断开参考连接" title="断开参考连接" onMouseDown={(event) => event.stopPropagation()} onClick={(event) => { event.stopPropagation(); onRemove(); }}><X className="size-3" /></button>
            </div>
        </Popover>
    );
}

function ReferenceVideoPreview({ reference, previewUrl }: { reference: CanvasResourceReference; previewUrl: string }) {
    const { playback } = useCanvasMediaRuntime();
    const videoRef = useRef<HTMLVideoElement>(null);
    const ownerId = `reference-video:${reference.nodeId}`;
    useEffect(() => playback.registerExternal(ownerId, () => videoRef.current?.pause()), [ownerId, playback]);
    return (
        <ResourceVideo
            ref={videoRef}
            src={previewUrl}
            className="block max-h-52 max-w-72 rounded-lg"
            autoPlay
            muted
            playsInline
            preload="metadata"
            onPlay={() => playback.claimExternal(ownerId)}
        />
    );
}

function ReferencePreview({ reference, previewUrl }: { reference: CanvasResourceReference; previewUrl?: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    if (reference.kind === "image" && previewUrl) return <img src={previewUrl} alt={reference.title} className="block max-h-52 max-w-72 rounded-lg object-contain" />;
    if (reference.kind === "video" && previewUrl) return <ReferenceVideoPreview reference={reference} previewUrl={previewUrl} />;
    if (reference.kind === "audio" && (previewUrl || reference.storageKey)) {
        const previewNode: CanvasNodeData = {
            id: `reference-preview:${reference.nodeId}`,
            type: CanvasNodeType.Audio,
            title: reference.title || "参考音频",
            position: { x: 0, y: 0 },
            width: 288,
            height: 144,
            metadata: { content: previewUrl || undefined, storageKey: reference.storageKey },
        };
        return (
            <div className="h-36 w-72">
                <CanvasAudioPlayer node={previewNode} theme={theme} />
            </div>
        );
    }
    return <div className="max-h-52 w-72 overflow-auto whitespace-pre-wrap text-sm">{reference.text || reference.title || "暂无内容"}</div>;
}
