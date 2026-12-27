import { Spin, Tag } from "antd";

import { AssetMediaPreview } from "@/shared/components/media/asset-media-preview";
import { cn } from "@/shared/lib/utils";
import type { Asset } from "@/features/asset-state";

export const PAGE_SIZE = 8;

export const kindOptions = [
    { label: "全部", value: "all" },
    { label: "文本", value: "text" },
    { label: "图片", value: "image" },
    { label: "视频", value: "video" },
    { label: "音频", value: "audio" },
];

export function AssetFilters({ categories, tags, category, selectedTags, onCategoryChange, onTagsChange }: { categories: string[]; tags: string[]; category: string; selectedTags: string[]; onCategoryChange: (value: string) => void; onTagsChange: (values: string[]) => void }) {
    return (
        <div className="grid gap-3">
            <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-center">
                <div className="text-xs font-medium text-zinc-500 dark:text-zinc-400">分类</div>
                <div className="flex max-h-[112px] flex-wrap gap-2 overflow-y-auto pr-1">
                    {["", ...categories].map((value) => (
                        <Tag.CheckableTag key={value || "all"} checked={category === value} className={cn("prompt-filter-tag", category === value && "is-active")} onChange={() => onCategoryChange(value)}>
                            {value || "全部"}
                        </Tag.CheckableTag>
                    ))}
                </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-[56px_minmax(0,1fr)] sm:items-center">
                <div className="text-xs font-medium text-zinc-500 dark:text-zinc-400">标签</div>
                <div className="flex max-h-[112px] flex-wrap gap-2 overflow-y-auto pr-1">
                    <Tag.CheckableTag checked={selectedTags.length === 0} className={cn("prompt-filter-tag", selectedTags.length === 0 && "is-active")} onChange={() => onTagsChange([])}>
                        全部
                    </Tag.CheckableTag>
                    {tags.map((tag) => (
                        <Tag.CheckableTag
                            key={tag}
                            checked={selectedTags.includes(tag)}
                            className={cn("prompt-filter-tag", selectedTags.includes(tag) && "is-active")}
                            onChange={() => onTagsChange(selectedTags.includes(tag) ? selectedTags.filter((value) => value !== tag) : [...selectedTags, tag])}
                        >
                            {tag}
                        </Tag.CheckableTag>
                    ))}
                </div>
            </div>
        </div>
    );
}

/** 素材网格键盘导航：方向键/Home/End 在卡片间移动焦点，Enter/Space 由按钮原生触发。 */
export function handlePickerGridKeyDown(event: { key: string; currentTarget: HTMLElement; target: EventTarget | null }) {
    const cards = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>("[data-picker-card]")).filter((card) => !card.disabled);
    if (!cards.length) return;
    const active = event.target instanceof Element ? event.target.closest<HTMLButtonElement>("[data-picker-card]") : null;
    const index = active ? cards.indexOf(active) : -1;
    let next = -1;
    if (event.key === "ArrowRight" || event.key === "ArrowDown") next = index < 0 ? 0 : Math.min(cards.length - 1, index + 1);
    else if (event.key === "ArrowLeft" || event.key === "ArrowUp") next = index <= 0 ? 0 : index - 1;
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = cards.length - 1;
    if (next < 0) return;
    cards[next]?.focus();
}

export function PickerCard({ title, kind, cover, asset, loading, onClick }: { title: string; kind: string; cover?: string; asset?: Asset; loading?: boolean; onClick: () => void }) {
    const empty = (
        <div className="flex aspect-[4/3] items-center justify-center bg-zinc-100 p-3 text-center text-xs leading-5 text-zinc-500 dark:bg-zinc-800 dark:text-zinc-400">{title}</div>
    );
    return (
        <button
            type="button"
            data-picker-card
            className="group relative cursor-pointer overflow-hidden rounded-lg border border-zinc-200 bg-white text-left transition hover:border-zinc-400 hover:shadow-md dark:border-zinc-700 dark:bg-zinc-900 dark:hover:border-zinc-500"
            onClick={onClick}
            disabled={loading}
        >
            {asset && asset.kind !== "text" ? (
                <div className="aspect-[4/3] w-full overflow-hidden">
                    <AssetMediaPreview asset={asset} alt={title} className="h-full w-full object-cover" fallback={empty} />
                </div>
            ) : cover ? (
                <img src={cover} alt={title} className="aspect-[4/3] w-full object-cover" />
            ) : (
                empty
            )}
            <div className="p-2.5">
                <div className="flex items-center justify-between gap-2">
                    <span className="line-clamp-1 text-xs font-medium text-zinc-800 dark:text-zinc-200">{title}</span>
                    <Tag className="m-0 shrink-0 text-[10px]">{kind === "image" ? "图片" : kind === "video" ? "视频" : kind === "audio" ? "音频" : "文本"}</Tag>
                </div>
            </div>
            {loading && (
                <div className="absolute inset-0 flex items-center justify-center bg-white/60 dark:bg-zinc-900/60">
                    <Spin size="small" />
                </div>
            )}
            <div className="pointer-events-none absolute inset-0 flex items-center justify-center bg-zinc-950/0 text-sm font-medium text-white opacity-0 transition group-hover:bg-zinc-950/55 group-hover:opacity-100">插入</div>
        </button>
    );
}
