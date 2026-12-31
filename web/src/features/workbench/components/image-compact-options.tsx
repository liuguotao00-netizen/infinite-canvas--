import { useMemo } from "react";

import { imageQualityLabel } from "@/shared/components/workbench/image-settings-shared";
import { coalesceImageSettingsChange } from "@/shared/components/workbench/image-profile-controls";
import { CompactOptionSelect, type CompactOption } from "./compact-option-select";
import { AspectParamIcon, CountParamIcon, ResolutionParamIcon } from "./workbench-compact-param-icons";
import { catalogHasPricedSelector, catalogPriceTiersForModel } from "@/shared/lib/catalog-capability";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import {
    imageDeclaredSizePresets,
    imagePresetValue,
    imageQualityForSelection,
    imageQualityForTier,
    imageResolutionTiers,
    imageResolutionUsesQuality,
    imageSizePresets,
    imageTierAvailable,
} from "@/shared/lib/image-size-presets";
import type { ImageParameterValue, ImageResolutionOption, ImageResolutionTier } from "@/shared/types/image-capability";
import { preserveImageSettings } from "@/shared/lib/media-settings";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";

export function ImageCompactOptions({
    config,
    model,
    updateConfig,
    maxCount = 10,
}: {
    config: AiConfig;
    model: string;
    updateConfig: <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
    maxCount?: number;
}) {
    const resolvedConfig = useMemo(() => withPreservedImageConfig(config), [config]);
    const profile = mergedImageCapabilityConfig(resolvedConfig, model);
    const handleImageSettingsChange = useMemo(() => coalesceImageSettingsChange((key, value) => updateConfig(key, value)), [updateConfig]);

    if (!profile) return null;
    const protocol = catalogModelProtocol(resolvedConfig, model, resolvedConfig.imageChannelId) || undefined;
    const normalized = preserveImageSettings(profile, imageSettingsFromAiConfig(resolvedConfig), protocol);
    const updateParameters = (patch: Record<string, ImageParameterValue>) =>
        updateConfig("imageParameters", { ...(resolvedConfig.imageParameters || {}), ...patch });
    const tiers = catalogPriceTiersForModel(resolvedConfig, model, resolvedConfig.imageChannelId);
    const priced = (selector: Record<string, string | number | undefined>) => !tiers.length || catalogHasPricedSelector(tiers, selector);

    const declaredPresets = imageDeclaredSizePresets(profile);
    const presets = (declaredPresets.length ? declaredPresets : imageSizePresets(profile)).filter((preset) => imageTierAvailable(profile, preset.tier));
    const ungrouped = Boolean(profile.parameters && !profile.resolution.supported);
    const rawTiers = ungrouped ? [...new Set(imageSizePresets(profile).map((preset) => preset.tier))] : imageResolutionTiers(profile);
    const tierValues = (declaredPresets.length ? rawTiers.map((value) => String(value).trim().toLowerCase()) : rawTiers).map((value) => String(value).toLowerCase()) as ImageResolutionTier[];
    const visibleTiers = [...new Set(tierValues)].filter((tier) => presets.some((preset) => String(preset.tier).toLowerCase() === tier));
    const sizeValue = normalized.size || "auto";
    const qualityValue = normalized.quality || profile.quality.default || "auto";
    const resolutionValue = normalized.imageResolution || "";
    const activePreset = presets.find((preset) => imagePresetValue(profile, preset) === sizeValue && (profile.size.parameter !== "aspect_ratio" || !resolutionValue || String(preset.tier).toLowerCase() === resolutionValue.toLowerCase()));
    const qualityTier = imageResolutionUsesQuality(profile) ? visibleTiers.find((tier) => imageQualityForTier(profile, tier) === qualityValue) : undefined;
    const currentTier = activePreset
        ? String(activePreset.tier).toLowerCase()
        : (resolutionValue && visibleTiers.includes(resolutionValue.toLowerCase() as ImageResolutionTier) ? resolutionValue.toLowerCase() : undefined) ||
          qualityTier ||
          visibleTiers[0] ||
          tierValues[0] ||
          "";
    const tierPresets = presets.filter((preset) => String(preset.tier).toLowerCase() === currentTier);
    const ratioCandidates = tierPresets.length ? tierPresets : presets;
    const currentRatio = activePreset?.ratio || (sizeValue === "auto" ? "auto" : ratioCandidates.some((preset) => preset.ratio === sizeValue) ? sizeValue : sizeValue);

    const applyPreset = (preset: ImageResolutionOption) => {
        const nextSize = imagePresetValue(profile, preset);
        const nextQuality = profile.resolution.supported ? undefined : profile.size.parameter === "aspect_ratio" ? imageQualityForSelection(profile, preset.tier as ImageResolutionTier) : undefined;
        const nextResolution = profile.resolution.supported ? profile.resolution.values.find((value) => value.toLowerCase() === String(preset.tier).toLowerCase()) || String(preset.tier) : undefined;
        handleImageSettingsChange("size", nextSize);
        if (nextQuality) handleImageSettingsChange("quality", nextQuality);
        if (nextResolution) {
            handleImageSettingsChange("imageResolution", nextResolution);
            updateParameters({ imageResolution: nextResolution });
        }
    };

    const resolutionOptions: CompactOption[] = [];
    if (profile.resolution.supported && profile.resolution.values.length) {
        for (const value of profile.resolution.values) {
            resolutionOptions.push({
                value,
                label: value.toUpperCase(),
                disabled: !priced({ imageResolution: value, resolution: value }),
            });
        }
    } else if (visibleTiers.length && (profile.size.parameter === "size" || !profile.quality.supported || imageResolutionUsesQuality(profile))) {
        for (const tier of visibleTiers) {
            const tierQuality = imageResolutionUsesQuality(profile) ? imageQualityForTier(profile, tier) : undefined;
            resolutionOptions.push({
                value: tier,
                label: tier.toUpperCase(),
                disabled: !priced({
                    resolution: tier,
                    imageResolution: tier,
                    ...(tierQuality ? { quality: tierQuality } : {}),
                }),
            });
        }
    }
    const currentResolution = resolutionOptions.find((item) => item.value.toLowerCase() === (resolutionValue || currentTier).toLowerCase())?.value || resolutionOptions[0]?.value || "";

    const ratioOptions: CompactOption[] = [];
    if (profile.size.parameter !== "none") {
        if (sizeValue === "auto" || profile.size.values.includes("auto")) {
            ratioOptions.push({ value: "auto", label: "自动", disabled: !priced({ size: "auto" }) });
        }
        const seen = new Set<string>();
        for (const preset of ratioCandidates) {
            if (seen.has(preset.ratio)) continue;
            seen.add(preset.ratio);
            const encodedSize = imagePresetValue(profile, preset);
            ratioOptions.push({
                value: preset.ratio,
                label: preset.ratio,
                disabled: !priced({
                    size: encodedSize,
                    ...(resolutionValue ? { imageResolution: resolutionValue } : {}),
                }),
            });
        }
        if (sizeValue !== "auto" && currentRatio && !seen.has(currentRatio)) {
            ratioOptions.push({ value: currentRatio, label: currentRatio });
        }
    }
    const currentRatioValue = ratioOptions.find((item) => item.value === currentRatio)?.value || ratioOptions[0]?.value || "";

    const qualityOptions: CompactOption[] = profile.quality.values.map((value) => ({
        value,
        label: imageQualityLabel(value),
        disabled: !priced({ quality: value, size: sizeValue }),
    }));
    const effectiveMaxCount = Math.min(maxCount, Math.max(1, profile.maxOutputs || 1));
    const count = Math.max(1, Math.min(effectiveMaxCount, Math.floor(Number(normalized.count || config.count || 1)) || 1));
    const countOptions: CompactOption[] = effectiveMaxCount > 1 ? Array.from({ length: effectiveMaxCount }, (_, index) => ({ value: String(index + 1), label: `${index + 1}个` })) : [];
    return (
        <>
            {countOptions.length ? (
                <CompactOptionSelect labelIcon={<CountParamIcon />} title="生成张数" value={String(count)} options={countOptions} onChange={(value) => handleImageSettingsChange("count", value)} />
            ) : null}
            {resolutionOptions.length ? (
                <CompactOptionSelect
                    labelIcon={<ResolutionParamIcon />}
                    title="分辨率"
                    value={currentResolution}
                    options={resolutionOptions}
                    onChange={(value) => {
                        const selected = ratioCandidates.find((preset) => String(preset.tier).toLowerCase() === value.toLowerCase() && (!activePreset || preset.ratio === activePreset.ratio)) ||
                            presets.find((preset) => String(preset.tier).toLowerCase() === value.toLowerCase() && (!activePreset || preset.ratio === activePreset.ratio)) ||
                            presets.find((preset) => String(preset.tier).toLowerCase() === value.toLowerCase());
                        if (selected && profile.size.parameter !== "none") applyPreset(selected);
                        else {
                            handleImageSettingsChange("imageResolution", value);
                            updateParameters({ imageResolution: value });
                        }
                    }}
                />
            ) : null}
            {ratioOptions.length ? (
                <CompactOptionSelect
                    labelIcon={<AspectParamIcon />}
                    title="画幅"
                    value={currentRatioValue}
                    options={ratioOptions}
                    onChange={(value) => {
                        if (value === "auto") {
                            handleImageSettingsChange("size", "auto");
                            return;
                        }
                        const selected = ratioCandidates.find((preset) => preset.ratio === value) || presets.find((preset) => preset.ratio === value);
                        if (selected) applyPreset(selected);
                        else handleImageSettingsChange("size", value);
                    }}
                />
            ) : null}
            {profile.quality.supported && profile.quality.values.length && !imageResolutionUsesQuality(profile) ? (
                <CompactOptionSelect
                    {...(profile.quality.values.some((value) => /^[1-4]k$/i.test(value))
                        ? { labelIcon: <ResolutionParamIcon />, title: "分辨率" }
                        : { label: "质量", title: "质量" })}
                    value={qualityOptions.find((item) => item.value.toLowerCase() === qualityValue.toLowerCase())?.value || qualityOptions[0].value}
                    options={qualityOptions}
                    onChange={(value) => handleImageSettingsChange("quality", value)}
                />
            ) : null}
        </>
    );
}
