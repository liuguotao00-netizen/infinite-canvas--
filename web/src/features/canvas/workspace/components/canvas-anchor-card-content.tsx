/**
 * 画布锚点卡（角色卡 / 商品卡）L3 纯 UI 海报式渲染器：
 * - 严格零网络请求：仅通过 props 消费节点数据与 onUpdateNodeMetadata / onEditAnchorCard 回调；
 * - 严格遵循 canvasThemes 浅/深色切换语义，支持角色多套服装零弹窗即时切换、
 *   商品多角度预览/勾选参与生成与透明抠图（cutout）棋盘格衬底高亮。
 */
import { useMemo, useState, type CSSProperties, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { AlertTriangle, BookmarkCheck, Check, ChevronDown, Image as ImageIcon, Mic, Pencil, RefreshCw, Shirt, ShoppingBag } from "lucide-react";

import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { scanSellingPointsCompliance } from "@/shared/lib/ad-compliance";
import { getTransparentCheckerboardStyle } from "@/shared/lib/anchor-cards";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasProductImage } from "@/shared/types/canvas-node";
import { buildAnchorCardSummary, normalizeCharacterCardData, normalizeProductCardData, productImageAngleLabel, selectCharacterOutfit, toggleProductActiveImage } from "@/features/canvas/lib/canvas-anchor-cards";
import type { NodeContentRendererProps } from "./canvas-node-types";

type BadgeTone = "emerald" | "amber" | "rose" | "sky" | "neutral";

/** 阻止卡片内局部控件交互冒泡至画布拖拽/双击逻辑。 */
function stopPropagation(event: MouseEvent | PointerEvent) {
    event.stopPropagation();
}

const STOP_EVENTS = { onMouseDown: stopPropagation, onPointerDown: stopPropagation, onDoubleClick: stopPropagation } as const;

const BADGE_CLASS: Record<"dark" | "light", Record<BadgeTone, string>> = {
    dark: { emerald: "bg-emerald-500/22 text-emerald-300", amber: "bg-amber-500/24 text-amber-200", rose: "bg-rose-500/26 text-rose-200", sky: "bg-sky-500/22 text-sky-200", neutral: "bg-white/14 text-white/82" },
    light: { emerald: "bg-emerald-500/14 text-emerald-700", amber: "bg-amber-500/16 text-amber-700", rose: "bg-rose-500/14 text-rose-700", sky: "bg-sky-500/12 text-sky-700", neutral: "" },
};

function isDarkCanvasTheme(theme: CanvasTheme): boolean {
    return theme.canvas.background === "#09090b";
}

/** 统一解析卡片封面/商品图地址并追踪图片加载失败态。 */
function useCardImage(storageKey?: string, previewUrl?: string) {
    const { url, missing } = useResourceAccessState(storageKey, previewUrl || "");
    const [brokenSrc, setBrokenSrc] = useState("");
    const ready = Boolean(url && !missing && brokenSrc !== url);
    return {
        src: url,
        ready,
        missing,
        onLoad: () => { if (brokenSrc === url) setBrokenSrc(""); },
        onError: () => setBrokenSrc(url),
    };
}

/** 商品透明主体（cutout）柔和棋盘格衬底（复用共享单源，按浅/深色主题自动切换对比度）。 */
function cutoutCheckerboardStyle(isDark: boolean): CSSProperties {
    return getTransparentCheckerboardStyle(isDark ? "dark" : "light", 16);
}

function bottomFooterGradient(onDarkBackdrop: boolean, isDark: boolean): string {
    if (onDarkBackdrop) return "linear-gradient(to top, rgba(9,9,11,0.90) 0%, rgba(9,9,11,0.60) 58%, rgba(9,9,11,0) 100%)";
    return isDark
        ? "linear-gradient(to top, rgba(24,24,27,0.94) 0%, rgba(24,24,27,0.72) 62%, rgba(24,24,27,0) 100%)"
        : "linear-gradient(to top, rgba(255,255,255,0.95) 0%, rgba(255,255,255,0.78) 62%, rgba(255,255,255,0) 100%)";
}

function topPillStyle(selected: boolean, onDarkBackdrop: boolean, theme: CanvasTheme): { className: string; style?: CSSProperties } {
    if (selected) {
        return { className: onDarkBackdrop ? "border-white/50 bg-white/90 text-zinc-900 shadow-sm" : "border-zinc-900 bg-zinc-900 text-white shadow-sm" };
    }
    if (onDarkBackdrop) {
        return { className: "border-white/15 bg-black/52 text-white/85 hover:border-white/35 hover:bg-black/70" };
    }
    return { className: "", style: { background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text } };
}

function shortProductAngleLabel(angle: CanvasProductImage["angle"]): string {
    return angle === "cutout" ? "透明" : productImageAngleLabel(angle);
}

function AnchorCardBadge({ tone, onDarkBackdrop, theme, title, className = "", children }: { tone: BadgeTone; onDarkBackdrop: boolean; theme: CanvasTheme; title?: string; className?: string; children: ReactNode }) {
    const toneClass = onDarkBackdrop ? BADGE_CLASS.dark[tone] : BADGE_CLASS.light[tone];
    const style = !onDarkBackdrop && tone === "neutral" ? { background: theme.toolbar.activeBg, color: theme.node.muted } : undefined;
    return (
        <span title={title} className={`inline-flex items-center gap-1 rounded-full px-1.5 py-0.5 text-[10px] font-medium leading-none ${toneClass} ${className}`} style={style}>
            {children}
        </span>
    );
}

/** 角色卡 / 商品卡共用海报外壳：统一主视觉层、透明棋盘格衬底、无图占位、顶部胶囊槽、悬浮编辑入口与底部渐变条。 */
function AnchorCardPosterShell({
    image,
    alt,
    isCutout = false,
    isDark,
    onDarkBackdrop,
    theme,
    emptyIcon,
    emptyText,
    editButtonLabel,
    emptyActionLabel,
    onEdit,
    topBar,
    footer,
}: {
    image: ReturnType<typeof useCardImage>;
    alt: string;
    isCutout?: boolean;
    isDark: boolean;
    onDarkBackdrop: boolean;
    theme: CanvasTheme;
    emptyIcon: ReactNode;
    emptyText: string;
    editButtonLabel: string;
    emptyActionLabel: string;
    onEdit?: () => void;
    topBar?: ReactNode;
    footer: ReactNode;
}) {
    const containerStyle: CSSProperties = image.ready && isCutout ? cutoutCheckerboardStyle(isDark) : { background: image.ready ? "#111114" : theme.node.fill };
    const editBtnStyle: CSSProperties = onDarkBackdrop
        ? { background: "rgba(18, 18, 22, 0.62)", borderColor: "rgba(255, 255, 255, 0.18)", color: "rgba(255, 255, 255, 0.92)" }
        : { background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text };

    return (
        <div className="relative isolate flex h-full w-full flex-col overflow-hidden rounded-[inherit]" style={containerStyle}>
            {image.ready ? (
                <>
                    {!isCutout ? (
                        <img src={image.src} alt="" aria-hidden="true" draggable={false} className="pointer-events-none absolute inset-0 -z-10 h-full w-full scale-125 select-none object-cover opacity-42 blur-2xl saturate-125" />
                    ) : null}
                    <img
                        src={image.src}
                        alt={alt}
                        draggable={false}
                        onDragStart={(event) => event.preventDefault()}
                        onLoad={image.onLoad}
                        onError={image.onError}
                        className={`pointer-events-none absolute inset-0 h-full w-full select-none object-contain px-3 pb-14 pt-10 ${isCutout ? "drop-shadow-[0_12px_22px_rgba(0,0,0,0.22)]" : "drop-shadow-[0_14px_26px_rgba(0,0,0,0.42)]"}`}
                    />
                </>
            ) : (
                <div
                    className="group/empty flex h-full w-full flex-col items-center justify-center gap-2.5 px-4 pb-16 pt-10 text-center select-none"
                    style={{
                        color: theme.node.text,
                        backgroundImage: isDark
                            ? "radial-gradient(64% 60% at 14% 12%, rgba(99, 102, 241, 0.08) 0%, transparent 64%), radial-gradient(58% 54% at 86% 86%, rgba(56, 189, 248, 0.065) 0%, transparent 66%)"
                            : "radial-gradient(64% 60% at 14% 12%, rgba(167, 139, 250, 0.11) 0%, transparent 64%), radial-gradient(58% 54% at 86% 86%, rgba(125, 211, 252, 0.11) 0%, transparent 66%)",
                    }}
                >
                    <div className="opacity-35 transition-[opacity,transform] duration-200 group-hover/empty:-translate-y-0.5 group-hover/empty:opacity-75 [&_svg]:size-8 [&_svg]:stroke-[1.35]">
                        {emptyIcon}
                    </div>
                    <span className="text-[13px] opacity-45 transition-opacity duration-200 group-hover/empty:opacity-80">
                        {emptyText}
                    </span>
                    {onEdit ? (
                        <button
                            type="button"
                            className="mt-0.5 inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border-0 bg-black/[0.06] px-3 text-xs font-medium text-inherit transition-colors hover:bg-black/[0.11] dark:bg-white/[0.08] dark:hover:bg-white/[0.15]"
                            {...STOP_EVENTS}
                            onClick={(event) => { event.stopPropagation(); onEdit(); }}
                        >
                            <Pencil className="size-3" />
                            <span>{emptyActionLabel}</span>
                        </button>
                    ) : null}
                </div>
            )}

            {topBar ? (
                <div className={`absolute left-2.5 top-2.5 z-20 flex items-center gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden ${onEdit ? "right-11" : "right-2.5"}`} {...STOP_EVENTS}>
                    {topBar}
                </div>
            ) : null}

            {onEdit ? (
                <button
                    type="button"
                    title={editButtonLabel}
                    aria-label={editButtonLabel}
                    className="absolute right-2.5 top-2.5 z-20 flex size-7 cursor-pointer items-center justify-center rounded-full border opacity-75 backdrop-blur-md transition-all hover:scale-105 hover:opacity-100"
                    style={editBtnStyle}
                    {...STOP_EVENTS}
                    onClick={(event) => { event.stopPropagation(); onEdit(); }}
                >
                    <Pencil className="size-3.5" />
                </button>
            ) : null}

            <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex flex-col gap-1.5 px-3.5 pb-3 pt-10" style={{ background: bottomFooterGradient(onDarkBackdrop, isDark) }}>
                {footer}
            </div>
        </div>
    );
}

/** 角色卡右下角影策同款极简圆形状态指示灯（形象就绪 / 声音绑定 / 卡库新版）。 */
function CharacterStatusDot({
    ready,
    accent = "emerald",
    label,
    onDarkBackdrop,
    theme,
    children,
}: {
    ready: boolean;
    accent?: "emerald" | "sky";
    label: string;
    onDarkBackdrop: boolean;
    theme: CanvasTheme;
    children: ReactNode;
}) {
    const style: CSSProperties | undefined = !onDarkBackdrop
        ? {
              background: ready ? theme.toolbar.panel : theme.node.panel,
              borderColor: theme.toolbar.border,
              color: ready ? theme.node.text : theme.node.muted,
          }
        : undefined;
    return (
        <span
            title={label}
            aria-label={label}
            className={`relative grid size-6 place-items-center rounded-full border backdrop-blur-md ${
                onDarkBackdrop
                    ? ready
                        ? "border-white/25 bg-white/16 text-white"
                        : "border-white/12 bg-white/[0.04] text-white/38"
                    : ""
            }`}
            style={style}
        >
            {children}
            {ready ? (
                <span
                    className={`absolute -right-px -top-px size-1.5 rounded-full ${accent === "sky" ? "bg-sky-400" : "bg-emerald-400"}`}
                    aria-hidden="true"
                />
            ) : null}
        </span>
    );
}

/** 角色卡海报节点渲染器：完整对齐影策画布角色卡——极简眉标、多造型才显示下拉胶囊、右下双圆指示灯。 */
function CharacterCardNodeContent({ node, theme, readOnly, anchorCardRemoteRevision, onUpdateNodeMetadata, onEditAnchorCard }: NodeContentRendererProps) {
    const isDark = isDarkCanvasTheme(theme);
    const card = useMemo(() => normalizeCharacterCardData(node.metadata?.characterCard), [node.metadata?.characterCard]);
    const [readOnlyOutfitId, setReadOnlyOutfitId] = useState("");

    const preferredId = readOnly && readOnlyOutfitId ? readOnlyOutfitId : card.selectedOutfitId;
    const activeOutfit = (preferredId ? card.outfits.find((item) => item.id === preferredId) : undefined) ?? card.outfits[0];
    const cover = useCardImage(activeOutfit?.storageKey, activeOutfit?.previewUrl);
    const onDarkBackdrop = cover.ready || isDark;

    const displayName = card.name || node.title || "未命名角色";
    const voiceBound = Boolean(card.voiceId || card.voiceName || card.voiceSampleResourceKey || card.voiceSampleUrl);
    const subtitle =
        card.role ||
        (voiceBound && card.voiceName ? `声音 · ${card.voiceName}` : [card.gender, card.age].filter(Boolean).join(" · ") || card.bodyStyle || "角色卡");
    const fromLibrary = Boolean(node.metadata?.sourceCardId);
    const hasRemoteUpdate = Boolean(
        !readOnly &&
            fromLibrary &&
            anchorCardRemoteRevision &&
            node.metadata?.sourceCardRevision &&
            anchorCardRemoteRevision > node.metadata.sourceCardRevision,
    );
    const initial = Array.from(displayName.trim())[0] || "角";
    const canSwitchOutfits = card.outfits.length > 1;
    const onEdit = !readOnly && onEditAnchorCard ? () => onEditAnchorCard(node) : undefined;

    const handleSelectOutfit = (outfitId: string) => {
        if (!canSwitchOutfits || outfitId === activeOutfit?.id) return;
        if (readOnly) {
            setReadOnlyOutfitId(outfitId);
            return;
        }
        const nextCard = selectCharacterOutfit(card, outfitId);
        onUpdateNodeMetadata?.(node.id, { characterCard: nextCard, content: buildAnchorCardSummary(nextCard) });
    };

    const editBtnStyle: CSSProperties = onDarkBackdrop
        ? { background: "rgba(18, 18, 22, 0.56)", borderColor: "rgba(255, 255, 255, 0.16)", color: "rgba(255, 255, 255, 0.9)" }
        : { background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text };

    return (
        <div
            className="group/char-card relative isolate flex h-full w-full flex-col overflow-hidden rounded-[inherit]"
            style={{ background: cover.ready ? "#111114" : theme.node.fill }}
        >
            {cover.ready ? (
                <>
                    <img
                        src={cover.src}
                        alt=""
                        aria-hidden="true"
                        draggable={false}
                        className="pointer-events-none absolute inset-0 -z-10 h-full w-full scale-125 select-none object-cover opacity-50 blur-2xl saturate-125"
                    />
                    <img
                        src={cover.src}
                        alt={displayName}
                        draggable={false}
                        onDragStart={(event) => event.preventDefault()}
                        onLoad={cover.onLoad}
                        onError={cover.onError}
                        className="pointer-events-none absolute inset-x-0 top-0 h-[calc(100%-40px)] w-full select-none object-contain px-3 pt-3 drop-shadow-[0_18px_30px_rgba(0,0,0,0.45)]"
                    />
                </>
            ) : (
                <div
                    className="absolute inset-0 grid place-items-center pb-10"
                    style={{
                        background: isDark
                            ? "radial-gradient(circle at 50% 36%, rgba(255,255,255,0.10), transparent 60%)"
                            : "radial-gradient(circle at 50% 36%, rgba(24,24,27,0.06), transparent 60%)",
                    }}
                >
                    <span
                        className="grid size-20 place-items-center rounded-full border text-3xl font-normal"
                        style={{
                            borderColor: isDark ? "rgba(255,255,255,0.15)" : theme.node.stroke,
                            background: isDark ? "rgba(255,255,255,0.03)" : theme.node.panel,
                            color: isDark ? "rgba(255,255,255,0.75)" : theme.node.muted,
                        }}
                    >
                        {initial}
                    </span>
                </div>
            )}

            <div
                className="pointer-events-none absolute inset-x-0 bottom-0 h-3/5"
                style={{ background: bottomFooterGradient(onDarkBackdrop, isDark) }}
            />

            <span
                className="pointer-events-none absolute left-3.5 top-3 z-10 text-[10px] font-medium uppercase tracking-[0.24em]"
                style={{ color: onDarkBackdrop ? "rgba(255,255,255,0.55)" : theme.node.muted }}
            >
                Character
            </span>

            {canSwitchOutfits ? (
                <div className="absolute left-3.5 top-8 z-20" {...STOP_EVENTS}>
                    <label
                        className="relative inline-flex cursor-pointer items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium backdrop-blur-md transition"
                        style={
                            onDarkBackdrop
                                ? { borderColor: "rgba(255,255,255,0.25)", background: "rgba(0,0,0,0.62)", color: "rgba(255,255,255,0.92)" }
                                : { borderColor: theme.toolbar.border, background: theme.toolbar.panel, color: theme.node.text }
                        }
                    >
                        <Shirt className="size-3 opacity-75" />
                        <span className="max-w-[92px] truncate">{activeOutfit?.label || "默认造型"}</span>
                        <ChevronDown className="size-3 opacity-65" />
                        <select
                            aria-label="切换角色造型"
                            value={activeOutfit?.id || ""}
                            onChange={(event) => handleSelectOutfit(event.target.value)}
                            className="absolute inset-0 cursor-pointer opacity-0"
                        >
                            {card.outfits.map((outfit) => (
                                <option
                                    key={outfit.id}
                                    value={outfit.id}
                                    style={{ background: theme.node.panel, color: theme.node.text }}
                                >
                                    {outfit.label}
                                </option>
                            ))}
                        </select>
                    </label>
                </div>
            ) : null}

            {onEdit ? (
                <button
                    type="button"
                    title="编辑角色卡"
                    aria-label="编辑角色卡"
                    className="absolute right-2.5 top-2.5 z-20 flex size-7 cursor-pointer items-center justify-center rounded-full border opacity-0 backdrop-blur-md transition-all hover:scale-105 focus-visible:opacity-100 group-hover/char-card:opacity-90"
                    style={editBtnStyle}
                    {...STOP_EVENTS}
                    onClick={(event) => {
                        event.stopPropagation();
                        onEdit();
                    }}
                >
                    <Pencil className="size-3.5" />
                </button>
            ) : null}

            <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 flex items-end gap-2.5 px-4 pb-3.5">
                <div className="min-w-0 flex-1">
                    <div
                        className="truncate text-[15px] font-semibold leading-6 tracking-tight"
                        style={{ color: onDarkBackdrop ? "#fafafa" : theme.node.text }}
                    >
                        {displayName}
                    </div>
                    <div
                        className="truncate text-[11px] leading-4"
                        style={{ color: onDarkBackdrop ? "rgba(255,255,255,0.58)" : theme.node.muted }}
                    >
                        {subtitle}
                    </div>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                    {hasRemoteUpdate ? (
                        <CharacterStatusDot
                            ready
                            accent="sky"
                            label={`关联角色卡库已更新至 v${anchorCardRemoteRevision}，打开档案可一键同步`}
                            onDarkBackdrop={onDarkBackdrop}
                            theme={theme}
                        >
                            <RefreshCw className="size-3" />
                        </CharacterStatusDot>
                    ) : null}
                    <CharacterStatusDot
                        ready={cover.ready}
                        label={cover.ready ? "形象已就绪" : "形象待完善"}
                        onDarkBackdrop={onDarkBackdrop}
                        theme={theme}
                    >
                        <ImageIcon className="size-3" />
                    </CharacterStatusDot>
                    <CharacterStatusDot
                        ready={voiceBound}
                        label={voiceBound ? `声音：${card.voiceName || "已绑定"}` : "声音未绑定"}
                        onDarkBackdrop={onDarkBackdrop}
                        theme={theme}
                    >
                        <Mic className="size-3" />
                    </CharacterStatusDot>
                </div>
            </div>
        </div>
    );
}

/** 商品卡海报节点渲染器：支持透明抠图棋盘格衬底、多角度切换与勾选参与生成、广告法风险提示。 */
function ProductCardNodeContent({ node, theme, readOnly, anchorCardRemoteRevision, onUpdateNodeMetadata, onEditAnchorCard }: NodeContentRendererProps) {
    const isDark = isDarkCanvasTheme(theme);
    const card = useMemo(() => normalizeProductCardData(node.metadata?.productCard), [node.metadata?.productCard]);
    const [viewingImageId, setViewingImageId] = useState("");

    const defaultImage = useMemo(() => {
        const byId = new Map(card.images.map((item) => [item.id, item]));
        for (const id of card.activeImageIds) {
            const matched = byId.get(id);
            if (matched) return matched;
        }
        return card.images[0];
    }, [card.activeImageIds, card.images]);

    const currentImage = (viewingImageId ? card.images.find((item) => item.id === viewingImageId) : undefined) ?? defaultImage;
    const cover = useCardImage(currentImage?.storageKey, currentImage?.previewUrl);
    const isCutout = currentImage?.angle === "cutout";
    // 实拍图采用深底海报；透明抠图与无图态按画布主题显色，避免浅色棋盘格上白字失对比度。
    const onDarkBackdrop = (cover.ready && !isCutout) || isDark;

    const displayName = card.name || node.title || "未命名商品";
    const fromLibrary = Boolean(node.metadata?.sourceCardId);
    const hasRemoteUpdate = Boolean(
        !readOnly &&
            fromLibrary &&
            anchorCardRemoteRevision &&
            node.metadata?.sourceCardRevision &&
            anchorCardRemoteRevision > node.metadata.sourceCardRevision,
    );
    const onEdit = !readOnly && onEditAnchorCard ? () => onEditAnchorCard(node) : undefined;

    const complianceHits = useMemo(() => scanSellingPointsCompliance(card.sellingPoints), [card.sellingPoints]);
    const complianceTitle = useMemo(() => {
        if (!complianceHits.length) return "";
        const terms = Array.from(new Set(complianceHits.flatMap((hit) => hit.violations.map((item) => item.term))));
        return `卖点含风险词：${terms.join("、")}`;
    }, [complianceHits]);

    const handleToggleActiveImage = (imageId: string) => {
        if (readOnly) return;
        const nextCard = toggleProductActiveImage(card, imageId);
        onUpdateNodeMetadata?.(node.id, { productCard: nextCard, content: buildAnchorCardSummary(nextCard) });
    };

    return (
        <AnchorCardPosterShell
            image={cover}
            alt={displayName}
            isCutout={isCutout}
            isDark={isDark}
            onDarkBackdrop={onDarkBackdrop}
            theme={theme}
            emptyIcon={<ShoppingBag className="size-7 opacity-65" />}
            emptyText={cover.missing ? "商品图已清理" : "暂未上传商品图"}
            editButtonLabel="编辑商品卡"
            emptyActionLabel="编辑档案 / 上传商品图"
            onEdit={onEdit}
            topBar={
                card.images.length > 0
                    ? card.images.map((img) => {
                          const isViewing = img.id === currentImage?.id;
                          const isActive = card.activeImageIds.includes(img.id);
                          const angleLabel = shortProductAngleLabel(img.angle);
                          const pill = topPillStyle(isViewing, onDarkBackdrop, theme);
                          const dotClass = isActive ? "border-emerald-500 bg-emerald-500 text-white" : "border-current/40 opacity-75 hover:border-emerald-400";
                          return (
                              <div key={img.id} className={`inline-flex h-6 shrink-0 items-center gap-1 rounded-full border pl-1 pr-2 text-[10.5px] font-medium backdrop-blur-md transition ${pill.className}`} style={pill.style}>
                                  {readOnly ? (
                                      <span title={isActive ? "参与下游视觉生成" : "未勾选参与生成"} className={`grid size-3.5 shrink-0 place-items-center rounded-full border ${dotClass}`}>
                                          {isActive ? <Check className="size-2.5 stroke-[3]" /> : null}
                                      </span>
                                  ) : (
                                      <button
                                          type="button"
                                          aria-label={`${isActive ? "取消勾选" : "勾选"}「${angleLabel}」参与视觉生成`}
                                          title={isActive ? "已勾选参与视觉生成（点击取消）" : "未参与视觉生成（点击勾选）"}
                                          onClick={(event) => { event.stopPropagation(); handleToggleActiveImage(img.id); }}
                                          className={`grid size-3.5 shrink-0 cursor-pointer place-items-center rounded-full border transition ${dotClass}`}
                                      >
                                          {isActive ? <Check className="size-2.5 stroke-[3]" /> : null}
                                      </button>
                                  )}
                                  <button
                                      type="button"
                                      title={img.label ? `预览 ${angleLabel}（${img.label}）` : `预览 ${angleLabel}`}
                                      onClick={(event) => { event.stopPropagation(); setViewingImageId(img.id); }}
                                      className="cursor-pointer whitespace-nowrap leading-none"
                                  >
                                      {angleLabel}
                                  </button>
                              </div>
                          );
                      })
                    : undefined
            }
            footer={
                <>
                    <div className="flex items-center justify-between gap-2">
                        <div className="min-w-0 flex-1 truncate text-[14px] font-semibold leading-5 tracking-tight" style={{ color: onDarkBackdrop ? "#fafafa" : theme.node.text }}>
                            {displayName}
                        </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-1">
                        {complianceHits.length > 0 ? (
                            <AnchorCardBadge tone="rose" onDarkBackdrop={onDarkBackdrop} theme={theme} title={complianceTitle}>
                                <AlertTriangle className="size-2.5" />
                                <span>含违禁词</span>
                            </AnchorCardBadge>
                        ) : null}
                        {hasRemoteUpdate ? (
                            <AnchorCardBadge tone="sky" onDarkBackdrop={onDarkBackdrop} theme={theme} title={`关联商品卡库已更新至 v${anchorCardRemoteRevision}，打开档案可一键同步`}>
                                <RefreshCw className="size-2.5" />
                                <span>有新版 v{anchorCardRemoteRevision}</span>
                            </AnchorCardBadge>
                        ) : fromLibrary ? (
                            <AnchorCardBadge tone="neutral" onDarkBackdrop={onDarkBackdrop} theme={theme}>
                                <BookmarkCheck className="size-2.5" />
                                <span>卡库</span>
                            </AnchorCardBadge>
                        ) : null}
                    </div>
                </>
            }
        />
    );
}

/** 画布锚点卡节点统一内容渲染入口（按节点类型分发角色卡 / 商品卡）。 */
export function AnchorCardNodeContent(props: NodeContentRendererProps) {
    if (props.node.type === CanvasNodeType.Character) return <CharacterCardNodeContent {...props} />;
    if (props.node.type === CanvasNodeType.Product) return <ProductCardNodeContent {...props} />;
    return null;
}
