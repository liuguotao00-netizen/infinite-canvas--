import React from "react";
import { Layers } from "lucide-react";

import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { resolveCanvasNotePalette } from "@/features/canvas/lib/canvas-note";
import { buildStackCoverKey } from "@/features/canvas/lib/canvas-stack";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { getCanvasNodeIcon } from "./canvas-node-icons";

type StackCardFaceProps = {
    node: CanvasNodeData;
};

/** 单张堆叠卡片的展示面（图/全景/锚点卡走签名缩略图，视频走首帧，文本/便笺显示摘要，其余显示图标）。 */
export function StackCardFace({ node }: StackCardFaceProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isVideo = node.type === CanvasNodeType.Video;
    const visual = !isVideo ? extractNodePrimaryVisual(node) : null;
    const localPreview = (visual?.previewUrl || node.metadata?.previewContent || "").trim();
    const resolvedSrc = useResourceAccessUrl(
        visual?.storageKey ?? node.metadata?.storageKey,
        visual?.content ?? node.metadata?.content,
        {
            variant: "original",
            enabled: !isVideo && !localPreview && Boolean(visual),
        },
    );
    const imageSrc = localPreview || resolvedSrc;

    if (isVideo) {
        return (
            <CanvasVideoPosterThumb
                storageKey={node.metadata?.storageKey}
                fallbackUrl={node.metadata?.content}
                previewContent={node.metadata?.previewContent}
                alt={node.title || "视频封面"}
                className="size-full object-cover"
                fallbackIcon={
                    <div className="grid size-full place-items-center" style={{ background: theme.node.panel, color: theme.node.muted }}>
                        <Layers className="size-6 opacity-55" />
                    </div>
                }
            />
        );
    }

    if (visual && imageSrc) {
        return (
            <img
                src={imageSrc}
                alt={node.title || "堆叠封面"}
                draggable={false}
                loading="lazy"
                decoding="async"
                className="size-full object-cover"
            />
        );
    }

    if (node.type === CanvasNodeType.Note) {
        const notePalette = resolveCanvasNotePalette(node.metadata?.accentColor, colorTheme);
        return (
            <div
                className="flex size-full flex-col gap-1.5 overflow-hidden p-3"
                style={{ background: notePalette.surface, color: notePalette.text }}
            >
                <div className="text-[11px] font-medium opacity-75">{node.title || "便笺"}</div>
                <div className="line-clamp-6 whitespace-pre-wrap text-xs leading-relaxed">
                    {node.metadata?.content?.trim() || "空白便笺"}
                </div>
            </div>
        );
    }

    if (node.type === CanvasNodeType.Text) {
        return (
            <div
                className="flex size-full flex-col gap-1.5 overflow-hidden p-3"
                style={{ background: theme.node.panel, color: theme.node.text }}
            >
                <div className="text-[11px] font-medium" style={{ color: theme.node.muted }}>
                    {node.title || "文本"}
                </div>
                <div className="line-clamp-6 whitespace-pre-wrap text-xs leading-relaxed opacity-90">
                    {node.metadata?.content?.trim() || "空文本节点"}
                </div>
            </div>
        );
    }

    const Icon = getCanvasNodeIcon(node.type);
    return (
        <div
            className="flex size-full flex-col items-center justify-center gap-2 p-3"
            style={{ background: theme.node.panel, color: theme.node.muted }}
        >
            <Icon className="size-7 opacity-65" strokeWidth={1.6} />
            <span className="max-w-full truncate text-xs font-medium">{node.title || "节点"}</span>
        </div>
    );
}

type CanvasStackPreviewProps = {
    stack: CanvasNodeData;
    coverNodes: readonly CanvasNodeData[];
    memberCount: number;
    hovered: boolean;
    isDropTarget?: boolean;
};

/**
 * 画布内三层叠卡封面组件（L3 纯表现，世界坐标系）：
 * - 首张成员完整显示，第 2/3 张在左右微探；悬停或拖入命中时向外微扇开；
 * - 仅依赖 buildStackCoverKey 做 memo 比较，画布其他节点拖动时零重绘。
 */
export const CanvasStackPreview = React.memo(
    function CanvasStackPreview({ coverNodes, memberCount, hovered, isDropTarget = false }: CanvasStackPreviewProps) {
        const colorTheme = useThemeStore((state) => state.theme);
        const isDark = colorTheme === "dark";
        const theme = canvasThemes[colorTheme];
        const fanned = hovered || isDropTarget;
        const cards = coverNodes.slice(0, 3);
        const cardBorder = isDark ? "rgba(255, 255, 255, 0.14)" : "rgba(15, 23, 42, 0.14)";

        return (
            <div data-stack-preview={memberCount} className="relative size-full select-none">
                {cards.length === 0 ? (
                    <div
                        className="flex size-full flex-col items-center justify-center gap-1.5 rounded-[inherit] border border-dashed"
                        style={{ borderColor: cardBorder, background: theme.node.panel, color: theme.node.muted }}
                    >
                        <Layers className="size-6 opacity-60" />
                        <span className="text-xs">空堆叠</span>
                    </div>
                ) : (
                    cards
                        .slice()
                        .reverse()
                        .map((member) => {
                            const layerIndex = cards.indexOf(member);
                            const isFront = layerIndex === 0;
                            const isSecond = layerIndex === 1;
                            const transform = isFront
                                ? "none"
                                : isSecond
                                  ? fanned
                                      ? "translate(16%, -2%) rotate(6.5deg) scale(0.9)"
                                      : "translate(10%, 0%) rotate(3deg) scale(0.9)"
                                  : fanned
                                    ? "translate(-16%, -2%) rotate(-6.5deg) scale(0.9)"
                                    : "translate(-10%, 0%) rotate(-3deg) scale(0.9)";
                            return (
                                <div
                                    key={member.id}
                                    data-stack-card-layer={layerIndex}
                                    className="pointer-events-none absolute inset-0 overflow-hidden rounded-[inherit] border transition-transform duration-200 ease-out"
                                    style={{
                                        transform,
                                        transformOrigin: "50% 85%",
                                        zIndex: 3 - layerIndex,
                                        borderColor: cardBorder,
                                        background: theme.node.panel,
                                        boxShadow: isFront
                                            ? isDark
                                                ? "0 8px 24px rgba(0,0,0,0.45)"
                                                : "0 8px 22px rgba(15,23,42,0.16)"
                                            : isDark
                                              ? "0 4px 12px rgba(0,0,0,0.38)"
                                              : "0 4px 12px rgba(15,23,42,0.12)",
                                    }}
                                >
                                    <StackCardFace node={member} />
                                </div>
                            );
                        })
                )}

                {/* 右上角极简计数徽标 */}
                <div
                    className="pointer-events-none absolute right-2 top-2 z-10 inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold tabular-nums backdrop-blur-md"
                    style={{
                        background: isDark ? "rgba(9, 9, 11, 0.72)" : "rgba(255, 255, 255, 0.86)",
                        color: theme.node.text,
                        border: `1px solid ${cardBorder}`,
                    }}
                >
                    <Layers className="size-3 opacity-80" />
                    <span>{memberCount}</span>
                </div>
            </div>
        );
    },
    (prev, next) =>
        prev.hovered === next.hovered &&
        prev.isDropTarget === next.isDropTarget &&
        prev.memberCount === next.memberCount &&
        buildStackCoverKey(prev.stack, prev.coverNodes, prev.memberCount) ===
            buildStackCoverKey(next.stack, next.coverNodes, next.memberCount),
);
