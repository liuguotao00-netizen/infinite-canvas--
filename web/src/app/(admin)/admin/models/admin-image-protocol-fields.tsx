"use client";

import { Segmented, Select, Typography } from "antd";

import type { AdminImageCapabilityConfig, ImageResponseFormat } from "@/lib/admin-image-capability";
import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/lib/admin-image-capability-bridge";
import { imageSizeConfigWithPresets, imageSizePresets } from "@/lib/image-size-presets";

import { AdminImageSizePresetsEditor } from "@/components/admin/admin-image-size-presets-editor";
import "@/components/admin/admin-image-size.css";
import { BooleanField, NumberField, ParameterField, ReferenceCard } from "./capability-field-chrome";
import { emptyAdminImageCapability } from "@/lib/admin-image-capability-defaults";

function uniqueStrings(values: unknown) {
    if (!Array.isArray(values)) return [] as string[];
    const seen = new Set<string>();
    const out: string[] = [];
    for (const item of values) {
        const text = String(item ?? "").trim();
        if (!text || seen.has(text)) continue;
        seen.add(text);
        out.push(text);
    }
    return out;
}

function QualityValueEditor({
    profile,
    disabled,
    onChange,
}: {
    profile: AdminImageCapabilityConfig;
    disabled?: boolean;
    onChange: (quality: AdminImageCapabilityConfig["quality"]) => void;
}) {
    if (!profile.quality.supported) return null;
    const values = profile.quality.values;
    const toggle = (value: string) => {
        const next = values.includes(value) ? values.filter((item) => item !== value) : [...values, value];
        const defaultValue = profile.quality.default && next.includes(profile.quality.default) ? profile.quality.default : next[0] || "auto";
        onChange({ ...profile.quality, values: next, default: defaultValue });
    };
    const suggestions = ["auto", "low", "medium", "high", "1k", "2k", "4k"];
    const choices = [...new Set([...suggestions, ...values])];
    return (
        <div className="min-w-0 space-y-2">
            <Typography.Text type="secondary" className="text-xs">
                当前默认：{profile.quality.default || "auto"}
            </Typography.Text>
            <div className="flex flex-wrap gap-1.5">
                {choices.map((value) => {
                    const selected = values.includes(value);
                    return (
                        <button
                            key={value}
                            type="button"
                            disabled={disabled}
                            className={`rounded-md border px-2 py-1 text-sm ${selected ? "border-neutral-400 bg-neutral-100 dark:border-white/25 dark:bg-white/10" : "border-neutral-200 dark:border-white/10"}`}
                            onClick={() => toggle(value)}
                        >
                            {value}
                            {profile.quality.default === value ? " ★" : ""}
                        </button>
                    );
                })}
            </div>
            {values.length ? (
                <Select
                    className="w-full max-w-xs"
                    disabled={disabled}
                    options={values.map((value) => ({ value, label: value }))}
                    value={values.includes(profile.quality.default) ? profile.quality.default : values[0]}
                    onChange={(defaultValue) => onChange({ ...profile.quality, default: defaultValue })}
                />
            ) : null}
        </div>
    );
}

function ResponseFormatEditor({
    value,
    disabled,
    onChange,
}: {
    value: AdminImageCapabilityConfig["responseFormat"];
    disabled?: boolean;
    onChange: (next: AdminImageCapabilityConfig["responseFormat"]) => void;
}) {
    if (!value.supported) return null;
    return (
        <label className="admin-capability-field block space-y-1">
            <span className="admin-capability-field-label">响应格式默认</span>
            <Select
                className="w-full"
                disabled={disabled}
                options={[
                    { value: "auto", label: "自动" },
                    { value: "url", label: "URL" },
                    { value: "b64_json", label: "Base64" },
                ]}
                value={value.default || "auto"}
                onChange={(defaultValue) => onChange({ ...value, default: defaultValue as ImageResponseFormat })}
            />
        </label>
    );
}

function FieldSelect({
    label,
    value,
    options,
    disabled,
    onChange,
}: {
    label: string;
    value: string;
    options: Array<{ value: string; label: string }>;
    disabled?: boolean;
    onChange: (value: string) => void;
}) {
    return (
        <label className="admin-capability-field block space-y-1">
            <span className="admin-capability-field-label">{label}</span>
            <Select className="w-full" disabled={disabled} options={options} value={value} onChange={onChange} />
        </label>
    );
}

export function AdminImageProtocolPanel({
    config,
    protocol,
    disabled,
    onPatchRoot,
}: {
    config: Record<string, unknown>;
    protocol: string;
    disabled?: boolean;
    onPatchRoot: (next: Record<string, unknown>) => void;
}) {
    const profile = imageCapabilityFromRecord(config) ?? emptyAdminImageCapability();

    const applyImage = (image: AdminImageCapabilityConfig) => {
        onPatchRoot(mergeImageCapabilityIntoRecord(config, image));
    };

    const update = (patch: Partial<AdminImageCapabilityConfig>) => applyImage({ ...profile, ...patch });
    const updateSize = (patch: Partial<AdminImageCapabilityConfig["size"]>) => update({ size: { ...profile.size, ...patch } });
    const updateQuality = (patch: Partial<AdminImageCapabilityConfig["quality"]>) => update({ quality: { ...profile.quality, ...patch } });

    return (
        <div className="admin-capability-protocol-editor admin-image-protocol-editor">
            <div className="admin-capability-step-stack">
                <ReferenceCard
                    step={1}
                    title="尺寸参数"
                    description="按分辨率配置可用画幅。选择 size 或 aspect_ratio 后，为各分辨率勾选允许的比例并设置默认项；保存前会按预设重算 size.values，与创作端尺寸选择一致。"
                >
                    <div className="admin-image-size-intro">
                        <Segmented
                            block
                            disabled={disabled}
                            value={profile.size.parameter}
                            options={[
                                { label: "不发送", value: "none" },
                                { label: "size", value: "size" },
                                { label: "aspect_ratio", value: "aspect_ratio" },
                            ]}
                            onChange={(value) => {
                                const parameter = value as AdminImageCapabilityConfig["size"]["parameter"];
                                if (parameter === "none") {
                                    updateSize({ parameter, values: [], presets: undefined, default: "auto", allowCustom: false });
                                    return;
                                }
                                updateSize(imageSizeConfigWithPresets({ ...profile, size: { ...profile.size, parameter } }, imageSizePresets({ ...profile, size: { ...profile.size, parameter } })));
                            }}
                        />
                        <p className="image-size-parameter-help">按档位勾选画幅并填像素；有规则时自动换算。size 发像素，aspect_ratio 发比例。</p>
                    </div>
                    {profile.size.parameter !== "none" ? (
                        <>
                            <AdminImageSizePresetsEditor profile={profile} disabled={disabled} onChange={updateSize} />
                            <ParameterField label="允许自定义" description="允许支持值之外的尺寸" supported={profile.size.allowCustom} disabled={disabled} onChange={(allowCustom) => updateSize({ allowCustom })} />
                        </>
                    ) : null}
                </ReferenceCard>
                <ReferenceCard
                    step={2}
                    title="输出数量"
                    description="单次生成张数上限（maxOutputs）。限制用户在一次请求中最多可生成的图片张数，创作端数量选项不会超过此值。"
                >
                    <NumberField label="maxOutputs" value={profile.maxOutputs} min={1} max={15} disabled={disabled} onChange={(maxOutputs) => update({ maxOutputs: maxOutputs || 1 })} />
                </ReferenceCard>
                <ReferenceCard
                    step={3}
                    title="可选参数"
                    description="质量、背景与响应格式。控制是否向上游发送 quality、透明背景、response_format、output_format 等可选字段，并配置允许值与默认项。"
                >
                    <ParameterField label="图片质量" description="发送 quality 参数" supported={profile.quality.supported} disabled={disabled} onChange={(supported) => updateQuality({ supported, values: supported ? uniqueStrings(profile.quality.values) : [] })} />
                    <QualityValueEditor profile={profile} disabled={disabled} onChange={updateQuality} />
                    <BooleanField
                        label="透明背景"
                        supported={profile.transparentBackground.supported}
                        defaultChecked={profile.transparentBackground.default}
                        disabled={disabled}
                        onChange={(transparentBackground) => update({ transparentBackground })}
                    />
                    <ParameterField label="response_format" description="控制接口响应为 URL 或 Base64" supported={profile.responseFormat.supported} disabled={disabled} onChange={(supported) => update({ responseFormat: { supported, default: profile.responseFormat.default || "auto" } })} />
                    <ResponseFormatEditor value={profile.responseFormat} disabled={disabled} onChange={(responseFormat) => update({ responseFormat })} />
                    <ParameterField label="output_format" description="请求 PNG 等输出格式" supported={profile.outputFormat.supported} disabled={disabled} onChange={(supported) => update({ outputFormat: { supported } })} />
                    {protocol === "gemini-image" && profile.resolutionUsesQuality ? (
                        <Typography.Text type="secondary" className="text-xs">
                            当前合同用 quality 表示分辨率档位（resolutionUsesQuality）。
                        </Typography.Text>
                    ) : null}
                </ReferenceCard>
            </div>
        </div>
    );
}