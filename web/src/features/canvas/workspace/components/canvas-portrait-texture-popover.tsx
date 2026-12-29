import { useMemo, useState } from "react";
import { Popover } from "antd";
import { ChevronDown, RotateCcw, SlidersHorizontal } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import {
    DEFAULT_PORTRAIT_TEXTURE_SETTINGS,
    PORTRAIT_TEXTURE_GROUPS,
    normalizePortraitTextureSettings,
    type PortraitTextureSettingKey,
    type PortraitTextureSettings,
} from "../../media/domain/portrait-texture";

type CanvasPortraitTexturePopoverProps = {
    value: unknown;
    placement?: "topLeft" | "topRight";
    onChange: (settings: PortraitTextureSettings) => void;
};

/**
 * 人像质感微调内嵌浮层：
 * - 位于节点提示词面板左上角，向上展开不遮挡参考图与输入区；
 * - 5 组 × 3 档选中态采用柔和提亮面 + 清晰细描边，高辨识度且与画布黑白灰主题保持一致。
 */
export function CanvasPortraitTexturePopover({
    value,
    placement = "topLeft",
    onChange,
}: CanvasPortraitTexturePopoverProps) {
    const [open, setOpen] = useState(false);
    const colorTheme = useThemeStore((state) => state.theme);
    const dark = colorTheme === "dark";
    const theme = canvasThemes[colorTheme];
    const settings = normalizePortraitTextureSettings(value);

    const isDefault = useMemo(
        () => PORTRAIT_TEXTURE_GROUPS.every((group) => settings[group.key] === DEFAULT_PORTRAIT_TEXTURE_SETTINGS[group.key]),
        [settings],
    );

    const updateSetting = (key: PortraitTextureSettingKey, nextValue: string) => {
        onChange(normalizePortraitTextureSettings({ ...settings, [key]: nextValue }));
    };

    const resetDefault = () => {
        onChange({ ...DEFAULT_PORTRAIT_TEXTURE_SETTINGS });
    };

    const accent = dark
        ? {
              primary: theme.node.activeStroke,
              text: "#ffffff",
              triggerText: theme.node.text,
              triggerBg: open ? "rgba(255, 255, 255, 0.18)" : "rgba(255, 255, 255, 0.11)",
              triggerBorder: open ? "rgba(255, 255, 255, 0.45)" : "rgba(255, 255, 255, 0.22)",
              selectedBg: "rgba(255, 255, 255, 0.15)",
              selectedBorder: "rgba(255, 255, 255, 0.68)",
              selectedShadow: "0 1px 4px rgba(0, 0, 0, 0.32)",
          }
        : {
              primary: theme.node.activeStroke,
              text: "#18181b",
              triggerText: theme.node.text,
              triggerBg: open ? "rgba(24, 24, 27, 0.12)" : "rgba(24, 24, 27, 0.07)",
              triggerBorder: open ? "rgba(24, 24, 27, 0.36)" : "rgba(24, 24, 27, 0.18)",
              selectedBg: "#ffffff",
              selectedBorder: "#18181b",
              selectedShadow: "0 1px 3px rgba(15, 15, 20, 0.10)",
          };

    const trackBg = dark ? "rgba(255, 255, 255, 0.045)" : "rgba(24, 24, 27, 0.045)";

    const content = (
        <div
            data-canvas-no-zoom
            className="w-[min(368px,calc(100vw-32px))] select-none"
            style={{ color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {/* 顶栏 */}
            <div
                className="flex items-center justify-between gap-2 border-b px-4 py-3"
                style={{ borderColor: dark ? "rgba(255, 255, 255, 0.08)" : "rgba(24, 24, 27, 0.08)" }}
            >
                <div className="flex items-center gap-2">
                    <SlidersHorizontal className="size-3.5" style={{ color: accent.primary }} />
                    <span className="text-[13px] font-medium tracking-tight">人像质感</span>
                </div>
                {!isDefault ? (
                    <button
                        type="button"
                        onClick={resetDefault}
                        className="inline-flex cursor-pointer items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        style={{ color: accent.triggerText }}
                    >
                        <RotateCcw className="size-3" />
                        <span>恢复默认</span>
                    </button>
                ) : (
                    <span className="text-[11px]" style={{ color: theme.node.faint }}>
                        五维精调
                    </span>
                )}
            </div>

            {/* 5 组 × 3 档分段轨道矩阵 */}
            <div className="space-y-2.5 px-4 py-3.5">
                {PORTRAIT_TEXTURE_GROUPS.map((group) => (
                    <div key={group.key} className="grid grid-cols-[56px_minmax(0,1fr)] items-center gap-3">
                        <span className="text-xs font-normal" style={{ color: theme.node.muted }}>
                            {group.label}
                        </span>
                        <div
                            className="grid min-w-0 grid-cols-3 gap-1 rounded-lg p-0.5"
                            style={{ background: trackBg }}
                            role="radiogroup"
                            aria-label={group.label}
                        >
                            {group.options.map((option) => {
                                const selected = settings[group.key] === option.value;
                                return (
                                    <button
                                        key={option.value}
                                        type="button"
                                        role="radio"
                                        aria-checked={selected}
                                        className="h-7 min-w-0 cursor-pointer rounded-[6px] border px-1.5 text-xs transition-all duration-150 focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-1"
                                        style={
                                            selected
                                                ? {
                                                      background: accent.selectedBg,
                                                      borderColor: accent.selectedBorder,
                                                      color: accent.text,
                                                      fontWeight: 600,
                                                      boxShadow: accent.selectedShadow,
                                                  }
                                                : {
                                                      background: "transparent",
                                                      borderColor: "transparent",
                                                      color: theme.node.muted,
                                                      fontWeight: 400,
                                                  }
                                        }
                                        onMouseEnter={(event) => {
                                            if (!selected) event.currentTarget.style.color = theme.node.text;
                                        }}
                                        onMouseLeave={(event) => {
                                            if (!selected) event.currentTarget.style.color = theme.node.muted;
                                        }}
                                        onClick={() => updateSetting(group.key, option.value)}
                                    >
                                        <span className="block truncate">{option.label}</span>
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                ))}
            </div>
        </div>
    );

    return (
        <Popover
            open={open}
            onOpenChange={setOpen}
            trigger="click"
            placement={placement}
            arrow={false}
            content={content}
            styles={{
                container: {
                    padding: 0,
                    overflow: "hidden",
                    borderRadius: 16,
                    background: dark ? "rgba(24, 24, 27, 0.94)" : "rgba(255, 255, 255, 0.96)",
                    border: `1px solid ${dark ? "rgba(255, 255, 255, 0.11)" : "rgba(24, 24, 27, 0.09)"}`,
                    backdropFilter: "blur(28px) saturate(1.25)",
                    boxShadow: dark
                        ? "0 20px 56px rgba(0, 0, 0, 0.56), inset 0 1px 0 rgba(255, 255, 255, 0.06)"
                        : "0 18px 48px rgba(15, 15, 20, 0.14)",
                },
            }}
        >
            <button
                type="button"
                className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition-all duration-150 hover:brightness-110 focus-visible:outline focus-visible:outline-1 focus-visible:outline-offset-1"
                style={{
                    background: accent.triggerBg,
                    borderColor: accent.triggerBorder,
                    color: accent.triggerText,
                }}
                aria-label="展开人像质感参数面板"
                aria-expanded={open}
            >
                <SlidersHorizontal className="size-3.5 shrink-0" />
                <span>人像质感</span>
                <ChevronDown className={`size-3 shrink-0 opacity-80 transition-transform duration-150 ${open ? "rotate-180" : ""}`} />
            </button>
        </Popover>
    );
}
