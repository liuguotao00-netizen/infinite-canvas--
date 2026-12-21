"use client";

import { type ReactNode } from "react";
import { ConfigProvider } from "antd";

import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { buildImageResolutionOptions, formatImageResolutionSize } from "@/shared/lib/image-resolution-tiers";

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
