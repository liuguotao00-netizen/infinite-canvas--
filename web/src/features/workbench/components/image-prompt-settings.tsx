import { useMemo } from "react";

import { ImageParameterFields } from "@/shared/components/workbench/image-parameter-fields";
import { ImageOutputFormatSection } from "@/shared/components/workbench/image-profile-controls";
import { ImageSettingsTheme } from "@/shared/components/workbench/image-settings-shared";
import { MediaSettingsNotice } from "@/shared/components/workbench/media-settings-notice";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import { imageHostControls, parseImageParameters } from "@/shared/lib/image-parameters";
import { mediaSettingIssues, preserveImageSettings } from "@/shared/lib/media-settings";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { ImageParameterValue } from "@/shared/types/image-capability";
import { WorkbenchPromptSettingRow, WorkbenchPromptSettingsPanel } from "./workbench-prompt-settings";

/** 生图工作台扩展参数面板：复用共享声明式参数表单、输出格式选择与非法设置提示。 */
export function ImagePromptSettings({
    config,
    model,
    updateConfig,
}: {
    config: AiConfig;
    model: string;
    updateConfig: <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
}) {
    const themeName = useThemeStore((state) => state.theme);
    const theme = canvasThemes[themeName === "light" ? "light" : "dark"];
    const resolvedConfig = useMemo(() => withPreservedImageConfig({ ...config, model, imageModel: model }), [config, model]);
    const profile = mergedImageCapabilityConfig(resolvedConfig, model);
    if (!profile) return null;

    const protocol = catalogModelProtocol(resolvedConfig, model, resolvedConfig.imageChannelId) || undefined;
    const settings = imageSettingsFromAiConfig(resolvedConfig);
    const normalized = preserveImageSettings(profile, settings, protocol);
    const hasDeclaredExtraParams = Boolean(
        profile.parameters?.some(
            (field) =>
                field.enabled !== false &&
                (!imageHostControls.has(field.name) || field.name === "transparentBackground"),
        ),
    );
    const hasLegacyTransparent = !profile.parameters?.length && profile.transparentBackground.supported;
    const hasOutputFormat = Boolean(profile.outputFormat?.supported);
    const hasIssues = mediaSettingIssues(resolvedConfig, "image", model).length > 0;
    if (!hasDeclaredExtraParams && !hasLegacyTransparent && !hasOutputFormat && !hasIssues) return null;

    const updateParameters = (patch: Record<string, ImageParameterValue>) =>
        updateConfig("imageParameters", { ...(resolvedConfig.imageParameters || {}), ...patch });

    const handleFieldChange = (
        key: "size" | "quality" | "imageResolution" | "transparentBackground" | "count" | "imageParameters" | string,
        value: string | Record<string, ImageParameterValue>,
    ) => {
        if (key === "imageParameters") {
            updateConfig("imageParameters", parseImageParameters(value));
            return;
        }
        const text = String(value);
        if (key === "transparentBackground") {
            updateConfig("transparentBackground", text);
            updateParameters({ transparentBackground: text === "true" });
            return;
        }
        if (key === "imageResolution") {
            updateConfig("imageResolution", text);
            updateParameters({ imageResolution: text });
            return;
        }
        if (key === "size" || key === "quality" || key === "count") {
            updateConfig(key, text);
        }
    };

    const transparent = normalized.transparentBackground === "true";

    return (
        <ImageSettingsTheme theme={theme}>
            <WorkbenchPromptSettingsPanel>
                {hasIssues ? (
                    <MediaSettingsNotice config={resolvedConfig} capability="image" onChange={handleFieldChange} />
                ) : null}
                {hasDeclaredExtraParams ? (
                    <ImageParameterFields
                        profile={profile}
                        config={settings}
                        protocol={protocol}
                        showSize={false}
                        showQuality={false}
                        showCount={false}
                        showTransparent
                        onChange={handleFieldChange}
                    />
                ) : hasLegacyTransparent ? (
                    <WorkbenchPromptSettingRow
                        label="背景透明"
                        value={transparent ? "true" : "false"}
                        options={[
                            { value: "false", label: "关闭" },
                            { value: "true", label: "开启" },
                        ]}
                        onChange={(value) => handleFieldChange("transparentBackground", value)}
                    />
                ) : null}
                {hasOutputFormat ? (
                    <ImageOutputFormatSection
                        profile={profile}
                        value={resolvedConfig.imageOutputFormat || ""}
                        theme={theme}
                        onChange={(format) => updateConfig("imageOutputFormat", format)}
                    />
                ) : null}
            </WorkbenchPromptSettingsPanel>
        </ImageSettingsTheme>
    );
}