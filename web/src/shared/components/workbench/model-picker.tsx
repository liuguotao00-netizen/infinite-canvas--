import { Check, ChevronDown, ChevronRight, Clock, Search, X } from "lucide-react";
import { Popover, Tooltip } from "antd";
import { useEffect, useId, useMemo, useRef, useState, type KeyboardEvent } from "react";

import { ModelLogo } from "@/shared/components/workbench/model-logo";
import { ModelAvailabilityBadge, ModelHealthDots, ModelTagPills } from "@/shared/components/workbench/model-picker-health";
import { catalogPriceTiersForModel, catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { modelCompatibilityError, resolveCompatibleModel, type ModelRequirements } from "@/shared/lib/model-selection";
import { modelQuoteDescription, modelQuoteRequest, priceTierSummaryLabel, tokenPriceRuleDescription, type ModelPriceTier } from "@/shared/lib/model-pricing";
import { workflowProviderPluginEnabled } from "@/shared/lib/workflow-plugin";
import { quoteModel, type LogicalModelQuote } from "@/shared/api/logical-models";
import { cn } from "@/shared/lib/utils";
import {
    groupPickerOptions,
    pickerOptionDisplayName,
    pickerOptionRouteLabel,
    type ModelPickerGroup,
    type PickerOptionLike,
} from "@/shared/lib/model-picker-groups";
import { useConfigStore } from "@/shared/stores/use-config-store";
import {
    filterModelsByCapability,
    modelIcon,
    PUBLIC_LOGICAL_CHANNEL_ID,
    type AiConfig,
    type ModelCapability,
} from "@/shared/lib/model-config-pure";
import { usePluginStore } from "@/shared/stores/use-plugin-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";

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
    /** 画布节点提示条内使用与右侧生成按钮一致的药丸外观 */
    canvasPill?: boolean;
    /** 可选模型过滤（如仅展示支持拆层的图片模型或可识图规划的文本模型）。 */
    modelFilter?: (model: string) => boolean;
};

const CAPABILITY_TABS: Array<{ value: "all" | ModelCapability; label: string }> = [
    { value: "all", label: "全部" },
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "text", label: "文本" },
    { value: "audio", label: "音频" },
];

export function ModelPicker({
    config,
    value,
    channelId,
    capability,
    onChange,
    className,
    fullWidth = false,
    placeholder = "选择模型",
    onMissingConfig,
    showSelectedPrice = true,
    requirements,
    videoDraftMode = false,
    onVideoDraftModeChange,
    canvasPill = false,
    modelFilter,
}: ModelPickerProps) {
    const pickerId = useId();
    const [open, setOpen] = useState(false);
    const [searchText, setSearchText] = useState("");
    const [activeCapabilityFilter, setActiveCapabilityFilter] = useState<"all" | ModelCapability>("all");
    const [activeGroupKey, setActiveGroupKey] = useState<string | null>(null);
    const triggerRef = useRef<HTMLButtonElement>(null);
    const menuRef = useRef<HTMLDivElement>(null);
    const canvasTheme = canvasThemes[useThemeStore((state) => state.theme)];
    const [routeQuote, setRouteQuote] = useState<LogicalModelQuote | undefined>();
    const token = useUserStore((state) => state.user?.id ?? "");
    const features = useConfigStore((state) => state.publicSettings?.features);
    const catalogStatus = useConfigStore((state) => state.catalogStatus);
    const isPublicSettingsLoading = useConfigStore((state) => state.isPublicSettingsLoading);
    const loadPublicSettings = useConfigStore((state) => state.loadPublicSettings);
    const pluginStatuses = usePluginStore((state) => state.runtimeStatuses);
    const creditsEnabled = features?.creditsEnabled !== false;
    const frontendModelsEnabled = features?.frontendModelsEnabled === true;
    const effectiveCatalogStatus = isPublicSettingsLoading ? "loading" : catalogStatus;
    const catalogPending = effectiveCatalogStatus === "loading" || effectiveCatalogStatus === "error";

    const effectiveCapability = capability || (activeCapabilityFilter === "all" ? undefined : activeCapabilityFilter);

    const allOptions = useMemo<PickerOptionLike[]>(() => {
        const remoteChannels = (config.publicChannels || []).filter((channel) =>
            frontendModelsEnabled ? channel.id === PUBLIC_LOGICAL_CHANNEL_ID : channel.id !== PUBLIC_LOGICAL_CHANNEL_ID,
        );
        return remoteChannels.flatMap((channel) =>
            filterModelsByCapability(channel.models ?? [], effectiveCapability, "", channel.modelCosts || [])
                .filter((model) => !modelFilter || modelFilter(model))
                .flatMap((model) => {
                    const cost = channel.modelCosts?.find((item) => item.model === model);
                    const protocol = cost?.protocol || "";
                    if (protocol.startsWith("runninghub-workflow-") && !workflowProviderPluginEnabled(pluginStatuses, "runninghub")) {
                        return [];
                    }
                    const tiers = (cost?.logicalPriceTiers || catalogPriceTiersForModel(config, model, channel.id)) as ModelPriceTier[];
                    const tierSummary = priceTierSummaryLabel(tiers, (cost?.capability as ModelCapability | undefined) || capability, true);
                    const rawPrice = tierSummary && tierSummary !== "未配置" ? tierSummary : cost?.priceLabel && cost.priceLabel !== "未配置" ? cost.priceLabel : "";
                    const tokenRuleSummary = tiers
                        .flatMap((tier) => (tier.tokenPriceRules || []).map((rule) => tokenPriceRuleDescription(rule)))
                        .filter(Boolean)
                        .join("；");
                    const displayName = cost?.displayName?.trim() || model;
                    const routeLabel = cost?.channelLabel?.trim() || model;
                    return [
                        {
                            key: `remote:${channel.id}::${model}`,
                            channelId: channel.id,
                            channelName: channel.id === PUBLIC_LOGICAL_CHANNEL_ID ? "" : channel.name || "",
                            channelLabel: routeLabel,
                            protocol,
                            capability: cost?.capability,
                            model,
                            icon: cost?.icon,
                            label: displayName,
                            displayName,
                            description: cost?.description?.trim() || "",
                            tags: cost?.tags || [],
                            sortOrder: cost?.sortOrder ?? 0,
                            availability: cost?.availability,
                            priceTiers: tiers,
                            priceSummary: rawPrice,
                            tokenRuleSummary,
                        },
                    ];
                }),
        );
    }, [capability, config, effectiveCapability, frontendModelsEnabled, modelFilter, pluginStatuses]);

    const filteredOptions = useMemo(() => {
        const q = searchText.trim().toLowerCase();
        if (!q) return allOptions;
        return allOptions.filter((option) => {
            const haystack = [
                option.displayName,
                option.model,
                option.channelLabel,
                option.description,
                ...(option.tags || []).map((tag) => tag.text),
            ]
                .filter(Boolean)
                .join(" ")
                .toLowerCase();
            return haystack.includes(q);
        });
    }, [allOptions, searchText]);

    const pickerGroups = useMemo(() => groupPickerOptions(config, filteredOptions), [config, filteredOptions]);
    const storedCurrent = value || "";
    const selectionRequirements = requirements
        ? { ...requirements, videoSeconds: undefined, imageSize: undefined, options: undefined }
        : capability
          ? { capability }
          : undefined;
    const resolvedCurrent = resolveCompatibleModel(config, storedCurrent, selectionRequirements) || storedCurrent;
    const currentOption = useMemo<PickerOptionLike | undefined>(() => {
        if (!resolvedCurrent) return undefined;
        return (
            allOptions.find((item) => item.model === resolvedCurrent && item.channelId === channelId) ||
            allOptions.find((item) => item.model === resolvedCurrent)
        );
    }, [allOptions, channelId, resolvedCurrent]);

    const current = resolvedCurrent;
    const draftCapable = Boolean(
        capability === "video" && current && videoSupportsDraftFinalize(catalogVideoCapability(config, current, channelId || currentOption?.channelId)),
    );
    const currentDisplayLabel = currentOption ? pickerOptionDisplayName(config, currentOption) : current;
    const currentRouteSuffix =
        !frontendModelsEnabled && currentOption?.channelLabel && currentOption.channelLabel !== currentDisplayLabel
            ? currentOption.channelLabel
            : "";

    const quoteRequest = useMemo(() => {
        if (!showSelectedPrice || !creditsEnabled || !current) return undefined;
        const selectedChannelId =
            channelId ||
            (capability === "image"
                ? config.imageChannelId
                : capability === "video"
                  ? config.videoChannelId
                  : capability === "audio"
                    ? config.audioChannelId
                    : config.textChannelId);
        return modelQuoteRequest(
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
            requirements,
        );
    }, [capability, channelId, config, creditsEnabled, current, requirements, showSelectedPrice]);

    const quoteRequestKey = JSON.stringify(quoteRequest || null);
    const currentTiers = useMemo(
        () => (current ? (catalogPriceTiersForModel(config, current, channelId || currentOption?.channelId) as ModelPriceTier[]) : []),
        [channelId, config, current, currentOption?.channelId],
    );
    const selectedPriceLabel = routeQuote
        ? `${(routeQuote.amountMicrocredits / 1_000_000).toLocaleString("zh-CN", { maximumFractionDigits: 6 })} 积分`
        : currentOption?.priceSummary || "";
    const tokenRuleTitle = currentTiers
        .flatMap((tier) => (tier.tokenPriceRules || []).map((rule) => tokenPriceRuleDescription(rule)))
        .filter(Boolean)
        .join("；");
    const selectedPriceTitle = [
        currentDisplayLabel || placeholder,
        currentRouteSuffix,
        routeQuote ? modelQuoteDescription(routeQuote) : selectedPriceLabel,
        tokenRuleTitle,
    ]
        .filter(Boolean)
        .join(" · ");

    const catalogMessage =
        effectiveCatalogStatus === "loading"
            ? "正在加载模型…"
            : allOptions.length > 0
              ? "模型列表刷新失败，仍可选择已加载模型。"
              : "模型列表加载失败，请重试。";

    const retryCatalog = () => {
        void loadPublicSettings();
    };

    const optionCompatibilityError = (option: PickerOptionLike): string => {
        const targetCapability = selectionRequirements?.capability;
        if (!targetCapability) return "";
        const optionChannelId = option.channelId || "";
        const optionConfig: AiConfig = {
            ...config,
            ...(targetCapability === "image"
                ? { imageChannelId: optionChannelId }
                : targetCapability === "video"
                  ? { videoChannelId: optionChannelId }
                  : targetCapability === "audio"
                    ? { audioChannelId: optionChannelId }
                    : { textChannelId: optionChannelId }),
        };
        return modelCompatibilityError(optionConfig, option.model, selectionRequirements);
    };

    useEffect(() => {
        if (!token || !showSelectedPrice || !creditsEnabled || !quoteRequest) {
            setRouteQuote(undefined);
            return;
        }
        const controller = new AbortController();
        setRouteQuote(undefined);
        quoteModel(quoteRequest, controller.signal)
            .then((payload) => setRouteQuote(payload.quote))
            .catch(() => {
                if (!controller.signal.aborted) setRouteQuote(undefined);
            });
        return () => controller.abort();
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [creditsEnabled, quoteRequestKey, showSelectedPrice, token]);

    useEffect(() => {
        const closeOtherPicker = (event: Event) => {
            if ((event as CustomEvent<string>).detail !== pickerId) setOpen(false);
        };
        window.addEventListener("model-picker-open", closeOtherPicker);
        return () => window.removeEventListener("model-picker-open", closeOtherPicker);
    }, [pickerId]);

    useEffect(() => {
        if (!open) return;
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (triggerRef.current?.contains(target) || menuRef.current?.contains(target)) return;
            setOpen(false);
        };
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        return () => window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
    }, [open]);

    const selectedGroup: ModelPickerGroup | undefined = useMemo(() => {
        if (!pickerGroups.length) return undefined;
        if (activeGroupKey) {
            const found = pickerGroups.find((group) => group.key === activeGroupKey);
            if (found) return found;
        }
        if (currentOption) {
            const containing = pickerGroups.find((group) => group.options.some((item) => item.key === currentOption.key));
            if (containing) return containing;
        }
        return pickerGroups[0];
    }, [activeGroupKey, currentOption, pickerGroups]);

    const handleSelectOption = (option: PickerOptionLike) => {
        if (optionCompatibilityError(option)) return;
        onChange(option.model, option.channelId);
        setOpen(false);
        window.requestAnimationFrame(() => triggerRef.current?.focus({ preventScroll: true }));
    };

    const focusMenuOption = (last = false) => {
        window.requestAnimationFrame(() => {
            const buttons = menuRef.current?.querySelectorAll<HTMLButtonElement>("[data-model-picker-item]:not(:disabled)");
            const target = last ? buttons?.item((buttons?.length || 1) - 1) : buttons?.item(0);
            target?.focus({ preventScroll: true });
        });
    };

    const handleTriggerKeyDown = (event: KeyboardEvent<HTMLButtonElement>) => {
        if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
        event.preventDefault();
        handleOpenChange(true);
        focusMenuOption(event.key === "ArrowUp");
    };

    const handleMenuKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Escape") {
            event.preventDefault();
            setOpen(false);
            triggerRef.current?.focus({ preventScroll: true });
            return;
        }
        const activeElement = document.activeElement as HTMLElement | null;
        const inSearchInput = activeElement?.tagName === "INPUT";
        if (event.key === "ArrowLeft") {
            if (inSearchInput) return;
            if (isTwoPaneSystemMode) {
                const activeGroupBtn = menuRef.current?.querySelector<HTMLButtonElement>('[data-model-picker-group][aria-pressed="true"]');
                if (activeGroupBtn && activeElement !== activeGroupBtn) {
                    event.preventDefault();
                    activeGroupBtn.focus({ preventScroll: true });
                }
            }
            return;
        }
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        if (inSearchInput && (event.key === "Home" || event.key === "End")) return;
        const inGroupPane = Boolean(activeElement?.closest("[data-model-picker-group-pane]"));
        const selector = inGroupPane ? "[data-model-picker-group]:not(:disabled)" : "[data-model-picker-item]:not(:disabled)";
        const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>(selector));
        if (!buttons.length) return;
        event.preventDefault();
        const activeIndex = buttons.indexOf(activeElement as HTMLButtonElement);
        let nextIndex: number;
        if (event.key === "Home") nextIndex = 0;
        else if (event.key === "End") nextIndex = buttons.length - 1;
        else if (event.key === "ArrowUp") nextIndex = activeIndex <= 0 ? (activeIndex === -1 ? buttons.length - 1 : 0) : activeIndex - 1;
        else nextIndex = activeIndex === -1 ? 0 : Math.min(buttons.length - 1, activeIndex + 1);
        buttons[nextIndex]?.focus({ preventScroll: true });
    };

    const handleOpenChange = (nextOpen: boolean) => {
        if (nextOpen && !allOptions.length && !catalogPending && !(config.publicChannels || []).some((channel) => (channel.models || []).length)) {
            onMissingConfig?.();
            return;
        }
        if (nextOpen) {
            window.dispatchEvent(new CustomEvent("model-picker-open", { detail: pickerId }));
            setSearchText("");
            const currentGroup = currentOption
                ? pickerGroups.find((group) => group.options.some((item) => item.key === currentOption.key))
                : undefined;
            setActiveGroupKey(currentGroup?.key ?? pickerGroups[0]?.key ?? null);
        }
        setOpen(nextOpen);
    };

    const isTwoPaneSystemMode = !frontendModelsEnabled;

    const renderOptionRow = (option: PickerOptionLike, showRouteAsPrimary: boolean) => {
        const isSelected = currentOption?.key === option.key;
        const disabledReason = optionCompatibilityError(option);
        const isDisabled = Boolean(disabledReason);
        const primaryTitle = isWorkflowProviderProtocol(option.protocol || "")
            ? `工作流 · ${showRouteAsPrimary ? pickerOptionRouteLabel(option) : pickerOptionDisplayName(config, option)}`
            : showRouteAsPrimary
              ? pickerOptionRouteLabel(option)
              : pickerOptionDisplayName(config, option);
        const hasTokenRules = Boolean(option.tokenRuleSummary);

        return (
            <button
                key={option.key}
                type="button"
                role="option"
                data-model-picker-item
                aria-selected={isSelected}
                aria-disabled={isDisabled}
                disabled={isDisabled}
                title={disabledReason || undefined}
                onClick={() => handleSelectOption(option)}
                className={cn(
                    "group flex w-full items-start gap-2.5 rounded-lg border px-2.5 py-2 text-left transition-colors",
                    isDisabled
                        ? "cursor-not-allowed border-transparent opacity-45 text-muted-foreground"
                        : isSelected
                          ? "border-primary/40 bg-primary/8 text-foreground"
                          : "border-transparent hover:border-border/70 hover:bg-muted/50 text-foreground",
                )}
            >
                <span className="mt-0.5 shrink-0">
                    <ModelLogo icon={option.icon} size={18} className="size-[18px]" />
                </span>
                <span className="min-w-0 flex-1 space-y-1">
                    <span className="flex items-center justify-between gap-2">
                        <span className="min-w-0 truncate text-xs font-medium leading-tight">{primaryTitle}</span>
                        <span className="flex shrink-0 items-center gap-1.5">
                            {option.availability ? <ModelAvailabilityBadge availability={option.availability} compact /> : null}
                            {isSelected ? <Check className="size-3.5 text-primary" aria-hidden="true" /> : null}
                        </span>
                    </span>
                    {disabledReason ? (
                        <span className="block line-clamp-2 text-[11px] leading-snug text-amber-600 dark:text-amber-400">{disabledReason}</span>
                    ) : option.description ? (
                        <span className="block line-clamp-2 text-[11px] leading-snug text-muted-foreground">{option.description}</span>
                    ) : null}
                    <span className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
                        <span className="flex min-w-0 flex-wrap items-center gap-1.5">
                            {creditsEnabled && option.priceSummary ? (
                                <span className="text-[11px] font-medium tabular-nums text-foreground/75">{option.priceSummary}</span>
                            ) : null}
                            {creditsEnabled && hasTokenRules ? (
                                <Tooltip title={`分时与阶梯价格：${option.tokenRuleSummary}`}>
                                    <span className="inline-flex items-center gap-0.5 rounded bg-amber-500/12 px-1 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300">
                                        <Clock className="size-2.5" aria-hidden="true" />
                                        分时优惠
                                    </span>
                                </Tooltip>
                            ) : null}
                            <ModelTagPills tags={option.tags} max={3} />
                        </span>
                        {option.availability ? <ModelHealthDots availability={option.availability} /> : null}
                    </span>
                </span>
            </button>
        );
    };

    const popoverContent = (
        <div
            ref={menuRef}
            data-canvas-no-zoom
            role="listbox"
            aria-label={placeholder}
            className={cn(
                "flex flex-col overflow-hidden rounded-lg text-foreground",
                isTwoPaneSystemMode ? "w-[min(580px,calc(100vw-24px))]" : "w-[min(340px,calc(100vw-24px))]",
            )}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onKeyDown={handleMenuKeyDown}
        >
            {/* 顶部搜索与类型筛选栏 */}
            <div className="flex flex-col gap-2 border-b border-border/70 px-2.5 py-2">
                <div className="relative flex items-center">
                    <Search className="pointer-events-none absolute left-2.5 size-3.5 text-muted-foreground" aria-hidden="true" />
                    <input
                        type="text"
                        value={searchText}
                        onChange={(event) => setSearchText(event.target.value)}
                        placeholder="搜索模型名称、渠道或标签…"
                        className="h-7 w-full rounded-md border border-border/70 bg-background/80 pl-8 pr-7 text-xs outline-none transition-colors focus:border-primary/60"
                    />
                    {searchText ? (
                        <button
                            type="button"
                            aria-label="清空搜索"
                            onClick={() => setSearchText("")}
                            className="absolute right-2 text-muted-foreground hover:text-foreground"
                        >
                            <X className="size-3.5" />
                        </button>
                    ) : null}
                </div>
                {!capability ? (
                    <div className="flex flex-wrap items-center gap-1">
                        {CAPABILITY_TABS.map((tab) => (
                            <button
                                key={tab.value}
                                type="button"
                                onClick={() => setActiveCapabilityFilter(tab.value)}
                                className={cn(
                                    "rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors",
                                    activeCapabilityFilter === tab.value
                                        ? "bg-primary/15 text-primary"
                                        : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
                                )}
                            >
                                {tab.label}
                            </button>
                        ))}
                    </div>
                ) : null}
            </div>

            {allOptions.length > 0 && catalogPending ? (
                <div role="status" className="flex items-center justify-between gap-2 border-b border-border/70 bg-muted/40 px-2.5 py-1.5 text-[11px] text-muted-foreground">
                    <span>{catalogMessage}</span>
                    {effectiveCatalogStatus === "error" ? (
                        <button type="button" onClick={retryCatalog} className="shrink-0 font-medium text-primary hover:underline">
                            重新加载
                        </button>
                    ) : null}
                </div>
            ) : null}

            {pickerGroups.length === 0 ? (
                <div className="flex flex-col items-center justify-center gap-2 px-4 py-8 text-center text-xs text-muted-foreground">
                    <span role={!searchText.trim() && catalogPending ? "status" : undefined}>
                        {searchText.trim() ? "没有匹配的模型或渠道" : catalogPending ? catalogMessage : "暂无可用模型"}
                    </span>
                    {!searchText.trim() && effectiveCatalogStatus === "error" ? (
                        <button
                            type="button"
                            onClick={retryCatalog}
                            className="rounded-md border border-border/80 bg-background px-2.5 py-1 text-xs font-medium text-foreground transition-colors hover:bg-muted"
                        >
                            重新加载
                        </button>
                    ) : null}
                </div>
            ) : isTwoPaneSystemMode ? (
                /* 系统渠道模式：左一级产品模型组 + 右二级渠道线路面板 */
                <div className="grid max-h-[380px] grid-cols-1 divide-y divide-border/70 sm:grid-cols-[224px_1fr] sm:divide-x sm:divide-y-0">
                    <div data-model-picker-group-pane className="max-h-[180px] overflow-y-auto p-1.5 sm:max-h-[380px]" aria-label="产品模型分组">
                        <div className="space-y-0.5">
                            {pickerGroups.map((group) => {
                                const isActive = selectedGroup?.key === group.key;
                                const containsCurrent = Boolean(currentOption && group.options.some((item) => item.key === currentOption.key));
                                return (
                                    <button
                                        key={group.key}
                                        type="button"
                                        data-model-picker-group
                                        aria-pressed={isActive}
                                        onClick={() => setActiveGroupKey(group.key)}
                                        onMouseEnter={() => setActiveGroupKey(group.key)}
                                        className={cn(
                                            "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left transition-colors",
                                            isActive
                                                ? "bg-primary/10 text-foreground"
                                                : containsCurrent
                                                  ? "bg-muted/40 text-foreground hover:bg-muted/70"
                                                  : "text-foreground/85 hover:bg-muted/50",
                                        )}
                                    >
                                        <span className="shrink-0">
                                            <ModelLogo icon={group.icon} size={18} className="size-[18px]" />
                                        </span>
                                        <span className="min-w-0 flex-1">
                                            <span className="flex items-center gap-1.5">
                                                <span className="truncate text-xs font-medium">{group.label}</span>
                                                {containsCurrent ? (
                                                    <span className="size-1.5 shrink-0 rounded-full bg-primary" aria-hidden="true" />
                                                ) : null}
                                            </span>
                                            <span className="mt-0.5 flex items-center justify-between gap-1.5 text-[10px] text-muted-foreground">
                                                <span className="truncate">{group.options.length} 条线路</span>
                                                <span className="flex shrink-0 items-center gap-1">
                                                    <ModelAvailabilityBadge availability={group.bestAvailability} compact />
                                                    <ModelHealthDots availability={group.bestAvailability} compact />
                                                </span>
                                            </span>
                                        </span>
                                        <ChevronRight className={cn("size-3.5 shrink-0 text-muted-foreground transition-transform", isActive && "text-primary")} />
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                    <div className="max-h-[260px] overflow-y-auto p-2 sm:max-h-[380px]" aria-label="可用渠道路线">
                        {selectedGroup ? (
                            <div className="space-y-1.5">
                                <div className="flex items-center justify-between gap-2 px-1 pb-1">
                                    <div className="flex min-w-0 items-center gap-1.5">
                                        <span className="truncate text-xs font-semibold text-foreground">{selectedGroup.label}</span>
                                        <ModelTagPills tags={selectedGroup.highlightTags} max={2} />
                                    </div>
                                    <span className="shrink-0 text-[10px] text-muted-foreground">{selectedGroup.options.length} 个渠道</span>
                                </div>
                                <div className="space-y-1">
                                    {selectedGroup.options.map((option) => renderOptionRow(option, true))}
                                </div>
                            </div>
                        ) : null}
                    </div>
                </div>
            ) : (
                /* 逻辑模型模式：单栏直接选型，保持平滑兼容 */
                <div className="max-h-[360px] space-y-1 overflow-y-auto p-1.5">
                    {pickerGroups.flatMap((group) => group.options).map((option) => renderOptionRow(option, false))}
                </div>
            )}
        </div>
    );

    return (
        <Popover
            open={open}
            onOpenChange={handleOpenChange}
            trigger="click"
            placement="bottomLeft"
            arrow={false}
            destroyOnHidden
            content={open ? popoverContent : null}
            styles={{ container: { padding: 0 } }}
            zIndex={1200}
        >
            <button
                ref={triggerRef}
                type="button"
                aria-haspopup="listbox"
                aria-expanded={open}
                className={cn(
                    "inline-flex w-fit max-w-full items-center gap-1.5 rounded-full border px-3 text-sm font-normal transition-colors",
                    canvasPill
                        ? "!h-[30px] !border-0 !bg-transparent !px-2.5 !text-xs !font-medium !shadow-none hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]"
                        : "h-8 border-input bg-transparent shadow-none hover:bg-muted/40",
                    fullWidth ? "w-full min-w-0 justify-start" : "min-w-[8rem] justify-start",
                    className,
                )}
                style={canvasPill ? { color: canvasTheme.node.text } : undefined}
                onKeyDown={handleTriggerKeyDown}
                onMouseDown={(event) => event.stopPropagation()}
                onPointerDown={(event) => event.stopPropagation()}
                title={selectedPriceTitle}
            >
                <ModelLogo icon={currentOption?.icon || modelIcon(config, current, channelId || currentOption?.channelId)} size={16} className="size-4 shrink-0" />
                <span className="min-w-0 flex-1 truncate text-left">
                    {currentDisplayLabel || placeholder}
                    {currentRouteSuffix ? <span className="ml-1 text-xs opacity-60">· {currentRouteSuffix}</span> : null}
                </span>
                {showSelectedPrice && selectedPriceLabel ? (
                    <span className="max-w-28 shrink-0 truncate text-[11px] opacity-60">{selectedPriceLabel}</span>
                ) : null}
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
                <ChevronDown className={cn("size-3.5 shrink-0 opacity-60 transition-transform", open && "rotate-180")} aria-hidden="true" />
            </button>
        </Popover>
    );
}
