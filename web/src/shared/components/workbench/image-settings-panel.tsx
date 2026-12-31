import { ImageProfileControls } from "@/shared/components/workbench/image-profile-controls";
import { ImageSettingsTheme, imageQualityLabel, imageSizeLabel } from "@/shared/components/workbench/image-settings-shared";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import { parseImageParameters } from "@/shared/lib/image-parameters";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import type { ImageParameterValue } from "@/shared/types/image-capability";

type ImageSettingsPanelProps = {
    config: AiConfig;
    onConfigChange: (key: "quality" | "size" | "count" | "imageResolution", value: string) => void;
    onImageParametersChange?: (value: Record<string, ImageParameterValue>) => void;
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
    const handleCatalogChange = (
        key: "size" | "quality" | "imageResolution" | "transparentBackground" | "count" | "imageParameters",
        value: string | Record<string, ImageParameterValue>,
    ) => {
        if (key === "imageParameters") {
            const parsed = parseImageParameters(value);
            onImageParametersChange?.({ ...parsed });
            return;
        }
        const text = String(value);
        if (key === "transparentBackground") {
            onImageParametersChange?.({ ...(resolved.imageParameters || {}), transparentBackground: text === "true" });
            return;
        }
        if (key === "imageResolution") {
            onConfigChange("imageResolution", text);
            onImageParametersChange?.({ ...(resolved.imageParameters || {}), imageResolution: text });
            return;
        }
        onConfigChange(key, text);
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


export { ImageSettingsTheme, imageQualityLabel, imageSizeLabel };
