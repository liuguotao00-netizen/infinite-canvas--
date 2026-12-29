import { useId } from "react";
import { Button, Tooltip } from "antd";
import { AlertCircle, Clock, Sparkles, X } from "lucide-react";

import {
    formatVideoResolutionLabel,
    videoDraftCapabilityFor,
} from "@/shared/lib/catalog-capability";
import {
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasGlassPanelSurface,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

export type CanvasVideoDraftActionMode = "draft" | "final";

type CanvasVideoDraftActionsProps = {
    node: CanvasNodeData;
    config: AiConfig;
    mode: CanvasVideoDraftActionMode;
    onModeChange: (mode: CanvasVideoDraftActionMode) => void;
    selectedResolution: string;
    onResolutionChange: (resolution: string) => void;
    upgrading: boolean;
    onUpgrade: (resolution: string) => void;
    onClose?: () => void;
};

/** 判定视频节点是否处于可展示样片升级条的样片态（样片就绪或原地升成片中，具备源任务 ID 与模型样片能力）。 */
export function isUpgradeableVideoDraftNode(node: CanvasNodeData, config: AiConfig): boolean {
    if (node.type !== CanvasNodeType.Video) return false;
    const meta = node.metadata;
    if (!meta) return false;
    const stage = meta.videoDraftStage;
    if (stage === "final_ready" || stage === "draft_generating") return false;
    const isDraftState =
        stage === "draft_ready" ||
        stage === "final_generating" ||
        (meta.videoDraft === true && Boolean(meta.content || meta.storageKey));
    if (!isDraftState) return false;
    const sourceTaskId = (meta.videoDraftSourceTaskId || meta.taskId || "").trim();
    if (!sourceTaskId) return false;
    const model = meta.model || config.model || config.videoModel;
    const channelId = meta.channelId || config.videoChannelId || config.activeChannelId;
    return videoDraftCapabilityFor(config, model, channelId).supported;
}

/**
 * 画布视频样片升级条（唯一样片升成片操作入口）：
 * - 顶部双模式切换：「继续生成样片」（展开下方 Prompt 面板建右侧样片兄弟节点）vs「生成成片」（收敛为 300px 精简多分辨率升级卡片）；
 * - 升级卡片支持动态分辨率选择、上次失败错误提示与原位一键重试、时效提示。
 */
export function CanvasVideoDraftActions({
    node,
    config,
    mode,
    onModeChange,
    selectedResolution,
    onResolutionChange,
    upgrading,
    onUpgrade,
    onClose,
}: CanvasVideoDraftActionsProps) {
    const panelId = useId();
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const model = node.metadata?.model || config.model || config.videoModel;
    const channelId = node.metadata?.channelId || config.videoChannelId || config.activeChannelId;
    const draftCapability = videoDraftCapabilityFor(config, model, channelId);
    const resolutions = draftCapability.finalResolutions;
    const effectiveResolution =
        selectedResolution && resolutions.includes(selectedResolution)
            ? selectedResolution
            : resolutions[0] || "";
    const draftError = node.metadata?.videoDraftError?.trim() || "";
    const locked = Boolean(node.metadata?.locked) || node.metadata?.videoDraftStage === "final_generating";
    const isFinalMode = mode === "final";
    const resolutionLabel = effectiveResolution ? formatVideoResolutionLabel(effectiveResolution) : "";
    const actionLabel = resolutionLabel
        ? draftError
            ? `重试生成 ${resolutionLabel} 成片`
            : `生成 ${resolutionLabel} 成片`
        : "生成成片";

    const glassSurface = canvasGlassPanelSurface(colorTheme);
    const tabButtonStyle = (active: boolean) => ({
        background: active ? theme.toolbar.activeBg : "transparent",
        color: active ? theme.node.text : theme.node.muted,
        borderColor: active ? theme.toolbar.border : "transparent",
    });

    return (
        <div
            data-canvas-no-zoom
            className="mx-auto flex w-full max-w-[300px] flex-col items-center gap-2"
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <div
                role="group"
                aria-label="样片操作"
                className={`inline-flex max-w-full items-center gap-1 rounded-full border p-1 shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={glassSurface}
            >
                <button
                    type="button"
                    aria-pressed={!isFinalMode}
                    className="cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition-colors"
                    style={tabButtonStyle(!isFinalMode)}
                    onClick={() => onModeChange("draft")}
                >
                    继续生成样片
                </button>
                <button
                    type="button"
                    aria-pressed={isFinalMode}
                    aria-expanded={isFinalMode}
                    aria-controls={isFinalMode ? panelId : undefined}
                    className="cursor-pointer rounded-full border px-3 py-1 text-xs font-medium transition-colors"
                    style={tabButtonStyle(isFinalMode)}
                    onClick={() => onModeChange("final")}
                >
                    生成成片
                </button>
            </div>

            {isFinalMode ? (
                <div
                    id={panelId}
                    className={`relative flex w-full flex-col gap-2.5 rounded-2xl border p-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                    style={glassSurface}
                >
                    <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-1.5 text-xs font-semibold" style={{ color: theme.node.text }}>
                            <Sparkles className="size-3.5 shrink-0" style={{ color: theme.node.activeStroke }} aria-hidden="true" />
                            <span>升级为正式成片</span>
                        </div>
                        {onClose ? (
                            <Tooltip title="关闭">
                                <Button
                                    type="text"
                                    className="!h-7 !w-7 !min-w-7 shrink-0 !rounded-full !bg-transparent !p-0"
                                    style={{ color: theme.node.text }}
                                    icon={<X className="size-3.5" />}
                                    onClick={onClose}
                                    aria-label="关闭"
                                />
                            </Tooltip>
                        ) : null}
                    </div>

                    {resolutions.length > 0 ? (
                        <>
                            <div className="flex flex-col gap-1.5">
                                <span className="text-[11px] font-medium" style={{ color: theme.node.muted }}>
                                    成片分辨率
                                </span>
                                <div role="group" aria-label="成片分辨率" className="flex gap-1.5">
                                    {resolutions.map((value) => {
                                        const active = value === effectiveResolution;
                                        return (
                                            <button
                                                key={value}
                                                type="button"
                                                aria-pressed={active}
                                                disabled={upgrading || locked}
                                                className="flex-1 cursor-pointer rounded-lg border px-2 py-1.5 text-xs font-semibold tabular-nums transition-colors disabled:cursor-not-allowed disabled:opacity-50"
                                                style={{
                                                    background: active ? theme.toolbar.activeBg : theme.node.fill,
                                                    borderColor: active ? theme.node.activeStroke : theme.toolbar.border,
                                                    color: active ? theme.node.text : theme.node.muted,
                                                }}
                                                onClick={() => onResolutionChange(value)}
                                            >
                                                {formatVideoResolutionLabel(value)}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>

                            {draftError ? (
                                <div
                                    role="alert"
                                    className="flex items-start gap-1.5 rounded-xl border border-red-500/30 bg-red-500/10 px-2.5 py-2 text-[11px] leading-4 text-red-500 dark:text-red-300"
                                >
                                    <AlertCircle className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
                                    <span className="min-w-0 break-words">{draftError}</span>
                                </div>
                            ) : null}

                            <div className="flex items-start gap-1.5 text-[11px] leading-4" style={{ color: theme.node.muted }}>
                                <Clock className="mt-0.5 size-3 shrink-0 opacity-75" aria-hidden="true" />
                                <span>样片具有时效性，建议确认效果后尽快升级成片</span>
                            </div>

                            <Button
                                type="primary"
                                block
                                size="middle"
                                className="!h-9 !rounded-xl !text-xs !font-medium"
                                loading={upgrading}
                                disabled={upgrading || locked || !effectiveResolution}
                                onClick={() => {
                                    if (!effectiveResolution || upgrading || locked) return;
                                    onUpgrade(effectiveResolution);
                                }}
                            >
                                {actionLabel}
                            </Button>
                        </>
                    ) : (
                        <>
                            <div className="rounded-xl border px-2.5 py-2 text-xs leading-5" style={{ borderColor: theme.toolbar.border, color: theme.node.muted }}>
                                当前渠道未开放样片成片分辨率
                            </div>
                            <Button type="primary" block size="middle" className="!h-9 !rounded-xl !text-xs !font-medium" disabled>
                                生成成片
                            </Button>
                        </>
                    )}
                </div>
            ) : null}
        </div>
    );
}
