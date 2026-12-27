import React from "react";
import type { ReactNode } from "react";
import { FolderOpen, Globe2, History, Image as ImageIcon, Layers3, Music2, Settings2, Type, Video } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes, type CanvasTheme } from "@/shared/lib/canvas-theme";
import { formatDuration } from "@/shared/lib/image-utils";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { resourceStorageLabel, resourceStorageLocation, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import { currentMediaVersion, listMediaVersions } from "@/features/canvas/lib/canvas-media-versions";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

type ResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";

export function NodeTypeIcon({ type, theme }: { type: CanvasNodeType; theme: CanvasTheme }) {
    const Icon =
        type === CanvasNodeType.Text
            ? Type
            : type === CanvasNodeType.Video
              ? Video
              : type === CanvasNodeType.Audio
                ? Music2
                : type === CanvasNodeType.Config
                  ? Settings2
                  : type === CanvasNodeType.Director
                    ? Layers3
                    : type === CanvasNodeType.Group
                      ? FolderOpen
                      : type === CanvasNodeType.Panorama
                        ? Globe2
                        : ImageIcon;
    return <Icon className="size-3.5 shrink-0" style={{ color: theme.node.muted }} aria-hidden="true" />;
}

function NodeGlassChip({ theme, title, children, className = "" }: { theme: CanvasTheme; title?: string; children: ReactNode; className?: string }) {
    return (
        <span
            className={`inline-flex max-w-full truncate rounded-full border px-2.5 py-1 text-[11px] font-medium leading-none ${CANVAS_GLASS_BACKDROP_CLASS} ${className}`}
            style={{ background: theme.toolbar.glass, borderColor: theme.toolbar.glassBorder, color: theme.node.text }}
            title={title}
        >
            {children}
        </span>
    );
}

function mediaSpecLabel(node: CanvasNodeData) {
    if (node.type === CanvasNodeType.Audio) {
        return node.metadata?.durationMs ? formatDuration(node.metadata.durationMs) : "";
    }
    const width = Math.round(node.metadata?.naturalWidth || node.width);
    const height = Math.round(node.metadata?.naturalHeight || node.height);
    return width > 0 && height > 0 ? `${width} x ${height}` : "";
}

export function MediaInfoBadge({ node, theme }: { node: CanvasNodeData; theme: CanvasTheme }) {
    const storageKey = node.metadata?.storageKey;
    const location = resourceStorageLocation(storageKey);
    const accent = location === "oss" ? "#16a34a" : location === "local" ? "#d97706" : theme.node.muted;
    const hasVisualMedia = isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video;
    const specLabel = hasVisualMedia ? "" : mediaSpecLabel(node);
    if (!specLabel && location === "none") return null;

    const title = [resourceStorageTitle(storageKey), specLabel].filter(Boolean).join(" · ");

    return (
        <NodeGlassChip theme={theme} title={title}>
            <span className="inline-flex max-w-full items-center gap-1.5">
                <span className="size-1.5 shrink-0 rounded-full" style={{ background: accent }} aria-label={resourceStorageLabel(storageKey)} />
                {specLabel ? <span className="truncate">{specLabel}</span> : null}
            </span>
        </NodeGlassChip>
    );
}

export function BatchFrame({ batchCount, batchExpanded, batchOpening, batchRecovering, onToggleBatch, children }: { batchCount: number; batchExpanded: boolean; batchOpening: boolean; batchRecovering: boolean; onToggleBatch?: () => void; children: ReactNode }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const isBatchRoot = batchCount > 1;
    return (
        <div
            className="group/batch relative h-full w-full overflow-visible"
            onDoubleClick={
                isBatchRoot
                    ? (event) => {
                        event.stopPropagation();
                        onToggleBatch?.();
                    }
                    : undefined
            }
        >
            {isBatchRoot ? (
                <div className="pointer-events-none absolute inset-0 overflow-visible">
                    {Array.from({ length: Math.min(batchCount - 1, 5) }).map((_, index) => (
                        <div
                            key={index}
                            className="absolute rounded-[inherit] border shadow-[0_14px_34px_rgba(63,63,70,.16)] transition-all duration-300 group-hover/batch:translate-x-2"
                            style={{
                                inset: 0,
                                background: `linear-gradient(135deg, ${theme.node.panel}, ${theme.node.fill})`,
                                borderColor: theme.node.stroke,
                                opacity: batchExpanded && !batchOpening ? 0.34 : 1,
                                transform:
                                    batchOpening || batchRecovering ? `translate(${54 + index * 22}px, ${20 + index * 12}px) rotate(${8 + index * 5}deg) scale(.98)` : `translate(${34 + index * 18}px, ${14 + index * 10}px) rotate(${6 + index * 4}deg)`,
                                zIndex: -index - 1,
                            }}
                        />
                    ))}
                </div>
            ) : null}
            {children}
        </div>
    );
}
export function ResizeHandle({ corner, onPointerDown }: { corner: ResizeCorner; onPointerDown: (event: React.PointerEvent<Element>, corner: ResizeCorner) => void }) {
    const positionClass = {
        "top-left": "-left-[14px] -top-[14px] cursor-nwse-resize",
        "top-right": "-right-[14px] -top-[14px] cursor-nesw-resize",
        "bottom-left": "-bottom-[14px] -left-[14px] cursor-nesw-resize",
        "bottom-right": "-bottom-[14px] -right-[14px] cursor-nwse-resize",
    }[corner];

    return (
        <div
            data-resize-handle={corner}
            className={`absolute z-50 size-7 touch-none ${positionClass}`}
            onMouseDown={(event) => {
                event.stopPropagation();
                event.preventDefault();
            }}
            onPointerDown={(event) => onPointerDown(event, corner)}
            onDoubleClick={(event) => event.stopPropagation()}
        />
    );
}

export function ConnectionHandleDot({ side, visible, onPointerDown }: { side: "left" | "right"; visible: boolean; onPointerDown: (event: React.PointerEvent) => void }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    return (
        <div
            data-connection-handle={side}
            className={`absolute top-1/2 z-30 flex size-12 -translate-y-1/2 cursor-crosshair items-center justify-center transition-opacity duration-150 ${side === "left" ? "-left-6" : "-right-6"
                } ${visible ? "pointer-events-auto opacity-100" : "pointer-events-none opacity-0"}`}
            onPointerDown={onPointerDown}
        >
            <div className="size-2.5 rounded-full border" style={{ background: theme.node.panel, borderColor: theme.node.muted }} />
        </div>
    );
}

export function MediaVersionBadge({ node, theme, onOpen }: { node: CanvasNodeData; theme: CanvasTheme; onOpen: () => void }) {
    const total = node.metadata?.mediaVersions?.length || 0;
    const current = currentMediaVersion(node);
    // 极端情况下媒体身份与版本记录失配时仍回退到最新版本号，徽标不显示 "V–"。
    const displayVersion = current ?? listMediaVersions(node).at(-1);
    const label = current ? `当前 V${current.number}，共 ${total} 个版本，打开版本历史` : `共 ${total} 个历史版本，打开版本历史`;
    return (
        <button
            type="button"
            className="pointer-events-auto absolute right-2 top-2 z-[66] inline-flex h-7 items-center gap-1 rounded-md border px-2 text-[11px] font-semibold tabular-nums backdrop-blur-md"
            style={{ background: `${theme.toolbar.panel}d9`, borderColor: `${theme.toolbar.border}cc`, color: theme.node.text }}
            title={label}
            aria-label={label}
            onClick={(event) => {
                event.stopPropagation();
                onOpen();
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <History className="size-3 opacity-70" />
            <span className="leading-none">
                {displayVersion ? `V${displayVersion.number}` : "V"}
                <span className="opacity-50">/{total}</span>
            </span>
        </button>
    );
}
