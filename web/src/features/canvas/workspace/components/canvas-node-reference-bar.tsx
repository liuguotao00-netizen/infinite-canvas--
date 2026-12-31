import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ChangeEvent, type DragEvent, type HTMLAttributes } from "react";
import { useParams } from "react-router";
import { FileText, FolderOpen, Image as ImageIcon, MousePointer, Music2, Plus, Upload, Video, X } from "lucide-react";
import { Dropdown, Popover } from "antd";

import { ResourceVideo } from "@/shared/components/media/resource-media";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { getImagePreviewRevision, previewUrlFor, subscribeImagePreviews } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { reuseCanvasReferenceList } from "@/features/canvas/lib/canvas-render-memo";
import { buildAllCanvasResourceReferences, resolveReferenceSourceNodeId, type CanvasResourceReference } from "../utils/canvas-resource-references";
import type { CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";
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
    /** 完整画布节点与连线上下文，用于为 ColorGrade 等依赖上游视觉源的节点回溯缩略图。 */
    allNodes?: readonly CanvasNodeData[];
    connections?: readonly CanvasConnection[];
    onDisconnect?: (fromNodeId: string, toNodeId: string) => void;
    onStartSelection?: (nodeId: string) => void;
    /** 上传本地文件并在当前节点左侧新建媒体参考节点、自动连线。 */
    onUploadFiles?: (nodeId: string, files: File[]) => void;
    /** 打开素材库并在选择素材后自动新建节点连入当前节点。 */
    onOpenAssetPicker?: (nodeId: string) => void;
    /** 点击参考卡片时一键向提示词光标处插入 `@引用` 芯片。 */
    onInsertReference?: (reference: CanvasResourceReference) => void;
    movableIds?: ReadonlySet<string>;
    onMove?: (nodeId: string, movedId: string, targetId: string) => void;
    /** 将画布上的其他节点拖放到指定参考芯片时触发，原地替换该参考槽位。 */
    onReplaceReferenceWithNode?: (oldSourceId: string, newSourceId: string) => void;
    /** 将本地图片文件拖放到指定参考芯片时触发，原地替换该参考槽位。 */
    onReplaceReferenceWithFile?: (oldSourceId: string, file: File) => void;
};

const REFERENCE_SQUARE_BTN_CLASS =
    "grid size-8 shrink-0 cursor-pointer place-items-center rounded-[10px] border-0 transition-colors duration-150 bg-black/[0.055] hover:bg-black/[0.10] dark:bg-white/[0.065] dark:hover:bg-white/[0.13]";

/** 左侧「鼠标箭头」按钮：一键进入从画布点选参考节点模式。 */
export function CanvasReferencePickerButton({
    nodeId,
    onStartSelection,
}: {
    nodeId: string;
    onStartSelection?: (nodeId: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <button
            type="button"
            className={REFERENCE_SQUARE_BTN_CLASS}
            style={{ color: theme.node.text }}
            title="从画布选择参考节点"
            aria-label="从画布选择参考节点"
            onClick={() => onStartSelection?.(nodeId)}
        >
            <MousePointer className="size-3.5 opacity-80" strokeWidth={1.75} />
        </button>
    );
}

/** 右侧「+」加号按钮：仅弹出「上传本地文件 / 从素材库选择」菜单（不重复展示从画布选择）。 */
export function CanvasReferenceAddMenuButton({
    nodeId,
    onUploadFiles,
    onOpenAssetPicker,
}: {
    nodeId: string;
    onUploadFiles?: (nodeId: string, files: File[]) => void;
    onOpenAssetPicker?: (nodeId: string) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const fileInputRef = useRef<HTMLInputElement>(null);
    const [menuOpen, setMenuOpen] = useState(false);

    const handleFileChange = (event: ChangeEvent<HTMLInputElement>) => {
        const files = Array.from(event.target.files || []);
        event.target.value = "";
        if (!files.length) return;
        onUploadFiles?.(nodeId, files);
    };

    const hasMenuActions = Boolean(onUploadFiles || onOpenAssetPicker);
    if (!hasMenuActions) return null;

    return (
        <>
            <input
                ref={fileInputRef}
                type="file"
                accept="image/*,video/*,audio/*"
                multiple
                className="hidden"
                data-reference-upload-input={nodeId}
                onChange={handleFileChange}
            />
            <Dropdown
                trigger={["click"]}
                placement="topLeft"
                open={menuOpen}
                onOpenChange={setMenuOpen}
                popupRender={() => (
                    <div
                        data-canvas-no-zoom
                        className="w-[164px] rounded-xl border p-1 shadow-xl"
                        style={{
                            background: colorTheme === "dark" ? "#16161a" : "#ffffff",
                            borderColor: theme.toolbar.border,
                            color: theme.node.text,
                        }}
                        onMouseDown={(event) => event.stopPropagation()}
                        onPointerDown={(event) => event.stopPropagation()}
                    >
                        {onUploadFiles ? (
                            <button
                                type="button"
                                className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 text-left text-[12.5px] transition-colors hover:bg-black/[0.05] dark:hover:bg-white/[0.08]"
                                onClick={() => {
                                    setMenuOpen(false);
                                    fileInputRef.current?.click();
                                }}
                            >
                                <Upload className="size-3.5 shrink-0 opacity-75" />
                                <span>上传本地文件</span>
                            </button>
                        ) : null}
                        {onOpenAssetPicker ? (
                            <button
                                type="button"
                                className="flex h-8 w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 text-left text-[12.5px] transition-colors hover:bg-black/[0.05] dark:hover:bg-white/[0.08]"
                                onClick={() => {
                                    setMenuOpen(false);
                                    onOpenAssetPicker(nodeId);
                                }}
                            >
                                <FolderOpen className="size-3.5 shrink-0 opacity-75" />
                                <span>从素材库选择</span>
                            </button>
                        ) : null}
                    </div>
                )}
            >
                <button
                    type="button"
                    className={REFERENCE_SQUARE_BTN_CLASS}
                    style={{ color: theme.node.text }}
                    title="添加参考输入"
                    aria-label="添加参考输入"
                >
                    <Plus className="size-4 opacity-80" strokeWidth={1.75} />
                </button>
            </Dropdown>
        </>
    );
}

export function CanvasNodeReferenceBar({
    nodeId,
    connectedNodes,
    allNodes,
    connections,
    onDisconnect,
    onStartSelection,
    onUploadFiles,
    onOpenAssetPicker,
    onInsertReference,
    movableIds,
    onMove,
    onReplaceReferenceWithNode,
    onReplaceReferenceWithFile,
}: CanvasNodeReferenceBarProps) {
    const prevReferencesRef = useRef<CanvasResourceReference[] | undefined>(undefined);
    const references = useMemo(() => {
        const stable = reuseCanvasReferenceList(
            prevReferencesRef.current,
            buildAllCanvasResourceReferences(connectedNodes, {
                allNodes: allNodes ?? connectedNodes,
                connections: connections ?? [],
            }),
        );
        prevReferencesRef.current = stable;
        return stable;
    }, [allNodes, connectedNodes, connections]);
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
        <div className="flex min-w-0 items-center gap-1.5">
            <CanvasReferencePickerButton nodeId={nodeId} onStartSelection={onStartSelection} />
            {references.length > 0 ? (
                <div className="hide-scrollbar flex min-w-0 items-center gap-1.5 overflow-x-auto py-0.5">
                    {references.map((reference, index) => {
                        const sourceNodeId = reference.sourceNodeId || resolveReferenceSourceNodeId(reference.nodeId);
                        const isMovable = Boolean(onMove && movableIds?.has(sourceNodeId));
                        const isReplaceable = Boolean(onReplaceReferenceWithNode || onReplaceReferenceWithFile);
                        const isReplaceHighlighted = replaceTargetId === reference.id;

                        const dragProps: HTMLAttributes<HTMLDivElement> | undefined = isMovable || isReplaceable ? {
                            draggable: isMovable || undefined,
                            className: drag?.sourceId === sourceNodeId
                                ? "opacity-50"
                                : isReplaceHighlighted
                                    ? "ring-2 ring-sky-500 ring-offset-1"
                                    : drag?.targetId === sourceNodeId
                                        ? "outline-2 -outline-offset-2"
                                        : undefined,
                            onDragStart: isMovable
                                ? (event) => {
                                    event.dataTransfer.setData(dragType, sourceNodeId);
                                    event.dataTransfer.effectAllowed = "move";
                                    setDrag({ sourceId: sourceNodeId });
                                }
                                : undefined,
                            onDragOver(event) {
                                if (isMovable && hasDataTransferType(event.dataTransfer, dragType)) {
                                    event.preventDefault();
                                    if (drag && drag.targetId !== sourceNodeId) setDrag({ ...drag, targetId: sourceNodeId });
                                    return;
                                }
                                if (canAcceptReplace(event)) {
                                    event.preventDefault();
                                    event.stopPropagation();
                                    event.dataTransfer.dropEffect = "copy";
                                    if (replaceTargetId !== reference.id) setReplaceTargetId(reference.id);
                                }
                            },
                            onDragLeave(event) {
                                if (event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget)) return;
                                setDrag((current) => (current?.targetId === sourceNodeId ? { ...current, targetId: undefined } : current));
                                setReplaceTargetId((current) => (current === reference.id ? null : current));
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
                                    if (movedId === sourceNodeId) return;
                                    const editor = document.activeElement;
                                    if (editor instanceof HTMLElement && editor.isContentEditable && event.currentTarget.closest("[data-canvas-no-zoom]")?.contains(editor)) editor.blur();
                                    onMove(nodeId, movedId, sourceNodeId);
                                    return;
                                }

                                setReplaceTargetId(null);

                                const draggedNodeId = event.dataTransfer.getData(CANVAS_NODE_DRAG_MIME).trim();
                                if (draggedNodeId && onReplaceReferenceWithNode) {
                                    event.preventDefault();
                                    event.stopPropagation();
                                    if (draggedNodeId === sourceNodeId || draggedNodeId === nodeId) return;
                                    onReplaceReferenceWithNode(sourceNodeId, draggedNodeId);
                                    return;
                                }

                                if (onReplaceReferenceWithFile && event.dataTransfer.files?.length) {
                                    const imageFile = Array.from(event.dataTransfer.files).find(isImageFile);
                                    if (!imageFile) return;
                                    event.preventDefault();
                                    event.stopPropagation();
                                    onReplaceReferenceWithFile(sourceNodeId, imageFile);
                                }
                            },
                        } : undefined;

                        return (
                            <ReferenceItem
                                key={reference.id}
                                reference={reference}
                                index={index + 1}
                                replaceHighlighted={isReplaceHighlighted}
                                onInsert={onInsertReference ? () => onInsertReference(reference) : undefined}
                                onRemove={() => onDisconnect?.(sourceNodeId, nodeId)}
                                dragProps={dragProps}
                            />
                        );
                    })}
                </div>
            ) : null}
            <CanvasReferenceAddMenuButton
                nodeId={nodeId}
                onUploadFiles={onUploadFiles}
                onOpenAssetPicker={onOpenAssetPicker}
            />
        </div>
    );
}

function ReferenceItem({
    reference,
    index,
    replaceHighlighted,
    onInsert,
    onRemove,
    dragProps,
}: {
    reference: CanvasResourceReference;
    index: number;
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
                className={`group relative grid size-8 shrink-0 place-items-center rounded-[10px] border transition-transform duration-150 hover:scale-[1.04] ${onInsert ? "cursor-pointer" : ""} [&[draggable=true]]:cursor-grab [&[draggable=true]:active]:opacity-50 ${dragProps?.className ?? ""}`}
                style={{
                    background: theme.toolbar.activeBg,
                    borderColor: replaceHighlighted ? "#0ea5e9" : theme.toolbar.border,
                    outlineColor: theme.node.text,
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
