import { useCallback } from "react";
import { useParams } from "react-router";
import { Palette, RotateCcw } from "lucide-react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { CanvasNodeType, type CanvasColorGrade } from "@/shared/types/canvas";
import {
    colorGradeCssFilter,
    DEFAULT_COLOR_GRADE,
    isNeutralColorGrade,
    normalizeColorGrade,
} from "../../media/domain/color-grade";
import { selectCanvasProject, useCanvasStore } from "../../stores/use-canvas-store";
import type { NodeContentRendererProps } from "./canvas-node-types";

const SLIDERS: Array<{ key: keyof CanvasColorGrade; label: string; min: number; max: number; unit: string }> = [
    { key: "brightness", label: "亮度", min: 0, max: 200, unit: "%" },
    { key: "contrast", label: "对比", min: 0, max: 200, unit: "%" },
    { key: "saturate", label: "饱和", min: 0, max: 200, unit: "%" },
    { key: "hueRotate", label: "色相", min: -180, max: 180, unit: "°" },
];

/**
 * 无损实时调色节点：
 * - 读取连入的首个有效上游视觉节点，用纯 CSS filter 实时预览，拖动滑杆零上传、零存储占用；
 * - 当连到下游生图/生视频节点触发生成时，由生成链路按需离屏烘焙并上传为参考图。
 */
export function ColorGradeNodeContent({ node, theme }: NodeContentRendererProps) {
    const projectId = useParams<{ id: string }>().id ?? "";

    const sourceNode = useCanvasStore((state) => {
        if (!projectId) return null;
        const project = selectCanvasProject(state, projectId);
        if (!project) return null;
        const incomingIds = project.connections.filter((edge) => edge.toNodeId === node.id).map((edge) => edge.fromNodeId);
        const byId = new Map(project.nodes.map((item) => [item.id, item]));
        for (const sourceId of incomingIds) {
            const candidate = byId.get(sourceId);
            if (!candidate) continue;
            if (
                candidate.type !== CanvasNodeType.Image &&
                candidate.type !== CanvasNodeType.Panorama &&
                candidate.type !== CanvasNodeType.MediaConversion
            ) {
                continue;
            }
            if (candidate.metadata?.content || candidate.metadata?.storageKey || candidate.metadata?.previewContent) {
                return candidate;
            }
        }
        return null;
    });

    const grade = normalizeColorGrade(node.metadata?.colorGrade);
    const storageKey = sourceNode?.metadata?.storageKey;
    const resourceId = resourceIdFromStorageKey(storageKey);
    const previewUrl = resourceId
        ? resourceFileUrl(resourceId, undefined, { proxy: true })
        : sourceNode?.metadata?.content || sourceNode?.metadata?.previewContent || "";

    const updateGrade = useCallback(
        (nextGrade: CanvasColorGrade) => {
            if (!projectId) return;
            const store = useCanvasStore.getState();
            const project = selectCanvasProject(store, projectId);
            if (!project) return;
            const nextNodes = project.nodes.map((item) =>
                item.id === node.id ? { ...item, metadata: { ...item.metadata, colorGrade: nextGrade } } : item,
            );
            store.updateProject(projectId, { nodes: nextNodes });
        },
        [node.id, projectId],
    );

    if (!previewUrl) {
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-2 px-4 text-center" style={{ color: theme.node.muted }}>
                <Palette className="size-5 opacity-60" />
                <span className="text-xs">连接一张图片即可实时调色</span>
            </div>
        );
    }

    return (
        <div className="flex h-full w-full flex-col overflow-hidden" style={{ background: theme.node.fill }}>
            <div className="relative min-h-0 flex-1 overflow-hidden bg-black/20">
                <img
                    src={previewUrl}
                    alt={node.title || "调色"}
                    draggable={false}
                    className="h-full w-full select-none object-contain"
                    style={{ filter: colorGradeCssFilter(grade) }}
                />
                {isNeutralColorGrade(grade) ? (
                    <span className="pointer-events-none absolute left-2 top-2 rounded-md bg-black/55 px-2 py-0.5 text-[11px] text-white/90 backdrop-blur">
                        未调色
                    </span>
                ) : null}
            </div>

            <div
                className="shrink-0 space-y-1 border-t px-2.5 py-2"
                data-canvas-no-zoom
                style={{ borderColor: theme.node.stroke }}
                onWheel={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
            >
                {SLIDERS.map((slider) => (
                    <label key={slider.key} className="flex items-center gap-2 text-[11px]" style={{ color: theme.node.muted }}>
                        <span className="w-7 shrink-0">{slider.label}</span>
                        <input
                            type="range"
                            className="h-1.5 min-w-0 flex-1 cursor-pointer accent-current"
                            min={slider.min}
                            max={slider.max}
                            value={grade[slider.key]}
                            onChange={(event) => updateGrade({ ...grade, [slider.key]: Number(event.target.value) })}
                        />
                        <span className="w-10 shrink-0 text-right tabular-nums">
                            {grade[slider.key]}
                            {slider.unit}
                        </span>
                    </label>
                ))}
                <div className="flex items-center justify-between pt-0.5">
                    <span className="text-[10px] opacity-65" style={{ color: theme.node.muted }}>
                        无损预览 · 下游生成自动烘焙
                    </span>
                    <button
                        type="button"
                        disabled={isNeutralColorGrade(grade)}
                        className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] transition-colors hover:bg-black/5 disabled:opacity-40 dark:hover:bg-white/10"
                        style={{ color: theme.node.muted }}
                        onClick={() => updateGrade(DEFAULT_COLOR_GRADE)}
                    >
                        <RotateCcw className="size-3" />
                        <span>复位</span>
                    </button>
                </div>
            </div>
        </div>
    );
}
