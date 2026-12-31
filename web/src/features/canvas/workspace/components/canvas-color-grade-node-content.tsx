import { useCallback, useMemo } from "react";
import { Palette, RotateCcw } from "lucide-react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import type { CanvasColorGrade } from "@/shared/types/canvas";
import { extractNodePrimaryVisual } from "../../editor/node-registry";
import {
    COLOR_GRADE_PRESETS,
    colorGradeCssFilter,
    DEFAULT_COLOR_GRADE,
    isNeutralColorGrade,
    normalizeColorGrade,
} from "../../media/domain/color-grade";
import { CanvasEmptyNodePlaceholder } from "./canvas-node-media-content";
import type { NodeContentRendererProps } from "./canvas-node-types";

const SLIDERS: Array<{ key: "brightness" | "contrast" | "saturate" | "hueRotate" | "sepia"; label: string; min: number; max: number; unit: string }> = [
    { key: "brightness", label: "亮度", min: 0, max: 200, unit: "%" },
    { key: "contrast", label: "对比", min: 0, max: 200, unit: "%" },
    { key: "saturate", label: "饱和", min: 0, max: 200, unit: "%" },
    { key: "hueRotate", label: "色相", min: -180, max: 180, unit: "°" },
    { key: "sepia", label: "暖调", min: 0, max: 100, unit: "%" },
];

/**
 * 无损实时调色节点：
 * - 读取连入的首个有效上游视觉节点，用纯 CSS filter 实时预览，拖动滑杆零上传、零存储占用；
 * - 所有写入统一走 `onUpdateNodeMetadata` 进入画布标准命令流与撤销栈；
 * - 只读分享页或锁定节点自动隐藏编辑滑杆，仅呈现调色后的预览画面。
 */
export function ColorGradeNodeContent({
    node,
    theme,
    readOnly = false,
    connectedNodes = [],
    onUpdateNodeMetadata,
}: NodeContentRendererProps) {
    // P0-17：统一调用 L1 注册表 extractNodePrimaryVisual，支持普通图、全景图、预处理图及角色卡/商品卡实时调色。
    const sourceVisual = useMemo(() => {
        for (const candidate of connectedNodes) {
            const visual = extractNodePrimaryVisual(candidate);
            if (visual && (visual.content || visual.previewUrl || visual.storageKey)) {
                return visual;
            }
        }
        return null;
    }, [connectedNodes]);

    const grade = normalizeColorGrade(node.metadata?.colorGrade);
    const storageKey = sourceVisual?.storageKey;
    const resourceId = resourceIdFromStorageKey(storageKey);
    const previewUrl = resourceId
        ? resourceFileUrl(resourceId, undefined, { proxy: true })
        : sourceVisual?.content || sourceVisual?.previewUrl || "";

    const editable = !readOnly && !node.metadata?.locked && Boolean(onUpdateNodeMetadata);

    const updateGrade = useCallback(
        (nextGrade: CanvasColorGrade) => {
            if (!editable || !onUpdateNodeMetadata) return;
            onUpdateNodeMetadata(node.id, { colorGrade: nextGrade });
        },
        [editable, node.id, onUpdateNodeMetadata],
    );

    if (!previewUrl) {
        return <CanvasEmptyNodePlaceholder icon={Palette} hint="连接图片开始调色" theme={theme} />;
    }

    return (
        <div className="flex h-full w-full flex-col overflow-hidden" style={{ background: theme.node.fill }}>
            <div className="relative min-h-0 flex-1 overflow-hidden" style={{ background: theme.toolbar.itemHover }}>
                <img
                    src={previewUrl}
                    alt={node.title || "调色"}
                    draggable={false}
                    className="h-full w-full select-none object-contain"
                    style={{ filter: colorGradeCssFilter(grade) }}
                />
                {isNeutralColorGrade(grade) ? (
                    <span
                        className="pointer-events-none absolute left-2 top-2 rounded-md border px-2 py-0.5 text-[11px] backdrop-blur"
                        style={{
                            background: theme.toolbar.panel,
                            borderColor: theme.toolbar.border,
                            color: theme.node.text,
                        }}
                    >
                        未调色
                    </span>
                ) : null}
            </div>

            {editable ? (
                <div
                    className="shrink-0 space-y-1.5 border-t px-2.5 py-2"
                    data-canvas-no-zoom
                    style={{ borderColor: theme.node.stroke }}
                    onWheel={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                    onPointerDown={(event) => event.stopPropagation()}
                >
                    <div className="grid grid-cols-3 gap-1">
                        {COLOR_GRADE_PRESETS.map((preset) => {
                            const active = grade.presetId === preset.id || (preset.id === "neutral" && isNeutralColorGrade(grade));
                            return (
                                <button
                                    key={preset.id}
                                    type="button"
                                    aria-pressed={active}
                                    className="h-5 cursor-pointer truncate rounded border px-1 text-[10px] transition-colors"
                                    style={{
                                        borderColor: active ? theme.node.activeStroke : theme.node.stroke,
                                        background: active ? theme.toolbar.activeBg : "transparent",
                                        color: active ? theme.toolbar.activeText : theme.node.muted,
                                    }}
                                    onClick={() => updateGrade({ ...preset.grade, presetId: preset.id === "neutral" ? undefined : preset.id })}
                                >
                                    {preset.label}
                                </button>
                            );
                        })}
                    </div>
                    {SLIDERS.map((slider) => {
                        const value = grade[slider.key] ?? 0;
                        return (
                            <label key={slider.key} className="flex items-center gap-2 text-[11px]" style={{ color: theme.node.muted }}>
                                <span className="w-7 shrink-0">{slider.label}</span>
                                <input
                                    type="range"
                                    className="h-1.5 min-w-0 flex-1 cursor-pointer accent-current"
                                    min={slider.min}
                                    max={slider.max}
                                    value={value}
                                    onChange={(event) => updateGrade({ ...grade, [slider.key]: Number(event.target.value), presetId: undefined })}
                                />
                                <span className="w-10 shrink-0 text-right tabular-nums">
                                    {value}
                                    {slider.unit}
                                </span>
                            </label>
                        );
                    })}
                    <div className="flex justify-end pt-0.5">
                        <button
                            type="button"
                            className="inline-flex cursor-pointer items-center gap-1 rounded px-1.5 py-0.5 text-[11px] transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                            style={{ color: theme.node.muted }}
                            onClick={() => updateGrade(DEFAULT_COLOR_GRADE)}
                        >
                            <RotateCcw className="size-3" />
                            <span>复位</span>
                        </button>
                    </div>
                </div>
            ) : null}
        </div>
    );
}
