import { Switch, Tooltip } from "antd";
import { HelpCircle } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";

import { ImageParameterFields } from "@/shared/components/workbench/image-parameter-fields";
import { ImageSizePicker } from "@/shared/components/workbench/image-size-picker";
import { ImageSettingsTheme, imageFormatLabel, imageQualityLabel } from "@/shared/components/workbench/image-settings-shared";
import type { ImageCapabilityConfig, ImageParameterValue } from "@/shared/types/image-capability";
import { catalogHasPricedSelector, catalogPriceTiersForModel } from "@/shared/lib/catalog-capability";
import { imageResolutionUsesQuality } from "@/shared/lib/image-size-presets";
import { MediaSettingsNotice } from "@/shared/components/workbench/media-settings-notice";
import { preserveImageSettings, type ImageSettings } from "@/shared/lib/media-settings";
import { type CanvasTheme } from "@/shared/lib/canvas-theme";
import type { AiConfig } from "@/shared/lib/model-config-pure";

type ProfileChangeKey = "size" | "quality" | "imageResolution" | "transparentBackground" | "count" | "imageParameters";
type ProfileChangeValue = string | Record<string, ImageParameterValue>;

type ImageProfileControlsProps = {
    config: ImageSettings;
    profile: ImageCapabilityConfig;
    protocol?: string;
    sourceConfig: AiConfig;
    onConfigChange: (key: ProfileChangeKey, value: ProfileChangeValue) => void;
    onOutputFormatChange?: (format: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    showQuality?: boolean;
    showTransparent?: boolean;
    showSize?: boolean;
    showCount?: boolean;
    className?: string;
    maxCount?: number;
    countLimit?: number;
    bypassPriceGuard?: boolean;
};

function applyImageSizeSelection(onConfigChange: ImageProfileControlsProps["onConfigChange"], size: string, quality?: string, resolution?: string) {
    onConfigChange("size", size);
    if (quality) onConfigChange("quality", quality);
    if (resolution) onConfigChange("imageResolution", resolution);
}

type ImageSettingsChangeKey = "size" | "quality" | "imageResolution" | "count";

/** 把 applyImageSizeSelection 的连发收成一次 onConfigChange 序列，供工作台 zustand 同一轮提交。 */
export function coalesceImageSettingsChange(onConfigChange: (key: ImageSettingsChangeKey, value: string) => void): (key: ImageSettingsChangeKey, value: string) => void {
    let pending: Partial<Record<ImageSettingsChangeKey, string>> | null = null;
    let scheduled = false;
    const flush = () => {
        scheduled = false;
        const patch = pending;
        pending = null;
        if (!patch) return;
        (["size", "quality", "imageResolution"] as const).forEach((key) => {
            const value = patch[key];
            if (value !== undefined) onConfigChange(key, value);
        });
    };
    return (key, value) => {
        if (key === "size" || key === "quality" || key === "imageResolution") {
            pending = { ...pending, [key]: value };
            if (!scheduled) {
                scheduled = true;
                queueMicrotask(flush);
            }
            return;
        }
        if (pending) flush();
        onConfigChange(key, value);
    };
}

export function ImageProfileControls({
    config,
    profile,
    protocol,
    sourceConfig,
    onConfigChange,
    onOutputFormatChange,
    theme,
    showTitle = true,
    showQuality = true,
    showTransparent = true,
    showSize = true,
    showCount = true,
    className = "w-[320px] space-y-4 rounded-2xl px-1 py-0.5",
    maxCount = 15,
    countLimit,
    bypassPriceGuard = false,
}: ImageProfileControlsProps) {
    const normalized = preserveImageSettings(profile, config, protocol);
    const quality = normalized.quality || "auto";
    const transparentBackground = normalized.transparentBackground === "true";
    const effectiveMaxCount = Math.min(maxCount, countLimit === undefined ? profile.maxOutputs : countLimit);
    const count = countLimit === undefined ? Math.max(1, Math.min(effectiveMaxCount, Number(normalized.count))) : Math.max(1, Math.min(effectiveMaxCount, Math.floor(Number(config.count)) || 1));
    const activeSize = normalized.size || "auto";
    const tiers = catalogPriceTiersForModel(sourceConfig, sourceConfig.imageModel || sourceConfig.model, sourceConfig.imageChannelId);
    const priced = (selector: Record<string, string | number | undefined>) => !tiers.length || catalogHasPricedSelector(tiers, selector);

    if (profile.parameters?.length) {
        return (
            <ImageSettingsTheme theme={theme}>
                <div className={className} style={{ color: theme.node.text }} onMouseDown={(event) => event.stopPropagation()}>
                    {showTitle ? <div className="text-lg font-semibold">图片设置</div> : null}
                    <MediaSettingsNotice config={sourceConfig} capability="image" onChange={(field, value) => onConfigChange(field as ProfileChangeKey, value)} />
                    <ImageParameterFields
                        profile={profile}
                        config={config}
                        protocol={protocol}
                        onChange={onConfigChange}
                        showSize={showSize}
                        showCount={showCount}
                        showQuality={showQuality}
                        showTransparent={showTransparent}
                        countLimit={countLimit}
                    />
                    <ImageOutputFormatSection profile={profile} value={sourceConfig.imageOutputFormat || ""} theme={theme} onChange={onOutputFormatChange} />
                </div>
            </ImageSettingsTheme>
        );
    }

    const activeQualityOptions = profile.quality.values.map((value) => ({ value, label: imageQualityLabel(value) }));

    return (
        <ImageSettingsTheme theme={theme}>
            <div
                className={className}
                style={{ color: theme.node.text }}
                onMouseDown={(event) => {
                    event.stopPropagation();
                    if (event.target instanceof HTMLInputElement) return;
                    if (document.activeElement instanceof HTMLInputElement && event.currentTarget.contains(document.activeElement)) document.activeElement.blur();
                }}
            >
                {showTitle ? <div className="text-lg font-semibold">图片设置</div> : null}
                <MediaSettingsNotice config={sourceConfig} capability="image" onChange={(field, value) => onConfigChange(field as ProfileChangeKey, value)} />
                {showCount && effectiveMaxCount > 1 ? (
                    <div className="space-y-2">
                        <SettingTitle color={theme.node.muted}>生成张数</SettingTitle>
                        <div className="grid grid-cols-4 gap-2">
                            {Array.from({ length: Math.min(3, effectiveMaxCount) }, (_, index) => index + 1).map((value) => (
                                <OptionPill key={value} selected={count === value} theme={theme} onClick={() => onConfigChange("count", String(value))}>
                                    {value}
                                </OptionPill>
                            ))}
                            {effectiveMaxCount >= 4 ? <CountStepperInput value={count} max={effectiveMaxCount} theme={theme} onChange={(value) => onConfigChange("count", String(value))} /> : null}
                        </div>
                    </div>
                ) : null}
                {showTransparent && profile.transparentBackground.supported ? (
                    <div className="flex items-center justify-between gap-3">
                        <SettingTitle color={theme.node.muted} hint="请求模型输出保留 Alpha 通道的 PNG">透明背景</SettingTitle>
                        <span className="flex items-center gap-2" onMouseDown={(event) => event.stopPropagation()}>
                            <Switch size="small" checked={transparentBackground} onChange={(checked) => onConfigChange("transparentBackground", checked ? "true" : "false")} />
                        </span>
                    </div>
                ) : null}
                {showQuality && profile.quality.supported && !imageResolutionUsesQuality(profile) ? (
                    <div className="space-y-2">
                        <SettingTitle color={theme.node.muted}>{isGrokResolutionQuality(profile) ? "分辨率" : "质量"}</SettingTitle>
                        <div className={`grid gap-2 ${activeQualityOptions.length <= 2 ? "grid-cols-2" : "grid-cols-4"}`}>
                            {activeQualityOptions.map((item) => (
                                <OptionPill
                                    key={item.value}
                                    selected={quality === item.value}
                                    disabled={!bypassPriceGuard && !priced({ quality: item.value, size: activeSize })}
                                    theme={theme}
                                    onClick={() => onConfigChange("quality", item.value)}
                                >
                                    {item.label}
                                </OptionPill>
                            ))}
                        </div>
                    </div>
                ) : null}
                {showSize ? (
                    <ImageSizePicker profile={profile} size={activeSize} quality={quality} imageResolution={normalized.imageResolution} onChange={(size, nextQuality, nextResolution) => applyImageSizeSelection(onConfigChange, size, nextQuality, nextResolution)} />
                ) : null}
                <ImageOutputFormatSection profile={profile} value={sourceConfig.imageOutputFormat || ""} theme={theme} onChange={onOutputFormatChange} />
            </div>
        </ImageSettingsTheme>
    );
}

function isGrokResolutionQuality(profile: ImageCapabilityConfig) {
    const values = profile.quality.values.map((item) => item.toLowerCase());
    return values.some((value) => ["1k", "2k", "4k"].includes(value));
}

function CountStepperInput({ value, max, theme, onChange }: { value: number; max: number; theme: CanvasTheme; onChange: (value: number) => void }) {
    const isSelected = value >= 4;
    const [draft, setDraft] = useState(String(value >= 4 ? value : 4));
    useEffect(() => {
        if (value >= 4) setDraft(String(value));
    }, [value]);
    return (
        <div className="col-span-1 flex h-9 items-center gap-1 rounded-xl border px-1" style={{ borderColor: theme.node.stroke, color: theme.node.text }}>
            <button type="button" className="px-2" onClick={() => onChange(Math.max(1, value - 1))}>
                −
            </button>
            <input className="min-w-0 flex-1 bg-transparent text-center text-xs outline-none" value={isSelected ? draft : String(value)} onChange={(e) => setDraft(e.target.value)} onBlur={() => onChange(Math.max(4, Math.min(max, Number(draft) || 4)))} />
            <button type="button" className="px-2" onClick={() => onChange(Math.min(max, value + 1))}>
                +
            </button>
        </div>
    );
}

export function ImageOutputFormatSection({
    profile,
    value,
    theme,
    onChange,
}: {
    profile: ImageCapabilityConfig;
    value: string;
    theme: CanvasTheme;
    onChange?: (format: string) => void;
}) {
    if (!profile.outputFormat?.supported || !onChange) return null;
    const formats = ["", "png", "jpeg", "webp", "gif", "svg"];
    return (
        <div className="space-y-2">
            <SettingTitle color={theme.node.muted}>输出格式</SettingTitle>
            <div className="grid grid-cols-3 gap-2">
                {formats.map((format) => (
                    <OptionPill key={format} selected={value === format} theme={theme} onClick={() => onChange(format)}>
                        {format ? imageFormatLabel(format) : "默认"}
                    </OptionPill>
                ))}
            </div>
        </div>
    );
}

function OptionPill({ selected, disabled = false, theme, onClick, children }: { selected: boolean; disabled?: boolean; theme: CanvasTheme; onClick: () => void; children: ReactNode }) {
    return (
        <button
            type="button"
            disabled={disabled}
            aria-pressed={selected}
            className="image-settings-option-pill rounded-xl border px-3 py-2 text-sm disabled:opacity-40"
            style={{ color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onClick={onClick}
        >
            {children}
        </button>
    );
}

function SettingTitle({ children, color, hint }: { children: ReactNode; color: string; hint?: string }) {
    return (
        <div className="flex min-w-0 items-center gap-1 text-sm opacity-70" style={{ color }}>
            <span>{children}</span>
            {hint ? (
                <Tooltip title={hint} zIndex={1400}>
                    <HelpCircle className="size-3.5 shrink-0 cursor-help opacity-70" aria-label={hint} />
                </Tooltip>
            ) : null}
        </div>
    );
}