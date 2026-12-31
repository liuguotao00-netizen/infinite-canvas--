import { Folder, Image as ImageIcon } from "lucide-react";

import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasGroupFolderStyle, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";
import { CANVAS_GROUP_FOLDER_STYLES } from "../utils/canvas-group";

type CanvasGroupFolderPreviewProps = {
    style: Exclude<CanvasGroupFolderStyle, "compact">;
    coverNodes: readonly CanvasNodeData[];
    childCount: number;
};

function FolderCoverTile({ node, className }: { node: CanvasNodeData; className?: string }) {
    const isVideo = node.type === CanvasNodeType.Video;
    const visual = !isVideo ? extractNodePrimaryVisual(node) : null;
    const localPreview = (visual?.previewUrl || node.metadata?.previewContent || "").trim();
    const resolvedSrc = useResourceAccessUrl(
        visual?.storageKey ?? node.metadata?.storageKey,
        visual?.content ?? node.metadata?.content,
        {
            variant: "original",
            enabled: !isVideo && !localPreview,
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
                className={className || "size-full object-cover"}
                fallbackIcon={
                    <span className="grid size-full place-items-center bg-black/25">
                        <ImageIcon className="size-4 opacity-50" />
                    </span>
                }
            />
        );
    }

    if (!imageSrc) {
        return (
            <span className="grid size-full place-items-center bg-black/15">
                <ImageIcon className="size-4 opacity-45" />
            </span>
        );
    }

    return <img src={imageSrc} alt={node.title || "分组封面"} draggable={false} loading="lazy" decoding="async" className={className || "size-full object-cover"} />;
}

/**
 * 分组折叠态视觉文件夹主体（5 套皮肤：glass / stacked / cinema / paper / midnight）：
 * 展示最多 4 张组内图/全景/视频缩略图拼贴或叠卡封面，适配浅/深色画布主题。
 */
export function CanvasGroupFolderPreview({ style, coverNodes, childCount }: CanvasGroupFolderPreviewProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const palette = CANVAS_GROUP_FOLDER_STYLES[style][colorTheme];
    const items = coverNodes.slice(0, 4);

    return (
        <div
            data-group-folder-preview={style}
            className="relative flex min-h-0 flex-1 flex-col overflow-hidden px-3 pb-3 pt-2"
            style={{ color: palette.text }}
        >
            {items.length === 0 ? (
                <div
                    className="flex flex-1 flex-col items-center justify-center gap-1.5 rounded-lg border border-dashed"
                    style={{ borderColor: palette.border, background: palette.mediaBg, color: palette.muted }}
                >
                    <Folder className="size-5 opacity-70" />
                    <span className="text-[11px]">{childCount > 0 ? `${childCount} 个文本/配置节点` : "空分组"}</span>
                </div>
            ) : style === "stacked" ? (
                <div
                    className="relative flex flex-1 items-center justify-center overflow-hidden rounded-lg px-2 py-1.5"
                    style={{ background: palette.mediaBg }}
                >
                    {items.map((node, index) => {
                        const offset = (index - (items.length - 1) / 2) * 26;
                        const rotate = (index - (items.length - 1) / 2) * 6;
                        return (
                            <div
                                key={node.id}
                                className="absolute h-[88px] w-[108px] overflow-hidden rounded-lg border shadow-md"
                                style={{
                                    transform: `translateX(${offset}px) rotate(${rotate}deg)`,
                                    zIndex: index + 1,
                                    borderColor: palette.border,
                                }}
                            >
                                <FolderCoverTile node={node} />
                            </div>
                        );
                    })}
                </div>
            ) : (
                <div
                    className={`grid flex-1 gap-1.5 overflow-hidden rounded-lg p-1 ${
                        items.length === 1
                            ? "grid-cols-1"
                            : items.length === 2
                              ? "grid-cols-2"
                              : items.length === 3
                                ? "grid-cols-3"
                                : "grid-cols-2 grid-rows-2"
                    }`}
                    style={{ background: palette.mediaBg }}
                >
                    {items.map((node) => (
                        <div
                            key={node.id}
                            className={`relative min-h-0 overflow-hidden rounded-md ${style === "cinema" ? "ring-1 ring-white/15" : ""}`}
                        >
                            <FolderCoverTile node={node} />
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}
