import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from "react";
import { Alert, Button, Input, Modal, Tag } from "antd";
import { ChevronDown, Layers3, Plus, RotateCcw, X } from "lucide-react";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { catalogModelCostFor, type AiConfig } from "@/shared/lib/model-config-pure";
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

type RegionBoxTuple = [number, number, number, number];

const DEFAULT_PROMPT = "拆出完整不透明背景和必要的独立前景。背景移除已拆内容并修补，保留其他环境与设计结构；框内完整照片或场景保留内部内容，不拆碎。前景保持原始比例、位置和细节，使用真实透明背景；不扩展原图画幅。";
const REGION_BOX_MIN_SIZE = 2;

/**
 * 图层拆分配置弹窗（对齐影策极简一键直达）：
 * - 支持在源图上框选重点区域、编辑拆层要求与选择图层拆分模型；
 * - 「视觉规划模型」默认自动选取当前可用的支持识图文本模型并收纳在可折叠「高级选项」中；
 * - 点击「开始拆分」立即触发提交并由外层关闭弹窗、后台全自动连续执行。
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
            centered
            width={1120}
            destroyOnHidden
            onCancel={onClose}
            modalRender={(content) => (
                <div data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
                    {content}
                </div>
            )}
        >
            <div className="grid max-h-[82vh] gap-6 overflow-y-auto p-1 md:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)]">
                <div className="grid min-h-[260px] place-items-center overflow-hidden rounded-xl bg-black/5 p-3 dark:bg-white/[0.04] md:min-h-[480px]">
                    <div
                        ref={imageFrameRef}
                        aria-label="框选重点区域"
                        className="relative inline-block max-h-[60vh] max-w-full touch-none select-none"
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
                            className="block max-h-[60vh] max-w-full object-contain"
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
                </div>
                <div className="flex min-w-0 flex-col gap-4">
                    <div>
                        <h3 className="text-lg font-semibold">拆分图片图层</h3>
                        <p className="mt-2 text-sm opacity-60">可在图片上拖拽框选重点区域，AI 将自动规划并拆出完整背景与独立图层，在画布中收纳为一组。</p>
                    </div>
                    {supportMessage ? <Alert type="warning" showIcon title={supportMessage} /> : null}
                    <div className="flex flex-wrap items-center gap-2">
                        {regions.length ? <Tag color="blue">已框选 {regions.length} 个区域</Tag> : <span className="rounded-md bg-black/5 px-2 py-1 text-xs dark:bg-white/5">未框选，按描述拆分</span>}
                        {regions.length ? (
                            <Button size="small" icon={<RotateCcw className="size-3.5" />} onClick={() => setRegions([])}>
                                清除选区
                            </Button>
                        ) : (
                            <span className="text-xs opacity-55">
                                <Plus className="mr-1 inline size-3" />
                                在图片上拖动添加选区
                            </span>
                        )}
                    </div>
                    <Input.TextArea
                        aria-label="拆层要求"
                        rows={5}
                        value={prompt}
                        placeholder="描述需要拆分的内容"
                        onChange={(event) => setPrompt(event.target.value)}
                    />
                    <div className="space-y-2">
                        <div className="text-sm font-medium opacity-75">图层拆分模型</div>
                        <ModelPicker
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
                        {!supported && layerModel ? (
                            <p role="alert" className="text-xs text-red-500">
                                请选择支持图层拆分的图片模型
                            </p>
                        ) : null}
                        {outputSizeError ? (
                            <p role="alert" className="text-xs text-red-500">
                                {outputSizeError}
                            </p>
                        ) : null}
                    </div>
                    <div className="rounded-xl border border-black/10 dark:border-white/10">
                        <button
                            type="button"
                            className="flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left text-xs font-medium opacity-75 transition-opacity hover:opacity-100"
                            aria-expanded={advancedOpen}
                            onClick={() => setAdvancedOpen((value) => !value)}
                        >
                            <span>高级选项</span>
                            <span className="flex min-w-0 items-center gap-1.5 opacity-75">
                                <span className="max-w-[180px] truncate">视觉规划：{plannerLabel}</span>
                                <ChevronDown className={`size-3.5 shrink-0 transition-transform duration-150 ${advancedOpen ? "rotate-180" : ""}`} aria-hidden="true" />
                            </span>
                        </button>
                        {advancedOpen ? (
                            <div className="space-y-2 border-t border-black/10 px-3 py-3 dark:border-white/10">
                                <div className="text-xs font-medium opacity-75">视觉规划模型</div>
                                <ModelPicker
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
                    {plannerError && !noPlannerConfigured ? (
                        <p role="alert" className="text-xs text-red-500">
                            {plannerError}
                        </p>
                    ) : null}
                    <div className="mt-auto flex justify-end gap-2 pt-2">
                        <Button icon={<X className="size-4" />} onClick={onClose}>
                            取消
                        </Button>
                        <Button type="primary" icon={<Layers3 className="size-4" />} disabled={!canSubmit} onClick={submit}>
                            开始拆分
                        </Button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}

function RegionBox({ region, label, draft = false }: { region: RegionBoxTuple; label: number; draft?: boolean }) {
    const [x1, y1, x2, y2] = region;
    return (
        <div
            className={`absolute rounded-sm border-2 ${draft ? "border-dashed border-blue-500 bg-blue-500/10" : "border-solid border-amber-400 bg-amber-400/10"}`}
            style={{ left: `${x1 / 10}%`, top: `${y1 / 10}%`, width: `${(x2 - x1) / 10}%`, height: `${(y2 - y1) / 10}%` }}
        >
            <span className="absolute -left-0.5 -top-0.5 grid size-5 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-amber-400 text-[11px] font-semibold text-black shadow">
                {label}
            </span>
        </div>
    );
}
