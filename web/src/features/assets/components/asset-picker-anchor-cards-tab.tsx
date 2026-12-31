/**
 * 素材选择器「角色卡 / 商品卡」快捷选图 Tab（归属 features/assets）：
 * - 支持独立 `/image`、`/video` 工作台与画布选图时直接从跨画布角色卡造型定妆照与商品卡实拍/透明主体中选图；
 * - 未登录态不发卡库查询请求（避免触发 401），透明抠图槽位自动展示中性棋盘格衬底。
 */
import { useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Empty, Input, Spin, Tag } from "antd";
import { Package, Search, UserRound } from "lucide-react";

import { listCharacterCards, listProductCards } from "@/shared/api/anchor-cards";
import { resolveResourceUrl } from "@/shared/api/resources";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import {
    getTransparentCheckerboardStyle,
    hasAnchorImagePayload,
    productImageAngleLabel,
} from "@/shared/lib/anchor-cards";
import { cn } from "@/shared/lib/utils";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { InsertAssetPayload } from "@/shared/types/canvas";

type AnchorCardPickerEntry = {
    key: string;
    cardId: string;
    cardName: string;
    slotLabel: string;
    badge?: string;
    isCutout?: boolean;
    storageKey?: string;
    previewUrl?: string;
};

const CUTOUT_CHECKERBOARD = getTransparentCheckerboardStyle("neutral", 12);

function AnchorCardImageTile({
    entry,
    onPick,
}: {
    entry: AnchorCardPickerEntry;
    onPick: (entry: AnchorCardPickerEntry) => void;
}) {
    const { url, missing } = useResourceAccessState(entry.storageKey, entry.previewUrl || "");
    const title = `${entry.cardName} · ${entry.slotLabel}`;
    return (
        <button
            type="button"
            disabled={missing}
            title={title}
            onClick={() => onPick(entry)}
            className={cn(
                "group relative flex cursor-pointer flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white text-left transition hover:border-zinc-400 dark:border-zinc-800 dark:bg-zinc-900/60 dark:hover:border-zinc-600 disabled:cursor-not-allowed disabled:opacity-50",
            )}
        >
            <div
                className="relative aspect-square w-full overflow-hidden bg-zinc-100 dark:bg-zinc-900"
                style={entry.isCutout ? CUTOUT_CHECKERBOARD : undefined}
            >
                {url && !missing ? (
                    <img
                        src={url}
                        alt={title}
                        loading="lazy"
                        draggable={false}
                        className={cn("h-full w-full transition-transform duration-200 group-hover:scale-[1.03]", entry.isCutout ? "object-contain p-2" : "object-cover")}
                    />
                ) : (
                    <div className="grid h-full w-full place-items-center text-xs text-zinc-400">
                        {missing ? "图片已清理" : "加载中"}
                    </div>
                )}
                {entry.badge ? (
                    <span className="pointer-events-none absolute left-1.5 top-1.5 rounded bg-black/65 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs">
                        {entry.badge}
                    </span>
                ) : null}
            </div>
            <div className="space-y-0.5 px-2.5 py-2">
                <div className="truncate text-xs font-medium text-zinc-800 dark:text-zinc-100">{entry.cardName}</div>
                <div className="truncate text-[11px] text-zinc-500 dark:text-zinc-400">{entry.slotLabel}</div>
            </div>
        </button>
    );
}

/** 选图弹窗内的角色卡 / 商品卡图片网格 Tab。 */
export function AnchorCardsPickerTab({
    kind,
    onInsert,
}: {
    kind: "characters" | "products";
    onInsert: (payload: InsertAssetPayload) => void;
}) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const [keyword, setKeyword] = useState("");
    const queryText = keyword.trim();

    const charactersQuery = useQuery({
        queryKey: ["asset-picker-anchor-cards", "characters", token, queryText],
        queryFn: ({ signal }) => listCharacterCards({ q: queryText || undefined, limit: 200 }, signal),
        enabled: Boolean(token) && kind === "characters",
        placeholderData: (prev) => prev,
    });

    const productsQuery = useQuery({
        queryKey: ["asset-picker-anchor-cards", "products", token, queryText],
        queryFn: ({ signal }) => listProductCards({ q: queryText || undefined, limit: 200 }, signal),
        enabled: Boolean(token) && kind === "products",
        placeholderData: (prev) => prev,
    });

    const entries = useMemo<AnchorCardPickerEntry[]>(() => {
        const lower = queryText.toLowerCase();
        if (kind === "characters") {
            const list: AnchorCardPickerEntry[] = [];
            for (const card of charactersQuery.data?.items || []) {
                const outfits = card.definition?.outfits || [];
                const activeOutfitId = card.selectedOutfitId || card.definition?.selectedOutfitId;
                for (const outfit of outfits) {
                    if (!hasAnchorImagePayload(outfit)) continue;
                    const slotLabel = outfit.label || "默认造型";
                    if (lower && !`${card.name} ${card.role || ""} ${slotLabel}`.toLowerCase().includes(lower)) continue;
                    list.push({
                        key: `char:${card.id}:${outfit.id}`,
                        cardId: card.id,
                        cardName: card.name || "未命名角色",
                        slotLabel,
                        badge: outfit.id === activeOutfitId ? "当前造型" : undefined,
                        storageKey: outfit.storageKey,
                        previewUrl: outfit.previewUrl,
                    });
                }
            }
            return list;
        }

        const list: AnchorCardPickerEntry[] = [];
        for (const card of productsQuery.data?.items || []) {
            const images = card.definition?.images || [];
            const activeSet = new Set(card.definition?.activeImageIds || []);
            for (const img of images) {
                if (!hasAnchorImagePayload(img)) continue;
                const angleLabel = productImageAngleLabel(img.angle);
                const slotLabel = img.label ? `${angleLabel} · ${img.label}` : angleLabel;
                if (lower && !`${card.name} ${slotLabel}`.toLowerCase().includes(lower)) continue;
                list.push({
                    key: `prod:${card.id}:${img.id}`,
                    cardId: card.id,
                    cardName: card.name || "未命名商品",
                    slotLabel,
                    badge: img.angle === "cutout" ? "透明主体" : activeSet.has(img.id) ? "主参考" : undefined,
                    isCutout: img.angle === "cutout",
                    storageKey: img.storageKey,
                    previewUrl: img.previewUrl,
                });
            }
        }
        return list;
    }, [charactersQuery.data?.items, kind, productsQuery.data?.items, queryText]);

    const handlePick = (entry: AnchorCardPickerEntry) => {
        onInsert({
            kind: "image",
            dataUrl: resolveResourceUrl(entry.storageKey, entry.previewUrl || ""),
            storageKey: entry.storageKey,
            title: `${entry.cardName} · ${entry.slotLabel}`,
            source: "asset",
        });
    };

    const isLoading = kind === "characters" ? charactersQuery.isLoading : productsQuery.isLoading;
    const label = kind === "characters" ? "角色卡" : "商品卡";

    if (!token) {
        return (
            <div className="flex h-[360px] items-center justify-center">
                <Empty description={`请先登录后从个人${label}库选择参考图`} />
            </div>
        );
    }

    return (
        <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <Input
                    allowClear
                    value={keyword}
                    onChange={(event) => setKeyword(event.target.value)}
                    prefix={<Search className="size-3.5 text-zinc-400" />}
                    placeholder={kind === "characters" ? "搜索角色名称或服装造型…" : "搜索商品名称或拍摄角度…"}
                    className="max-w-sm"
                />
                <Tag className="m-0 inline-flex items-center gap-1">
                    {kind === "characters" ? <UserRound className="size-3" /> : <Package className="size-3" />}
                    <span>共 {entries.length} 张可选图片</span>
                </Tag>
            </div>

            {isLoading ? (
                <div className="flex h-[320px] items-center justify-center">
                    <Spin size="small" />
                </div>
            ) : entries.length === 0 ? (
                <div className="flex h-[320px] items-center justify-center">
                    <Empty
                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                        description={queryText ? `没有匹配的${label}图片` : `暂无可用的${label}图片，可在「素材库」中创建并上传`}
                    />
                </div>
            ) : (
                <div className="grid max-h-[400px] grid-cols-2 gap-3 overflow-y-auto pr-1 sm:grid-cols-3 md:grid-cols-4">
                    {entries.map((entry) => (
                        <AnchorCardImageTile key={entry.key} entry={entry} onPick={handlePick} />
                    ))}
                </div>
            )}
        </div>
    );
}
