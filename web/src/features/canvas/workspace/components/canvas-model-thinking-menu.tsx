import { useMemo, useState } from "react";
import { Check, ChevronDown } from "lucide-react";
import { Button, Popover } from "antd";

import { ModelLogo } from "@/shared/components/workbench/model-logo";
import { canvasGlassOverlayStyle, canvasThemes } from "@/shared/lib/canvas-theme";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { usePluginStore } from "@/shared/stores/use-plugin-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { filterModelsByCapability, modelIcon, PUBLIC_LOGICAL_CHANNEL_ID, type AiConfig } from "@/shared/lib/model-config-pure";
import { workflowProviderPluginEnabled } from "@/shared/lib/workflow-plugin";
import { ThinkingDepthSlider } from "./thinking-depth-slider";

type ModelOption = {
    key: string;
    model: string;
    channelId: string;
    label: string;
    channelName: string;
    icon?: string;
    protocol?: string;
};

type CanvasModelThinkingMenuProps = {
    config: AiConfig;
    value: string;
    channelId?: string;
    thinkingOptions: Array<{ value: string; label: string }>;
    thinkingValue: string;
    thinkingDisabled?: boolean;
    disabled?: boolean;
    onModelChange: (model: string, channelId?: string) => void;
    onThinkingChange: (value: string) => void;
    onMissingConfig?: () => void;
};

export function CanvasModelThinkingMenu({
    config,
    value,
    channelId,
    thinkingOptions,
    thinkingValue,
    thinkingDisabled = false,
    disabled = false,
    onModelChange,
    onThinkingChange,
}: CanvasModelThinkingMenuProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const frontendModelsEnabled = useConfigStore((state) => state.publicSettings?.features?.frontendModelsEnabled === true);
    const catalogStatus = useConfigStore((state) => state.catalogStatus);
    const isPublicSettingsLoading = useConfigStore((state) => state.isPublicSettingsLoading);
    const loadPublicSettings = useConfigStore((state) => state.loadPublicSettings);
    const pluginStatuses = usePluginStore((state) => state.runtimeStatuses);
    const [open, setOpen] = useState(false);

    const effectiveCatalogStatus = isPublicSettingsLoading ? "loading" : catalogStatus;
    const catalogPending = effectiveCatalogStatus === "loading" || effectiveCatalogStatus === "error";

    const options = useMemo<ModelOption[]>(() => {
        const channels = (config.publicChannels || [])
            .filter((channel) => (frontendModelsEnabled ? channel.id === PUBLIC_LOGICAL_CHANNEL_ID : channel.id !== PUBLIC_LOGICAL_CHANNEL_ID));
        return channels.flatMap((channel) => {
            const channelId = channel.id || "";
            const channelName = channel.id === PUBLIC_LOGICAL_CHANNEL_ID ? "" : channel.name || "";
            return filterModelsByCapability(channel.models || [], "text", "", channel.modelCosts || []).flatMap((model) => {
                const cost = channel.modelCosts?.find((item) => item.model === model);
                const protocol = cost?.protocol || "";
                if (protocol.startsWith("runninghub-workflow-") && !workflowProviderPluginEnabled(pluginStatuses, "runninghub")) return [];
                return [{
                    key: `${channelId}::${model}`,
                    model,
                    channelId,
                    label: cost?.displayName?.trim() || model,
                    channelName,
                    icon: cost?.icon,
                    protocol,
                }];
            });
        });
    }, [config, frontendModelsEnabled, pluginStatuses]);

    const current = useMemo(() => {
        if (!value) return undefined;
        return options.find((item) => item.model === value && item.channelId === channelId)
            || options.find((item) => item.model === value);
    }, [channelId, options, value]);
    // 仅展示当前目录中真实存在的模型，杜绝在无模型或模型下架时裸显失效标识。
    const currentLabel = current?.label || "";
    const triggerPlaceholder = !options.length && !catalogPending ? "暂无可用模型" : "选择模型";
    const currentIcon = current ? (current.icon || modelIcon(config, current.model, channelId || current.channelId)) : "";
    const menuOpen = open && !disabled;

    const pickModel = (option: ModelOption) => {
        onModelChange(option.model, option.channelId);
    };

    return (
        <Popover
            trigger={["click"]}
            placement="topLeft"
            arrow={false}
            open={menuOpen}
            onOpenChange={(next) => {
                if (disabled) {
                    setOpen(false);
                    return;
                }
                setOpen(next);
            }}
            styles={{ container: { padding: 0, ...canvasGlassOverlayStyle(colorTheme), borderRadius: 18, overflow: "hidden" } }}
            content={
                <div className="w-[264px] max-w-[calc(100vw-28px)] text-sm" style={{ color: theme.node.text }}>
                    <div className="max-h-[230px] overflow-y-auto p-1.5 [scrollbar-gutter:auto]">
                        {options.length ? options.map((option) => {
                            const active = current?.key === option.key;
                            return (
                                <button
                                    key={option.key}
                                    type="button"
                                    className="flex h-8 w-full items-center gap-2 rounded-lg px-2.5 text-left text-[13px] transition-colors"
                                    style={{ background: active ? theme.toolbar.activeBg : undefined, color: theme.node.text }}
                                    onMouseEnter={(event) => { if (!active) event.currentTarget.style.background = theme.toolbar.itemHover; }}
                                    onMouseLeave={(event) => { if (!active) event.currentTarget.style.background = ""; }}
                                    onClick={() => pickModel(option)}
                                >
                                    <ModelLogo icon={option.icon || modelIcon(config, option.model, option.channelId)} size={16} className="size-4 shrink-0" />
                                    <span className="min-w-0 flex-1 truncate">{option.label}</span>
                                    {option.channelName ? <span className="max-w-20 shrink-0 truncate text-[11px] opacity-55">{option.channelName}</span> : null}
                                    {active ? <Check className="size-3.5 shrink-0" /> : null}
                                </button>
                            );
                        }) : (
                            <div className="flex flex-col items-center justify-center gap-2 px-2.5 py-5 text-center text-xs opacity-65">
                                <span>
                                    {effectiveCatalogStatus === "loading"
                                        ? "正在加载模型…"
                                        : effectiveCatalogStatus === "error"
                                          ? "模型列表加载失败，请重试"
                                          : "暂无可用文本模型"}
                                </span>
                                {effectiveCatalogStatus === "error" ? (
                                    <button
                                        type="button"
                                        onClick={() => void loadPublicSettings()}
                                        className="rounded-md border px-2.5 py-1 text-xs font-medium transition hover:opacity-85"
                                        style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                                    >
                                        重新加载
                                    </button>
                                ) : null}
                            </div>
                        )}
                    </div>
                    {thinkingOptions.length > 1 ? (
                        <div className="border-t" style={{ borderColor: theme.node.stroke }}>
                            <ThinkingDepthSlider
                                options={thinkingOptions}
                                value={thinkingValue}
                                disabled={thinkingDisabled}
                                theme={{ text: theme.node.text, muted: theme.node.muted, stroke: theme.node.stroke }}
                                onRequestClose={() => setOpen(false)}
                                onChange={onThinkingChange}
                            />
                        </div>
                    ) : null}
                </div>
            }
        >
            <Button
                type="text"
                disabled={disabled}
                className={`!h-8 !min-w-0 !max-w-[168px] !justify-start !gap-1.5 !rounded-full !px-2.5 ${disabled ? "pointer-events-none opacity-50" : ""}`}
                style={{ color: theme.node.text, background: theme.toolbar.glass }}
                aria-label={currentLabel ? `当前模型：${currentLabel}` : triggerPlaceholder}
                aria-expanded={menuOpen}
            >
                {current ? <ModelLogo icon={currentIcon} size={16} className="size-4 shrink-0" /> : null}
                <span className={`min-w-0 flex-1 truncate text-left ${!currentLabel ? "opacity-60" : ""}`}>
                    {currentLabel || triggerPlaceholder}
                </span>
                <ChevronDown className="size-3.5 shrink-0 opacity-60" />
            </Button>
        </Popover>
    );
}
