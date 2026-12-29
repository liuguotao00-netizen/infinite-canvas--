import { useEffect, useMemo, useState } from "react";
import { Button, Modal, Slider, Tooltip } from "antd";
import { Expand, RotateCcw, X, Zap } from "lucide-react";

import {
    computeOutpaintLayout,
    computePresetExpansionPcts,
    OUTPAINT_ASPECT_PRESETS,
    type CanvasImageOutpaintParams,
    type OutpaintAspectPreset,
} from "@/features/canvas/media/domain/image-outpaint";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type CanvasOutpaintConfirmPayload = CanvasImageOutpaintParams & {
    model?: string;
    channelId?: string;
};

type CanvasNodeOutpaintDialogProps = {
    open: boolean;
    imageUrl: string;
    sourceWidth: number;
    sourceHeight: number;
    config?: AiConfig;
    submitting?: boolean;
    onClose: () => void;
    onMissingConfig?: () => void;
    onConfirm: (params: CanvasOutpaintConfirmPayload) => void;
};

const DIRECTION_SLIDERS: ReadonlyArray<{
    key: "topPct" | "bottomPct" | "leftPct" | "rightPct";
    label: string;
}> = [
    { key: "topPct", label: "向上扩展" },
    { key: "bottomPct", label: "向下扩展" },
    { key: "leftPct", label: "向左扩展" },
    { key: "rightPct", label: "向右扩展" },
];

/**
 * 智能扩图（Outpainting）工作室弹窗（L3 纯展示层，零离屏 Canvas/上传/Store 直连）：
 * - 左侧可视化展示原图与四向透明留白扩展画幅及最终像素尺寸；
 * - 右侧支持目标画幅一键预设、四向扩展滑杆与可选补充描述。
 */
export function CanvasNodeOutpaintDialog({
    open,
    imageUrl,
    sourceWidth,
    sourceHeight,
    config,
    submitting = false,
    onClose,
    onMissingConfig,
    onConfirm,
}: CanvasNodeOutpaintDialogProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const dark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];

    const [preset, setPreset] = useState<OutpaintAspectPreset>("free");
    const [topPct, setTopPct] = useState(0);
    const [bottomPct, setBottomPct] = useState(0);
    const [leftPct, setLeftPct] = useState(20);
    const [rightPct, setRightPct] = useState(20);
    const [prompt, setPrompt] = useState("");
    const [selectedModel, setSelectedModel] = useState(() => config?.imageModel || config?.model || "");
    const [selectedChannelId, setSelectedChannelId] = useState(() => config?.imageChannelId || config?.activeChannelId || "");

    useEffect(() => {
        if (!open) return;
        setSelectedModel(config?.imageModel || config?.model || "");
        setSelectedChannelId(config?.imageChannelId || config?.activeChannelId || "");
    }, [config?.activeChannelId, config?.imageChannelId, config?.imageModel, config?.model, open]);

    const quoteConfig = useMemo(
        () => (config ? { ...config, model: selectedModel, imageModel: selectedModel, imageChannelId: selectedChannelId || config.imageChannelId } : undefined),
        [config, selectedChannelId, selectedModel],
    );

    useEffect(() => {
        if (!open) return;
        setPreset("free");
        setTopPct(0);
        setBottomPct(0);
        setLeftPct(20);
        setRightPct(20);
        setPrompt("");
    }, [open]);

    const params: CanvasImageOutpaintParams = useMemo(
        () => ({ preset, topPct, bottomPct, leftPct, rightPct, prompt }),
        [bottomPct, leftPct, preset, prompt, rightPct, topPct],
    );
    const layout = useMemo(
        () => computeOutpaintLayout(sourceWidth, sourceHeight, params),
        [params, sourceHeight, sourceWidth],
    );

    const billingQuote = useBillingQuote({
        config: quoteConfig,
        capability: "image",
        model: open && quoteConfig ? selectedModel : "",
        channelId: selectedChannelId,
        size: layout.targetAspectRatio,
        count: 1,
    });
    const compactCost = billingQuoteCompactAmount(billingQuote);
    const costTooltip = billingQuoteLabel(billingQuote);

    const handleSelectPreset = (nextPreset: OutpaintAspectPreset) => {
        setPreset(nextPreset);
        if (nextPreset === "free") return;
        const pcts = computePresetExpansionPcts(sourceWidth, sourceHeight, nextPreset);
        setTopPct(pcts.topPct);
        setBottomPct(pcts.bottomPct);
        setLeftPct(pcts.leftPct);
        setRightPct(pcts.rightPct);
    };

    const handleDirectionChange = (key: "topPct" | "bottomPct" | "leftPct" | "rightPct", value: number) => {
        setPreset("free");
        if (key === "topPct") setTopPct(value);
        else if (key === "bottomPct") setBottomPct(value);
        else if (key === "leftPct") setLeftPct(value);
        else setRightPct(value);
    };

    const borderColor = dark ? "rgba(255, 255, 255, 0.09)" : "rgba(24, 24, 27, 0.09)";
    const surfaceBg = dark ? "#141417" : "#ffffff";
    const stageBg = dark ? "#0c0c0f" : "#f4f4f5";
    const subtleBg = dark ? "rgba(255, 255, 255, 0.045)" : "rgba(24, 24, 27, 0.04)";
    const checkerboard = dark
        ? "repeating-conic-gradient(rgba(255,255,255,0.06) 0% 25%, rgba(255,255,255,0.02) 0% 50%) 50% / 16px 16px"
        : "repeating-conic-gradient(rgba(24,24,27,0.06) 0% 25%, rgba(24,24,27,0.015) 0% 50%) 50% / 16px 16px";

    const previewBoxStyle = {
        aspectRatio: `${layout.canvasWidth} / ${layout.canvasHeight}`,
        maxWidth: "100%",
        maxHeight: "100%",
        background: checkerboard,
        borderColor: dark ? "rgba(255, 255, 255, 0.16)" : "rgba(24, 24, 27, 0.18)",
    };

    const innerImageStyle = {
        left: `${(layout.offsetX / layout.canvasWidth) * 100}%`,
        top: `${(layout.offsetY / layout.canvasHeight) * 100}%`,
        width: `${(layout.sourceWidth / layout.canvasWidth) * 100}%`,
        height: `${(layout.sourceHeight / layout.canvasHeight) * 100}%`,
    };

    return (
        <Modal
            open={open}
            onCancel={onClose}
            footer={null}
            title={null}
            closable={false}
            centered
            keyboard
            destroyOnHidden
            width="min(860px, calc(100vw - 24px))"
            styles={{
                container: {
                    padding: 0,
                    overflow: "hidden",
                    borderRadius: 18,
                    background: surfaceBg,
                    border: `1px solid ${borderColor}`,
                    color: theme.node.text,
                    boxShadow: dark ? "0 28px 80px rgba(0, 0, 0, 0.62)" : "0 24px 70px rgba(15, 15, 20, 0.16)",
                },
                body: { padding: 0 },
            }}
        >
            <div
                data-canvas-no-zoom
                className="flex h-[min(560px,calc(100dvh-64px))] flex-col"
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
                onWheel={(event) => event.stopPropagation()}
            >
                <header className="flex items-center justify-between border-b px-5 py-3.5" style={{ borderColor }}>
                    <div className="flex items-center gap-2">
                        <Expand className="size-4 opacity-75" />
                        <span className="text-sm font-semibold">智能扩图</span>
                        <span className="rounded-md px-1.5 py-0.5 text-[11px] tabular-nums" style={{ background: subtleBg, color: theme.node.muted }}>
                            {layout.canvasWidth} × {layout.canvasHeight} ({layout.targetAspectRatio})
                        </span>
                    </div>
                    <button
                        type="button"
                        aria-label="关闭智能扩图"
                        onClick={onClose}
                        className="grid size-7 cursor-pointer place-items-center rounded-lg transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        style={{ color: theme.node.muted }}
                    >
                        <X className="size-4" />
                    </button>
                </header>

                <div className="flex min-h-0 flex-1 flex-col md:flex-row">
                    {/* 左侧可视化画幅预览 */}
                    <div className="flex min-h-[240px] flex-1 items-center justify-center p-6" style={{ background: stageBg }}>
                        <div className="relative h-full w-full flex items-center justify-center">
                            <div
                                className="relative overflow-hidden rounded-lg border border-dashed transition-all duration-150"
                                style={previewBoxStyle}
                            >
                                <img
                                    src={imageUrl}
                                    alt="扩图原图预览"
                                    draggable={false}
                                    className="absolute select-none object-fill shadow-sm"
                                    style={innerImageStyle}
                                />
                            </div>
                        </div>
                    </div>

                    {/* 右侧控制栏 */}
                    <aside className="flex w-full shrink-0 flex-col justify-between border-t p-4 md:w-[290px] md:border-l md:border-t-0" style={{ borderColor }}>
                        <div className="space-y-4 overflow-y-auto pr-0.5">
                            <div className="space-y-2">
                                <div className="flex items-center justify-between text-xs" style={{ color: theme.node.muted }}>
                                    <span>目标画幅</span>
                                    <button
                                        type="button"
                                        className="inline-flex cursor-pointer items-center gap-1 text-[11px] opacity-75 transition-opacity hover:opacity-100"
                                        onClick={() => {
                                            setPreset("free");
                                            setTopPct(0);
                                            setBottomPct(0);
                                            setLeftPct(0);
                                            setRightPct(0);
                                        }}
                                    >
                                        <RotateCcw className="size-3" />
                                        <span>重置</span>
                                    </button>
                                </div>
                                <div className="grid grid-cols-4 gap-1.5">
                                    {OUTPAINT_ASPECT_PRESETS.map((item) => {
                                        const active = preset === item.id;
                                        return (
                                            <button
                                                key={item.id}
                                                type="button"
                                                aria-pressed={active}
                                                className="h-7 cursor-pointer rounded-lg border px-1.5 text-[11px] font-medium transition-colors"
                                                style={{
                                                    borderColor: active ? theme.node.activeStroke : borderColor,
                                                    background: active ? theme.toolbar.activeBg : "transparent",
                                                    color: active ? theme.toolbar.activeText : theme.node.text,
                                                }}
                                                onClick={() => handleSelectPreset(item.id)}
                                            >
                                                {item.label}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>

                            <div className="space-y-2.5">
                                {DIRECTION_SLIDERS.map((item) => {
                                    const value = params[item.key];
                                    return (
                                        <div key={item.key} className="space-y-0.5">
                                            <div className="flex items-center justify-between text-xs" style={{ color: theme.node.muted }}>
                                                <span>{item.label}</span>
                                                <span className="tabular-nums">+{value}%</span>
                                            </div>
                                            <Slider
                                                min={0}
                                                max={100}
                                                value={value}
                                                onChange={(next) => handleDirectionChange(item.key, next)}
                                            />
                                        </div>
                                    );
                                })}
                            </div>

                            <div className="space-y-1.5">
                                <label className="block text-xs" style={{ color: theme.node.muted }}>
                                    扩图补充提示词（可选）
                                </label>
                                <textarea
                                    value={prompt}
                                    onChange={(event) => setPrompt(event.target.value)}
                                    rows={2}
                                    placeholder="例如：自然延展室内木质桌面与柔和窗光…"
                                    className="w-full resize-none rounded-xl border px-3 py-2 text-xs outline-none transition-colors focus:border-current"
                                    style={{ borderColor, background: subtleBg, color: theme.node.text }}
                                />
                            </div>

                            {quoteConfig ? (
                                <div className="space-y-1.5">
                                    <div className="text-xs" style={{ color: theme.node.muted }}>
                                        生成模型
                                    </div>
                                    <ModelPicker
                                        config={quoteConfig}
                                        value={selectedModel}
                                        channelId={selectedChannelId}
                                        capability="image"
                                        showSelectedPrice={false}
                                        onChange={(nextModel, nextChannelId) => {
                                            setSelectedModel(nextModel);
                                            setSelectedChannelId(nextChannelId || "");
                                        }}
                                        onMissingConfig={onMissingConfig}
                                    />
                                </div>
                            ) : null}
                        </div>

                        <div className="mt-4 flex items-center justify-end gap-2 border-t pt-3" style={{ borderColor }}>
                            <Button onClick={onClose} disabled={submitting}>
                                取消
                            </Button>
                            <Tooltip title={costTooltip || undefined}>
                                <Button
                                    type="primary"
                                    loading={submitting}
                                    disabled={!layout.hasExpansion}
                                    onClick={() =>
                                        onConfirm({
                                            ...params,
                                            model: selectedModel || undefined,
                                            channelId: selectedChannelId || undefined,
                                        })
                                    }
                                >
                                    <span className="inline-flex items-center gap-1">
                                        <span>生成扩图</span>
                                        {compactCost ? (
                                            <span className="inline-flex items-center gap-0.5 text-[11px] opacity-90">
                                                <Zap className="size-3" />
                                                {compactCost}
                                            </span>
                                        ) : null}
                                    </span>
                                </Button>
                            </Tooltip>
                        </div>
                    </aside>
                </div>
            </div>
        </Modal>
    );
}
