import { useMemo, useState, type JSX, type ReactNode } from "react";
import {
    Layers,
    Mic,
    Package,
    PencilLine,
    Plus,
    Search,
    Sparkles,
    Trash2,
    UserRound,
} from "lucide-react";
import { Button, Empty, Input } from "antd";

import type { CharacterCardRecord, ProductCardRecord } from "@/shared/api/anchor-cards";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import {
    getTransparentCheckerboardStyle,
    resolveCharacterCardCover,
    resolveProductCardCover,
} from "@/shared/lib/anchor-cards";
import { cn } from "@/shared/lib/utils";

export type AnchorCardKind = "character" | "product";

export type AnchorCardLibraryPanelProps = {
    kind: AnchorCardKind;
    onKindChange?: (kind: AnchorCardKind) => void;
    showKindTabs?: boolean;
    characterCards: CharacterCardRecord[];
    productCards: ProductCardRecord[];
    loading?: boolean;
    mode?: "manage" | "picker";
    onCreateNew?: (kind: AnchorCardKind) => void;
    onEditCharacter?: (card: CharacterCardRecord) => void;
    onEditProduct?: (card: ProductCardRecord) => void;
    onDeleteCharacter?: (card: CharacterCardRecord) => void;
    onDeleteProduct?: (card: ProductCardRecord) => void;
    onSelectCharacter?: (card: CharacterCardRecord) => void;
    onSelectProduct?: (card: ProductCardRecord) => void;
};

/** 透明主体商品图的柔和中性棋盘格衬底样式（复用共享单源）。 */
const CUTOUT_CHECKERBOARD_STYLE = getTransparentCheckerboardStyle("neutral", 14);

function AnchorCardCover({
    kind,
    alt,
    storageKey,
    previewUrl,
    isCutout = false,
}: {
    kind: AnchorCardKind;
    alt: string;
    storageKey?: string;
    previewUrl?: string;
    isCutout?: boolean;
}) {
    const { url, missing } = useResourceAccessState(storageKey, previewUrl || "");
    const Icon = kind === "character" ? UserRound : Package;
    if (!url || missing) {
        return (
            <div className="flex h-full w-full flex-col items-center justify-center gap-1.5 bg-zinc-100/80 text-zinc-400 dark:bg-zinc-900/80 dark:text-zinc-500">
                <Icon className="size-7 stroke-[1.5]" />
                <span className="text-[11px]">{missing ? "图片已清理" : kind === "character" ? "暂无定妆照" : "暂无商品图"}</span>
            </div>
        );
    }
    return (
        <div
            className={cn(
                "flex h-full w-full items-center justify-center overflow-hidden",
                isCutout ? "bg-zinc-50 dark:bg-zinc-900/70" : "bg-zinc-100 dark:bg-zinc-900",
            )}
            style={isCutout ? CUTOUT_CHECKERBOARD_STYLE : undefined}
        >
            <img
                src={url}
                alt={alt}
                loading="lazy"
                className={cn(
                    "h-full w-full transition-transform duration-300 group-hover/anchor-card:scale-[1.03]",
                    isCutout ? "object-contain p-2.5" : "object-cover",
                )}
            />
        </div>
    );
}

/** 角色卡与商品卡共享卡片外壳：统一封面比例、版本号角标与管理/选择操作栏。 */
function AnchorCardShell({
    title,
    subtitle,
    revision,
    topLeftBadge,
    cover,
    meta,
    isPicker,
    onPrimary,
    onSelect,
    onEdit,
    onDelete,
}: {
    title: string;
    subtitle: string;
    revision: number;
    topLeftBadge?: ReactNode;
    cover: ReactNode;
    meta: ReactNode;
    isPicker: boolean;
    onPrimary?: () => void;
    onSelect?: () => void;
    onEdit?: () => void;
    onDelete?: () => void;
}) {
    return (
        <article className="group/anchor-card flex flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white transition-all hover:border-zinc-300 hover:shadow-sm dark:border-zinc-800 dark:bg-zinc-950 dark:hover:border-zinc-700">
            <div
                role={onPrimary ? "button" : undefined}
                tabIndex={onPrimary ? 0 : undefined}
                onClick={onPrimary}
                onKeyDown={(event) => {
                    if (onPrimary && (event.key === "Enter" || event.key === " ")) {
                        event.preventDefault();
                        onPrimary();
                    }
                }}
                className={cn("relative aspect-[4/3] w-full overflow-hidden", onPrimary && "cursor-pointer")}
            >
                {cover}
                <span className="pointer-events-none absolute right-2 top-2 rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-white backdrop-blur-xs">
                    v{revision}
                </span>
                {topLeftBadge}
            </div>
            <div className="flex flex-1 flex-col gap-2 p-3">
                <div className="min-w-0">
                    <div className="truncate text-sm font-semibold text-zinc-900 dark:text-zinc-100" title={title}>
                        {title}
                    </div>
                    <div className="mt-0.5 truncate text-xs text-zinc-500 dark:text-zinc-400">{subtitle}</div>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-[11px]">{meta}</div>
                <div className="mt-auto flex items-center justify-end gap-1.5 border-t border-zinc-100 pt-2.5 dark:border-zinc-800/80">
                    {isPicker ? (
                        <Button type="primary" size="small" block icon={<Sparkles className="size-3.5" />} onClick={onSelect}>
                            插入画布
                        </Button>
                    ) : (
                        <>
                            {onEdit ? (
                                <Button size="small" icon={<PencilLine className="size-3.5" />} onClick={onEdit}>
                                    编辑
                                </Button>
                            ) : null}
                            {onDelete ? (
                                <Button size="small" danger icon={<Trash2 className="size-3.5" />} onClick={onDelete}>
                                    删除
                                </Button>
                            ) : null}
                        </>
                    )}
                </div>
            </div>
        </article>
    );
}

/** 共享角色卡 / 商品卡库 L3 列表面板：支持资产页管理态与画布插卡选择态。 */
export function AnchorCardLibraryPanel({
    kind,
    onKindChange,
    showKindTabs = false,
    characterCards,
    productCards,
    loading = false,
    mode = "manage",
    onCreateNew,
    onEditCharacter,
    onEditProduct,
    onDeleteCharacter,
    onDeleteProduct,
    onSelectCharacter,
    onSelectProduct,
}: AnchorCardLibraryPanelProps): JSX.Element {
    const [keyword, setKeyword] = useState("");

    const filteredCharacters = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        if (!q) return characterCards;
        return characterCards.filter((card) =>
            [
                card.name,
                card.role,
                card.definition?.role,
                card.definition?.appearance,
                card.definition?.voiceName,
            ]
                .filter(Boolean)
                .join(" ")
                .toLowerCase()
                .includes(q),
        );
    }, [characterCards, keyword]);

    const filteredProducts = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        if (!q) return productCards;
        return productCards.filter((card) =>
            [
                card.name,
                card.definition?.visualAnchor,
                ...(card.definition?.sellingPoints || []),
            ]
                .filter(Boolean)
                .join(" ")
                .toLowerCase()
                .includes(q),
        );
    }, [keyword, productCards]);

    const isPicker = mode === "picker";
    const activeItemsCount = kind === "character" ? filteredCharacters.length : filteredProducts.length;
    const totalCount = kind === "character" ? characterCards.length : productCards.length;

    return (
        <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-2.5">
                <div className="flex flex-wrap items-center gap-2">
                    {showKindTabs ? (
                        <div
                            role="tablist"
                            aria-label="卡库类型"
                            className="inline-flex items-center rounded-lg bg-zinc-100/90 p-0.5 dark:bg-zinc-800/80"
                        >
                            {(
                                [
                                    { key: "character", label: "角色卡", count: characterCards.length, Icon: UserRound },
                                    { key: "product", label: "商品卡", count: productCards.length, Icon: Package },
                                ] as const
                            ).map(({ key, label, count, Icon }) => {
                                const active = kind === key;
                                return (
                                    <button
                                        key={key}
                                        type="button"
                                        role="tab"
                                        aria-selected={active}
                                        onClick={() => onKindChange?.(key)}
                                        className={cn(
                                            "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border-0 px-2.5 text-xs transition-colors",
                                            active
                                                ? "!bg-white font-medium !text-zinc-900 shadow-xs dark:!bg-zinc-900 dark:!text-zinc-100"
                                                : "!bg-transparent !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-zinc-100",
                                        )}
                                    >
                                        <Icon className="size-3.5" />
                                        <span>{label}</span>
                                        <span className="tabular-nums text-[11px] opacity-65">{count}</span>
                                    </button>
                                );
                            })}
                        </div>
                    ) : null}

                    <div className="w-full sm:w-64">
                        <Input
                            allowClear
                            prefix={<Search className="size-3.5 text-zinc-400" />}
                            value={keyword}
                            placeholder={kind === "character" ? "搜索角色名称、剧情身份或外貌..." : "搜索商品名称、外观锚点或卖点..."}
                            onChange={(event) => setKeyword(event.target.value)}
                        />
                    </div>
                </div>

                {onCreateNew ? (
                    <Button type="primary" icon={<Plus className="size-3.5" />} onClick={() => onCreateNew(kind)}>
                        {kind === "character" ? "新建角色卡" : "新建商品卡"}
                    </Button>
                ) : null}
            </div>

            {loading ? (
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4" aria-hidden>
                    {Array.from({ length: 8 }).map((_, index) => (
                        <div
                            key={index}
                            className="h-64 animate-pulse rounded-xl border border-zinc-200/70 bg-zinc-100/80 dark:border-zinc-800 dark:bg-zinc-900/70"
                        />
                    ))}
                </div>
            ) : activeItemsCount === 0 ? (
                <div className="flex flex-col items-center justify-center rounded-xl border border-dashed border-zinc-200/80 py-16 dark:border-zinc-800">
                    <Empty
                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                        description={
                            totalCount > 0
                                ? `没有符合筛选条件的${kind === "character" ? "角色卡" : "商品卡"}`
                                : kind === "character"
                                  ? "还没有角色卡，创建后可在任意画布一键复用角色外貌、服装与音色"
                                  : "还没有商品卡，创建后可在任意画布锁定商品实拍图、外观锚点与核心卖点"
                        }
                    />
                    {totalCount === 0 && onCreateNew ? (
                        <Button type="primary" icon={<Plus className="size-3.5" />} className="mt-2" onClick={() => onCreateNew(kind)}>
                            {kind === "character" ? "创建第一张角色卡" : "创建第一张商品卡"}
                        </Button>
                    ) : null}
                </div>
            ) : kind === "character" ? (
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
                    {filteredCharacters.map((card) => {
                        const cover = resolveCharacterCardCover(card);
                        const outfitCount = card.definition?.outfits?.length ?? 0;
                        const voiceLabel = card.definition?.voiceName || (card.voiceId ? "已绑定音色" : "");
                        const primaryAction = isPicker
                            ? onSelectCharacter ? () => onSelectCharacter(card) : undefined
                            : onEditCharacter ? () => onEditCharacter(card) : undefined;
                        return (
                            <AnchorCardShell
                                key={card.id}
                                title={card.name || "未命名角色"}
                                subtitle={card.role || card.definition?.role || "未填写角色定位"}
                                revision={card.revision}
                                isPicker={isPicker}
                                onPrimary={primaryAction}
                                onSelect={onSelectCharacter ? () => onSelectCharacter(card) : undefined}
                                onEdit={onEditCharacter ? () => onEditCharacter(card) : undefined}
                                onDelete={onDeleteCharacter ? () => onDeleteCharacter(card) : undefined}
                                cover={
                                    <AnchorCardCover
                                        kind="character"
                                        alt={card.name}
                                        storageKey={cover.storageKey}
                                        previewUrl={cover.previewUrl}
                                    />
                                }
                                meta={
                                    <>
                                        <span className="inline-flex items-center gap-1 rounded-md bg-zinc-100 px-1.5 py-0.5 text-zinc-600 dark:bg-zinc-800/80 dark:text-zinc-300">
                                            <Layers className="size-3" />
                                            {outfitCount} 套服装
                                        </span>
                                        {voiceLabel ? (
                                            <span className="inline-flex max-w-[130px] items-center gap-1 truncate rounded-md bg-blue-50 px-1.5 py-0.5 text-blue-700 dark:bg-blue-950/50 dark:text-blue-300">
                                                <Mic className="size-3 shrink-0" />
                                                <span className="truncate">{voiceLabel}</span>
                                            </span>
                                        ) : null}
                                    </>
                                }
                            />
                        );
                    })}
                </div>
            ) : (
                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4">
                    {filteredProducts.map((card) => {
                        const cover = resolveProductCardCover(card);
                        const primaryAction = isPicker
                            ? onSelectProduct ? () => onSelectProduct(card) : undefined
                            : onEditProduct ? () => onEditProduct(card) : undefined;
                        return (
                            <AnchorCardShell
                                key={card.id}
                                title={card.name || "未命名商品"}
                                subtitle={card.definition?.visualAnchor || card.definition?.verifiedSpecs || "商品卡"}
                                revision={card.revision}
                                isPicker={isPicker}
                                onPrimary={primaryAction}
                                onSelect={onSelectProduct ? () => onSelectProduct(card) : undefined}
                                onEdit={onEditProduct ? () => onEditProduct(card) : undefined}
                                onDelete={onDeleteProduct ? () => onDeleteProduct(card) : undefined}
                                cover={
                                    <AnchorCardCover
                                        kind="product"
                                        alt={card.name}
                                        storageKey={cover.storageKey}
                                        previewUrl={cover.previewUrl}
                                        isCutout={cover.isCutout}
                                    />
                                }
                                meta={
                                    <span className="inline-flex items-center rounded-md bg-zinc-100 px-1.5 py-0.5 tabular-nums text-zinc-600 dark:bg-zinc-800/80 dark:text-zinc-300">
                                        参考图 {cover.activeCount}/{cover.totalCount}
                                    </span>
                                }
                            />
                        );
                    })}
                </div>
            )}
        </div>
    );
}
