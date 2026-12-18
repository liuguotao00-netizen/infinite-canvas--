"use client";

import { ImageProfileControls } from "@/components/image-profile-controls";
import { ImageSettingsTheme, imageFormatLabel, imageQualityLabel, imageSizeLabel } from "@/components/image-settings-shared";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/lib/image-config-preserve";
import { parseImageParameters } from "@/lib/image-parameters";
import { mergedImageCapabilityConfig } from "@/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/stores/use-config-store";
import type { CanvasTheme } from "@/lib/canvas-theme";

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


export { ImageSettingsTheme, imageFormatLabel, imageQualityLabel, imageSizeLabel };
