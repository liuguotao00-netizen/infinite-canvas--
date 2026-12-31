import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { ArrowUp, Check, ChevronDown, Image as ImageIcon, Package, Palette, UserRound, X } from "lucide-react";
import { Button, Spin, Tooltip } from "antd";

import type {
    EcommerceBriefCharacterCard,
    EcommerceBriefProductCard,
} from "@/features/canvas/lib/canvas-anchor-cards";
import {
    DELIVERABLE_TYPES,
    FALLBACK_STYLE_PRESETS,
    OUTPUT_COUNTS,
    STYLE_GROUPS,
    TARGET_PLATFORMS,
    buildEcommerceBriefPrompt,
    formatBriefMood,
    parseStylePaletteHexes,
    resolveKnowledgePresetForDeliverable,
} from "@/features/canvas/lib/ecommerce-brief-compiler";
import type { CanvasAgentPermissionMode } from "@/features/canvas/services/api/agent-control";
import { fetchKnowledgeStylePresets } from "@/shared/api/knowledge";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { KnowledgeStylePreset } from "@/shared/types/knowledge";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";

type CanvasEcommerceBriefPopoverProps = {
    projectId: string;
    selectedImageReferences?: CanvasResourceReference[];
    selectedProductCards?: EcommerceBriefProductCard[];
    selectedCharacterCards?: EcommerceBriefCharacterCard[];
    permissionMode?: CanvasAgentPermissionMode;
    disabled?: boolean;
    onSubmitBrief: (prompt: string, referenceNodeIds: string[]) => void | Promise<void>;
};

type OpenDropdownKey = "platform" | "deliverable" | "count" | null;

type PreviewBadgeItem = {
    key: string;
    label: string;
    storageKey?: string;
    previewUrl?: string;
    kind: "product" | "character" | "image";
};

/** 企划浮层顶栏单枚参考图圆徽章：走受控 `useResourceAccessState` 解析卡库 `storageKey` 签名地址，杜绝缩略图断链。 */
function BriefReferenceBadge({
    badge,
    solidBg,
    trackBg,
    mutedColor,
}: {
    badge: PreviewBadgeItem;
    solidBg: string;
    trackBg: string;
    mutedColor: string;
}) {
    const { url, missing } = useResourceAccessState(badge.storageKey, badge.previewUrl || "");
    if (url && !missing) {
        return (
            <img
                src={url}
                alt={badge.label}
                className="size-5 rounded-full object-cover"
                style={{ boxShadow: `0 0 0 1.5px ${solidBg}` }}
            />
        );
    }
    return (
        <span
            className="grid size-5 place-items-center rounded-full"
            style={{
                background: trackBg,
                color: mutedColor,
                boxShadow: `0 0 0 1.5px ${solidBg}`,
            }}
        >
            {badge.kind === "product" ? (
                <Package className="size-3" />
            ) : badge.kind === "character" ? (
                <UserRound className="size-3" />
            ) : (
                <ImageIcon className="size-3" />
            )}
        </span>
    );
}

/**
 * 可视化风格色板 & 电商企划起手浮层（方案 E · 苹果 / Linear 极致原生克制流）：
 * - 496px 宽，顶部直接由 3 枚轻柔参数词槽（平台 / 类型 / 张数）+ 已选参考图叠放缩略图开篇；
 * - 极简下划线分组导航 + 2 列去边框三联叠球色票行，选态柔和克制，全界面严格 12px 统一字号；
 * - 底部一体化无框输入即发条，回车或点击箭头直接切换知识库预设并提交强约束企划指令。
 */
export function CanvasEcommerceBriefPopover({
    projectId,
    selectedImageReferences = [],
    selectedProductCards = [],
    selectedCharacterCards = [],
    permissionMode = "request_approval",
    disabled = false,
    onSubmitBrief,
}: CanvasEcommerceBriefPopoverProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const isDark = colorTheme === "dark";
    const addKnowledgePresets = useKnowledgeStore((state) => state.addPresets);

    const buttonRef = useRef<HTMLSpanElement>(null);
    const panelRef = useRef<HTMLDivElement>(null);
    const hasFetchedRef = useRef(false);

    const [open, setOpen] = useState(false);
    const [openDropdown, setOpenDropdown] = useState<OpenDropdownKey>(null);
    const [buttonRect, setButtonRect] = useState<DOMRect | null>(null);
    const [loadingStyles, setLoadingStyles] = useState(false);
    const [styles, setStyles] = useState<KnowledgeStylePreset[]>(() => [...FALLBACK_STYLE_PRESETS]);

    const [platform, setPlatform] = useState<string>(TARGET_PLATFORMS[0]);
    const [deliverableType, setDeliverableType] = useState<string>(DELIVERABLE_TYPES[0]);
    const [count, setCount] = useState<number>(OUTPUT_COUNTS[1]);
    const [activeGroup, setActiveGroup] = useState<string>("全部");
    const [selectedStyleKey, setSelectedStyleKey] = useState<string>(FALLBACK_STYLE_PRESETS[0]!.key);
    const [extraNotes, setExtraNotes] = useState("");

    // 打开时懒加载后台视觉风格预设，成功且非空则替换兜底目录；失败/空库静默保留兜底避免空白
    useEffect(() => {
        if (!open || hasFetchedRef.current) return;
        let cancelled = false;
        setLoadingStyles(true);
        void fetchKnowledgeStylePresets()
            .then((items) => {
                if (cancelled) return;
                hasFetchedRef.current = true;
                if (Array.isArray(items) && items.length > 0) {
                    setStyles(items);
                    setSelectedStyleKey((current) =>
                        items.some((item) => item.key === current) ? current : items[0]!.key,
                    );
                }
            })
            .catch(() => {
                // 保持兜底默认风格，不中断用户企划起手
            })
            .finally(() => {
                if (!cancelled) setLoadingStyles(false);
            });
        return () => {
            cancelled = true;
        };
    }, [open]);

    useEffect(() => {
        if (!open) {
            setOpenDropdown(null);
            return;
        }
        const syncPosition = () => setButtonRect(buttonRef.current?.getBoundingClientRect() || null);
        const closeOnOutsidePointer = (event: PointerEvent) => {
            const target = event.target;
            if (!(target instanceof Node)) return;
            if (buttonRef.current?.contains(target) || panelRef.current?.contains(target)) return;
            if (document.activeElement instanceof HTMLElement && panelRef.current?.contains(document.activeElement)) {
                document.activeElement.blur();
            }
            setOpen(false);
        };
        const closeOnEsc = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            if (openDropdown) {
                setOpenDropdown(null);
            } else {
                setOpen(false);
            }
        };

        syncPosition();
        window.addEventListener("resize", syncPosition);
        window.addEventListener("scroll", syncPosition, true);
        window.addEventListener("pointerdown", closeOnOutsidePointer, true);
        window.addEventListener("keydown", closeOnEsc);
        return () => {
            window.removeEventListener("resize", syncPosition);
            window.removeEventListener("scroll", syncPosition, true);
            window.removeEventListener("pointerdown", closeOnOutsidePointer, true);
            window.removeEventListener("keydown", closeOnEsc);
        };
    }, [open, openDropdown]);

    const filteredStyles = useMemo(() => {
        if (activeGroup === "全部") return styles;
        return styles.filter((item) => item.group === activeGroup);
    }, [activeGroup, styles]);

    const selectedStyle = useMemo(
        () => styles.find((item) => item.key === selectedStyleKey) ?? styles[0] ?? FALLBACK_STYLE_PRESETS[0]!,
        [selectedStyleKey, styles],
    );

    const targetKnowledgePreset = resolveKnowledgePresetForDeliverable(deliverableType);

    const handleSendBrief = () => {
        if (disabled) return;
        addKnowledgePresets(projectId, [targetKnowledgePreset]);
        const prompt = buildEcommerceBriefPrompt({
            platform,
            deliverableType,
            count,
            style: selectedStyle,
            extraNotes,
            selectedImages: selectedImageReferences,
            selectedProductCards,
            selectedCharacterCards,
            permissionMode,
        });
        const referenceNodeIds = Array.from(
            new Set([
                ...selectedProductCards.map((card) => card.nodeId),
                ...selectedCharacterCards.map((char) => char.nodeId),
                ...selectedImageReferences.map((item) => item.nodeId),
            ]),
        );
        setOpenDropdown(null);
        setOpen(false);
        void onSubmitBrief(prompt, referenceNodeIds);
    };

    const hairline = isDark ? "rgba(255, 255, 255, 0.09)" : "rgba(15, 23, 42, 0.08)";
    const borderStrong = isDark ? "rgba(255, 255, 255, 0.28)" : "rgba(15, 23, 42, 0.22)";
    const trackBg = isDark ? "rgba(255, 255, 255, 0.065)" : "rgba(15, 23, 42, 0.048)";
    const hoverBg = isDark ? "rgba(255, 255, 255, 0.06)" : "rgba(15, 23, 42, 0.045)";
    const activeSoftBg = isDark ? "rgba(255, 255, 255, 0.105)" : "rgba(15, 23, 42, 0.075)";
    const solidBg = isDark ? "#16161a" : "#ffffff";
    const accentBg = isDark ? "#f4f4f5" : "#18181b";
    const accentFg = isDark ? "#111113" : "#ffffff";
    const swatchRing = isDark ? "rgba(255, 255, 255, 0.18)" : "rgba(15, 23, 42, 0.12)";
    const menuShadow = isDark
        ? "0 20px 48px rgba(0, 0, 0, 0.65), 0 2px 10px rgba(0, 0, 0, 0.4)"
        : "0 18px 44px rgba(15, 23, 42, 0.13), 0 2px 8px rgba(15, 23, 42, 0.05)";

    const renderTokenDropdown = <T extends string | number>(
        key: Exclude<OpenDropdownKey, null>,
        ariaLabel: string,
        displayValue: string,
        options: readonly T[],
        formatOption: (opt: T) => string,
        isOptionActive: (opt: T) => boolean,
        onSelect: (opt: T) => void,
    ) => {
        const isOpen = openDropdown === key;
        return (
            <span className="relative inline-flex">
                <button
                    type="button"
                    aria-label={ariaLabel}
                    aria-haspopup="listbox"
                    aria-expanded={isOpen}
                    className="inline-flex h-[26px] cursor-pointer items-center gap-1 rounded-[7px] px-2.5 text-[12px] font-medium leading-[18px] transition-colors"
                    style={{
                        background: isOpen ? activeSoftBg : trackBg,
                        color: theme.node.text,
                        boxShadow: isOpen ? `inset 0 0 0 1px ${borderStrong}` : "none",
                    }}
                    onClick={(event) => {
                        event.stopPropagation();
                        setOpenDropdown((current) => (current === key ? null : key));
                    }}
                >
                    <span>{displayValue}</span>
                    <ChevronDown className="size-3 shrink-0" style={{ color: theme.node.faint }} />
                </button>
                {isOpen ? (
                    <div
                        role="listbox"
                        aria-label={ariaLabel}
                        className="absolute top-[calc(100%+6px)] left-0 z-50 min-w-[148px] rounded-[12px] border p-1"
                        style={{
                            background: solidBg,
                            borderColor: hairline,
                            boxShadow: menuShadow,
                        }}
                        onClick={(event) => event.stopPropagation()}
                    >
                        {options.map((opt) => {
                            const active = isOptionActive(opt);
                            const label = formatOption(opt);
                            return (
                                <button
                                    key={String(opt)}
                                    type="button"
                                    role="option"
                                    aria-selected={active}
                                    className="flex h-8 w-full cursor-pointer items-center justify-between gap-2 rounded-[8px] px-2.5 text-left text-[12px] leading-[18px] transition-colors"
                                    style={{
                                        background: active ? trackBg : "transparent",
                                        color: active ? theme.node.text : theme.node.muted,
                                        fontWeight: active ? 500 : 400,
                                    }}
                                    onMouseEnter={(event) => {
                                        if (!active) event.currentTarget.style.background = hoverBg;
                                    }}
                                    onMouseLeave={(event) => {
                                        if (!active) event.currentTarget.style.background = "transparent";
                                    }}
                                    onClick={() => {
                                        onSelect(opt);
                                        setOpenDropdown(null);
                                    }}
                                >
                                    <span>{label}</span>
                                    {active ? <Check className="size-3 shrink-0" strokeWidth={2.5} /> : null}
                                </button>
                            );
                        })}
                    </div>
                ) : null}
            </span>
        );
    };

    const previewBadges = useMemo<PreviewBadgeItem[]>(() => {
        const badges: PreviewBadgeItem[] = [];
        for (const card of selectedProductCards) {
            badges.push({
                key: `prod-${card.nodeId}`,
                label: card.name,
                storageKey: card.storageKey,
                previewUrl: card.previewUrl,
                kind: "product",
            });
        }
        for (const char of selectedCharacterCards) {
            badges.push({
                key: `char-${char.nodeId}`,
                label: char.name,
                storageKey: char.storageKey,
                previewUrl: char.previewUrl,
                kind: "character",
            });
        }
        for (const ref of selectedImageReferences) {
            badges.push({
                key: `img-${ref.nodeId}`,
                label: ref.title || ref.label,
                storageKey: ref.storageKey,
                previewUrl: ref.previewUrl,
                kind: "image",
            });
        }
        return badges;
    }, [selectedCharacterCards, selectedImageReferences, selectedProductCards]);

    const refSummaryTitle = useMemo(() => {
        const parts: string[] = [];
        if (selectedProductCards.length > 0) {
            parts.push(
                `商品卡：${selectedProductCards
                    .map((card) => `${card.name}（${card.activeImageCount} 张激活图）`)
                    .join("、")}`,
            );
        }
        if (selectedCharacterCards.length > 0) {
            parts.push(
                `角色卡：${selectedCharacterCards
                    .map((char) => `${char.name}（${char.activeImageCount} 张激活图）`)
                    .join("、")}`,
            );
        }
        if (selectedImageReferences.length > 0) {
            parts.push(
                `参考图 ${selectedImageReferences.length} 张：${selectedImageReferences
                    .map((img) => img.title || img.label)
                    .join("、")}`,
            );
        }
        if (parts.length === 0) {
            return "当前未选中参考图，可在画布点选商品卡/商品图或直接文字起手";
        }
        return `已自动附带 ${parts.join(" · ")}`;
    }, [selectedCharacterCards, selectedImageReferences, selectedProductCards]);

    const panel = open && buttonRect ? (() => {
        const width = 496;
        const gap = 8;
        const margin = 12;
        const maxHeight = Math.min(520, Math.max(320, buttonRect.top - margin * 2));
        const style = {
            position: "fixed" as const,
            zIndex: 1200,
            width,
            maxWidth: "calc(100vw - 24px)",
            left: Math.max(margin, Math.min(window.innerWidth - width - margin, buttonRect.left)),
            bottom: window.innerHeight - buttonRect.top + gap,
            maxHeight,
            background: isDark ? "rgba(22, 22, 26, 0.97)" : "rgba(255, 255, 255, 0.97)",
            border: `1px solid ${hairline}`,
            borderRadius: 16,
            boxShadow: isDark
                ? "0 32px 72px rgba(0, 0, 0, 0.66), 0 2px 12px rgba(0, 0, 0, 0.42)"
                : "0 28px 68px rgba(15, 23, 42, 0.12), 0 2px 10px rgba(15, 23, 42, 0.05)",
            overflow: "visible",
            color: theme.node.text,
            fontSize: 12,
            lineHeight: "18px",
        };

        return createPortal(
            <div
                ref={panelRef}
                data-canvas-ecommerce-brief-popover="true"
                className={`flex flex-col ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={style}
                onPointerDown={(event) => event.stopPropagation()}
                onMouseDown={(event) => event.stopPropagation()}
                onClick={() => {
                    if (openDropdown) setOpenDropdown(null);
                }}
            >
                {/* 顶栏直接融合参数词槽（零多余标题栏与套框） */}
                <div
                    className="flex shrink-0 items-center justify-between gap-2 border-b px-4 py-3"
                    style={{ borderColor: hairline }}
                >
                    <div className="flex flex-wrap items-center gap-1.5">
                        {renderTokenDropdown(
                            "platform",
                            "选择目标平台",
                            platform,
                            TARGET_PLATFORMS,
                            (opt) => opt,
                            (opt) => opt === platform,
                            (opt) => setPlatform(opt),
                        )}
                        {renderTokenDropdown(
                            "deliverable",
                            "选择出图类型",
                            deliverableType,
                            DELIVERABLE_TYPES,
                            (opt) => opt,
                            (opt) => opt === deliverableType,
                            (opt) => setDeliverableType(opt),
                        )}
                        {renderTokenDropdown(
                            "count",
                            "选择生成张数",
                            `${count} 张`,
                            OUTPUT_COUNTS,
                            (opt) => `${opt} 张`,
                            (opt) => opt === count,
                            (opt) => setCount(opt),
                        )}
                    </div>

                    <div className="flex shrink-0 items-center gap-2">
                        {previewBadges.length > 0 ? (
                            <Tooltip title={refSummaryTitle}>
                                <span
                                    className="inline-flex items-center -space-x-1.5"
                                    aria-label={refSummaryTitle}
                                >
                                    {previewBadges.slice(0, 3).map((badge) => (
                                        <BriefReferenceBadge
                                            key={badge.key}
                                            badge={badge}
                                            solidBg={solidBg}
                                            trackBg={trackBg}
                                            mutedColor={theme.node.muted}
                                        />
                                    ))}
                                </span>
                            </Tooltip>
                        ) : (
                            <Tooltip title={refSummaryTitle}>
                                <span
                                    className="inline-flex items-center text-[12px] leading-[18px]"
                                    style={{ color: theme.node.faint }}
                                    aria-label={refSummaryTitle}
                                >
                                    <ImageIcon className="size-3.5" />
                                </span>
                            </Tooltip>
                        )}
                        <button
                            type="button"
                            aria-label="关闭风格企划浮层"
                            onClick={() => setOpen(false)}
                            className="inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-lg opacity-55 transition-opacity hover:opacity-100"
                            style={{ color: theme.node.muted }}
                        >
                            <X className="size-3.5" />
                        </button>
                    </div>
                </div>

                {/* 极简下划线分组导航 */}
                <div
                    className="flex shrink-0 items-center gap-4 overflow-x-auto border-b px-4"
                    style={{ borderColor: hairline }}
                    role="tablist"
                    aria-label="视觉风格分组"
                >
                    {STYLE_GROUPS.map((group) => {
                        const active = activeGroup === group;
                        return (
                            <button
                                key={group}
                                type="button"
                                role="tab"
                                aria-selected={active}
                                className="relative shrink-0 cursor-pointer py-2.5 text-[12px] leading-[18px] transition-colors"
                                style={{
                                    color: active ? theme.node.text : theme.node.muted,
                                    fontWeight: active ? 600 : 400,
                                }}
                                onClick={() => setActiveGroup(group)}
                            >
                                <span>{group}</span>
                                {active ? (
                                    <span
                                        aria-hidden="true"
                                        className="absolute inset-x-0 bottom-0 h-[1.5px] rounded-full"
                                        style={{ background: theme.node.text }}
                                    />
                                ) : null}
                            </button>
                        );
                    })}
                </div>

                {/* 2 列去边框纯净三联叠球色票行 */}
                <div className="min-h-0 flex-1 overflow-y-auto p-2.5" style={{ maxHeight: 288 }}>
                    <Spin spinning={loadingStyles} size="small">
                        <div
                            className="grid grid-cols-2 gap-1"
                            role="listbox"
                            aria-label="商业视觉风格色板"
                        >
                            {filteredStyles.map((preset) => {
                                const active = selectedStyle.key === preset.key;
                                const swatches = parseStylePaletteHexes(preset.palette);
                                return (
                                    <button
                                        key={preset.key}
                                        type="button"
                                        role="option"
                                        aria-selected={active}
                                        aria-label={preset.label}
                                        title={preset.summary}
                                        className="flex cursor-pointer items-center gap-3 rounded-[10px] px-2.5 py-2 text-left transition-colors"
                                        style={{
                                            background: active ? activeSoftBg : "transparent",
                                        }}
                                        onMouseEnter={(event) => {
                                            if (!active) event.currentTarget.style.background = hoverBg;
                                        }}
                                        onMouseLeave={(event) => {
                                            if (!active) event.currentTarget.style.background = "transparent";
                                        }}
                                        onClick={() => setSelectedStyleKey(preset.key)}
                                    >
                                        {/* 三色圆润叠球色票 */}
                                        <span className="relative flex h-6 w-10 shrink-0 items-center" aria-hidden="true">
                                            {swatches.map((hex, index) => (
                                                <span
                                                    key={`${preset.key}-swatch-${index}`}
                                                    data-swatch-hex={hex}
                                                    className="absolute size-5 rounded-full"
                                                    style={{
                                                        left: index * 10,
                                                        backgroundColor: hex,
                                                        boxShadow: `0 0 0 1.5px ${solidBg}, 0 0 0 2.2px ${swatchRing}`,
                                                    }}
                                                />
                                            ))}
                                        </span>
                                        <span className="min-w-0 flex-1 flex flex-col">
                                            <span
                                                className="truncate text-[12px] font-medium leading-[18px]"
                                                style={{ color: theme.node.text }}
                                            >
                                                {preset.label}
                                            </span>
                                            <span
                                                className="truncate text-[12px] leading-[18px]"
                                                style={{ color: theme.node.faint }}
                                            >
                                                {formatBriefMood(preset.summary)}
                                            </span>
                                        </span>
                                        <span
                                            className="grid w-4 shrink-0 place-items-center"
                                            style={{ color: theme.node.text }}
                                            aria-hidden="true"
                                        >
                                            {active ? <Check className="size-3.5" strokeWidth={2.4} /> : null}
                                        </span>
                                    </button>
                                );
                            })}
                        </div>
                    </Spin>
                </div>

                {/* 底部极简输入即发条 */}
                <div
                    className="flex shrink-0 items-center gap-2 border-t px-3 py-2.5"
                    style={{ borderColor: hairline }}
                >
                    <input
                        type="text"
                        value={extraNotes}
                        onChange={(event) => setExtraNotes(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                                event.preventDefault();
                                handleSendBrief();
                            }
                        }}
                        placeholder="补充商品名或要求，回车开始企划…"
                        aria-label="补充企划说明"
                        className="h-8 min-w-0 flex-1 border-0 bg-transparent px-2 text-[12px] leading-[18px] outline-none"
                        style={{ color: theme.node.text }}
                    />
                    <button
                        type="button"
                        disabled={disabled}
                        aria-label="发送企划"
                        title="开始企划"
                        onClick={handleSendBrief}
                        className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-[9px] border-0 transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-40"
                        style={{ background: accentBg, color: accentFg }}
                    >
                        <ArrowUp className="size-4" strokeWidth={2.1} aria-hidden="true" />
                    </button>
                </div>
            </div>,
            document.body,
        );
    })() : null;

    return (
        <>
            <span ref={buttonRef} className="relative inline-flex">
                <Tooltip title="电商视觉企划与风格色板" open={open ? false : undefined}>
                    <Button
                        type="text"
                        disabled={disabled}
                        className="!h-7 !min-w-7 !rounded-lg !px-1.5"
                        style={{
                            color: open ? theme.node.text : theme.node.muted,
                            background: open ? trackBg : undefined,
                        }}
                        aria-label="风格企划"
                        aria-expanded={open}
                        onClick={() => setOpen((current) => !current)}
                    >
                        <Palette className="size-3.5" />
                    </Button>
                </Tooltip>
            </span>
            {panel}
        </>
    );
}
