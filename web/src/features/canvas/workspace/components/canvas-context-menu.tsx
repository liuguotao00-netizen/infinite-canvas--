import { useEffect } from "react";
import type { ReactNode } from "react";
import { BetweenHorizontalStart, Copy, Download, GalleryHorizontal, GalleryHorizontalEnd, Maximize2, Plus, Trash2 } from "lucide-react";

import { canvasGlassChrome, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { ContextMenuState } from "@/shared/types/canvas";
import type { VideoFramePosition } from "../../media/domain/video-frame";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { nodeToolCommand } from "./canvas-tool-commands";

export function CanvasNodeContextMenu({
    menu,
    canCaptureVideoFrame,
    captureFrameDisabledReason,
    videoTools = [],
    onClose,
    onCaptureVideoFrame,
    onDuplicate,
    onCopyGenerationConfig,
    onDelete,
    onDecomposeLayers,
    decomposeLayersDisabledReason,
    onRegionEdit,
    onOpenTextEditor,
    onCopyImagePng,
    onBatchDownloadMedia,
}: {
    menu: ContextMenuState;
    canCaptureVideoFrame: boolean;
    captureFrameDisabledReason?: string;
    videoTools?: Array<{ id: string; label: string; icon: ReactNode; onClick: () => void; disabledReason?: string }>;
    onClose: () => void;
    onCaptureVideoFrame: (position: VideoFramePosition) => void;
    onDuplicate: () => void;
    onCopyGenerationConfig?: () => void;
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

    useEffect(() => {
        const close = (event: PointerEvent) => {
            const target = event.target;
            if (target instanceof Element && target.closest(".ant-popover")) return;
            onClose();
        };
        window.addEventListener("pointerdown", close);
        return () => window.removeEventListener("pointerdown", close);
    }, [onClose]);

    return (
        <div
            className={`fixed min-w-44 overflow-hidden rounded-xl border py-1 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{ left: menu.x, top: menu.y, zIndex: overlayLayer.zIndex, ...canvasGlassChrome(colorTheme), color: theme.node.text }}
            onPointerDownCapture={overlayLayer.activate}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {canCaptureVideoFrame ? (
                <>
                    <MenuButton commandId="captureFirstFrame" icon={<BetweenHorizontalStart className="size-4" />} label="截取首帧" onClick={() => onCaptureVideoFrame("first")} disabledReason={captureFrameDisabledReason} />
                    <MenuButton commandId="captureLastFrame" icon={<GalleryHorizontalEnd className="size-4" />} label="截取尾帧" onClick={() => onCaptureVideoFrame("last")} disabledReason={captureFrameDisabledReason} />
                    <MenuButton commandId="captureCurrentFrame" icon={<GalleryHorizontal className="size-4" />} label="截取当前帧" onClick={() => onCaptureVideoFrame("current")} disabledReason={captureFrameDisabledReason} />
                    <div className="my-1 border-t" style={{ borderColor: theme.toolbar.border }} />
                </>
            ) : null}
            {videoTools.map((tool) => (
                <MenuButton key={tool.id} commandId={tool.id} icon={tool.icon} label={tool.label} onClick={tool.onClick} disabledReason={tool.disabledReason} />
            ))}
            {videoTools.length ? <div className="my-1 border-t" style={{ borderColor: theme.toolbar.border }} /> : null}
            {onDecomposeLayers ? <MenuButton commandId="decomposeLayers" icon={<Plus className="size-4" />} label="分解图层" onClick={onDecomposeLayers} disabledReason={decomposeLayersDisabledReason} /> : null}
            {onOpenTextEditor ? <MenuButton commandId="openTextEditor" icon={<Maximize2 className="size-4" />} label="放大编辑" onClick={onOpenTextEditor} /> : null}
            {onRegionEdit ? <MenuButton commandId="regionEdit" icon={<Plus className="size-4" />} label="区域编辑" onClick={onRegionEdit} /> : null}
            {onCopyImagePng ? <MenuButton commandId="copyImagePng" icon={<Copy className="size-4" />} label="复制图片（PNG）" onClick={onCopyImagePng} /> : null}
            {onBatchDownloadMedia ? <MenuButton commandId="batchDownloadMedia" icon={<Download className="size-4" />} label="批量下载选区媒体" onClick={onBatchDownloadMedia} /> : null}
            {menu.type === "node" ? <MenuButton commandId="duplicate" icon={<Plus className="size-4" />} label="复制" onClick={onDuplicate} /> : null}
            {onCopyGenerationConfig ? <MenuButton commandId="copyConfig" icon={<Plus className="size-4" />} label="复制生成配置" onClick={onCopyGenerationConfig} /> : null}
            <MenuButton commandId="delete" icon={<Trash2 className="size-4" />} label="删除" onClick={onDelete} danger />
        </div>
    );
}

function MenuButton({ commandId, icon, label, onClick, danger = false, disabledReason }: { commandId?: string; icon: ReactNode; label: string; onClick?: () => void; danger?: boolean; disabledReason?: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const disabled = Boolean(disabledReason);
    const command = commandId ? nodeToolCommand(commandId, label) : undefined;

    return (
        <button
            type="button"
            data-command-id={command?.definition.id}
            data-command-group={command?.layout.group}
            data-command-available={disabled ? "false" : "true"}
            className="flex w-full items-center gap-2 px-3 py-2 text-left text-xs transition-colors hover:opacity-80 disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:opacity-40"
            style={{ color: danger ? "#f87171" : theme.node.text }}
            title={disabled ? disabledReason : command?.presentation.tooltip || command?.definition.title}
            disabled={disabled}
            onClick={disabled ? undefined : onClick}
        >
            {icon}
            <span>{label}</span>
        </button>
    );
}
