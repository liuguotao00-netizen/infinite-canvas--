"use client";

import { Button, Input, InputNumber } from "antd";
import { Check, Plus, X } from "lucide-react";
import { useId, useState } from "react";

import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import type { ImageResolutionOption, ImageResolutionTier } from "@/shared/lib/image-resolution-tiers";
import { validateImageSize } from "@/shared/lib/image-size-validation";
import {
    DEFAULT_IMAGE_RATIOS,
    IMAGE_RATIOS,
    imagePresetForRatio,
    imageResolutionTiers,
    imageResolutionUsesQuality,
    imageSizeConfigWithPresets,
    imageSizePresets,
    imageTierAvailable,
} from "@/shared/lib/image-size-presets";

import "./admin-image-size.css";

export function AdminImageSizePresetsEditor({
    profile,
    disabled,
    onChange,
    onClearDefault,
    tiers,
    ratios: allowedRatios,
    allowCustomRatio = true,
    grouped = true,
    defaultPresets = [],
}: {
    profile: AdminImageCapabilityConfig;
    disabled?: boolean;
    onChange: (size: AdminImageCapabilityConfig["size"]) => void;
    onClearDefault?: () => void;
    tiers?: string[];
    ratios?: string[];
    allowCustomRatio?: boolean;
    grouped?: boolean;
    defaultPresets?: ImageResolutionOption[];
}) {
    const IMAGE_RESOLUTIONS = tiers ?? imageResolutionTiers(profile);
    const presets = imageSizePresets(profile);
    const presetValue = (preset: ImageResolutionOption) => (profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size);
    const defaultOptions = profile.size.values.length ? profile.size.values : [...new Set(presets.map(presetValue).filter(Boolean))];
    const defaultTier = grouped && profile.resolution.supported && IMAGE_RESOLUTIONS.includes(profile.resolution.default) ? profile.resolution.default : undefined;
    const tierPresets = defaultTier ? presets.filter((preset) => preset.tier === defaultTier) : [];
    const allMapped = new Set(presets.map(presetValue));
    const tierValues = new Set(tierPresets.map(presetValue));
    const options = tierValues.size ? defaultOptions.filter((value) => value === profile.size.default || !allMapped.has(value) || tierValues.has(value)) : defaultOptions;
    const defaultSize = profile.parameters ? profile.parameters.find((field) => field.name === "size")?.default : profile.size.default;
    const id = useId();
    const [drafts, setDrafts] = useState<Partial<Record<ImageResolutionTier, string>>>({});
    const [errors, setErrors] = useState<Partial<Record<ImageResolutionTier, string>>>({});
    const candidate = (tier: string, ratio: string) => {
        const existing = presets.find((preset) => preset.tier === tier && preset.ratio === ratio) || defaultPresets.find((preset) => preset.tier === tier && preset.ratio === ratio);
        if (existing) return existing;
        try {
            return imagePresetForRatio(tier as ImageResolutionTier, ratio);
        } catch {
            return { tier, ratio, width: 0, height: 0, size: "" };
        }
    };
    const update = (tier: ImageResolutionTier, ratios: string[]) => {
        if (disabled) return false;
        try {
            const next = [
                ...new Map(
                    ratios.map((ratio) => {
                        if (!/^\d+[:：]\d+$/.test(ratio) || ratio.split(/[:：]/).some((part) => Number(part) <= 0)) throw new Error("请输入正数比例，例如 16:9");
                        const preset = candidate(tier, ratio);
                        return [preset.ratio, preset] as const;
                    }),
                ).values(),
            ];
            onChange(imageSizeConfigWithPresets(profile, [...presets.filter((preset) => preset.tier !== tier), ...next]));
            setErrors((current) => ({ ...current, [tier]: "" }));
            return true;
        } catch (reason) {
            setErrors((current) => ({ ...current, [tier]: reason instanceof Error ? reason.message : "比例格式无效" }));
            return false;
        }
    };
    const editDimensions = (tier: ImageResolutionTier, ratio: string, field: "width" | "height", rawValue: number | null) => {
        if (disabled) return;
        const value = rawValue == null ? NaN : Math.round(rawValue);
        const selected = presets.find((preset) => preset.tier === tier && preset.ratio === ratio);
        if (!selected || !Number.isInteger(value) || value <= 0) {
            setErrors((current) => ({ ...current, [tier]: "请输入正整数像素" }));
            return;
        }
        const width = field === "width" ? value : selected.width;
        const height = field === "height" ? value : selected.height;
        try {
            if (width > 0 && height > 0) validateImageSize(width, height, !profile.parameters);
            const next = presets.map((preset) => (preset === selected ? { ...preset, width, height, size: `${width}x${height}` } : preset));
            onChange(imageSizeConfigWithPresets(profile, next));
            setErrors((current) => ({ ...current, [tier]: "" }));
        } catch (reason) {
            setErrors((current) => ({ ...current, [tier]: reason instanceof Error ? reason.message : "像素尺寸无效" }));
        }
    };
    const addRatio = (tier: ImageResolutionTier) => {
        const ratios = (drafts[tier] || "")
            .split(/[,，\n]/)
            .map((value) => value.trim())
            .filter(Boolean);
        if (!ratios.length) return;
        if (update(tier, [...presets.filter((preset) => preset.tier === tier).map((preset) => preset.ratio), ...ratios])) {
            setDrafts((current) => ({ ...current, [tier]: "" }));
        }
    };
    const mappings = (
        <section className="image-size-mappings" aria-labelledby={`${id}-mappings-title`}>
            <header className="image-size-mappings-heading" id={`${id}-mappings-title`}>
                <strong>配置画幅与精确像素</strong>
                <span>{presets.length} 项映射</span>
            </header>
            {IMAGE_RESOLUTIONS.map((tier) => {
                const items = presets.filter((preset) => preset.tier === tier);
                const ratios = [...new Set([...(allowedRatios ?? IMAGE_RATIOS), ...items.map((item) => item.ratio)])];
                return (
                    <section key={tier} className={`image-size-preset-group${grouped ? "" : " is-ungrouped"}`} aria-labelledby={grouped ? `${id}-${tier}-title` : undefined}>
                        {grouped ? (
                            <header className="image-size-tier-bar">
                                <div className="image-size-tier-bar-title" id={`${id}-${tier}-title`}>
                                    <strong>{tier.toUpperCase()}</strong>
                                    <span>{items.length ? `${items.length} 个比例` : "未启用"}</span>
                                </div>
                                {!items.length && DEFAULT_IMAGE_RATIOS.some((ratio) => ratios.includes(ratio)) ? (
                                    <Button
                                        size="small"
                                        disabled={disabled}
                                        onClick={() =>
                                            update(
                                                tier as ImageResolutionTier,
                                                DEFAULT_IMAGE_RATIOS.filter((ratio) => ratios.includes(ratio)),
                                            )
                                        }
                                    >
                                        选择常用比例
                                    </Button>
                                ) : null}
                            </header>
                        ) : null}
                        <div className="image-size-preset-body">
                            {items.some((item) => !item.width || !item.height || !item.size) ? (
                                <p role="alert" className="image-size-error">
                                    请填写所选比例的宽度和高度，完成像素尺寸配置后再保存。
                                </p>
                            ) : null}
                            {imageResolutionUsesQuality(profile) && !imageTierAvailable(profile, tier) ? <p className="image-size-hint">需先配置此档位对应的质量值，用户端才会开放。</p> : null}
                            <div className="image-size-field image-size-field--ratios">
                                <div className="image-size-field-label">画幅</div>
                                <div className="image-size-ratio-chips" role="group" aria-label={grouped ? `${tier.toUpperCase()} 支持的宽高比` : "支持的宽高比"}>
                                    {ratios.map((ratio) => {
                                        const selected = items.some((item) => item.ratio === ratio);
                                        const preview = candidate(tier, ratio);
                                        return (
                                            <button
                                                key={ratio}
                                                type="button"
                                                disabled={disabled}
                                                aria-pressed={selected}
                                                className="image-size-ratio-chip"
                                                title={
                                                    preview.width && preview.height
                                                        ? `${ratio} · ${preview.width}×${preview.height}px${selected ? " · 点击取消" : " · 点击启用"}`
                                                        : `${ratio}${selected ? " · 点击取消" : " · 点击启用"}`
                                                }
                                                onClick={() =>
                                                    update(
                                                        tier as ImageResolutionTier,
                                                        selected ? items.filter((item) => item.ratio !== ratio).map((item) => item.ratio) : [...items.map((item) => item.ratio), ratio],
                                                    )
                                                }
                                            >
                                                <span>{ratio}</span>
                                                {selected ? <Check size={12} aria-hidden /> : null}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            {items.length ? (
                                <div className="image-size-field image-size-field--pixels">
                                    <div className="image-size-field-label">精确像素</div>
                                    <div className="image-size-pixel-table" role="table" aria-label={grouped ? `${tier.toUpperCase()} 画幅像素` : "画幅像素"}>
                                        <div className="image-size-pixel-row image-size-pixel-row--head" role="row">
                                            <span role="columnheader">画幅</span>
                                            <span role="columnheader">宽</span>
                                            <span role="columnheader">高</span>
                                            <span className="image-size-pixel-row-action" role="columnheader" aria-hidden />
                                        </div>
                                        {items.map((item) => (
                                            <div key={item.ratio} className="image-size-pixel-row" role="row">
                                                <span className="image-size-pixel-ratio" role="rowheader">
                                                    {item.ratio}
                                                </span>
                                                <InputNumber
                                                    className="image-size-pixel-input"
                                                    controls={false}
                                                    min={1}
                                                    precision={0}
                                                    value={item.width || null}
                                                    disabled={disabled}
                                                    aria-label={`${grouped ? tier.toUpperCase() + " " : ""}${item.ratio} 宽度像素`}
                                                    onChange={(value) => editDimensions(tier as ImageResolutionTier, item.ratio, "width", value)}
                                                />
                                                <InputNumber
                                                    className="image-size-pixel-input"
                                                    controls={false}
                                                    min={1}
                                                    precision={0}
                                                    value={item.height || null}
                                                    disabled={disabled}
                                                    aria-label={`${grouped ? tier.toUpperCase() + " " : ""}${item.ratio} 高度像素`}
                                                    onChange={(value) => editDimensions(tier as ImageResolutionTier, item.ratio, "height", value)}
                                                />
                                                <button
                                                    type="button"
                                                    className="image-size-pixel-remove"
                                                    disabled={disabled}
                                                    aria-label={`移除 ${item.ratio}`}
                                                    onClick={() => update(tier as ImageResolutionTier, items.filter((row) => row.ratio !== item.ratio).map((row) => row.ratio))}
                                                >
                                                    <X size={14} aria-hidden />
                                                </button>
                                            </div>
                                        ))}
                                    </div>
                                </div>
                            ) : (
                                <p className="image-size-hint image-size-hint--inline">尚未勾选画幅，可点「选择常用比例」快速开始。</p>
                            )}
                            {allowCustomRatio ? (
                                <div className="image-size-field image-size-field--add image-size-preset-add">
                                    <div className="image-size-field-label">自定义</div>
                                    <div className="image-size-preset-add-controls">
                                    <Input
                                        aria-invalid={Boolean(errors[tier as ImageResolutionTier])}
                                        disabled={disabled}
                                        placeholder="其他比例，如 17:11"
                                        value={drafts[tier as ImageResolutionTier] || ""}
                                        onChange={(event) => {
                                            setDrafts((current) => ({ ...current, [tier]: event.target.value }));
                                            setErrors((current) => ({ ...current, [tier]: "" }));
                                        }}
                                        onPressEnter={(event) => {
                                            event.preventDefault();
                                            event.stopPropagation();
                                            addRatio(tier as ImageResolutionTier);
                                        }}
                                    />
                                    <Button disabled={disabled || !drafts[tier as ImageResolutionTier]?.trim()} icon={<Plus size={14} />} onClick={() => addRatio(tier as ImageResolutionTier)} aria-label={`添加 ${tier} 比例`}>
                                        添加
                                    </Button>
                                    </div>
                                </div>
                            ) : null}
                            {errors[tier as ImageResolutionTier] ? (
                                <p role="alert" className="image-size-error">
                                    {errors[tier as ImageResolutionTier]}
                                </p>
                            ) : null}
                        </div>
                    </section>
                );
            })}
        </section>
    );
    return (
        <div className="image-size-presets-editor">
            <div className="image-size-defaults">
                <div className="image-size-defaults-heading">
                    <strong>默认输出</strong>
                    <span>{tierPresets.length ? `${defaultTier?.toUpperCase()} 档位的初始画幅` : "用户选择模型时的初始尺寸"}</span>
                </div>
                <div className="image-size-default-options" role="group" aria-label="默认输出">
                    {onClearDefault ? (
                        <button type="button" disabled={disabled} aria-pressed={defaultSize === undefined} onClick={onClearDefault}>
                            跟随模型默认
                        </button>
                    ) : null}
                    {options.map((value) => {
                        const preset = presets.find((item) => presetValue(item) === value);
                        const label = value === "auto" ? "自动" : preset && profile.size.parameter === "size" ? `${grouped ? preset.tier.toUpperCase() + " · " : ""}${preset.ratio}` : value;
                        return (
                            <button key={value} type="button" disabled={disabled} aria-pressed={defaultSize === value} title={value} onClick={() => onChange({ ...profile.size, default: value })}>
                                {label}
                            </button>
                        );
                    })}
                </div>
            </div>
            {mappings}
        </div>
    );
}