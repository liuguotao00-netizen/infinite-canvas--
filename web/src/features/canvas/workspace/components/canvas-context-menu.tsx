import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { createPortal } from "react-dom";
import {
    AtSign,
    AudioLines,
    BetweenHorizontalStart,
    BookmarkPlus,
    ChevronRight,
    Clipboard,
    Copy,
    Download,
    FolderOpen,
    GalleryHorizontal,
    GalleryHorizontalEnd,
    History,
    Image as ImageIcon,
    Layers3,
    LayoutTemplate,
    Library,
    Link2,
    Maximize2,
    Pencil,
    PenTool,
    PersonStanding,
    Plus,
    Redo2,
    Scan,
    Scissors,
    ShoppingBag,
    Trash2,
    Undo2,
    Ungroup,
    Upload,
    UserRound,
    Volume2,
} from "lucide-react";

import { CANVAS_NODE_REGISTRY } from "@/features/canvas/editor/node-registry";
import { canvasGlassFrostedSurface, CANVAS_GLASS_FROSTED_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type ContextMenuState } from "@/shared/types/canvas";
import type { VideoFramePosition } from "../../media/domain/video-frame";
import { getCanvasNodeIcon } from "./canvas-node-icons";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { nodeToolCommand } from "./canvas-tool-commands";

const CREATABLE_NODE_TYPES: readonly CanvasNodeType[] = [
    CanvasNodeType.Text,
    CanvasNodeType.Note,
    CanvasNodeType.Image,
    CanvasNodeType.Video,
    CanvasNodeType.Audio,
    CanvasNodeType.Character,
    CanvasNodeType.Product,
    CanvasNodeType.Panorama,
    CanvasNodeType.ColorGrade,
    CanvasNodeType.MediaConversion,
    CanvasNodeType.Config,
    CanvasNodeType.Director,
];

const MENU_EDGE_MARGIN = 12;

export function CanvasNodeContextMenu({
    menu,
    selectedCount = 0,
    downloadableSelectionCount = 0,
    isNodeInMultiSelection = false,
    isNodeLocked = false,
    canUndo = false,
    canRedo = false,
    canPaste = false,
    canCaptureVideoFrame,
    captureFrameDisabledReason,
    videoTools = [],
    versionCount = 0,
    onClose,
    onCreateNode,
    onUploadHere,
    onOpenAssetLibrary,
    onOpenAnchorCardLibrary,
    onOpenPoseLibrary,
    onOpenDrawingBoard,
    onUndo,
    onRedo,
    onPaste,
    onCopyNode,
    onCopySelection,
    onSpreadSelection,
    onCreateStack,
    onOpenStackFocus,
    onUnstack,
    onConvertNoteToText,
    onSendToAgent,
    onViewMedia,
    onOpenVersions,
    onSaveAsset,
    onEditAnchorCard,
    onSaveAnchorCardToLibrary,
    anchorCardHasLibrarySource = false,
    onConvertImageToCharacterCard,
    onConvertImageToProductCard,
    onCopyMediaUrl,
    onCopyTextContent,
    onGenerateImageFromText,
    onGenerateAudioFromText,
    onCaptureVideoFrame,
    onSeparateAudio,
    onTrimAudio,
    onDuplicate,
    onCreateVariant,
    onDelete,
    onDecomposeLayers,
    decomposeLayersDisabledReason,
    onRegionEdit,
    onOpenTextEditor,
    onCopyImagePng,
    onBatchDownloadMedia,
}: {
    menu: ContextMenuState;
    selectedCount?: number;
    downloadableSelectionCount?: number;
    isNodeInMultiSelection?: boolean;
    isNodeLocked?: boolean;
    canUndo?: boolean;
    canRedo?: boolean;
    canPaste?: boolean;
    canCaptureVideoFrame: boolean;
    captureFrameDisabledReason?: string;
    videoTools?: Array<{ id: string; label: string; icon: ReactNode; onClick: () => void; disabledReason?: string }>;
    versionCount?: number;
    onClose: () => void;
    onCreateNode?: (type: CanvasNodeType, worldPosition: { x: number; y: number }) => void;
    onUploadHere?: (worldPosition: { x: number; y: number }) => void;
    onOpenAssetLibrary?: (worldPosition: { x: number; y: number }) => void;
    onOpenAnchorCardLibrary?: (worldPosition: { x: number; y: number }) => void;
    onOpenPoseLibrary?: (worldPosition: { x: number; y: number }) => void;
    onOpenDrawingBoard?: (worldPosition: { x: number; y: number }) => void;
    onUndo?: () => void;
    onRedo?: () => void;
    onPaste?: () => void;
    onCopyNode?: () => void;
    onCopySelection?: () => void;
    onSpreadSelection?: () => void;
    onCreateStack?: () => void;
    onOpenStackFocus?: () => void;
    onUnstack?: () => void;
    onConvertNoteToText?: () => void;
    onSendToAgent?: () => void;
    onViewMedia?: () => void;
    onOpenVersions?: () => void;
    onSaveAsset?: () => void;
    onEditAnchorCard?: () => void;
    onSaveAnchorCardToLibrary?: () => void;
    anchorCardHasLibrarySource?: boolean;
    onConvertImageToCharacterCard?: () => void;
    onConvertImageToProductCard?: () => void;
    onCopyMediaUrl?: () => void;
    onCopyTextContent?: () => void;
    onGenerateImageFromText?: () => void;
    onGenerateAudioFromText?: () => void;
    onCaptureVideoFrame: (position: VideoFramePosition) => void;
    onSeparateAudio?: () => void;
    onTrimAudio?: () => void;
    onDuplicate: () => void;
    onCreateVariant?: () => void;
    onDelete: () => void;
    onDecomposeLayers?: () => void;
    decomposeLayersDisabledReason?: string;
    onRegionEdit?: () => void;
    onOpenTextEditor?: () => void;
    onCopyImagePng?: () => void;
    onBatchDownloadMedia?: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("context-menu");
    const menuRef = useRef<HTMLDivElement>(null);
    const [createOpen, setCreateOpen] = useState(false);
    const [pos, setPos] = useState({ left: menu.x, top: menu.y });

    useEffect(() => {
        setCreateOpen(false);
        setPos({ left: menu.x, top: menu.y });
    }, [menu]);

    // 根据实际渲染尺寸向视口安全区钳位，防止在屏幕右/下边缘右键时被裁切。
    useLayoutEffect(() => {
        const element = menuRef.current;
        if (!element) return;
        const rect = element.getBoundingClientRect();
        const maxLeft = Math.max(MENU_EDGE_MARGIN, window.innerWidth - rect.width - MENU_EDGE_MARGIN);
        const maxTop = Math.max(MENU_EDGE_MARGIN, window.innerHeight - rect.height - MENU_EDGE_MARGIN);
        const nextLeft = Math.min(Math.max(menu.x, MENU_EDGE_MARGIN), maxLeft);
        const nextTop = Math.min(Math.max(menu.y, MENU_EDGE_MARGIN), maxTop);
        setPos((current) => (current.left === nextLeft && current.top === nextTop ? current : { left: nextLeft, top: nextTop }));
    }, [menu.x, menu.y, menu.type, createOpen]);

    useEffect(() => {
        const close = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Element && (menuRef.current?.contains(target) || target.closest(".ant-popover"))) return;
            onClose();
        };
        const closeOnEscape = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            if (createOpen) {
                setCreateOpen(false);
                return;
            }
            onClose();
        };
        window.addEventListener("pointerdown", close, true);
        window.addEventListener("keydown", closeOnEscape, true);
        return () => {
            window.removeEventListener("pointerdown", close, true);
            window.removeEventListener("keydown", closeOnEscape, true);
        };
    }, [createOpen, onClose]);

    const runAction = (action?: () => void) => {
        if (!action) return;
        action();
        onClose();
    };

    const showMultiSelectionMenu = menu.type === "node" && isNodeInMultiSelection && selectedCount >= 2;
    const hasMultiSelection = selectedCount >= 2;
    const skippedDownloadCount = Math.max(0, selectedCount - downloadableSelectionCount);
    const multiDownloadButton = hasMultiSelection ? (
        <MenuButton
            commandId="batchDownloadMedia"
            icon={<Download className="size-4" />}
            label={downloadableSelectionCount > 0 ? `下载 ${downloadableSelectionCount} 个资源` : "下载资源"}
            detail={
                downloadableSelectionCount === 0
                    ? "选区内没有图片、视频或音频"
                    : skippedDownloadCount > 0
                      ? `逐个下载，跳过 ${skippedDownloadCount} 个非媒体节点`
                      : "逐个下载为独立文件"
            }
            disabled={!onBatchDownloadMedia || downloadableSelectionCount === 0}
            onClick={() => runAction(onBatchDownloadMedia)}
        />
    ) : null;

    return createPortal(
        <div
            ref={menuRef}
            data-canvas-no-zoom
            data-canvas-context-menu
            role="menu"
            className={`fixed flex max-h-[calc(100dvh-24px)] w-[232px] flex-col overflow-hidden rounded-xl border py-1.5 shadow-2xl ${CANVAS_GLASS_FROSTED_CLASS}`}
            style={{
                left: pos.left,
                top: pos.top,
                zIndex: overlayLayer.zIndex,
                ...canvasGlassFrostedSurface(colorTheme),
            }}
            onContextMenu={(event) => event.preventDefault()}
            onPointerDownCapture={overlayLayer.activate}
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
                {menu.type === "canvas" ? (
                    <>
                        {hasMultiSelection ? (
                            <>
                                {onSpreadSelection ? (
                                    <MenuButton
                                        icon={<LayoutTemplate className="size-4" />}
                                        label="自适应整理画布"
                                        detail="保持相对布局并加大边距"
                                        onClick={() => runAction(onSpreadSelection)}
                                    />
                                ) : null}
                                {multiDownloadButton}
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {onCreateNode ? (
                            <>
                                <MenuButton
                                    icon={<Plus className="size-4" />}
                                    label="添加节点"
                                    endIcon={<ChevronRight className={`size-3.5 opacity-55 transition-transform duration-150 ${createOpen ? "rotate-90" : ""}`} />}
                                    onClick={() => setCreateOpen((current) => !current)}
                                />
                                {createOpen ? (
                                    <div className="my-1 ml-2.5 mr-1.5 space-y-0.5 border-l pl-1.5" style={{ borderColor: theme.toolbar.border }}>
                                        {CREATABLE_NODE_TYPES.map((type) => {
                                            const NodeIcon =
                                                type === CanvasNodeType.Character
                                                    ? UserRound
                                                    : type === CanvasNodeType.Product
                                                      ? ShoppingBag
                                                      : getCanvasNodeIcon(type);
                                            return (
                                                <MenuButton
                                                    key={type}
                                                    icon={<NodeIcon className="size-3.5" />}
                                                    label={CANVAS_NODE_REGISTRY[type]?.label || type}
                                                    onClick={() => runAction(() => onCreateNode(type, menu.worldPosition))}
                                                />
                                            );
                                        })}
                                    </div>
                                ) : null}
                            </>
                        ) : null}
                        {onUploadHere ? (
                            <MenuButton icon={<Upload className="size-4" />} label="上传到这里" onClick={() => runAction(() => onUploadHere(menu.worldPosition))} />
                        ) : null}
                        {onOpenAssetLibrary ? (
                            <MenuButton icon={<FolderOpen className="size-4" />} label="从素材库插入" onClick={() => runAction(() => onOpenAssetLibrary(menu.worldPosition))} />
                        ) : null}
                        {onOpenAnchorCardLibrary ? (
                            <MenuButton icon={<Library className="size-4" />} label="从卡库插入" onClick={() => runAction(() => onOpenAnchorCardLibrary(menu.worldPosition))} />
                        ) : null}
                        {onOpenPoseLibrary ? (
                            <MenuButton icon={<PersonStanding className="size-4" />} label="姿势参考" onClick={() => runAction(() => onOpenPoseLibrary(menu.worldPosition))} />
                        ) : null}
                        {onOpenDrawingBoard ? (
                            <MenuButton icon={<PenTool className="size-4" />} label="草图画板" onClick={() => runAction(() => onOpenDrawingBoard(menu.worldPosition))} />
                        ) : null}
                        <MenuDivider color={theme.toolbar.border} />
                        <MenuButton icon={<Undo2 className="size-4" />} label="撤销" shortcut="⌘Z" disabled={!canUndo || !onUndo} onClick={() => runAction(onUndo)} />
                        <MenuButton icon={<Redo2 className="size-4" />} label="重做" shortcut="⇧⌘Z" disabled={!canRedo || !onRedo} onClick={() => runAction(onRedo)} />
                        <MenuButton icon={<Clipboard className="size-4" />} label="粘贴" shortcut="⌘V" disabled={!canPaste || !onPaste} onClick={() => runAction(onPaste)} />
                    </>
                ) : showMultiSelectionMenu ? (
                    <>
                        <div className="px-3 py-1 text-[11px] font-medium" style={{ color: theme.node.muted }}>
                            已选 {selectedCount} 个节点
                        </div>
                        {onSpreadSelection ? (
                            <MenuButton
                                icon={<LayoutTemplate className="size-4" />}
                                label="自适应整理画布"
                                detail="保持相对布局并加大边距"
                                onClick={() => runAction(onSpreadSelection)}
                            />
                        ) : null}
                        {onCreateStack ? (
                            <MenuButton
                                icon={<Layers3 className="size-4" />}
                                label="堆叠选中节点"
                                shortcut="⇧S"
                                onClick={() => runAction(onCreateStack)}
                            />
                        ) : null}
                        <MenuDivider color={theme.toolbar.border} />
                        {onCopySelection ? (
                            <MenuButton icon={<Copy className="size-4" />} label={`复制 ${selectedCount} 个节点`} shortcut="⌘C" onClick={() => runAction(onCopySelection)} />
                        ) : null}
                        {multiDownloadButton}
                        {onSendToAgent ? (
                            <MenuButton icon={<AtSign className="size-4" />} label="发送到 Agent" onClick={() => runAction(onSendToAgent)} />
                        ) : null}
                        <MenuDivider color={theme.toolbar.border} />
                        <MenuButton commandId="delete" icon={<Trash2 className="size-4" />} label={`删除 ${selectedCount} 个节点`} onClick={() => runAction(onDelete)} danger />
                    </>
                ) : menu.type === "connection" ? (
                    <MenuButton commandId="delete" icon={<Trash2 className="size-4" />} label="删除连线" onClick={() => runAction(onDelete)} danger />
                ) : (
                    <>
                        {canCaptureVideoFrame ? (
                            <>
                                <MenuButton commandId="captureFirstFrame" icon={<BetweenHorizontalStart className="size-4" />} label="截取首帧" onClick={() => onCaptureVideoFrame("first")} disabledReason={captureFrameDisabledReason} />
                                <MenuButton commandId="captureLastFrame" icon={<GalleryHorizontalEnd className="size-4" />} label="截取尾帧" onClick={() => onCaptureVideoFrame("last")} disabledReason={captureFrameDisabledReason} />
                                <MenuButton commandId="captureCurrentFrame" icon={<GalleryHorizontal className="size-4" />} label="截取当前帧" onClick={() => onCaptureVideoFrame("current")} disabledReason={captureFrameDisabledReason} />
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {videoTools.length ? (
                            <>
                                {videoTools.map((tool) => (
                                    <MenuButton key={tool.id} commandId={tool.id} icon={tool.icon} label={tool.label} onClick={tool.onClick} disabledReason={tool.disabledReason} />
                                ))}
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {onSeparateAudio || onTrimAudio ? (
                            <>
                                {onSeparateAudio ? (
                                    <MenuButton
                                        commandId="separateAudio"
                                        icon={<AudioLines className="size-4" />}
                                        label="人声 / 伴奏分离"
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onSeparateAudio)}
                                    />
                                ) : null}
                                {onTrimAudio ? (
                                    <MenuButton
                                        commandId="trimAudio"
                                        icon={<Scissors className="size-4" />}
                                        label="截取音频"
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onTrimAudio)}
                                    />
                                ) : null}
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {onEditAnchorCard || onSaveAnchorCardToLibrary ? (
                            <>
                                {onEditAnchorCard ? (
                                    <MenuButton
                                        commandId="editAnchorCard"
                                        icon={<Pencil className="size-4" />}
                                        label="编辑档案"
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onEditAnchorCard)}
                                    />
                                ) : null}
                                {onSaveAnchorCardToLibrary ? (
                                    <MenuButton
                                        commandId="saveAnchorCardToLibrary"
                                        icon={<BookmarkPlus className="size-4" />}
                                        label={anchorCardHasLibrarySource ? "更新卡库" : "存入卡库"}
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onSaveAnchorCardToLibrary)}
                                    />
                                ) : null}
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {onOpenStackFocus || onUnstack || onConvertNoteToText ? (
                            <>
                                {onOpenStackFocus ? (
                                    <MenuButton icon={<Maximize2 className="size-4" />} label="展开堆叠" onClick={() => runAction(onOpenStackFocus)} />
                                ) : null}
                                {onUnstack ? (
                                    <MenuButton
                                        icon={<Ungroup className="size-4" />}
                                        label="取消堆叠"
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onUnstack)}
                                    />
                                ) : null}
                                {onConvertNoteToText ? (
                                    <MenuButton
                                        icon={<Pencil className="size-4" />}
                                        label="转为文本节点"
                                        disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined}
                                        onClick={() => runAction(onConvertNoteToText)}
                                    />
                                ) : null}
                                <MenuDivider color={theme.toolbar.border} />
                            </>
                        ) : null}
                        {onViewMedia ? <MenuButton icon={<Maximize2 className="size-4" />} label="全屏预览" onClick={() => runAction(onViewMedia)} /> : null}
                        {onOpenVersions ? (
                            <MenuButton
                                icon={<History className="size-4" />}
                                label="版本历史"
                                badge={versionCount > 1 ? String(versionCount) : undefined}
                                onClick={() => runAction(onOpenVersions)}
                            />
                        ) : null}
                        {onOpenTextEditor ? <MenuButton commandId="editText" icon={<Maximize2 className="size-4" />} label="放大编辑" onClick={onOpenTextEditor} /> : null}
                        {onGenerateImageFromText ? (
                            <MenuButton icon={<ImageIcon className="size-4" />} label="用文本生图" onClick={() => runAction(onGenerateImageFromText)} />
                        ) : null}
                        {onGenerateAudioFromText ? (
                            <MenuButton icon={<Volume2 className="size-4" />} label="用文本转语音" onClick={() => runAction(onGenerateAudioFromText)} />
                        ) : null}
                        {onSendToAgent ? <MenuButton icon={<AtSign className="size-4" />} label="发送到 Agent" onClick={() => runAction(onSendToAgent)} /> : null}
                        {onDecomposeLayers ? <MenuButton commandId="layerDecomposition" icon={<Plus className="size-4" />} label="分解图层" onClick={onDecomposeLayers} disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : decomposeLayersDisabledReason} /> : null}
                        {onRegionEdit ? <MenuButton commandId="regionEdit" icon={<Scan className="size-4" />} label="区域标注" onClick={onRegionEdit} disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined} /> : null}
                        {onConvertImageToCharacterCard ? (
                            <MenuButton commandId="convertToCharacterCard" icon={<UserRound className="size-4" />} label="转为角色卡" onClick={() => runAction(onConvertImageToCharacterCard)} />
                        ) : null}
                        {onConvertImageToProductCard ? (
                            <MenuButton commandId="convertToProductCard" icon={<ShoppingBag className="size-4" />} label="转为商品卡" onClick={() => runAction(onConvertImageToProductCard)} />
                        ) : null}
                        {(onViewMedia || onOpenVersions || onOpenTextEditor || onGenerateImageFromText || onGenerateAudioFromText || onSendToAgent || onDecomposeLayers || onRegionEdit || onConvertImageToCharacterCard || onConvertImageToProductCard) ? (
                            <MenuDivider color={theme.toolbar.border} />
                        ) : null}
                        {onCopyNode ? <MenuButton icon={<Copy className="size-4" />} label="复制节点" shortcut="⌘C" onClick={() => runAction(onCopyNode)} /> : null}
                        {onCopyTextContent ? <MenuButton icon={<Clipboard className="size-4" />} label="复制文本" onClick={() => runAction(onCopyTextContent)} /> : null}
                        {onCopyImagePng ? <MenuButton commandId="copyImagePng" icon={<Clipboard className="size-4" />} label="复制图片" onClick={onCopyImagePng} /> : null}
                        {onCopyMediaUrl ? <MenuButton icon={<Link2 className="size-4" />} label="复制媒体链接" onClick={() => runAction(onCopyMediaUrl)} /> : null}
                        {onSaveAsset ? <MenuButton icon={<BookmarkPlus className="size-4" />} label="保存到素材库" onClick={() => runAction(onSaveAsset)} /> : null}
                        {onBatchDownloadMedia ? <MenuButton commandId="batchDownloadMedia" icon={<Download className="size-4" />} label="下载媒体" onClick={onBatchDownloadMedia} /> : null}
                        <MenuButton commandId="duplicate" icon={<Copy className="size-4" />} label="创建生成副本" onClick={onDuplicate} />
                        {onCreateVariant ? (
                            <MenuButton commandId="copyConfig" icon={<Layers3 className="size-4" />} label="创建参数变体" shortcut="⌘D" onClick={onCreateVariant} />
                        ) : null}
                        <MenuDivider color={theme.toolbar.border} />
                        <MenuButton commandId="delete" icon={<Trash2 className="size-4" />} label="删除" onClick={onDelete} disabledReason={isNodeLocked ? "节点已锁定，请先解锁" : undefined} danger />
                    </>
                )}
            </div>
        </div>,
        document.body,
    );
}

function MenuDivider({ color }: { color: string }) {
    return <div className="my-1 border-t" style={{ borderColor: color }} />;
}

function MenuButton({
    commandId,
    icon,
    label,
    detail,
    shortcut,
    badge,
    endIcon,
    onClick,
    danger = false,
    disabled = false,
    disabledReason,
}: {
    commandId?: string;
    icon: ReactNode;
    label: string;
    detail?: string;
    shortcut?: string;
    badge?: string;
    endIcon?: ReactNode;
    onClick?: () => void;
    danger?: boolean;
    disabled?: boolean;
    disabledReason?: string;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const isDisabled = disabled || Boolean(disabledReason);
    const command = commandId ? nodeToolCommand(commandId, label) : undefined;

    return (
        <button
            type="button"
            role="menuitem"
            data-command-id={command?.definition.id}
            data-command-group={command?.layout.group}
            data-command-available={isDisabled ? "false" : "true"}
            className={`flex w-full cursor-pointer items-center gap-2 px-3 text-left text-xs transition-colors hover:bg-(--canvas-tool-hover) disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent ${detail ? "py-1.5" : "py-1.5"}`}
            style={{ color: danger ? "#f87171" : theme.node.text }}
            title={isDisabled ? disabledReason : command?.presentation.tooltip || command?.definition.title}
            disabled={isDisabled}
            onClick={isDisabled ? undefined : onClick}
        >
            <span className={`inline-flex size-4 shrink-0 items-center justify-center opacity-80 ${detail ? "mt-0.5 self-start" : ""}`}>{icon}</span>
            <span className="min-w-0 flex-1">
                <span className="flex items-center gap-1.5">
                    <span className="truncate">{label}</span>
                    {badge ? (
                        <span
                            className="rounded-full px-1.5 py-0.5 text-[10px] font-medium tabular-nums"
                            style={{ background: theme.toolbar.itemHover, color: theme.node.muted }}
                        >
                            {badge}
                        </span>
                    ) : null}
                </span>
                {detail ? (
                    <span className="mt-0.5 block truncate text-[10.5px] leading-4" style={{ color: theme.node.muted }}>
                        {detail}
                    </span>
                ) : null}
            </span>
            {shortcut ? <span className="shrink-0 text-[11px] opacity-45">{shortcut}</span> : null}
            {endIcon}
        </button>
    );
}
