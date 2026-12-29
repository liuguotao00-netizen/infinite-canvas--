import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { createPortal } from "react-dom";
import { Settings2 } from "lucide-react";
import { Button } from "antd";

import { ImageSettingsPanel, imageQualityLabel, imageSizeLabel } from "@/shared/components/workbench/image-settings-panel";
import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { imageLayerDecomposition } from "@/shared/lib/catalog-capability";
import { catalogImageProfile } from "@/shared/lib/model-image-capability";
import { preservedImageSettingsView } from "@/shared/lib/image-config-preserve";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { AiConfig } from "@/shared/lib/model-config-pure";

type CanvasImageSettingsPopoverProps = {
    config: AiConfig;
    onConfigChange: (key: "quality" | "size" | "count" | "imageResolution" | "imageParameters" | keyof AiConfig, value: AiConfig[keyof AiConfig]) => void;
    onMissingConfig?: () => void;
    onOpenChange?: (open: boolean) => void;
    buttonClassName?: string;
    getPopupContainer?: (triggerNode: HTMLElement) => HTMLElement;
    placement?: "topLeft" | "top" | "topRight" | "bottomLeft" | "bottom" | "bottomRight";
    autoAdjustOverflow?: boolean;
    showSize?: boolean;
    showCount?: boolean;
    buttonIcon?: ReactNode;
    countLimit?: number;
};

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
    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);

    const view = preservedImageSettingsView(config);
    const profile = view?.profile ?? null;
    const current = view?.current;
    const layerProfile = catalogImageProfile(config, config.imageModel || config.model, config.imageChannelId);
    const layerDecomposition = imageLayerDecomposition(layerProfile);
    const effectiveShowSize = showSize && !layerDecomposition && (!profile || profile.size.parameter !== "none" || Boolean(profile.parameters?.some((p) => p.name === "size" && p.enabled !== false)));
    const effectiveShowCount =
        showCount && !layerDecomposition && (!profile || (countLimit === undefined ? profile.maxOutputs > 1 : countLimit > 1));

    const parts: string[] = [];
    if (profile && current) {
        if (effectiveShowSize && current.size && current.size !== "auto") parts.push(imageSizeLabel(current.size));
        else if (effectiveShowSize && current.size) parts.push(imageSizeLabel(current.size));
        if (current.imageResolution && current.imageResolution !== "auto") parts.push(current.imageResolution.toUpperCase());
        if (profile.quality.supported || profile.parameters?.some((p) => p.name === "quality" && p.enabled !== false)) parts.push(imageQualityLabel(current.quality));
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

    const updateOpen = (nextOpen: boolean) => {
        setOpen(nextOpen);
        onOpenChange?.(nextOpen);
    };

    useEffect(() => {
        if (!open) return;
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) document.activeElement.blur();
            setOpen(false);
            onOpenChange?.(false);
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
        };
    }, [onOpenChange, open]);

    if (!profile) return null;

    const panel = open && buttonRect ? (
        <ImageSettingsPortal
            buttonRect={buttonRect}
            panelRef={panelRef}
            placement={placement}
            theme={theme}
            config={config}
            onConfigChange={onConfigChange}
            showSize={effectiveShowSize}
            showCount={effectiveShowCount}
            countLimit={countLimit}
        />
    ) : null;

    return (
        <>
            <span ref={buttonRef} className="inline-flex min-w-0">
                <Button
                    size="small"
                    type="text"
                    className={buttonClassName || "!h-[30px] !max-w-[200px] !justify-start !rounded-full !bg-transparent !px-2.5 !text-xs hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"}
                    style={{ color: theme.node.muted }}
                    icon={buttonIcon || <Settings2 className="size-3.5" />}
                    onClick={() => updateOpen(!open)}
                >
                    <span className="truncate">{summary}</span>
                </Button>
            </span>
            {panel}
        </>
    );
}

function ImageSettingsPortal({
    buttonRect,
    panelRef,
    placement,
    theme,
    config,
    onConfigChange,
    showSize,
    showCount,
    countLimit,
}: {
    buttonRect: DOMRect;
    panelRef: RefObject<HTMLDivElement | null>;
    placement: CanvasImageSettingsPopoverProps["placement"];
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    config: AiConfig;
    onConfigChange: CanvasImageSettingsPopoverProps["onConfigChange"];
    showSize: boolean;
    showCount: boolean;
    countLimit?: number;
}) {
    const width = 400;
    const gap = 8;
    const margin = 12;
    const alignRight = placement?.endsWith("Right");
    const alignCenter = placement === "top" || placement === "bottom";
    const left = alignCenter ? buttonRect.left + buttonRect.width / 2 - width / 2 : alignRight ? buttonRect.right - width : buttonRect.left;
    const topPlacement = placement?.startsWith("top");
    const style = {
        position: "fixed",
        zIndex: 1200,
        width,
        left: Math.max(margin, Math.min(window.innerWidth - width - margin, left)),
        ...(topPlacement ? { bottom: window.innerHeight - buttonRect.top + gap, maxHeight: Math.max(260, buttonRect.top - margin * 2) } : { top: buttonRect.bottom + gap, maxHeight: Math.max(260, window.innerHeight - buttonRect.bottom - margin * 2) }),
        background: theme.toolbar.glass,
        border: `1px solid ${theme.toolbar.glassBorder}`,
        borderRadius: 18,
        boxShadow: "0 18px 54px rgba(24, 24, 27, 0.16)",
        padding: 18,
        overflowY: "auto",
        color: theme.node.text,
    } as const;

    return createPortal(
        <div
            ref={panelRef}
            className={`canvas-image-settings-popover ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={style}
            onPointerDown={(event) => event.stopPropagation()}
            onMouseDown={(event) => event.stopPropagation()}
            onClick={(event) => event.stopPropagation()}
        >
            <ImageSettingsPanel
                config={config}
                onConfigChange={(key, value) => onConfigChange(key, value)}
                onImageParametersChange={(value) => onConfigChange("imageParameters", value)}
                theme={theme}
                showTitle={false}
                className="space-y-4"
                showSize={showSize}
                showCount={showCount}
                countLimit={countLimit}
            />
        </div>,
        document.body,
    );
}