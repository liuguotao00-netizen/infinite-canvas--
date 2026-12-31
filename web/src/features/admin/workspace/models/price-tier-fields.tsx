import { Collapse, Flex, Form, Input, InputNumber, Segmented, Select, Switch, Typography, type FormInstance } from "antd";

import { billingModeSegmentOptions, priceCurrencyUnit } from "@/features/admin/lib/channel-model-billing";
import { asStringList } from "@/features/admin/lib/channel-model-price-selector";
import type { EditorForm } from "@/features/admin/types/admin-model-editor";
import { IMAGE_RESOLUTIONS } from "@/shared/lib/image-size-presets";
import { fpsBandForFps, VIDEO_FPS_BAND_OPTIONS } from "@/shared/lib/video-fps";
import type { ImageParameter } from "@/shared/types/image-capability";

import { VIDEO_OPERATION_OPTIONS } from "./capability-config-utils";
import { CreditCostFields } from "./credit-cost-fields";
import { ImageUsagePriceFields } from "./image-usage-price-fields";

type PriceTierFieldsProps = {
    field: { name: number; key: number };
    form: FormInstance<EditorForm>;
    capability: string;
    protocol: string;
    priceCurrency?: string;
    referenceVideoBilling: boolean;
    capabilityConfig?: Record<string, unknown> | null;
    modelUpstream?: string;
    /** 外部 SKU 主表已经作为列管理的规格维度键（抽屉内不再重复展示）。 */
    managedDimKeys?: string[];
};

type SelectorDraft = Record<string, string | undefined>;

type VideoCapabilityShape = {
    resolutions?: unknown;
    ratios?: unknown;
    operations?: unknown;
    duration?: { selection?: string; values?: unknown[]; min?: number; max?: number; step?: number };
    durationSupported?: boolean;
    processing?: { fpsPolicy?: string; fpsOptions?: unknown; maxSourceSeconds?: number } | null;
};

type ImageCapabilityShape = {
    parameters?: ImageParameter[];
    size?: { parameter?: string; values?: unknown };
    quality?: { supported?: boolean; values?: unknown };
    resolution?: { values?: unknown };
};

const VIDEO_KEYS = new Set(["vquality", "size", "operation", "videoGenerateAudio", "fpsBand", "videoSeconds", "imageCount"]);
const IMAGE_HOST_KEYS = new Set(["size", "quality", "imageResolution", "operation"]);
const VIDEO_OPERATIONS = [{ label: "任意方式", value: "*" }, ...VIDEO_OPERATION_OPTIONS];

function buildTierSelector(capability: string, draft: SelectorDraft, extraKeys: string[] = []): Record<string, string> {
    const out: Record<string, string> = {};
    const allowed =
        capability === "video"
            ? VIDEO_KEYS
            : capability === "audio"
              ? new Set(["operation"])
              : new Set([...IMAGE_HOST_KEYS, ...extraKeys]);
    for (const [key, value] of Object.entries(draft)) {
        const text = String(value || "").trim();
        if (!text || text === "*") continue;
        if (capability === "video" && !VIDEO_KEYS.has(key)) continue;
        if (capability === "audio" && key !== "operation") continue;
        if (capability === "image" && !allowed.has(key)) continue;
        if (capability !== "video" && capability !== "image" && capability !== "audio") continue;
        out[key] = text;
    }
    return out;
}

function selectorDraftFromRecord(selector?: Record<string, string>): SelectorDraft {
    const out: SelectorDraft = {};
    for (const [key, value] of Object.entries(selector || {})) {
        const text = String(value ?? "").trim();
        if (text && text !== "*") out[key] = text;
    }
    return out;
}

function PriceTierSelectorFields({
    index,
    form,
    capability,
    capabilityConfig,
    managedDimKeys = [],
}: {
    index: number;
    form: FormInstance<EditorForm>;
    capability: string;
    capabilityConfig?: Record<string, unknown> | null;
    managedDimKeys?: string[];
}) {
    const selectorRecord = Form.useWatch(["tiers", index, "selector"], { form, preserve: true }) || {};
    const draft = selectorDraftFromRecord(selectorRecord as Record<string, string>);
    const video = (capabilityConfig?.video || {}) as VideoCapabilityShape;
    const image = (capabilityConfig?.image || {}) as ImageCapabilityShape;
    const pricingFields = (image.parameters || []).filter((field) => field.enabled !== false && field.pricing);
    const extraKeys = pricingFields.map((field) => field.name);
    const commit = (patch: Partial<SelectorDraft>) => {
        form.setFieldValue(["tiers", index, "selector"], buildTierSelector(capability, { ...draft, ...patch }, extraKeys));
    };

    const managedSet = new Set(managedDimKeys);
    const visiblePricingFields = pricingFields.filter((field) => {
        if (managedSet.has(field.name)) return false;
        if (field.name === "count") return false;
        if (!field.values?.length && !draft[field.name]) return false;
        return true;
    });

    const videoResolutions = asStringList(video.resolutions);
    const videoRatios = asStringList(video.ratios);
    const videoOperations = asStringList(video.operations);
    const videoDuration = (video.duration || {}) as { values?: unknown[]; min?: number; max?: number; step?: number };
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

    if (capability !== "video" && capability !== "image" && capability !== "audio") {
        return <Typography.Text type="secondary">当前能力价档不使用选择器条件。</Typography.Text>;
    }

    if (capability === "audio") {
        return !managedSet.has("operation") ? (
            <Form.Item label="音频生成方式" className="min-w-[160px] mb-0">
                <Select
                    className="min-w-[160px]"
                    value={draft.operation || "*"}
                    options={[
                        { label: "任意（默认通用）", value: "*" },
                        { label: "语音合成", value: "text_to_speech" },
                        { label: "音色设计", value: "voice_design" },
                        { label: "音色复刻", value: "voice_clone" },
                    ]}
                    onChange={(value) => commit({ operation: value === "*" ? "" : value })}
                />
            </Form.Item>
        ) : (
            <Typography.Text type="secondary" className="text-xs">
                规格维度已由外部主表管理。
            </Typography.Text>
        );
    }

    if (capability === "video") {
        return (
            <Flex gap={8} wrap="wrap">
                {!managedSet.has("operation") ? (
                    <Form.Item label="生成方式" className="min-w-[160px] mb-0">
                        <Select
                            className="min-w-[160px]"
                            value={draft.operation || "*"}
                            options={videoOperations.length ? optionStar(videoOperations, "任意方式") : VIDEO_OPERATIONS}
                            onChange={(value) => commit({ operation: value === "*" ? "" : value })}
                        />
                    </Form.Item>
                ) : null}
                {!managedSet.has("vquality") ? (
                    <Form.Item label="分辨率" className="min-w-[140px] mb-0">
                        <Select
                            className="min-w-[140px]"
                            value={draft.vquality || "*"}
                            options={optionStar(videoResolutions, "任意分辨率")}
                            onChange={(value) => commit({ vquality: value === "*" ? "" : value })}
                        />
                    </Form.Item>
                ) : null}
                {!managedSet.has("size") ? (
                    <Form.Item label="画幅" className="min-w-[140px] mb-0">
                        <Select
                            className="min-w-[140px]"
                            value={draft.size || "*"}
                            options={optionStar(videoRatios, "任意画幅")}
                            onChange={(value) => commit({ size: value === "*" ? "" : value })}
                        />
                    </Form.Item>
                ) : null}
                {videoDurationSupported && !managedSet.has("videoSeconds") ? (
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
                {!managedSet.has("videoGenerateAudio") ? (
                    <Form.Item label="生成音频" className="min-w-[140px] mb-0">
                        <Select
                            allowClear
                            className="min-w-[140px]"
                            value={draft.videoGenerateAudio || undefined}
                            options={[
                                { label: "有声", value: "true" },
                                { label: "无声", value: "false" },
                            ]}
                            onChange={(value) => commit({ videoGenerateAudio: value || "" })}
                        />
                    </Form.Item>
                ) : null}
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
        );
    }

    return (
        <Flex gap={8} wrap="wrap">
            {visiblePricingFields.map((field) => (
                <Form.Item key={field.name} label={field.label || field.name} className="min-w-[140px] mb-0">
                    {field.values?.length ? (
                        <Select
                            className="min-w-[140px]"
                            value={draft[field.name] || "*"}
                            options={optionStar(field.values.map(String))}
                            onChange={(value) => commit({ [field.name]: value === "*" ? "" : value })}
                        />
                    ) : (
                        <Input
                            className="min-w-[140px]"
                            value={draft[field.name] || ""}
                            placeholder="任意"
                            onChange={(event) => commit({ [field.name]: event.target.value })}
                        />
                    )}
                </Form.Item>
            ))}
            {!pricingFields.length && image.size?.parameter !== "none" && !managedSet.has("size") ? (
                <Form.Item label="尺寸" className="min-w-[140px] mb-0">
                    {imageSizes.length ? (
                        <Select
                            className="min-w-[140px]"
                            value={draft.size || "*"}
                            options={optionStar(imageSizes, "任意尺寸")}
                            onChange={(value) => commit({ size: value === "*" ? "" : value })}
                        />
                    ) : (
                        <Input
                            className="min-w-[140px]"
                            value={draft.size || ""}
                            placeholder="1:1、1024x1024"
                            onChange={(event) => commit({ size: event.target.value })}
                        />
                    )}
                </Form.Item>
            ) : null}
            {!pricingFields.length && image.quality?.supported && !managedSet.has("quality") ? (
                <Form.Item label="质量" className="min-w-[140px] mb-0">
                    <Select
                        className="min-w-[140px]"
                        value={draft.quality || "*"}
                        options={optionStar(imageQualities, "任意画质")}
                        onChange={(value) => commit({ quality: value === "*" ? "" : value })}
                    />
                </Form.Item>
            ) : null}
            {!pricingFields.length && !managedSet.has("imageResolution") ? (
                <Form.Item label="图片分辨率" className="min-w-[140px] mb-0">
                    <Select
                        className="min-w-[140px]"
                        value={draft.imageResolution || "*"}
                        options={optionStar(imageResolutions.length ? imageResolutions : [...IMAGE_RESOLUTIONS], "任意分辨率")}
                        onChange={(value) => commit({ imageResolution: value === "*" ? "" : value })}
                    />
                </Form.Item>
            ) : null}
            {(!pricingFields.length || !pricingFields.some((f) => f.name === "operation")) && !managedSet.has("operation") ? (
                <Form.Item label="生成方式" className="min-w-[160px] mb-0">
                    <Select
                        className="min-w-[160px]"
                        value={draft.operation || "*"}
                        options={[
                            { label: "任意", value: "*" },
                            { label: "文生图", value: "text_to_image" },
                            { label: "图生图", value: "image_to_image" },
                        ]}
                        onChange={(value) => commit({ operation: value === "*" ? "" : value })}
                    />
                </Form.Item>
            ) : null}
        </Flex>
    );
}

/**
 * 单个价格档高级规则抽屉表单（唯一单轨实现）：
 * - 主表已直改的基础售价、基础成本与启用开关不再重复绘制；
 * - 聚焦独立上游模型 ID、仅成本档开关、单档计费方式覆写、按需特殊计费（image_usage / 缓存 Token / 参考视频成本）与小众补充条件。
 */
export function PriceTierFields({
    field,
    form,
    capability,
    protocol,
    priceCurrency,
    referenceVideoBilling,
    capabilityConfig,
    modelUpstream,
    managedDimKeys = [],
}: PriceTierFieldsProps) {
    const index = field.name;
    const watchedTier = Form.useWatch(["tiers", index], { form, preserve: true }) as Record<string, unknown> | undefined;
    const billingMode = (watchedTier?.billingMode as string) || "fixed_request";
    const priceConfigured = watchedTier?.priceConfigured === true;
    const costConfigured = watchedTier?.costConfigured === true;
    const isVideo = capability === "video";
    const unit = priceCurrencyUnit(priceCurrency);
    const referenceVideoPriced = isVideo && referenceVideoBilling && (billingMode === "per_second" || billingMode === "token");

    return (
        <div className="space-y-4">
            <Form.Item name={[index, "providerModelKey"]} label="命中后独立上游模型 ID" extra="留空则沿用模型默认上游 ID；不同规格走不同上游模型时填写。" className="!mb-0">
                <Input placeholder={modelUpstream || "跟随模型默认"} className="amd-mono" />
            </Form.Item>

            <Flex justify="space-between" align="center" gap={12} className="rounded-md border border-[var(--amd-border)] px-3 py-2.5">
                <div className="min-w-0">
                    <div className="text-[13px] font-medium">仅记录成本（不对用户售卖）</div>
                    <div className="text-xs text-neutral-500">开启后仅用于统一逻辑模型成本核算，不作为渠道售价。</div>
                </div>
                <Switch
                    size="small"
                    checked={!priceConfigured}
                    onChange={(costOnly) => {
                        form.setFieldValue(["tiers", index, "priceConfigured"], !costOnly);
                    }}
                />
            </Flex>

            <Form.Item name={[index, "billingMode"]} label="单档计费方式" rules={[{ required: true }]} className="!mb-0">
                <Segmented options={billingModeSegmentOptions(capability, protocol)} />
            </Form.Item>

            {billingMode === "image_usage" ? (
                <div className="space-y-3 border-t border-[var(--amd-border)] pt-3">
                    <ImageUsagePriceFields index={index} form={form} unit={unit} />
                    <CreditCostFields
                        fieldIndex={index}
                        form={form}
                        billingMode={billingMode}
                        isVideo={isVideo}
                        referenceVideoBilling={referenceVideoBilling}
                    />
                </div>
            ) : null}

            {billingMode === "token" && !isVideo ? (
                <div className="space-y-3 border-t border-[var(--amd-border)] pt-3">
                    <div className="text-xs font-medium text-neutral-500">Prompt 缓存读写单价（{unit}/百万 Token）</div>
                    <div className="grid grid-cols-2 gap-3">
                        <Form.Item name={[index, "cachedTokenPrice"]} label="缓存读售价" className="!mb-0">
                            <InputNumber min={0} step={0.000001} className="w-full" placeholder="可选" />
                        </Form.Item>
                        <Form.Item name={[index, "cacheWriteTokenPrice"]} label="缓存写售价" className="!mb-0">
                            <InputNumber min={0} step={0.000001} className="w-full" placeholder="可选" />
                        </Form.Item>
                        {costConfigured ? (
                            <>
                                <Form.Item name={[index, "costCachedTokenPrice"]} label="缓存读成本" className="!mb-0">
                                    <InputNumber min={0} step={0.000001} className="w-full" placeholder="可选" />
                                </Form.Item>
                                <Form.Item name={[index, "costCacheWriteTokenPrice"]} label="缓存写成本" className="!mb-0">
                                    <InputNumber min={0} step={0.000001} className="w-full" placeholder="可选" />
                                </Form.Item>
                            </>
                        ) : null}
                    </div>
                </div>
            ) : null}

            {referenceVideoPriced && costConfigured ? (
                <div className="border-t border-[var(--amd-border)] pt-3">
                    <Form.Item
                        name={[index, billingMode === "token" ? "costReferenceVideoOutputTokenPrice" : "costReferenceVideoUnitPrice"]}
                        label={billingMode === "token" ? "带参考视频成本（积分/百万 Token）" : "带参考视频成本（积分/秒）"}
                        className="!mb-0"
                    >
                        <InputNumber min={0} step={0.000001} className="w-full" placeholder="可选" />
                    </Form.Item>
                </div>
            ) : null}

            <Collapse
                size="small"
                defaultActiveKey={capability === "image" || capability === "video" || capability === "audio" ? ["custom-selector"] : []}
                items={[
                    {
                        key: "custom-selector",
                        label: "自定义匹配条件与档名",
                        children: (
                            <div className="space-y-3">
                                <Form.Item name={[index, "name"]} label="价格档名称" rules={[{ required: true }]} className="!mb-0">
                                    <Input />
                                </Form.Item>
                                <PriceTierSelectorFields
                                    index={index}
                                    form={form}
                                    capability={capability}
                                    capabilityConfig={capabilityConfig}
                                    managedDimKeys={managedDimKeys}
                                />
                            </div>
                        ),
                    },
                ]}
            />
        </div>
    );
}
