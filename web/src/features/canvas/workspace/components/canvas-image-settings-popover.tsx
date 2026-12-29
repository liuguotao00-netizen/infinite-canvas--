import type { ReactNode } from "react";

import { ImageSettingsPanel, imageQualityLabel, imageSizeLabel } from "@/shared/components/workbench/image-settings-panel";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { preservedImageSettingsView } from "@/shared/lib/image-config-preserve";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { CanvasSettingsPopover, type CanvasSettingsPlacement } from "./canvas-settings-popover";

type CanvasImageSettingsPopoverProps = {
    config: AiConfig;
    onConfigChange: (key: "quality" | "size" | "count" | "imageResolution" | "imageParameters" | keyof AiConfig, value: AiConfig[keyof AiConfig]) => void;
    onMissingConfig?: () => void;
    onOpenChange?: (open: boolean) => void;
    buttonClassName?: string;
    getPopupContainer?: (triggerNode: HTMLElement) => HTMLElement;
    placement?: CanvasSettingsPlacement;
    autoAdjustOverflow?: boolean;
    showSize?: boolean;
    showCount?: boolean;
    buttonIcon?: ReactNode;
    countLimit?: number;
};

/** 画布生图设置弹层：复用统一锚定跟随 `CanvasSettingsPopover`，零独立定位代码。 */
export function CanvasImageSettingsPopover({
    config,
    onConfigChange,
    onOpenChange,
    buttonClassName,
    placement = "topLeft",
    showSize = true,
    showCount = true,
    buttonIcon,
    countLimit,
}: CanvasImageSettingsPopoverProps) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    const view = preservedImageSettingsView(config);
    const profile = view?.profile ?? null;
    const current = view?.current;
    const layerProfile = catalogImageProfile(config, config.imageModel || config.model, config.imageChannelId);
    const layerDecomposition = imageLayerDecomposition(layerProfile);
    const effectiveShowSize =
        showSize &&
        !layerDecomposition &&
        (!profile ||
            profile.size.parameter !== "none" ||
            Boolean(profile.parameters?.some((p) => p.name === "size" && p.enabled !== false)));
    const effectiveShowCount =
        showCount &&
        !layerDecomposition &&
        (!profile || (countLimit === undefined ? profile.maxOutputs > 1 : countLimit > 1));

    if (!profile) return null;

    const parts: string[] = [];
    if (current) {
        if (effectiveShowSize && current.size) parts.push(imageSizeLabel(current.size));
        if (current.imageResolution && current.imageResolution !== "auto") parts.push(current.imageResolution.toUpperCase());
        if (profile.quality.supported || profile.parameters?.some((p) => p.name === "quality" && p.enabled !== false)) {
            parts.push(imageQualityLabel(current.quality));
        }
        if (effectiveShowCount) {
            const count =
                countLimit === undefined
                    ? current.count
                    : String(Math.max(1, Math.min(15, countLimit, Math.floor(Number(config.count)) || 1)));
            parts.push(`${count} 张`);
        }
        if (profile.transparentBackground.supported && current.transparentBackground === "true") parts.push("透明背景");
    }
    const summary = parts.filter(Boolean).join(" · ") || imageQualityLabel(current?.quality || config.quality || "auto");

    return (
        <CanvasSettingsPopover
            ariaLabel="图片生成设置"
            summary={summary}
            width={400}
            placement={placement}
            buttonClassName={buttonClassName}
            buttonIcon={buttonIcon}
            onOpenChange={onOpenChange}
        >
            <ImageSettingsPanel
                config={config}
                onConfigChange={(key, value) => onConfigChange(key, value)}
                onImageParametersChange={(value) => onConfigChange("imageParameters", value)}
                theme={theme}
                showTitle={false}
                className="space-y-4"
                showSize={effectiveShowSize}
                showCount={effectiveShowCount}
                countLimit={countLimit}
            />
        </CanvasSettingsPopover>
    );
}
