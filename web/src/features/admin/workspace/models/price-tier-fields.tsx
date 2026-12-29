import { Alert, Button, Flex, Form, Input, InputNumber, Segmented, Select, Switch, Tooltip, Typography, type FormInstance } from "antd";

import { billingModeSegmentOptions, priceCurrencyUnit, tierCostReady, tierSalePriceReady } from "@/features/admin/lib/channel-model-billing";
import { IMAGE_RESOLUTIONS } from "@/shared/lib/image-size-presets";
import { fpsBandForFps, VIDEO_FPS_BAND_OPTIONS } from "@/shared/lib/video-fps";
import type { ImageParameter } from "@/shared/types/image-capability";

import { CreditCostFields } from "./credit-cost-fields";
import { ImageUsagePriceFields } from "./image-usage-price-fields";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";

type Props = {
    field: { name: number; key: number };
    form: FormInstance<EditorForm>;
    capability: string;
    protocol: string;
    priceCurrency?: string;
    referenceVideoBilling: boolean;
    capabilityConfig?: Record<string, unknown> | null;
    modelUpstream?: string;
    onRemove: () => void;
};

type SelectorDraft = Record<string, string | undefined>;

type VideoCapabilityShape = {
    resolutions?: unknown;
    ratios?: unknown;
    operations?: unknown;
    duration?: { selection?: string; values?: unknown[]; min?: number; max?: number; step?: number };
    durationSupported?: boolean;
    processing?: { fpsPolicy?: string; fpsOptions?: unknown; maxSourceSeconds?: number } | null;
    defaultOperation?: string;
};

type ImageCapabilityShape = {
    parameters?: ImageParameter[];
    size?: { parameter?: string; values?: unknown };
    quality?: { supported?: boolean; values?: unknown };
    resolution?: { values?: unknown };
};

const VIDEO_KEYS = new Set(["vquality", "size", "operation", "videoGenerateAudio", "fpsBand", "videoSeconds", "imageCount"]);
const IMAGE_HOST_KEYS = new Set(["size", "quality", "imageResolution", "operation"]);
const VIDEO_OPERATIONS = [
    { label: "任意方式", value: "*" },
    { label: "文生视频", value: "text_to_video" },
    { label: "图生视频", value: "image_to_video" },
    { label: "音频生视频", value: "audio_to_video" },
    { label: "全模态参考", value: "reference_to_video" },
    { label: "视频续写", value: "extend" },
    { label: "画质增强", value: "enhance" },
    { label: "深度估计", value: "depth" },
];

function buildTierSelector(capability: string, draft: SelectorDraft, extraKeys: string[] = []): Record<string, string> {
    const out: Record<string, string> = {};
    const allowed = capability === "video" ? VIDEO_KEYS : new Set([...IMAGE_HOST_KEYS, ...extraKeys]);
    for (const [key, value] of Object.entries(draft)) {
        const text = String(value || "").trim();
        if (!text) continue;
        if (capability === "video" && !VIDEO_KEYS.has(key)) continue;
        if (capability === "image" && !allowed.has(key)) continue;
        if (capability !== "video" && capability !== "image") continue;
        out[key] = text;
    }
    return out;
}

function selectorDraftFromRecord(selector?: Record<string, string>): SelectorDraft {
    const out: SelectorDraft = {};
    for (const [key, value] of Object.entries(selector || {})) {
        const text = String(value ?? "").trim();
        if (text) out[key] = text;
    }
    return out;
}

function asStringList(value: unknown): string[] {
    return Array.isArray(value) ? value.map((item) => String(item).trim()).filter(Boolean) : [];
}

function PriceTierSelectorFields({
    index,
    form,
    capability,
    capabilityConfig,
    modelUpstream,
}: {
    index: number;
    form: FormInstance<EditorForm>;
    capability: string;
    capabilityConfig?: Record<string, unknown> | null;
    modelUpstream?: string;
}) {
    const selectorRecord = Form.useWatch(["tiers", index, "selector"], { form, preserve: true }) || {};
    const providerModelKey = Form.useWatch(["tiers", index, "providerModelKey"], form) || "";
    const draft = selectorDraftFromRecord(selectorRecord as Record<string, string>);
    const matchMode = Object.keys(draft).length ? "advanced" : "default";
    const video = (capabilityConfig?.video || {}) as VideoCapabilityShape;
    const image = (capabilityConfig?.image || {}) as ImageCapabilityShape;
    const pricingFields = (image.parameters || []).filter((field) => field.enabled !== false && field.pricing);
    const extraKeys = pricingFields.map((field) => field.name);
    const commit = (patch: Partial<SelectorDraft>) => {
        form.setFieldValue(["tiers", index, "selector"], buildTierSelector(capability, { ...draft, ...patch }, extraKeys));
    };
    const setMatchMode = (mode: string) => {
        if (mode === "default") form.setFieldValue(["tiers", index, "selector"], {});
        else if (!Object.keys(draft).length) form.setFieldValue(["tiers", index, "selector"], { operation: "*" });
    };
    const staleUpstream = matchMode === "default" && providerModelKey && modelUpstream && providerModelKey !== modelUpstream ? providerModelKey : "";
    const videoResolutions = asStringList(video.resolutions);
    const videoRatios = asStringList(video.ratios);
    const videoOperations = asStringList(video.operations);
    const videoDuration = (video.duration || {}) as { selection?: string; values?: unknown[]; min?: number; max?: number; step?: number };
    const videoDurations = (() => {
        const enumValues = Array.isArray(videoDuration.values) ? videoDuration.values.map((item) => String(item).trim()).filter(Boolean) : [];
        if (enumValues.length) return Array.from(new Set(enumValues));
        const min = Number(videoDuration.min);
        const max = Number(videoDuration.max);
        const step = Number(videoDuration.step) || 1;
        if (Number.isFinite(min) && Number.isFinite(max) && min > 0 && max >= min && step > 0 && (max - min) / step <= 60) {
            const values: string[] = [];
            for (let value = min; value <= max; value += step) values.push(String(value));
            return values;
        }
        return [];
    })();
    const videoDurationSupported = video.durationSupported !== false;
    const videoProcessing = video.processing && typeof video.processing === "object" ? video.processing : null;
    const showFpsBand = videoOperations.includes("enhance") && videoProcessing?.fpsPolicy === "user_select";
    const fpsBandOptions = (() => {
        const raw = Array.isArray(videoProcessing?.fpsOptions) ? videoProcessing.fpsOptions : [];
        const fpsValues = raw.map(Number).filter((value) => Number.isFinite(value) && value > 0);
        if (!fpsValues.length) return [...VIDEO_FPS_BAND_OPTIONS];
        const reachable = new Set(fpsValues.map(fpsBandForFps));
        return VIDEO_FPS_BAND_OPTIONS.filter((item) => reachable.has(item.value));
    })();
    const imageSizes = asStringList(image.size?.values);
    const imageQualities = asStringList(image.quality?.values);
    const imageResolutions = asStringList(image.resolution?.values).filter((value) => value === "1k" || value === "2k" || value === "4k");
    const optionStar = (values: string[], label = "任意") => [{ label, value: "*" }, ...values.map((value) => ({ label: value, value }))];

    if (capability !== "video" && capability !== "image") {
        return <Typography.Text type="secondary">当前能力价档不使用选择器条件。</Typography.Text>;
    }

    return (
        <Flex vertical gap={8}>
            <Form.Item label="适用范围" className="mb-0">
                <Segmented
                    block
                    value={matchMode}
                    options={[
                        { label: "统一价格", value: "default" },
                        { label: "按规格定价", value: "advanced" },
                    ]}
                    onChange={(value) => setMatchMode(String(value))}
                />
            </Form.Item>
            {matchMode === "advanced" ? (
                capability === "video" ? (
                    <Flex gap={8} wrap="wrap">
                        <Form.Item label="生成方式" className="min-w-[160px] mb-0">
                            <Select className="min-w-[160px]" value={draft.operation || "*"} options={videoOperations.length ? optionStar(videoOperations) : VIDEO_OPERATIONS} onChange={(value) => commit({ operation: value })} />
                        </Form.Item>
                        <Form.Item label="分辨率" className="min-w-[140px] mb-0">
                            <Select className="min-w-[140px]" value={draft.vquality || "*"} options={optionStar(videoResolutions, "任意分辨率")} onChange={(value) => commit({ vquality: value === "*" ? "" : value })} />
                        </Form.Item>
                        <Form.Item label="画幅" className="min-w-[140px] mb-0">
                            <Select className="min-w-[140px]" value={draft.size || "*"} options={optionStar(videoRatios, "任意画幅")} onChange={(value) => commit({ size: value === "*" ? "" : value })} />
                        </Form.Item>
                        {videoDurationSupported ? (
                            <Form.Item label="视频时长（秒）" className="min-w-[140px] mb-0">
                                {videoDurations.length ? (
                                    <Select
                                        allowClear
                                        placeholder="任意时长"
                                        className="min-w-[140px]"
                                        value={draft.videoSeconds || undefined}
                                        options={videoDurations.map((value) => ({ label: `${value} 秒`, value }))}
                                        onChange={(value) => commit({ videoSeconds: value || "" })}
                                    />
                                ) : (
                                    <Input
                                        className="min-w-[140px]"
                                        placeholder="任意"
                                        value={draft.videoSeconds || ""}
                                        onChange={(event) => commit({ videoSeconds: event.target.value.trim() })}
                                    />
                                )}
                            </Form.Item>
                        ) : null}
                        <Form.Item label="生成音频" className="min-w-[140px] mb-0">
                            <Select
                                allowClear
                                className="min-w-[140px]"
                                value={draft.videoGenerateAudio || undefined}
                                options={[
                                    { label: "true", value: "true" },
                                    { label: "false", value: "false" },
                                ]}
                                onChange={(value) => commit({ videoGenerateAudio: value || "" })}
                            />
                        </Form.Item>
                        {showFpsBand ? (
                            <Form.Item label="帧率档" className="min-w-[140px] mb-0">
                                <Select
                                    allowClear
                                    placeholder="不限"
                                    className="min-w-[140px]"
                                    value={draft.fpsBand || undefined}
                                    options={fpsBandOptions}
                                    onChange={(value) => commit({ fpsBand: value || "" })}
                                />
                            </Form.Item>
                        ) : null}
                    </Flex>
                ) : (
                    <Flex gap={8} wrap="wrap">
                        {pricingFields.length
                            ? pricingFields.map((field) => (
                                  <Form.Item key={field.name} label={field.label || field.name} className="min-w-[140px] mb-0">
                                      {field.values?.length ? (
                                          <Select className="min-w-[140px]" value={draft[field.name] || "*"} options={optionStar(field.values.map(String))} onChange={(value) => commit({ [field.name]: value === "*" ? "" : value })} />
                                      ) : (
                                          <Input className="min-w-[140px]" value={draft[field.name] || ""} placeholder="任意" onChange={(event) => commit({ [field.name]: event.target.value })} />
                                      )}
                                  </Form.Item>
                              ))
                            : null}
                        {!pricingFields.length && image.size?.parameter !== "none" ? (
                            <Form.Item label="尺寸" className="min-w-[140px] mb-0">
                                {imageSizes.length ? (
                                    <Select className="min-w-[140px]" value={draft.size || "*"} options={optionStar(imageSizes, "任意尺寸")} onChange={(value) => commit({ size: value === "*" ? "" : value })} />
                                ) : (
                                    <Input className="min-w-[140px]" value={draft.size || ""} placeholder="1:1、1024x1024" onChange={(event) => commit({ size: event.target.value })} />
                                )}
                            </Form.Item>
                        ) : null}
                        {!pricingFields.length && image.quality?.supported ? (
                            <Form.Item label="质量" className="min-w-[140px] mb-0">
                                <Select className="min-w-[140px]" value={draft.quality || "*"} options={optionStar(imageQualities, "任意画质")} onChange={(value) => commit({ quality: value === "*" ? "" : value })} />
                            </Form.Item>
                        ) : null}
                        {!pricingFields.length ? (
                            <>
                                <Form.Item label="图片分辨率" className="min-w-[140px] mb-0">
                                    <Select className="min-w-[140px]" value={draft.imageResolution || "*"} options={optionStar(imageResolutions.length ? imageResolutions : [...IMAGE_RESOLUTIONS], "任意分辨率")} onChange={(value) => commit({ imageResolution: value === "*" ? "" : value })} />
                                </Form.Item>
                                <Form.Item label="生成方式" className="min-w-[160px] mb-0">
                                    <Select
                                        className="min-w-[160px]"
                                        value={draft.operation || "*"}
                                        options={[
                                            { label: "任意", value: "*" },
                                            { label: "文生图", value: "text_to_image" },
                                            { label: "图生图", value: "image_to_image" },
                                        ]}
                                        onChange={(value) => commit({ operation: value })}
                                    />
                                </Form.Item>
                            </>
                        ) : null}
                    </Flex>
                )
            ) : (
                <Typography.Text type="secondary" className="text-xs">
                    所有请求使用同一价格。需要按 1k + 1024x1024 等规格拆档时，改选「按规格定价」。
                </Typography.Text>
            )}
            <Form.Item name={[index, "providerModelKey"]} label="命中后使用的上游模型 ID" extra="留空则使用模型默认上游 ID" className="mb-0 max-w-md">
                <Input placeholder={modelUpstream || "跟随模型默认"} />
            </Form.Item>
            {staleUpstream ? (
                <Alert
                    type="warning"
                    showIcon
                    title="统一价格档使用了与模型默认不同的上游 ID"
                    description={
                        <Button type="link" className="px-0" onClick={() => form.setFieldValue(["tiers", index, "providerModelKey"], "")}>
                            恢复跟随模型默认（{modelUpstream}）
                        </Button>
                    }
                />
            ) : null}
        </Flex>
    );
}

export function PriceTierFields({ field, form, capability, protocol, priceCurrency, referenceVideoBilling, capabilityConfig, modelUpstream, onRemove }: Props) {
    const index = field.name;
    const watchedTier = Form.useWatch(["tiers", index], form) as Record<string, unknown> | undefined;
    const billingMode = (watchedTier?.billingMode as string) || "fixed_request";
    const priceConfigured = watchedTier?.priceConfigured === true;
    const tierEnabled = watchedTier?.enabled !== false;
    const isVideo = capability === "video";
    const unit = priceCurrencyUnit(priceCurrency);
    const saleReady = tierSalePriceReady(billingMode, isVideo, watchedTier);
    const costReady = tierCostReady(billingMode, isVideo, watchedTier);
    const ready = saleReady || costReady;
    const referenceVideoPriced = isVideo && referenceVideoBilling && (billingMode === "per_second" || billingMode === "token");

    return (
        <div className="rounded border border-solid border-neutral-200 p-3 dark:border-white/10">
            <Form.Item name={[index, "id"]} hidden>
                <Input />
            </Form.Item>
            <Form.Item name={[index, "enabled"]} hidden valuePropName="checked">
                <Switch />
            </Form.Item>
            <Form.Item name={[index, "priceConfigured"]} hidden valuePropName="checked">
                <Switch />
            </Form.Item>
            <Flex justify="space-between" align="center" wrap="wrap" gap={8} className="mb-3">
                <Typography.Text strong>价格档 {index + 1}</Typography.Text>
                <Flex align="center" gap={8}>
                    <span className="text-sm text-neutral-600 dark:text-neutral-300">{tierEnabled && !priceConfigured ? "仅成本档（不可供渠道价使用）" : "可供用户使用"}</span>
                    <Tooltip title={!ready && !tierEnabled ? "请先填写完整售价或成本价后再开启" : undefined}>
                        <Switch
                            aria-label="可供用户使用"
                            checked={tierEnabled}
                            disabled={!ready && !tierEnabled}
                            onChange={(checked) => {
                                form.setFieldValue(["tiers", index, "enabled"], checked);
                                form.setFieldValue(["tiers", index, "priceConfigured"], checked && saleReady);
                            }}
                        />
                    </Tooltip>
                    <Button danger type="text" onClick={onRemove}>
                        删除
                    </Button>
                </Flex>
            </Flex>
            <Flex gap={8} wrap="wrap">
                <Form.Item name={[index, "name"]} label="档名" className="min-w-[120px] flex-1" rules={[{ required: true }]}>
                    <Input />
                </Form.Item>
                <Form.Item name={[index, "billingMode"]} label="计费方式" className="min-w-[200px] flex-[2]" rules={[{ required: true }]}>
                    <Segmented options={billingModeSegmentOptions(capability, protocol)} />
                </Form.Item>
            </Flex>
            {billingMode === "image_usage" ? <ImageUsagePriceFields index={index} form={form} unit={unit} /> : null}
            {billingMode === "token" ? (
                isVideo ? (
                    <Flex vertical gap={8} className="mb-2">
                        <Form.Item name={[index, "outputTokenPrice"]} label={`${unit} / 百万视频 Token`} className="mb-0 max-w-md">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                        <Alert
                            type="info"
                            showIcon
                            title="视频 Token 估算口径：公式 Token = 向上取整((生成秒数 + 参考视频秒数) × 宽 × 高 × 24 ÷ 1024)，预占含 10% 缓冲，终态按上游实际返回用量结算。"
                        />
                    </Flex>
                ) : (
                    <Flex gap={8} wrap="wrap">
                        <Form.Item name={[index, "inputTokenPrice"]} label={`输入 Token 价（${unit}/百万）`} className="min-w-[140px]">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                        <Form.Item name={[index, "outputTokenPrice"]} label={`输出 Token 价（${unit}/百万）`} className="min-w-[140px]">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                        <Form.Item name={[index, "cachedTokenPrice"]} label={`缓存读 Token 价（${unit}/百万）`} className="min-w-[140px]">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                        <Form.Item name={[index, "cacheWriteTokenPrice"]} label={`缓存写 Token 价（${unit}/百万）`} className="min-w-[140px]">
                            <InputNumber min={0} step={0.000001} className="w-full" />
                        </Form.Item>
                    </Flex>
                )
            ) : null}
            {billingMode !== "token" && billingMode !== "image_usage" ? (
                <Form.Item name={[index, "unitPrice"]} label={billingMode === "per_second" ? `每秒售价（${unit}）` : `每次售价（${unit}）`} className="max-w-md">
                    <InputNumber min={0} step={0.000001} className="w-full" />
                </Form.Item>
            ) : null}
            {referenceVideoPriced ? (
                <Form.Item
                    name={[index, billingMode === "token" ? "referenceVideoOutputTokenPrice" : "referenceVideoUnitPrice"]}
                    label={billingMode === "token" ? `带参考视频 ${unit} / 百万视频 Token` : `带参考视频每秒售价（${unit}）`}
                    className="max-w-md"
                >
                    <InputNumber min={0} step={0.000001} className="w-full" />
                </Form.Item>
            ) : null}
            <CreditCostFields fieldIndex={index} form={form} billingMode={billingMode} isVideo={isVideo} referenceVideoBilling={referenceVideoBilling} />
            <Form.Item label="匹配条件" className="mt-2 mb-0">
                <PriceTierSelectorFields index={index} form={form} capability={capability} capabilityConfig={capabilityConfig} modelUpstream={modelUpstream} />
            </Form.Item>
        </div>
    );
}
