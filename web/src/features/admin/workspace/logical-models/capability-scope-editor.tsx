import { Alert, Button, InputNumber, Select, Space, Spin, Switch, Tag, Typography } from "antd";
import { AlertTriangle, Layers, Minimize2, RotateCcw } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import {
    previewAdminLogicalModelCapability,
    type LogicalCapabilityPreviewResponse,
    type LogicalCapabilityPreviewRouteInput,
} from "@/features/admin";
import { isAbortError } from "@/shared/api/client";
import type { CapabilitySpec, OptionConstraint } from "@/shared/api/logical-models";
import { FPS_BAND_LABELS, THINKING_LABELS } from "@/shared/lib/video-fps";
import type { VideoDraftCapability } from "@/shared/types/model-contracts";

export type CapabilityKind = CapabilitySpec["capability"];

export function emptyCapabilitySpec(capability: CapabilityKind): CapabilitySpec {
    return { version: 1, capability, operations: [], inputs: {}, options: {} };
}

function normalizeCapabilityScalar(value: unknown) {
    return typeof value === "boolean" || typeof value === "number" ? value : String(value ?? "").trim();
}

function capabilityScalarKey(value: unknown) {
    const normalized = normalizeCapabilityScalar(value);
    return `${typeof normalized}:${String(normalized)}`;
}

/** 路由变化时仅按后端权威 union 裁剪当前已选子集（不执行任何前端能力交集/并集推导）。 */
export function clampCapabilityScopeToUnion(
    current: CapabilitySpec | undefined,
    union: CapabilitySpec,
): CapabilitySpec {
    if (!current || current.capability !== union.capability) return union;
    const hasCurrentDeclaration =
        Boolean(current.operations?.length) ||
        Boolean(current.inputs && Object.keys(current.inputs).length) ||
        Boolean(current.options && Object.keys(current.options).length);
    if (!hasCurrentDeclaration) return union;

    const next: CapabilitySpec = {
        version: 1,
        capability: union.capability,
        operations: (current.operations || []).filter((op) => !union.operations?.length || union.operations.includes(op)),
        inputs: {},
        options: {},
        imageSize: union.imageSize,
        imageParameters: union.imageParameters,
    };

    for (const [name, constraint] of Object.entries(current.inputs || {})) {
        const bound = union.inputs?.[name];
        if (!bound) continue;
        const min = Math.max(bound.min, Math.min(bound.max, constraint.min));
        const max = Math.max(min, Math.min(bound.max, constraint.max));
        next.inputs![name] = { min, max };
    }

    for (const [name, constraint] of Object.entries(current.options || {})) {
        const bound = union.options?.[name];
        if (!bound) continue;
        const hasWildcard = Boolean(bound.values?.some((item) => String(normalizeCapabilityScalar(item)) === "*"));
        if (bound.values?.length && constraint.values?.length) {
            if (hasWildcard) {
                next.options![name] = { values: [...constraint.values] };
            } else {
                const kept = constraint.values.filter((val) =>
                    bound.values!.some((allowed) => capabilityScalarKey(allowed) === capabilityScalarKey(val)),
                );
                if (kept.length) next.options![name] = { values: kept };
            }
        } else if (bound.min !== undefined && bound.max !== undefined && constraint.min !== undefined && constraint.max !== undefined) {
            const min = Math.max(bound.min, Math.min(bound.max, constraint.min));
            const max = Math.max(min, Math.min(bound.max, constraint.max));
            next.options![name] = { min, max, step: constraint.step ?? bound.step };
        }
    }

    if (next.imageParameters?.length) {
        next.imageParameters = next.imageParameters.filter((param) => Boolean(next.options?.[param.name]));
    }
    return next;
}

/**
 * 逻辑模型能力预览 Hook（后端单源）：
 * - 防抖合并连续路由/能力编辑；
 * - 使用 AbortController 取消过期请求；
 * - 使用单调递增序号防乱序，确保慢响应不会覆盖最新结果。
 */
export function useLogicalCapabilityPreview(params: {
    enabled: boolean;
    capability: CapabilityKind;
    pricePolicy?: string;
    billingMode?: string;
    routes: LogicalCapabilityPreviewRouteInput[];
    debounceMs?: number;
}) {
    const { enabled, capability, pricePolicy, billingMode, routes, debounceMs = 200 } = params;
    const [preview, setPreview] = useState<LogicalCapabilityPreviewResponse | null>(null);
    const [resolvedFingerprint, setResolvedFingerprint] = useState<string>("");
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string>("");
    const requestSeqRef = useRef(0);

    const normalizedRoutes = useMemo(
        () =>
            routes
                .filter((row) => Boolean(row.channelModelId?.trim()))
                .map((row) => ({
                    channelModelId: row.channelModelId.trim(),
                    enabled: row.enabled !== false,
                    priority: Number(row.priority) || 0,
                    weight: Math.max(0, Number(row.weight) || 0),
                })),
        [routes],
    );
    const routeFingerprint = useMemo(() => JSON.stringify(normalizedRoutes), [normalizedRoutes]);
    const requestFingerprint = useMemo(
        () =>
            JSON.stringify({
                capability,
                pricePolicy: pricePolicy || "",
                billingMode: billingMode || "",
                routes: normalizedRoutes,
            }),
        [billingMode, capability, normalizedRoutes, pricePolicy],
    );

    useEffect(() => {
        if (!enabled) {
            requestSeqRef.current += 1;
            setLoading(false);
            setError("");
            return;
        }
        const parsedRoutes = JSON.parse(routeFingerprint) as LogicalCapabilityPreviewRouteInput[];
        if (!parsedRoutes.length) {
            requestSeqRef.current += 1;
            setPreview(null);
            setResolvedFingerprint("");
            setLoading(false);
            setError("");
            return;
        }

        const seq = ++requestSeqRef.current;
        const controller = new AbortController();
        setLoading(true);
        setError("");

        const timer = window.setTimeout(() => {
            void previewAdminLogicalModelCapability(
                {
                    capability,
                    ...(pricePolicy ? { pricePolicy } : {}),
                    ...(billingMode ? { billingMode } : {}),
                    routes: parsedRoutes,
                },
                controller.signal,
            )
                .then((result) => {
                    if (seq !== requestSeqRef.current || controller.signal.aborted) return;
                    setPreview(result);
                    setResolvedFingerprint(requestFingerprint);
                    setError("");
                })
                .catch((err) => {
                    if (seq !== requestSeqRef.current || controller.signal.aborted || isAbortError(err)) return;
                    setError(err instanceof Error ? err.message : "预览逻辑模型能力失败");
                })
                .finally(() => {
                    if (seq === requestSeqRef.current && !controller.signal.aborted) {
                        setLoading(false);
                    }
                });
        }, debounceMs);

        return () => {
            window.clearTimeout(timer);
            controller.abort();
        };
    }, [billingMode, capability, debounceMs, enabled, pricePolicy, requestFingerprint, routeFingerprint]);

    return { preview, loading, error, requestFingerprint, resolvedFingerprint };
}

type Props = {
    capability: CapabilityKind;
    preview: LogicalCapabilityPreviewResponse | null;
    videoDraft?: VideoDraftCapability | null;
    loading?: boolean;
    error?: string;
    value?: CapabilitySpec;
    onChange: (next: CapabilitySpec) => void;
};

const OPERATION_LABELS: Record<string, string> = {
    text_to_video: "文生视频",
    image_to_video: "图生视频",
    reference_to_video: "全模态参考",
    audio_to_video: "音频生视频",
    extend: "视频续写",
    enhance: "画质增强",
    depth: "深度估计",
    inpaint: "局部修改",
    replace_element: "元素替换",
    camera_motion: "运镜调整",
    style_transfer: "风格迁移",
};

const INPUT_DEFINITIONS: Record<CapabilityKind, Array<{ name: string; label: string; unit: string }>> = {
    text: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "video", label: "参考视频", unit: "个" },
    ],
    image: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "mask", label: "蒙版", unit: "张" },
    ],
    video: [
        { name: "image", label: "参考图片", unit: "张" },
        { name: "video", label: "参考视频", unit: "个" },
        { name: "audio", label: "参考音频", unit: "个" },
    ],
    audio: [],
};

const OPTION_LABELS: Record<string, { label: string; unit?: string }> = {
    size: { label: "画面比例 / 尺寸" },
    imageResolution: { label: "图片分辨率" },
    quality: { label: "生成质量" },
    transparentBackground: { label: "透明背景" },
    count: { label: "输出数量", unit: "张" },
    vquality: { label: "输出分辨率" },
    videoSeconds: { label: "视频时长", unit: "秒" },
    videoGenerateAudio: { label: "同步生成音频" },
    videoWatermark: { label: "输出水印" },
    fpsBand: { label: "帧率档位" },
    videoPromptExtend: { label: "智能优化提示词" },
    videoOutputFormat: { label: "输出格式" },
    videoCameraFixed: { label: "固定镜头" },
    videoReturnLastFrame: { label: "返回尾帧" },
    thinkingLevel: { label: "思维模式" },
    audioVoice: { label: "音色" },
    audioFormat: { label: "音频格式" },
    audioSpeed: { label: "语速", unit: "倍" },
    audioInstructions: { label: "朗读指令" },
};

function scalarDisplayLabel(optionName: string, value: unknown): string {
    const normalized = normalizeCapabilityScalar(value);
    if (normalized === true) return "支持";
    if (normalized === false) return "关闭";
    if (normalized === "*") return "自定义 (*)";
    if (optionName === "thinkingLevel" && typeof normalized === "string" && THINKING_LABELS[normalized]) {
        return THINKING_LABELS[normalized];
    }
    if (optionName === "fpsBand" && typeof normalized === "string" && normalized in FPS_BAND_LABELS) {
        return FPS_BAND_LABELS[normalized as keyof typeof FPS_BAND_LABELS];
    }
    return String(normalized);
}

function summarizeConstraint(optionName: string, constraint: OptionConstraint, unit = ""): string {
    if (constraint.values?.length) {
        return constraint.values.map((v) => scalarDisplayLabel(optionName, v)).join(" / ");
    }
    if (constraint.min !== undefined && constraint.max !== undefined) {
        return `${constraint.min}-${constraint.max}${unit}${constraint.step ? `（步长 ${constraint.step}）` : ""}`;
    }
    return "不限";
}

/** 逻辑模型对外能力范围裁剪编辑器：直接消费后端 `/api/admin/logical-models/capability-preview` 单源结果。 */
export function CapabilityScopeEditor({ capability, preview, videoDraft: videoDraftProp, loading = false, error = "", value, onChange }: Props) {
    const brokenRoutes = useMemo(
        () => (preview?.routeSpecs || []).filter((item) => item.broken === true),
        [preview?.routeSpecs],
    );
    const warnings = useMemo(() => (preview?.warnings || []).filter(Boolean), [preview?.warnings]);

    if (error) {
        return <Alert type="error" showIcon title="读取逻辑模型能力预览失败" description={error} />;
    }

    if (loading && !preview) {
        return (
            <div className="flex items-center justify-center py-8">
                <Spin tip="正在计算后端权威能力边界..." />
            </div>
        );
    }

    if (!preview || preview.totalRouteCount === 0) {
        return (
            <Alert
                type="info"
                showIcon
                title="尚未选择匹配的供应线路"
                description="请先在「供应线路」页签添加至少一条与当前能力类型一致的渠道模型，再在此裁剪对外暴露的能力范围。"
            />
        );
    }

    const unionSpec = preview.union || emptyCapabilitySpec(capability);
    const intersectionSpec = preview.intersection || emptyCapabilitySpec(capability);
    const activeRouteCount = preview.activeRouteCount ?? 0;
    const current = value?.capability === capability ? value : unionSpec;

    const updateSpec = (patch: Partial<CapabilitySpec>) => {
        const next: CapabilitySpec = {
            ...current,
            ...patch,
            version: 1,
            capability,
            imageSize: unionSpec.imageSize,
        };
        if (unionSpec.imageParameters?.length) {
            next.imageParameters = unionSpec.imageParameters.filter((p) => Boolean(next.options?.[p.name]));
        }
        onChange(next);
    };

    const inputDefs = INPUT_DEFINITIONS[capability].filter((item) => Boolean(unionSpec.inputs?.[item.name]));
    const optionKeys = Object.keys(unionSpec.options || {});
    const imageParamLabels = new Map((unionSpec.imageParameters || []).map((p) => [p.name, p.label || p.name]));
    const effectiveVideoDraft = capability === "video" ? (preview.videoDraft ?? videoDraftProp ?? null) : null;
    const draftResolution = String(effectiveVideoDraft?.resolution || "").trim();
    const draftFinalResolutions = Array.isArray(effectiveVideoDraft?.finalResolutions)
        ? effectiveVideoDraft.finalResolutions.map((item) => String(item || "").trim()).filter(Boolean)
        : [];
    const hasVideoDraft = Boolean(draftResolution || draftFinalResolutions.length);

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/70 bg-muted/20 px-3 py-2">
                <div className="space-y-0.5">
                    <div className="flex items-center gap-2 text-xs font-medium">
                        <span>
                            已基于后端权威预览（有效线路 {activeRouteCount} / 共 {preview.totalRouteCount} 条）计算能力边界
                        </span>
                        {loading ? <Spin size="small" /> : null}
                    </div>
                    <Typography.Text type="secondary" className="text-[11px]">
                        对外暴露的能力范围必须为后端并集边界内的合法子集；保存时后端将再次强校验。
                    </Typography.Text>
                </div>
                <Space size={6} wrap>
                    {activeRouteCount > 1 ? (
                        <Button
                            size="small"
                            icon={<Minimize2 size={13} />}
                            onClick={() => onChange(intersectionSpec)}
                        >
                            采用路由交集
                        </Button>
                    ) : null}
                    <Button size="small" icon={<RotateCcw size={13} />} onClick={() => onChange(unionSpec)}>
                        采用全部并集
                    </Button>
                </Space>
            </div>

            {brokenRoutes.length > 0 ? (
                <div data-testid="broken-routes-alert" className="space-y-2 rounded-md border border-red-500/40 bg-red-500/5 p-3">
                    <div className="flex items-center gap-1.5 text-xs font-semibold text-red-600 dark:text-red-400">
                        <AlertTriangle size={14} />
                        <span>发现 {brokenRoutes.length} 条失效供应线路</span>
                    </div>
                    <div className="space-y-1.5">
                        {brokenRoutes.map((route) => {
                            const label = route.displayName || route.modelKey || route.channelModelId;
                            return (
                                <div
                                    key={route.channelModelId}
                                    data-testid={`broken-route-${route.channelModelId}`}
                                    className="flex flex-wrap items-center gap-2 rounded border border-red-500/30 bg-red-500/10 px-2.5 py-1.5 text-xs text-red-700 dark:text-red-300"
                                >
                                    <Tag color="error" className="!m-0">
                                        失效线路
                                    </Tag>
                                    <span className="font-medium">{label}</span>
                                    <span className="text-red-600/90 dark:text-red-300/90">
                                        {route.brokenReason || "线路配置异常"}
                                    </span>
                                </div>
                            );
                        })}
                    </div>
                </div>
            ) : null}

            {warnings.length > 0 ? (
                <Alert
                    type="warning"
                    showIcon
                    title="能力预览提示"
                    description={
                        <ul className="m-0 list-disc pl-4 text-xs">
                            {warnings.map((item, idx) => (
                                <li key={idx}>{item}</li>
                            ))}
                        </ul>
                    }
                />
            ) : null}

            {activeRouteCount === 0 ? (
                <Alert
                    type="warning"
                    showIcon
                    title="当前无有效可用供应线路"
                    description="请检查供应线路是否已启用、权重是否大于 0，或修复上方标红的失效线路。"
                />
            ) : null}

            {hasVideoDraft ? (
                <section data-testid="logical-video-draft-preview" className="space-y-2 rounded-md border border-border/70 p-3">
                    <div className="text-xs font-semibold">视频样片能力（由供应线路自动聚合）</div>
                    <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        {draftResolution ? <Tag color="purple" className="!m-0">预览：{draftResolution}</Tag> : null}
                        {draftFinalResolutions.length ? (
                            <Tag className="!m-0">可升成片：{draftFinalResolutions.join(" / ")}</Tag>
                        ) : null}
                        {effectiveVideoDraft?.referenceOnly ? (
                            <Tag color="cyan" className="!m-0">支持仅参考素材生样片</Tag>
                        ) : null}
                    </div>
                </section>
            ) : null}

            {/* 1. 生成方式（Operations） */}
            {unionSpec.operations?.length ? (
                <section className="space-y-2 rounded-md border border-border/70 p-3">
                    <div className="flex items-center justify-between gap-2">
                        <span className="inline-flex items-center gap-1.5 text-xs font-semibold">
                            <Layers size={13} />
                            生成方式
                        </span>
                        {activeRouteCount > 1 && intersectionSpec.operations?.length ? (
                            <Tag className="!m-0 text-[11px]">
                                交集：{intersectionSpec.operations.map((op) => OPERATION_LABELS[op] || op).join("、")}
                            </Tag>
                        ) : null}
                    </div>
                    <Select
                        mode="multiple"
                        className="w-full"
                        placeholder="选择对外暴露的生成方式"
                        value={current.operations || []}
                        options={unionSpec.operations.map((op) => ({
                            value: op,
                            label: OPERATION_LABELS[op] || op,
                        }))}
                        onChange={(operations) => updateSpec({ operations })}
                    />
                </section>
            ) : null}

            {/* 2. 参考素材数量范围（Inputs） */}
            {inputDefs.length ? (
                <section className="space-y-2 rounded-md border border-border/70 p-3">
                    <div className="text-xs font-semibold">参考素材数量范围</div>
                    <div className="divide-y divide-border/60">
                        {inputDefs.map((def) => {
                            const unionLimit = unionSpec.inputs![def.name];
                            const interLimit = intersectionSpec.inputs?.[def.name];
                            const selected = current.inputs?.[def.name];
                            return (
                                <div key={def.name} className="grid grid-cols-12 items-center gap-2 py-2.5 first:pt-0 last:pb-0">
                                    <div className="col-span-12 sm:col-span-5">
                                        <div className="text-xs font-medium">{def.label}</div>
                                        <div className="text-[11px] text-muted-foreground">
                                            并集 {unionLimit.min}-{unionLimit.max} {def.unit}
                                            {activeRouteCount > 1 && interLimit
                                                ? ` · 交集 ${interLimit.min}-${interLimit.max} ${def.unit}`
                                                : ""}
                                        </div>
                                    </div>
                                    <div className="col-span-12 sm:col-span-1">
                                        <Switch
                                            size="small"
                                            checked={Boolean(selected)}
                                            onChange={(enabled) => {
                                                const nextInputs = { ...(current.inputs || {}) };
                                                if (enabled) nextInputs[def.name] = { ...unionLimit };
                                                else delete nextInputs[def.name];
                                                updateSpec({ inputs: nextInputs });
                                            }}
                                        />
                                    </div>
                                    <div className="col-span-6 sm:col-span-3">
                                        <span className="mb-1 block text-[11px] text-muted-foreground">最少 ({def.unit})</span>
                                        <InputNumber
                                            size="small"
                                            className="w-full"
                                            precision={0}
                                            disabled={!selected}
                                            min={unionLimit.min}
                                            max={selected?.max ?? unionLimit.max}
                                            value={selected?.min}
                                            onChange={(val) => {
                                                const nextInputs = { ...(current.inputs || {}) };
                                                nextInputs[def.name] = {
                                                    min: val ?? unionLimit.min,
                                                    max: selected?.max ?? unionLimit.max,
                                                };
                                                updateSpec({ inputs: nextInputs });
                                            }}
                                        />
                                    </div>
                                    <div className="col-span-6 sm:col-span-3">
                                        <span className="mb-1 block text-[11px] text-muted-foreground">最多 ({def.unit})</span>
                                        <InputNumber
                                            size="small"
                                            className="w-full"
                                            precision={0}
                                            disabled={!selected}
                                            min={selected?.min ?? unionLimit.min}
                                            max={unionLimit.max}
                                            value={selected?.max}
                                            onChange={(val) => {
                                                const nextInputs = { ...(current.inputs || {}) };
                                                nextInputs[def.name] = {
                                                    min: selected?.min ?? unionLimit.min,
                                                    max: val ?? unionLimit.max,
                                                };
                                                updateSpec({ inputs: nextInputs });
                                            }}
                                        />
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </section>
            ) : null}

            {/* 3. 生成参数范围（分辨率、画幅、时长、质量、思维模式等） */}
            {optionKeys.length ? (
                <section className="space-y-2 rounded-md border border-border/70 p-3">
                    <div className="text-xs font-semibold">生成参数范围裁剪</div>
                    <div className="divide-y divide-border/60">
                        {optionKeys.map((name) => {
                            const unionOpt = unionSpec.options![name];
                            const interOpt = intersectionSpec.options?.[name];
                            const selected = current.options?.[name];
                            const meta = OPTION_LABELS[name];
                            const label = imageParamLabels.get(name) || meta?.label || name;
                            const unit = meta?.unit || "";

                            const updateOption = (constraint: OptionConstraint | undefined) => {
                                const nextOptions = { ...(current.options || {}) };
                                if (constraint) nextOptions[name] = constraint;
                                else delete nextOptions[name];
                                updateSpec({ options: nextOptions });
                            };

                            return (
                                <div key={name} className="grid grid-cols-12 items-center gap-2 py-2.5 first:pt-0 last:pb-0">
                                    <div className="col-span-12 sm:col-span-5">
                                        <div className="text-xs font-medium">{label}</div>
                                        <div className="text-[11px] text-muted-foreground">
                                            并集：{summarizeConstraint(name, unionOpt, unit)}
                                            {activeRouteCount > 1 && interOpt
                                                ? ` · 交集：${summarizeConstraint(name, interOpt, unit)}`
                                                : ""}
                                        </div>
                                    </div>
                                    <div className="col-span-12 sm:col-span-1">
                                        <Switch
                                            size="small"
                                            checked={Boolean(selected)}
                                            onChange={(enabled) => updateOption(enabled ? unionOpt : undefined)}
                                        />
                                    </div>
                                    <div className="col-span-12 sm:col-span-6">
                                        {unionOpt.values?.length ? (
                                            <Select
                                                mode="multiple"
                                                size="small"
                                                className="w-full"
                                                disabled={!selected}
                                                placeholder="勾选允许对外暴露的取值"
                                                value={(selected?.values || []).map(capabilityScalarKey)}
                                                options={unionOpt.values.map((item) => ({
                                                    value: capabilityScalarKey(item),
                                                    label: scalarDisplayLabel(name, item),
                                                }))}
                                                onChange={(keys) => {
                                                    const picked = keys
                                                        .map((key) =>
                                                            unionOpt.values!.find((item) => capabilityScalarKey(item) === key),
                                                        )
                                                        .filter((item) => item !== undefined);
                                                    updateOption(picked.length ? { values: picked } : undefined);
                                                }}
                                            />
                                        ) : (
                                            <div className="grid grid-cols-3 gap-2">
                                                <div>
                                                    <span className="mb-1 block text-[11px] text-muted-foreground">最小值</span>
                                                    <InputNumber
                                                        size="small"
                                                        className="w-full"
                                                        disabled={!selected}
                                                        min={unionOpt.min}
                                                        max={selected?.max ?? unionOpt.max}
                                                        value={selected?.min}
                                                        onChange={(val) =>
                                                            updateOption({
                                                                min: val ?? unionOpt.min,
                                                                max: selected?.max ?? unionOpt.max,
                                                                step: selected?.step ?? unionOpt.step,
                                                            })
                                                        }
                                                    />
                                                </div>
                                                <div>
                                                    <span className="mb-1 block text-[11px] text-muted-foreground">最大值</span>
                                                    <InputNumber
                                                        size="small"
                                                        className="w-full"
                                                        disabled={!selected}
                                                        min={selected?.min ?? unionOpt.min}
                                                        max={unionOpt.max}
                                                        value={selected?.max}
                                                        onChange={(val) =>
                                                            updateOption({
                                                                min: selected?.min ?? unionOpt.min,
                                                                max: val ?? unionOpt.max,
                                                                step: selected?.step ?? unionOpt.step,
                                                            })
                                                        }
                                                    />
                                                </div>
                                                <div>
                                                    <span className="mb-1 block text-[11px] text-muted-foreground">步长</span>
                                                    <InputNumber
                                                        size="small"
                                                        className="w-full"
                                                        disabled={!selected}
                                                        min={unionOpt.step || 1}
                                                        max={unionOpt.max}
                                                        value={selected?.step}
                                                        onChange={(val) =>
                                                            updateOption({
                                                                min: selected?.min ?? unionOpt.min,
                                                                max: selected?.max ?? unionOpt.max,
                                                                step: val ?? unionOpt.step,
                                                            })
                                                        }
                                                    />
                                                </div>
                                            </div>
                                        )}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </section>
            ) : null}

            {activeRouteCount > 0 && !unionSpec.operations?.length && !inputDefs.length && !optionKeys.length ? (
                <Alert
                    type="info"
                    showIcon
                    title="该能力类型暂无可裁剪的细粒度参数"
                    description="已选供应线路仍可按优先级和权重参与负载均衡与故障切换。"
                />
            ) : null}
        </div>
    );
}
