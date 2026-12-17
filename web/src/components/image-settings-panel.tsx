"use client";

import { type ReactNode } from "react";
import { ConfigProvider } from "antd";

import { ImageProfileControls } from "@/components/image-profile-controls";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/lib/image-config-preserve";
import { parseImageParameters } from "@/lib/image-parameters";
import { buildImageResolutionOptions, formatImageResolutionSize } from "@/lib/image-resolution-tiers";
import { mergedImageCapabilityConfig } from "@/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/stores/use-config-store";
import { type CanvasTheme } from "@/lib/canvas-theme";

type ImageSettingsPanelProps = {
    config: AiConfig;
    onConfigChange: (key: "quality" | "size" | "count" | "imageResolution", value: string) => void;
    onImageParametersChange?: (value: Record<string, string>) => void;
    onOutputFormatChange?: (format: string) => void;
    theme: CanvasTheme;
    showTitle?: boolean;
    showSize?: boolean;
    showCount?: boolean;
    className?: string;
    maxCount?: number;
    countLimit?: number;
};

const MISSING_PROFILE_MESSAGE = "当前模型未配置图片能力，请在模型管理中配置 capabilityConfig / 生成参数后再使用。";

export function ImageSettingsPanel({
    config,
    onConfigChange,
    onImageParametersChange,
    onOutputFormatChange,
    theme,
    showTitle = true,
    showSize = true,
    showCount = true,
    className = "w-[320px] space-y-4 rounded-2xl px-1 py-0.5",
    maxCount = 15,
    countLimit,
}: ImageSettingsPanelProps) {
    const model = config.imageModel || config.model;
    const profile = mergedImageCapabilityConfig(config, model);
    if (!profile) {
        return (
            <ImageSettingsTheme theme={theme}>
                <div className={className} style={{ color: theme.node.text }}>
                    {showTitle ? <div className="text-lg font-semibold">图片设置</div> : null}
                    <div className="text-sm opacity-70">{MISSING_PROFILE_MESSAGE}</div>
                </div>
            </ImageSettingsTheme>
        );
    }

    const resolved = withPreservedImageConfig(config);
    const handleCatalogChange = (key: "size" | "quality" | "imageResolution" | "transparentBackground" | "count" | "imageParameters", value: string) => {
        if (key === "imageParameters") {
            const parsed = parseImageParameters(value);
            const record: Record<string, string> = {};
            for (const [name, raw] of Object.entries(parsed)) record[name] = String(raw);
            onImageParametersChange?.({ ...record });
            return;
        }
        if (key === "transparentBackground") {
            onImageParametersChange?.({ ...(resolved.imageParameters || {}), transparentBackground: value });
            return;
        }
        if (key === "imageResolution") {
            onConfigChange("imageResolution", value);
            onImageParametersChange?.({ ...(resolved.imageParameters || {}), imageResolution: value });
            return;
        }
        onConfigChange(key, value);
    };

    const protocol = catalogModelProtocol(config, model, config.imageChannelId);
    return (
        <ImageProfileControls
            profile={profile}
            config={imageSettingsFromAiConfig(resolved)}
            sourceConfig={config}
            protocol={protocol || undefined}
            onConfigChange={handleCatalogChange}
            onOutputFormatChange={onOutputFormatChange}
            theme={theme}
            showTitle={showTitle}
            showSize={showSize}
            showCount={showCount}
            className={className}
            maxCount={maxCount}
            countLimit={countLimit}
        />
    );
}

export function ImageSettingsTheme({ theme, children }: { theme: CanvasTheme; children: ReactNode }) {
    return (
        <ConfigProvider
            theme={{
                token: { colorBgContainer: theme.toolbar.panel, colorBgElevated: theme.toolbar.panel, colorBorder: theme.node.stroke, colorPrimary: theme.node.activeStroke, colorText: theme.node.text, colorTextLightSolid: theme.node.panel, zIndexPopupBase: 1250 },
                components: {
                    Button: { defaultBg: theme.toolbar.panel, defaultBorderColor: theme.node.stroke, defaultColor: theme.node.text },
                    Slider: { railBg: theme.node.stroke, railHoverBg: theme.node.stroke, trackBg: theme.node.activeStroke, trackHoverBg: theme.node.activeStroke, handleColor: theme.node.text, handleActiveColor: theme.node.text },
                },
            }}
        >
            {children}
        </ConfigProvider>
    );
}

export function imageQualityLabel(value: string) {
    return ({ auto: "自动", high: "高 · 4K", medium: "中 · 2K", low: "低 · 1K" } as Record<string, string>)[value] || value;
}

export function imageSizeLabel(size: string) {
    if (!size || size === "auto") return "自动";
    const formatted = formatImageResolutionSize(size, buildImageResolutionOptions([size]));
    return formatted !== size ? formatted : size;
}

export function imageFormatLabel(format: string) {
    const map: Record<string, string> = { png: "PNG", jpeg: "JPEG", webp: "WebP", gif: "GIF", svg: "SVG" };
    return map[format] || format;
}