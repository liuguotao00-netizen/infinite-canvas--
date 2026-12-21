"use client";

import { ImageSettingsTheme } from "@/shared/components/workbench/image-settings-panel";
import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { imageHostControls, type ImageParameter } from "@/shared/lib/image-parameters";

function PreviewPill({ selected, theme, children }: { selected: boolean; theme: CanvasTheme; children: React.ReactNode }) {
    return (
        <span
            className="inline-flex min-h-9 items-center justify-center rounded-full border px-2.5 py-1 text-center text-xs"
            style={{
                background: selected ? theme.toolbar.activeBg : "transparent",
                borderColor: selected ? theme.node.activeStroke : theme.node.stroke,
                color: theme.node.text,
                opacity: selected ? 1 : 0.55,
            }}
        >
            {children}
        </span>
    );
}

function formatOption(field: ImageParameter, value: unknown) {
    if (value === "auto") {
        if (field.name === "size") return "自动";
        if (field.name === "quality") return "自动质量";
        return "自动";
    }
    if (typeof value === "boolean") return value ? "开启" : "关闭";
    if (field.name === "imageResolution" && typeof value === "string") return value.toUpperCase();
    return String(value);
}

function selectedValue(field: ImageParameter): string {
    if (field.default !== undefined) return String(field.default);
    if (field.values?.length) return String(field.values[0]);
    return "";
}

export function AdminImageCapabilityPreview({ profile, theme }: { profile: AdminImageCapabilityConfig; theme: CanvasTheme }) {
    const hostOrder = [...imageHostControls];
    const parameters = (profile.parameters || []).filter((field) => field.enabled !== false);
    const ordered = [
        ...hostOrder.map((name) => parameters.find((field) => field.name === name)).filter((field): field is ImageParameter => Boolean(field)),
        ...parameters.filter((field) => !hostOrder.includes(field.name as (typeof hostOrder)[number])),
    ];

    const maxCount = Math.max(1, Math.min(15, profile.maxOutputs || 1));

    return (
        <ImageSettingsTheme theme={theme}>
            <div className="min-w-0 space-y-3 text-sm" style={{ color: theme.node.text }}>
                <p className="m-0 text-xs" style={{ color: theme.node.muted }}>
                    只读预览：星标默认与已启用参数在创作端的展示效果。
                </p>
                {!parameters.length ? (
                    <p className="m-0 text-xs" style={{ color: theme.node.muted }}>
                        未走 imageParameters 时，创作端使用尺寸 / 质量合同（见协议级编辑器预览列）。
                    </p>
                ) : null}
                {ordered.map((field) => {
                    const current = selectedValue(field);
                    const values = field.values?.length ? field.values : field.type === "boolean" ? [false, true] : [];
                    const label = field.label || field.name;
                    if (field.name === "count") {
                        const selected = Number(current || 1);
                        const max = Math.max(1, Math.min(15, Number(field.max ?? profile.maxOutputs ?? 15)));
                        return (
                            <div key={field.name} className="space-y-2">
                                <div style={{ color: theme.node.muted }}>生成张数</div>
                                <div className="flex flex-wrap gap-2">
                                    {Array.from({ length: Math.min(max, 6) }, (_, i) => i + 1).map((n) => (
                                        <PreviewPill key={n} selected={selected === n} theme={theme}>
                                            {n}
                                        </PreviewPill>
                                    ))}
                                    {max > 6 ? <PreviewPill selected={selected > 6} theme={theme}>{selected > 6 ? selected : "…"}</PreviewPill> : null}
                                </div>
                            </div>
                        );
                    }
                    if (!values.length) {
                        return (
                            <div key={field.name} className="space-y-1">
                                <div style={{ color: theme.node.muted }}>
                                    {label}
                                    {field.pricing ? " · 计价" : ""}
                                </div>
                                <div className="rounded-lg border px-3 py-2 text-xs" style={{ borderColor: theme.node.stroke }}>
                                    {current || "跟随模型默认"}
                                </div>
                            </div>
                        );
                    }
                    return (
                        <div key={field.name} className="space-y-2">
                            <div style={{ color: theme.node.muted }}>
                                {label}
                                {field.pricing ? " · 计价" : ""}
                            </div>
                            <div className="flex flex-wrap gap-2">
                                {values.map((value) => (
                                    <PreviewPill key={`${typeof value}:${value}`} selected={String(current) === String(value)} theme={theme}>
                                        {formatOption(field, value)}
                                    </PreviewPill>
                                ))}
                            </div>
                        </div>
                    );
                })}
                {maxCount > 1 && !ordered.some((field) => field.name === "count") ? (
                    <div className="space-y-2">
                        <div style={{ color: theme.node.muted }}>数量</div>
                        <PreviewPill selected theme={theme}>
                            1
                        </PreviewPill>
                    </div>
                ) : null}
            </div>
        </ImageSettingsTheme>
    );
}