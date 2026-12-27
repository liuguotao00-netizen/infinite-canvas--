import { Button, Input, InputNumber, Tooltip } from "antd";
import { Copy, Plus, Star, Trash2, X } from "lucide-react";
import { useId, useState } from "react";

import type { ImageCapabilityConfig, ImageResolutionOption, ImageResolutionTier } from "@/shared/types/image-capability";
import { validateImageSize } from "@/shared/lib/image-size-validation";
import {
    DEFAULT_IMAGE_RATIOS,
    IMAGE_RATIOS,
    IMAGE_RESOLUTIONS as STANDARD_IMAGE_RESOLUTIONS,
    imagePresetForRatio,
    imageResolutionUsesQuality,
    imageSizeConfigWithPresets,
    imageSizePresets,
    imageTierAvailable,
} from "@/shared/lib/image-size-presets";

import "./admin-image-size.css";

/** 按真实比例绘制 16×16 微缩矩形框，直观区分横图、竖图、方图与超宽画幅。 */
function RatioFrameIcon({ ratio }: { ratio: string }) {
    const [rawW, rawH] = ratio.split(/[:：]/).map(Number);
    let boxW = 12;
    let boxH = 12;
    if (Number.isFinite(rawW) && Number.isFinite(rawH) && rawW > 0 && rawH > 0) {
        const aspect = rawW / rawH;
        if (aspect >= 1) {
            boxW = 14;
            boxH = Math.max(5, Math.round(14 / Math.min(aspect, 2.8)));
        } else {
            boxH = 14;
            boxW = Math.max(5, Math.round(14 * Math.max(aspect, 1 / 2.8)));
        }
    }
    return (
        <span className="image-size-ratio-frame" aria-hidden>
            <span className="image-size-ratio-frame-box" style={{ width: `${boxW}px`, height: `${boxH}px` }} />
        </span>
    );
}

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
    profile: ImageCapabilityConfig;
    disabled?: boolean;
    onChange: (size: ImageCapabilityConfig["size"]) => void;
    onClearDefault?: () => void;
    tiers?: string[];
    ratios?: string[];
    allowCustomRatio?: boolean;
    grouped?: boolean;
    defaultPresets?: ImageResolutionOption[];
}) {
    const presets = imageSizePresets(profile);
    // 管理端未显式传入 tiers 时始终保留全部标准分辨率档位（1K/2K/4K）并合并已有档位，
    // 避免前台筛选函数 imageResolutionTiers 在某档位刚勾选画幅后把其余未配置档位过滤隐藏。
    const editableTiers = tiers
        ? tiers
        : [
              ...new Set([
                  ...STANDARD_IMAGE_RESOLUTIONS,
                  ...presets.map((preset) => preset.tier).filter(Boolean),
                  ...(profile.resolution.supported ? profile.resolution.values.filter((value) => value && value !== "auto") : []),
              ]),
          ];
    const presetValue = (preset: ImageResolutionOption) => (profile.size.parameter === "aspect_ratio" ? preset.ratio : preset.size);
    const defaultOptions = profile.size.values.length ? profile.size.values : [...new Set(presets.map(presetValue).filter(Boolean))];
    const defaultTier = grouped && profile.resolution.supported && editableTiers.includes(profile.resolution.default) ? profile.resolution.default : undefined;
    const tierPresets = defaultTier ? presets.filter((preset) => preset.tier === defaultTier) : [];
    const allMapped = new Set(presets.map(presetValue));
    const tierValues = new Set(tierPresets.map(presetValue));
    const options = tierValues.size ? defaultOptions.filter((value) => value === profile.size.default || !allMapped.has(value) || tierValues.has(value)) : defaultOptions;
    const defaultSize = profile.parameters ? profile.parameters.find((field) => field.name === "size")?.default : profile.size.default;
    const id = useId();
    const initialTier = defaultTier ?? editableTiers.find((tier) => presets.some((preset) => preset.tier === tier)) ?? editableTiers[0] ?? "";
    const [selectedTier, setSelectedTier] = useState<string>(initialTier);
    const activeTier = editableTiers.includes(selectedTier) ? selectedTier : (editableTiers[0] ?? "");
    const [drafts, setDrafts] = useState<Partial<Record<ImageResolutionTier, string>>>({});
    const [dimDrafts, setDimDrafts] = useState<Record<string, { width?: number | null; height?: number | null }>>({});
    const [errors, setErrors] = useState<Partial<Record<ImageResolutionTier, string>>>({});

    const dimKey = (tier: string, ratio: string) => `${tier}::${ratio}`;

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

    /** 将当前 K 档位已勾选的比例同步到其余 K 档位：目标档位已有自定义像素保持不动，缺失比例按目标档位推荐像素补齐。 */
    const syncRatiosToOtherTiers = (sourceTier: string, sourceRatios: string[]) => {
        if (disabled || !sourceRatios.length) return;
        const targetTiers = editableTiers.filter((tier) => tier !== sourceTier);
        if (!targetTiers.length) return;
        const nextPresets = [...presets];
        for (const targetTier of targetTiers) {
            for (const ratio of sourceRatios) {
                const exists = nextPresets.some((preset) => preset.tier === targetTier && preset.ratio === ratio);
                if (!exists) {
                    nextPresets.push(candidate(targetTier, ratio));
                }
            }
        }
        onChange(imageSizeConfigWithPresets(profile, nextPresets));
    };

    const updateDimensionDraft = (tier: ImageResolutionTier, ratio: string, field: "width" | "height", rawValue: number | null) => {
        if (disabled) return;
        const key = dimKey(tier, ratio);
        setDimDrafts((current) => ({
            ...current,
            [key]: {
                ...current[key],
                [field]: rawValue,
            },
        }));
        setErrors((current) => (current[tier] ? { ...current, [tier]: "" } : current));
    };

    const commitDimensions = (tier: ImageResolutionTier, ratio: string, field: "width" | "height") => {
        if (disabled) return;
        const key = dimKey(tier, ratio);
        const draft = dimDrafts[key];
        if (!draft || !(field in draft)) return;
        const selected = presets.find((preset) => preset.tier === tier && preset.ratio === ratio);
        if (!selected) return;
        const rawWidth = "width" in draft ? draft.width : selected.width;
        const rawHeight = "height" in draft ? draft.height : selected.height;
        const width = rawWidth == null ? NaN : Math.round(rawWidth);
        const height = rawHeight == null ? NaN : Math.round(rawHeight);
        if (!Number.isInteger(width) || width <= 0 || !Number.isInteger(height) || height <= 0) {
            setErrors((current) => ({ ...current, [tier]: "请输入正整数像素" }));
            return;
        }
        try {
            validateImageSize(width, height, !profile.parameters);
            const next = presets.map((preset) => (preset === selected ? { ...preset, width, height, size: `${width}x${height}` } : preset));
            onChange(imageSizeConfigWithPresets(profile, next));
            setDimDrafts((current) => {
                const nextDrafts = { ...current };
                delete nextDrafts[key];
                return nextDrafts;
            });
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

    const visibleTiers = grouped && editableTiers.length > 1 ? (activeTier ? [activeTier] : []) : editableTiers;
    const mappings = (
        <section className="image-size-mappings" aria-labelledby={`${id}-mappings-title`}>
            <header className="image-size-mappings-heading" id={`${id}-mappings-title`}>
                <strong>配置画幅与精确像素</strong>
                <span>{presets.length} 项映射 · 点击卡片启用并直接修改宽高</span>
            </header>
            {grouped && editableTiers.length > 1 ? (
                <div className="image-size-tier-tabs" role="tablist" aria-label="选择分辨率档位">
                    {editableTiers.map((tier) => {
                        const count = presets.filter((preset) => preset.tier === tier).length;
                        const hasIncomplete = presets.some((preset) => preset.tier === tier && (!preset.width || !preset.height || !preset.size));
                        const isActive = tier === activeTier;
                        return (
                            <button
                                key={tier}
                                type="button"
                                role="tab"
                                id={`${id}-tab-${tier}`}
                                aria-selected={isActive}
                                aria-controls={`${id}-panel-${tier}`}
                                className={`image-size-tier-tab${isActive ? " is-active" : ""}${count > 0 ? " is-configured" : ""}`}
                                onClick={() => setSelectedTier(tier)}
                            >
                                <span className="image-size-tier-tab-label">{tier.toUpperCase()}</span>
                                <span className="image-size-tier-tab-meta">{count ? `${count} 项` : "未启用"}</span>
                                {hasIncomplete ? <span className="image-size-tier-tab-dot" aria-label="存在未填像素" /> : null}
                            </button>
                        );
                    })}
                </div>
            ) : null}
            {visibleTiers.map((tier) => {
                const items = presets.filter((preset) => preset.tier === tier);
                const ratios = [...new Set([...(allowedRatios ?? IMAGE_RATIOS), ...items.map((item) => item.ratio)])];
                const commonRatios = DEFAULT_IMAGE_RATIOS.filter((ratio) => ratios.includes(ratio));
                const missingCommonRatios = commonRatios.filter((ratio) => !items.some((item) => item.ratio === ratio));
                return (
                    <section
                        key={tier}
                        id={grouped && editableTiers.length > 1 ? `${id}-panel-${tier}` : undefined}
                        role={grouped && editableTiers.length > 1 ? "tabpanel" : undefined}
                        aria-labelledby={grouped ? (editableTiers.length > 1 ? `${id}-tab-${tier}` : `${id}-${tier}-title`) : undefined}
                        className={`image-size-preset-group${grouped ? "" : " is-ungrouped"}`}
                    >
                        {grouped ? (
                            <header className="image-size-tier-bar">
                                <div className="image-size-tier-bar-title" id={`${id}-${tier}-title`}>
                                    <strong>{tier.toUpperCase()}</strong>
                                    <span>{items.length ? `已启用 ${items.length} / ${ratios.length} 个画幅` : "未启用"}</span>
                                </div>
                                <div className="image-size-tier-bar-actions">
                                    {missingCommonRatios.length ? (
                                        <Button
                                            size="small"
                                            disabled={disabled}
                                            onClick={() => update(tier as ImageResolutionTier, [...items.map((item) => item.ratio), ...missingCommonRatios])}
                                        >
                                            选择常用比例
                                        </Button>
                                    ) : null}
                                    {editableTiers.length > 1 && items.length ? (
                                        <Tooltip title="把当前档位勾选的比例同步补齐到其他 K 档位（自动换算推荐像素，不覆盖已配置项）">
                                            <Button
                                                size="small"
                                                icon={<Copy size={12} />}
                                                disabled={disabled}
                                                onClick={() => syncRatiosToOtherTiers(tier, items.map((item) => item.ratio))}
                                            >
                                                同步到其他 K
                                            </Button>
                                        </Tooltip>
                                    ) : null}
                                    {items.length ? (
                                        <Button
                                            size="small"
                                            type="text"
                                            icon={<Trash2 size={12} />}
                                            disabled={disabled}
                                            onClick={() => update(tier as ImageResolutionTier, [])}
                                        >
                                            清空本档
                                        </Button>
                                    ) : null}
                                </div>
                            </header>
                        ) : null}
                        <div className="image-size-preset-body">
                            {items.some((item) => !item.width || !item.height || !item.size) ? (
                                <p role="alert" className="image-size-error">
                                    请填写所选比例的宽度和高度，完成像素尺寸配置后再保存。
                                </p>
                            ) : null}
                            {imageResolutionUsesQuality(profile) && !imageTierAvailable(profile, tier) ? (
                                <p className="image-size-hint">需先配置此档位对应的质量值，用户端才会开放。</p>
                            ) : null}
                            <div className="image-size-card-grid" role="group" aria-label={grouped ? `${tier.toUpperCase()} 画幅与精确像素` : "画幅与精确像素"}>
                                {ratios.map((ratio) => {
                                    const selected = items.find((item) => item.ratio === ratio);
                                    if (!selected) {
                                        const preview = candidate(tier, ratio);
                                        return (
                                            <button
                                                key={ratio}
                                                type="button"
                                                disabled={disabled}
                                                aria-pressed={false}
                                                className="image-size-ratio-card"
                                                onClick={() => update(tier as ImageResolutionTier, [...items.map((item) => item.ratio), ratio])}
                                            >
                                                <div className="image-size-ratio-card-head">
                                                    <span className="image-size-ratio-card-title">
                                                        <RatioFrameIcon ratio={ratio} />
                                                        <strong>{ratio}</strong>
                                                    </span>
                                                    <span className="image-size-ratio-card-enable">
                                                        <Plus size={12} aria-hidden />
                                                        启用
                                                    </span>
                                                </div>
                                                <div className="image-size-ratio-card-preview">
                                                    {preview.width && preview.height ? `${preview.width} × ${preview.height}` : "点击配置像素"}
                                                </div>
                                            </button>
                                        );
                                    }
                                    const valueForDefault = presetValue(selected);
                                    const isDefault = Boolean(valueForDefault) && defaultSize === valueForDefault && (!defaultTier || defaultTier === tier);
                                    const canSetDefault = Boolean(valueForDefault) && (!defaultTier || defaultTier === tier);
                                    const incomplete = !selected.width || !selected.height || !selected.size;
                                    return (
                                        <div
                                            key={ratio}
                                            className={`image-size-ratio-card is-selected${incomplete ? " is-incomplete" : ""}`}
                                        >
                                            <div className="image-size-ratio-card-head">
                                                <span className="image-size-ratio-card-title">
                                                    <RatioFrameIcon ratio={ratio} />
                                                    <strong>{ratio}</strong>
                                                </span>
                                                <div className="image-size-ratio-card-tools">
                                                    {canSetDefault ? (
                                                        <button
                                                            type="button"
                                                            disabled={disabled}
                                                            aria-pressed={isDefault}
                                                            aria-label={isDefault ? `${ratio} 已是默认输出` : `将 ${ratio} 设为默认输出`}
                                                            title={isDefault ? "当前默认输出" : "设为默认输出"}
                                                            className={`image-size-card-icon-btn${isDefault ? " is-star-active" : ""}`}
                                                            onClick={() => onChange({ ...profile.size, default: valueForDefault })}
                                                        >
                                                            <Star size={12} fill={isDefault ? "currentColor" : "none"} aria-hidden />
                                                        </button>
                                                    ) : null}
                                                    <button
                                                        type="button"
                                                        disabled={disabled}
                                                        aria-label={`移除 ${ratio}`}
                                                        title={`移除 ${ratio}`}
                                                        className="image-size-card-icon-btn"
                                                        onClick={() => update(tier as ImageResolutionTier, items.filter((row) => row.ratio !== ratio).map((row) => row.ratio))}
                                                    >
                                                        <X size={13} aria-hidden />
                                                    </button>
                                                </div>
                                            </div>
                                            <div className="image-size-ratio-card-dims">
                                                {(() => {
                                                    const key = dimKey(tier, ratio);
                                                    const draft = dimDrafts[key];
                                                    const widthValue = draft && "width" in draft ? (draft.width ?? null) : selected.width || null;
                                                    const heightValue = draft && "height" in draft ? (draft.height ?? null) : selected.height || null;
                                                    return (
                                                        <>
                                                            <InputNumber
                                                                size="small"
                                                                className="image-size-pixel-input"
                                                                controls={false}
                                                                min={1}
                                                                precision={0}
                                                                placeholder="宽"
                                                                value={widthValue}
                                                                disabled={disabled}
                                                                aria-label={`${grouped ? tier.toUpperCase() + " " : ""}${ratio} 宽度像素`}
                                                                onChange={(value) => updateDimensionDraft(tier as ImageResolutionTier, ratio, "width", value)}
                                                                onBlur={() => commitDimensions(tier as ImageResolutionTier, ratio, "width")}
                                                                onPressEnter={() => commitDimensions(tier as ImageResolutionTier, ratio, "width")}
                                                            />
                                                            <span className="image-size-dim-sep" aria-hidden>
                                                                ×
                                                            </span>
                                                            <InputNumber
                                                                size="small"
                                                                className="image-size-pixel-input"
                                                                controls={false}
                                                                min={1}
                                                                precision={0}
                                                                placeholder="高"
                                                                value={heightValue}
                                                                disabled={disabled}
                                                                aria-label={`${grouped ? tier.toUpperCase() + " " : ""}${ratio} 高度像素`}
                                                                onChange={(value) => updateDimensionDraft(tier as ImageResolutionTier, ratio, "height", value)}
                                                                onBlur={() => commitDimensions(tier as ImageResolutionTier, ratio, "height")}
                                                                onPressEnter={() => commitDimensions(tier as ImageResolutionTier, ratio, "height")}
                                                            />
                                                        </>
                                                    );
                                                })()}
                                            </div>
                                        </div>
                                    );
                                })}
                            </div>
                            {allowCustomRatio ? (
                                <div className="image-size-field image-size-field--add image-size-preset-add">
                                    <div className="image-size-field-label">自定义</div>
                                    <div className="image-size-preset-add-controls">
                                        <Input
                                            aria-invalid={Boolean(errors[tier as ImageResolutionTier])}
                                            disabled={disabled}
                                            placeholder="添加其他比例，如 17:11（支持逗号分隔）"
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
                                        <Button
                                            disabled={disabled || !drafts[tier as ImageResolutionTier]?.trim()}
                                            icon={<Plus size={14} />}
                                            onClick={() => addRatio(tier as ImageResolutionTier)}
                                            aria-label={`添加 ${tier} 比例`}
                                        >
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
