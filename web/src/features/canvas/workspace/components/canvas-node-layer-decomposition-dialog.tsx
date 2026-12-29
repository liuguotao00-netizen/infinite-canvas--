import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Modal } from "antd";
import { ChevronDown, X } from "lucide-react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { catalogModelCostFor, type AiConfig } from "@/shared/lib/model-config-pure";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { imageExecutionCapabilities } from "@/features/canvas/lib/model-capability-resolution";
import {
    defaultImageLayerBackgroundRemovalModel,
    defaultImageLayerDecompositionModel,
    defaultImageLayerPlannerModel,
    imageLayerDecompositionModels,
    imageLayerOutputSize,
    imageLayerPlannerError,
    imageLayerPlannerModels,
    type ImageLayerDecompositionPayload,
} from "../../media/domain/image-layer-plan";
import { imageLayerModelStrategy } from "../../media/domain/image-layer-strategy";
import "./canvas-studio-modal.css";

type RegionBoxTuple = [number, number, number, number];

const DEFAULT_PROMPT = "拆出完整不透明背景和必要的独立前景。背景移除已拆内容并修补，保留其他环境与设计结构；框内完整照片或场景保留内部内容，不拆碎。前景保持原始比例、位置和细节，使用真实透明背景；不扩展原图画幅。";
const REGION_BOX_MIN_SIZE = 2;

/**
 * 图层拆分工作室弹窗（与区域标注共享 Atelier 双栏骨架与精密取景框）：
 * - 左：大画幅原图框选重点保护区 + 底部极薄光学悬浮 HUD；
 * - 右：无硬边拆层说明槽 + 拆分模型 + 极简可折叠视觉规划模型 + 单一黑白反色主按钮。
 */
export function CanvasNodeLayerDecompositionDialog({
    open,
    node,
    config,
    onClose,
    onConfirm,
    onMissingConfig,
}: {
    open: boolean;
    node: CanvasNodeData | null;
    config: AiConfig;
    onClose: () => void;
    onConfirm: (payload: ImageLayerDecompositionPayload) => void;
    onMissingConfig?: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const configRef = useRef(config);
    configRef.current = config;
    const [prompt, setPrompt] = useState(DEFAULT_PROMPT);
    const [plannerModel, setPlannerModel] = useState("");
    const [plannerChannelId, setPlannerChannelId] = useState("");
    const [layerModel, setLayerModel] = useState("");
    const [layerChannelId, setLayerChannelId] = useState("");
    const [advancedOpen, setAdvancedOpen] = useState(false);
    const [measuredSize, setMeasuredSize] = useState<{ width: number; height: number }>();
    const [regions, setRegions] = useState<RegionBoxTuple[]>([]);
    const [drawing, setDrawing] = useState<{ x: number; y: number } | null>(null);
    const [draft, setDraft] = useState<RegionBoxTuple | null>(null);
    const imageFrameRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!open) return;
        const current = configRef.current;
        setPrompt(DEFAULT_PROMPT);
        setPlannerModel(defaultImageLayerPlannerModel(current));
        setPlannerChannelId("");
        setLayerModel(defaultImageLayerDecompositionModel(current, node?.metadata?.model));
        setLayerChannelId("");
        setAdvancedOpen(false);
        setMeasuredSize(undefined);
        setRegions([]);
        setDrawing(null);
        setDraft(null);
    }, [open, node?.id]);

    const dataUrl = node?.metadata?.content || node?.metadata?.previewContent || "";
    const sourceSize =
        node?.metadata?.naturalWidth && node.metadata.naturalHeight
            ? { width: node.metadata.naturalWidth, height: node.metadata.naturalHeight }
            : measuredSize;
    const strategy = layerModel ? imageLayerModelStrategy(config, layerModel, layerChannelId || undefined) : "";
    const supported = strategy !== "";
    const plannerError = imageLayerPlannerError(config, plannerModel, plannerChannelId || undefined);
    const outputSize = supported ? imageLayerOutputSize(config, layerModel, sourceSize, layerChannelId || undefined) : "";
    const outputSizeError = supported && !outputSize ? "所选模型没有支持原图比例的尺寸，或源图尺寸尚未读取；请更换模型或重新打开图片" : "";
    const noModelConfigured = imageLayerDecompositionModels(config).length === 0;
    const noPlannerConfigured = imageLayerPlannerModels(config).length === 0;
    const supportMessage = noModelConfigured
        ? "未配置支持图层拆分的图片模型，请先在设置中配置专用拆层或支持参考图编辑的图片模型"
        : noPlannerConfigured
          ? "未配置支持识图规划的文本模型，请在设置中配置支持图片输入的文本模型"
          : "";
    const invalidPrompt = !prompt.trim();
    const canSubmit =
        Boolean(dataUrl) &&
        !invalidPrompt &&
        supported &&
        !plannerError &&
        !outputSizeError &&
        !supportMessage &&
        !drawing;

    const plannerLabel = plannerModel
        ? catalogModelCostFor(config, plannerModel, plannerChannelId || config.textChannelId)?.displayName?.trim() || plannerModel
        : "未配置";

    const point = (event: ReactPointerEvent<HTMLDivElement>) => {
        const rect = imageFrameRef.current?.getBoundingClientRect();
        if (!rect) return null;
        return {
            x: Math.max(0, Math.min(1000, ((event.clientX - rect.left) / Math.max(1, rect.width)) * 1000)),
            y: Math.max(0, Math.min(1000, ((event.clientY - rect.top) / Math.max(1, rect.height)) * 1000)),
        };
    };

    const finishBox = (event: ReactPointerEvent<HTMLDivElement>) => {
        if (!drawing) return;
        const next = point(event);
        const box = next
            ? ([Math.min(drawing.x, next.x), Math.min(drawing.y, next.y), Math.max(drawing.x, next.x), Math.max(drawing.y, next.y)] as RegionBoxTuple)
            : draft;
        if (box && box[2] - box[0] >= REGION_BOX_MIN_SIZE && box[3] - box[1] >= REGION_BOX_MIN_SIZE) {
            setRegions((current) => [...current, box.map((value) => Math.round(value)) as RegionBoxTuple]);
        }
        setDrawing(null);
        setDraft(null);
        if (event.currentTarget.hasPointerCapture(event.pointerId)) event.currentTarget.releasePointerCapture(event.pointerId);
    };

    const submit = () => {
        if (!canSubmit) return;
        const needsRemovalFallback =
            strategy === "layered" && !imageExecutionCapabilities(config, layerModel, layerChannelId || undefined).supportsTransparentOutput;
        const backgroundRemovalModel = needsRemovalFallback ? defaultImageLayerBackgroundRemovalModel(config, layerModel) : "";
        onConfirm({
            prompt: prompt.trim(),
            plannerModel: plannerModel.trim(),
            ...(plannerChannelId ? { plannerChannelId } : {}),
            ...(layerChannelId ? { layerChannelId } : {}),
            regions,
            ...(backgroundRemovalModel ? { backgroundRemovalModel } : {}),
            generationConfig: {
                model: layerModel,
                imageModel: layerModel,
                ...(layerChannelId ? { channelId: layerChannelId } : {}),
                size: outputSize,
                quality: config.quality,
            },
        });
    };

    return (
        <Modal
            open={open && Boolean(node) && Boolean(dataUrl)}
            title={null}
            footer={null}
            closable={false}
            centered
            width="min(1040px, calc(100vw - 48px))"
            className="atelier-modal"
            destroyOnHidden
            onCancel={onClose}
            modalRender={(content) => (
                <div data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
                    {content}
                </div>
            )}
        >
            <div
                data-atelier-theme={colorTheme}
                className="atelier-shell grid h-[min(620px,calc(100dvh-48px))] grid-cols-1 overflow-hidden rounded-2xl md:grid-cols-[minmax(0,1fr)_316px]"
            >
                {/* 左：与区域标注同源的沉浸式大画幅舞台 */}
                <section className="atelier-stage relative flex min-h-0 flex-col items-center justify-center px-8 pb-16 pt-8">
                    <div
                        ref={imageFrameRef}
                        aria-label="框选重点区域"
                        className="relative inline-block max-w-full cursor-crosshair touch-none select-none leading-none"
                        onPointerDown={(event) => {
                            if (event.button !== 0) return;
                            const next = point(event);
                            if (!next) return;
                            event.preventDefault();
                            event.currentTarget.setPointerCapture(event.pointerId);
                            setDrawing(next);
                            setDraft([next.x, next.y, next.x, next.y]);
                        }}
                        onPointerMove={(event) => {
                            if (!drawing) return;
                            const next = point(event);
                            if (next) setDraft([Math.min(drawing.x, next.x), Math.min(drawing.y, next.y), Math.max(drawing.x, next.x), Math.max(drawing.y, next.y)]);
                        }}
                        onPointerUp={finishBox}
                        onPointerCancel={() => {
                            setDrawing(null);
                            setDraft(null);
                        }}
                    >
                        <img
                            src={dataUrl}
                            alt="待拆分图片"
                            className="block max-h-[calc(min(620px,100dvh-48px)-116px)] max-w-full rounded-xl object-contain"
                            style={{ boxShadow: "var(--a-art-shadow)" }}
                            draggable={false}
                            onLoad={(event) => setMeasuredSize({ width: event.currentTarget.naturalWidth, height: event.currentTarget.naturalHeight })}
                        />
                        <div className="pointer-events-none absolute inset-0">
                            {regions.map((region, index) => (
                                <RegionBox key={`${region.join("-")}-${index}`} region={region} label={index + 1} />
                            ))}
                            {draft ? <RegionBox region={draft} label={regions.length + 1} draft /> : null}
                        </div>
                    </div>

                    {/* 底部极薄光学悬浮 HUD */}
                    <div className="atelier-hud absolute bottom-5 left-1/2 z-10 flex h-8 -translate-x-1/2 items-center gap-2 rounded-full px-3 text-xs">
                        <span className="whitespace-nowrap tabular-nums" style={{ color: "var(--a-muted)" }}>
                            {regions.length ? `已框选 ${regions.length} 个区域` : "未框选，按描述拆分"}
                        </span>
                        {regions.length ? (
                            <>
                                <span aria-hidden="true" className="h-3 w-px" style={{ background: "var(--a-hairline-strong)" }} />
                                <button
                                    type="button"
                                    className="cursor-pointer whitespace-nowrap border-0 bg-transparent p-0 text-xs font-medium opacity-75 transition-opacity hover:opacity-100"
                                    style={{ color: "var(--a-text)" }}
                                    onClick={() => setRegions([])}
                                >
                                    清除选区
                                </button>
                            </>
                        ) : null}
                    </div>
                </section>

                {/* 右：无框一体化拆层控制面 */}
                <aside className="atelier-panel flex min-h-0 flex-col px-5 pb-5 pt-4">
                    <div className="flex items-center justify-between gap-2">
                        <h3 className="m-0 text-sm font-semibold tracking-tight" style={{ color: "var(--a-text)" }}>
                            拆分图片图层
                        </h3>
                        <button
                            type="button"
                            aria-label="关闭"
                            className="atelier-ghost grid size-7 shrink-0 place-items-center rounded-lg"
                            onClick={onClose}
                        >
                            <X className="size-3.5" strokeWidth={1.75} />
                        </button>
                    </div>

                    <div className="mt-4 flex min-h-0 flex-1 flex-col">
                        <div className="mb-2 flex items-center justify-between text-xs">
                            <span style={{ color: "var(--a-muted)" }}>拆层说明</span>
                            <span style={{ color: "var(--a-faint)" }}>背景与前景自动成组</span>
                        </div>
                        <div className="atelier-well atelier-well-focus flex min-h-0 flex-1 flex-col rounded-xl p-3">
                            <textarea
                                aria-label="拆层要求"
                                value={prompt}
                                placeholder="描述需要拆分的内容"
                                className="min-h-0 w-full flex-1 resize-none border-0 bg-transparent text-[13px] leading-6 outline-none"
                                style={{ color: "var(--a-text)" }}
                                onChange={(event) => setPrompt(event.target.value)}
                            />
                        </div>
                    </div>

                    <div className="atelier-picker-host mt-4 space-y-2 text-xs">
                        <ModelPicker
                            className="!h-9 !w-full !min-w-0 !justify-start !rounded-xl !text-xs !font-medium"
                            config={{ ...config, model: layerModel, imageModel: layerModel }}
                            value={layerModel}
                            channelId={layerChannelId || undefined}
                            capability="image"
                            fullWidth
                            showSelectedPrice
                            placeholder="选择图层拆分模型"
                            modelFilter={(model) => imageLayerModelStrategy(config, model) !== ""}
                            onMissingConfig={onMissingConfig}
                            onChange={(model, channelId) => {
                                setLayerModel(model);
                                setLayerChannelId(channelId || "");
                            }}
                        />

                        {/* 极简无外框折叠行：高级选项 · 视觉规划模型 */}
                        <div className="px-1 pt-1">
                            <button
                                type="button"
                                className="flex w-full cursor-pointer items-center justify-between gap-2 border-0 bg-transparent py-1 text-left text-xs transition-opacity opacity-70 hover:opacity-100"
                                style={{ color: "var(--a-muted)" }}
                                aria-expanded={advancedOpen}
                                onClick={() => setAdvancedOpen((value) => !value)}
                            >
                                <span>高级选项</span>
                                <span className="flex min-w-0 items-center gap-1" style={{ color: "var(--a-secondary)" }}>
                                    <span className="max-w-[168px] truncate">视觉规划 · {plannerLabel}</span>
                                    <ChevronDown
                                        className={`size-3.5 shrink-0 transition-transform duration-150 ${advancedOpen ? "rotate-180" : ""}`}
                                        aria-hidden="true"
                                    />
                                </span>
                            </button>
                            {advancedOpen ? (
                                <div className="mt-1.5">
                                    <ModelPicker
                                        className="!h-8 !w-full !min-w-0 !justify-start !rounded-lg !text-xs"
                                        config={config}
                                        value={plannerModel}
                                        channelId={plannerChannelId || undefined}
                                        capability="text"
                                        fullWidth
                                        showSelectedPrice
                                        placeholder="选择视觉规划模型"
                                        modelFilter={(model) => !imageLayerPlannerError(config, model)}
                                        onMissingConfig={onMissingConfig}
                                        onChange={(model, channelId) => {
                                            setPlannerModel(model);
                                            setPlannerChannelId(channelId || "");
                                        }}
                                    />
                                </div>
                            ) : null}
                        </div>
                    </div>

                    {supportMessage ? (
                        <p role="alert" className="m-0 mt-2.5 text-xs leading-snug" style={{ color: "var(--a-danger)" }}>
                            {supportMessage}
                        </p>
                    ) : !supported && layerModel ? (
                        <p role="alert" className="m-0 mt-2.5 text-xs leading-snug" style={{ color: "var(--a-danger)" }}>
                            请选择支持图层拆分的图片模型
                        </p>
                    ) : outputSizeError ? (
                        <p role="alert" className="m-0 mt-2.5 text-xs leading-snug" style={{ color: "var(--a-danger)" }}>
                            {outputSizeError}
                        </p>
                    ) : plannerError && !noPlannerConfigured ? (
                        <p role="alert" className="m-0 mt-2.5 text-xs leading-snug" style={{ color: "var(--a-danger)" }}>
                            {plannerError}
                        </p>
                    ) : null}

                    <button
                        type="button"
                        disabled={!canSubmit}
                        className="atelier-cta mt-4 flex h-9 w-full items-center justify-center rounded-xl text-xs font-medium"
                        onClick={submit}
                    >
                        开始拆分
                    </button>
                </aside>
            </div>
        </Modal>
    );
}

function RegionBox({ region, label, draft = false }: { region: RegionBoxTuple; label: number; draft?: boolean }) {
    const [x1, y1, x2, y2] = region;
    return (
        <div
            className={`atelier-reticle${draft ? " is-draft" : " is-active"}`}
            style={{ left: `${x1 / 10}%`, top: `${y1 / 10}%`, width: `${(x2 - x1) / 10}%`, height: `${(y2 - y1) / 10}%` }}
        >
            <span className="atelier-reticle-corner" data-corner="nw" />
            <span className="atelier-reticle-corner" data-corner="ne" />
            <span className="atelier-reticle-corner" data-corner="sw" />
            <span className="atelier-reticle-corner" data-corner="se" />
            <span className="atelier-reticle-tag">{String(label).padStart(2, "0")}</span>
        </div>
    );
}
