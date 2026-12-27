import { useMemo } from "react";

import { WorkbenchPromptSettingRow, WorkbenchPromptSettingsPanel } from "./workbench-prompt-settings";
import { imageSettingsFromAiConfig, withPreservedImageConfig } from "@/shared/lib/image-config-preserve";
import { preserveImageSettings } from "@/shared/lib/media-settings";
import { mergedImageCapabilityConfig } from "@/shared/lib/model-image-selection";
import { catalogModelProtocol, type AiConfig } from "@/shared/lib/model-config-pure";

export function ImagePromptSettings({
    config,
    model,
    updateConfig,
}: {
    config: AiConfig;
    model: string;
    updateConfig: <K extends keyof AiConfig>(key: K, value: AiConfig[K]) => void;
}) {
    const resolvedConfig = useMemo(() => withPreservedImageConfig(config), [config]);
    const profile = mergedImageCapabilityConfig(resolvedConfig, model);
    if (!profile?.transparentBackground.supported) return null;

    const protocol = catalogModelProtocol(resolvedConfig, model, resolvedConfig.imageChannelId) || undefined;
    const normalized = preserveImageSettings(profile, imageSettingsFromAiConfig(resolvedConfig), protocol);
    const transparent = normalized.transparentBackground === "true";

    const updateParameters = (patch: Record<string, string>) =>
        updateConfig("imageParameters", { ...(resolvedConfig.imageParameters || {}), ...patch });

    return (
        <WorkbenchPromptSettingsPanel>
            <WorkbenchPromptSettingRow
                label="背景透明"
                value={transparent ? "true" : "false"}
                options={[
                    { value: "false", label: "关闭" },
                    { value: "true", label: "开启" },
                ]}
                onChange={(value) => updateParameters({ transparentBackground: value })}
            />
        </WorkbenchPromptSettingsPanel>
    );
}