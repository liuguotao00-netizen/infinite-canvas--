"use client";

import { useEffect, useId, useMemo, useState } from "react";
import { Cpu } from "lucide-react";

import { Select, SelectContent, SelectItem, SelectTrigger } from "@/components/ui/select";
import { catalogPriceTiersForModel, catalogVideoCapability, videoSupportsDraftFinalize } from "@/lib/catalog-capability";
import { isWorkflowProviderProtocol } from "@/lib/model-channel";
import { resolveCompatibleModel, type ModelRequirements } from "@/lib/model-selection";
import { modelQuoteDescription, priceTierSummaryLabel, systemModelQuoteRequest, tokenPriceRuleDescription, type ModelPriceTier } from "@/lib/model-pricing";
import { workflowProviderPluginEnabled } from "@/lib/plugins/builtin/workflows";
import { quoteModel, type LogicalModelQuote } from "@/services/api/logical-models";
import { cn } from "@/lib/utils";
import { filterModelsByCapability, isGeminiLikeChannel, normalizeLocalChannels, useConfigStore, type AiConfig, type ModelCapability } from "@/stores/use-config-store";
import { usePluginStore } from "@/stores/use-plugin-store";
import { useUserStore } from "@/stores/use-user-store";

type ModelPickerProps = {
    config: AiConfig;
    value?: string;
    channelId?: string;
    capability?: ModelCapability;
    onChange: (model: string, channelId?: string) => void;
    className?: string;
    fullWidth?: boolean;
    placeholder?: string;
    onMissingConfig?: () => void;
    showSelectedPrice?: boolean;
    requirements?: ModelRequirements;
    videoDraftMode?: boolean;
    onVideoDraftModeChange?: (enabled: boolean) => void;
};

type PickerOption = {
    key: string;
    model: string;
    label?: string;
    channelId?: string;
    channelName: string;
    protocol?: string;
    baseUrl?: string;
    source: "remote" | "local";
    priceSummary?: string;
};

export function ModelPicker({ config, value, channelId, capability, onChange, className, fullWidth = false, placeholder = "选择模型", onMissingConfig, showSelectedPrice = true, requirements, videoDraftMode = false, onVideoDraftModeChange }: ModelPickerProps) {
    const pickerId = useId();
    const [open, setOpen] = useState(false);
    const [routeQuote, setRouteQuote] = useState<LogicalModelQuote | undefined>();
    const token = useUserStore((state) => state.token);
    const user = useUserStore((state) => state.user);
    const features = useConfigStore((state) => state.publicSettings?.features);
    const pluginStatuses = usePluginStore((state) => state.runtimeStatuses);
    const creditsEnabled = features?.creditsEnabled !== false;
    const canUseLocal = Boolean(token && user?.allowCustomChannel && features?.customChannelsEnabled !== false);
    const channelOptions = useMemo<PickerOption[]>(() => {
        const remoteChannels = (config.publicChannels || []).map((channel) => ({
            id: channel.id,
            protocol: channel.protocol,
            apiFormat: channel.apiFormat,
            name: channel.name || "云端渠道",
            baseUrl: channel.baseUrl,
            models: channel.models,
            modelCapabilities: channel.modelCapabilities,
            modelCosts: channel.modelCosts,
            source: "remote" as const,
        }));
        const localChannels = canUseLocal
            ? normalizeLocalChannels(config).map((channel) => ({
                  id: channel.id,
                  protocol: channel.protocol,
                  apiFormat: channel.apiFormat,
                  name: channel.name || "本地渠道",
                  baseUrl: channel.baseUrl,
                  models: channel.models,
                  modelCapabilities: channel.modelCapabilities,
                  modelCosts: channel.modelCosts as typeof remoteChannels[number]["modelCosts"],
                  source: "local" as const,
              }))
            : [];
        return [...remoteChannels, ...localChannels].flatMap((channel) =>
            filterModelsByCapability(channel.models ?? [], capability, isGeminiLikeChannel(channel) ? "gemini" : "openai", channel.modelCapabilities).flatMap((model) => {
                const protocol = channel.modelCosts?.find((item) => item.model === model)?.protocol || "";
                if (protocol.startsWith("runninghub-workflow-") && !workflowProviderPluginEnabled(pluginStatuses, "runninghub")) return [];
                const named = channel.modelCosts?.find((item) => item.model === model)?.displayName?.trim();
                const priceSummary = channel.source === "remote" ? priceTierSummaryLabel(catalogPriceTiersForModel(config, model, channel.id), capability) : "";
                return [{
                    key: `${channel.source}:${channel.id}::${model}`,
                    channelId: channel.id,
                    channelName: channel.source === "local" ? channel.name : "",
                    protocol,
                    baseUrl: channel.baseUrl,
                    source: channel.source,
                    model,
                    label: named || model,
                    priceSummary: priceSummary && priceSummary !== "未配置" ? priceSummary : "",
                }];
            }),
        );
    }, [capability, canUseLocal, config, pluginStatuses]);
    const storedCurrent = value || "";
    const selectionRequirements = requirements ? { ...requirements, videoSeconds: undefined, imageSize: undefined, options: undefined } : capability ? { capability } : undefined;
    const resolvedCurrent = resolveCompatibleModel(config, storedCurrent, selectionRequirements) || storedCurrent;
    const currentOption = useMemo<PickerOption | undefined>(() => {
        if (!resolvedCurrent) return undefined;
        return channelOptions.find((item) => item.model === resolvedCurrent && item.channelId === channelId) || channelOptions.find((item) => item.model === resolvedCurrent);
    }, [channelId, channelOptions, resolvedCurrent]);
    const options = channelOptions;
    const current = resolvedCurrent;
    const draftCapable = Boolean(capability === "video" && current && videoSupportsDraftFinalize(catalogVideoCapability(config, current, channelId || currentOption?.channelId)));
    const currentLabel = currentOption?.label || current;
    const currentValue = current && currentOption ? currentOption.key : "";
    const quoteRequest = useMemo(() => {
        if (!showSelectedPrice || !creditsEnabled || !current) return undefined;
        const selectedChannelId = channelId || (capability === "image" ? config.imageChannelId : capability === "video" ? config.videoChannelId : capability === "audio" ? config.audioChannelId : config.textChannelId);
        return systemModelQuoteRequest(
            {
                ...config,
                model: current,
                ...(capability === "image"
                    ? { imageModel: current, imageChannelId: selectedChannelId }
                    : capability === "video"
                      ? { videoModel: current, videoChannelId: selectedChannelId }
                      : capability === "audio"
                        ? { audioModel: current, audioChannelId: selectedChannelId }
                        : { textModel: current, textChannelId: selectedChannelId }),
            },
            current,
            capability,
        );
    }, [capability, channelId, config, creditsEnabled, current, showSelectedPrice]);
    // 与影策对齐：用序列化 key 挡掉 config 对象引用抖动，避免每帧重报。
    const quoteRequestKey = JSON.stringify(quoteRequest || null);
    const currentTiers = useMemo(() => (current ? (catalogPriceTiersForModel(config, current, channelId || currentOption?.channelId) as ModelPriceTier[]) : []), [channelId, config, current, currentOption?.channelId]);
    const selectedPriceLabel = routeQuote ? `${(routeQuote.amountMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 })} 积分` : currentOption?.priceSummary || "";
    const tokenRuleTitle = currentTiers.flatMap((tier) => (tier.tokenPriceRules || []).map((rule) => tokenPriceRuleDescription(rule))).filter(Boolean).join("；");
    const selectedPriceTitle = [currentLabel || placeholder, routeQuote ? modelQuoteDescription(routeQuote) : selectedPriceLabel, tokenRuleTitle].filter(Boolean).join(" · ");

    useEffect(() => {
        if (value && currentOption?.channelId && channelId !== currentOption.channelId) onChange(value, currentOption.channelId);
    }, [channelId, currentOption, onChange, value]);

    useEffect(() => {
        if (!token || !showSelectedPrice || !creditsEnabled || !quoteRequest) {
            setRouteQuote(undefined);
            return;
        }
        const controller = new AbortController();
        setRouteQuote(undefined);
        quoteModel(quoteRequest, token, controller.signal)
            .then((payload) => setRouteQuote(payload.quote))
            .catch(() => {
                if (!controller.signal.aborted) setRouteQuote(undefined);
            });
        return () => controller.abort();
        // quoteRequestKey 捕获完整规范化请求，避免对象引用变化重复报价。
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [creditsEnabled, quoteRequestKey, showSelectedPrice, token]);

    useEffect(() => {
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [pickerId]);

    return (
        <Select
            open={open}
            value={current ? currentValue : ""}
            onOpenChange={(nextOpen) => {
                if (nextOpen && !options.length && canUseLocal && !(config.publicChannels || []).some((channel) => (channel.models || []).length)) {
                    onMissingConfig?.();
                    return;
                }
                if (nextOpen) window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
                setOpen(nextOpen);
            }}
            onValueChange={(nextValue) => {
                const option = options.find((item) => item.key === nextValue);
                if (!option) return;
                onChange(option.model, option.channelId);
            }}
        >
            <SelectTrigger
                className={cn(
                    "canvas-composer-model-picker h-8 w-fit max-w-full gap-2 rounded-full border border-input bg-transparent px-3 text-sm font-normal shadow-sm transition-colors",
                    fullWidth ? "w-full min-w-0 justify-start" : "min-w-[9rem] justify-start",
                    "data-[state=open]:border-ring data-[state=open]:ring-2 data-[state=open]:ring-ring/20",
                    className,
                )}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
                title={selectedPriceTitle}
            >
                <ModelIcon model={current} />
                <span className="canvas-model-picker-text min-w-0 flex-1 truncate text-left">{currentLabel || placeholder}</span>
                {showSelectedPrice && selectedPriceLabel ? <span className="max-w-28 shrink-0 truncate text-[11px] opacity-60">{selectedPriceLabel}</span> : null}
                {draftCapable && onVideoDraftModeChange ? (
                    <span
                        role="button"
                        tabIndex={0}
                        className={cn("shrink-0 rounded-full px-1.5 text-[10px]", videoDraftMode ? "bg-amber-500/20 text-amber-600" : "opacity-55")}
                        title={videoDraftMode ? "样片模式已开" : "样片模式"}
                        onMouseDown={(event) => event.stopPropagation()}
                        onClick={(event) => {
                            event.preventDefault();
                            event.stopPropagation();
                            onVideoDraftModeChange(!videoDraftMode);
                        }}
                    >
                        样片
                    </span>
                ) : null}
            </SelectTrigger>
            <SelectContent
                data-canvas-no-zoom
                className="z-[1200] w-80 max-w-[calc(100vw-24px)] rounded-xl border border-border/70 bg-popover p-1 shadow-xl"
                position="popper"
                align="start"
                side="bottom"
                sideOffset={6}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
            >
                {options.length ? (
                    options.map((option) => (
                        <SelectItem key={option.key} value={option.key} textValue={`${option.label || option.model} ${option.channelName} ${option.priceSummary || ""}`}>
                            <ModelLabel model={option.model} label={isWorkflowProviderProtocol(option.protocol || "") ? `工作流 · ${option.label || option.model}` : option.label || option.model} channelName={option.channelName} priceSummary={option.priceSummary} />
                        </SelectItem>
                    ))
                ) : (
                    <SelectItem value="__empty__" disabled>
                        {canUseLocal ? "请先在前台模型中启用可用模型，或到偏好里拉取本地模型" : "暂无可用模型"}
                    </SelectItem>
                )}
            </SelectContent>
        </Select>
    );
}

function ModelLabel({ model, label, channelName, priceSummary }: { model: string; label?: string; channelName?: string; priceSummary?: string }) {
    return (
        <span className="flex min-w-0 items-center gap-2">
            <ModelIcon model={model} />
            <span className="min-w-0 flex-1 truncate" title={[label || model, priceSummary].filter(Boolean).join(" · ")}>
                {label || model}
                {priceSummary ? <span className="ml-2 text-[11px] opacity-50">{priceSummary}</span> : null}
            </span>
            {channelName ? <span className="ml-auto max-w-24 shrink-0 truncate text-xs opacity-50">{channelName}</span> : null}
        </span>
    );
}

function ModelIcon({ model }: { model: string }) {
    const icon = resolveModelIcon(model);
    return icon ? <img src={icon} alt="" className="size-4 shrink-0 dark:invert" /> : <Cpu className="size-4 shrink-0 opacity-70" />;
}

function resolveModelIcon(model: string) {
    const name = model.toLowerCase();
    if (name.includes("claude") || name.includes("anthropic")) return "/icons/claude.svg";
    if (name.includes("gemini") || name.includes("google")) return "/icons/gemini.svg";
    if (name.includes("gpt") || name.includes("openai")) return "/icons/openai.svg";
    if (name.includes("grok") || name.includes("grok")) return "/icons/grok.svg";
    if (name.includes("deepseek") || name.includes("deepseek")) return "/icons/deepseek.svg";
    if (name.includes("glm") || name.includes("glm")) return "/icons/glm.svg";
    return "";
}
