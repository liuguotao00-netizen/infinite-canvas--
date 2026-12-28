import React from "react";
import type { ReactNode } from "react";
import { History } from "lucide-react";

import { canvasThemes, type CanvasTheme } from "@/shared/lib/canvas-theme";
import { currentMediaVersion, listMediaVersions } from "@/features/canvas/lib/canvas-media-versions";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { getCanvasNodeIcon } from "./canvas-node-icons";

type ResizeCorner = "top-left" | "top-right" | "bottom-left" | "bottom-right";

export function NodeTypeIcon({ type, theme }: { type: CanvasNodeType; theme: CanvasTheme }) {
    const Icon = getCanvasNodeIcon(type);
    return <Icon className="size-3.5 shrink-0" style={{ color: theme.node.muted }} aria-hidden="true" />;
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
