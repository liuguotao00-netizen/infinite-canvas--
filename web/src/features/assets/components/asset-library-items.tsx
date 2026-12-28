import { Copy, Download, Ellipsis, PencilLine, RotateCcw, Trash2 } from "lucide-react";
import { Button, Checkbox, Drawer, Dropdown, Space, Tag } from "antd";

import { AssetMediaPreview } from "@/shared/components/media/asset-media-preview";
import { assetGenerationSummary } from "@/shared/lib/asset-generation";
import {
    resourceStorageLabel,
    resourceStorageTagColor,
    resourceStorageTitle,
} from "@/shared/lib/resource-storage-status";
import { formatAssetDateTime } from "@/features/assets/lib/media-spec";
import { cn } from "@/shared/lib/utils";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import type { Asset } from "@/features/asset-state";
import { assetArchiveFacts, assetKindLabel, assetPrompt } from "../lib/asset-library-helpers";

/** 单个素材卡片：默认克制干净，悬停显现操作按钮，图片隐藏多余类型角标。 */
export function AssetCard({
    asset,
    selecting,
    selected,
    trash,
    onToggleSelect,
    onOpen,
    onRename,
    onEdit,
    onCopy,
    onDownload,
    onArchive,
    onRestore,
    onDelete,
}: {
    asset: Asset;
    selecting: boolean;
    selected: boolean;
    trash: boolean;
    onToggleSelect: (shiftKey: boolean) => void;
    onOpen: () => void;
    onRename: () => void;
    onEdit: () => void;
    onCopy: (asset: Asset) => void;
    onDownload: (asset: Asset) => void;
    onArchive: () => void;
    onRestore: () => void;
    onDelete: () => void;
}) {
    const emptyCover = (
        <div className="flex h-full items-center justify-center p-4 text-center text-xs leading-5 text-zinc-500 dark:text-zinc-400">
            <span className="line-clamp-5">{asset.kind === "text" ? asset.data.content : "暂无封面"}</span>
        </div>
    );
    const loadingCover = <div className="h-full w-full bg-zinc-100 dark:bg-zinc-900" />;
    const onSelectClick = (event: { shiftKey: boolean }) => onToggleSelect(event.shiftKey);

    return (
        <article
            className={cn(
                "group/card relative flex flex-col overflow-hidden rounded-xl border border-zinc-200/80 bg-white transition-all hover:border-zinc-300 hover:shadow-sm dark:border-zinc-800 dark:bg-zinc-950 dark:hover:border-zinc-700",
                selected && "ring-2 ring-zinc-900 dark:ring-zinc-100",
            )}
        >
            {selecting ? (
                <div className="absolute left-2 top-2 z-20">
                    <Checkbox
                        checked={selected}
                        onChange={(event) => onToggleSelect((event.nativeEvent as MouseEvent).shiftKey)}
                    />
                </div>
            ) : (
                <Dropdown
                    trigger={["click"]}
                    placement="bottomRight"
                    menu={{
                        items: trash
                            ? [
                                  {
                                      key: "restore",
                                      icon: <RotateCcw className="size-3.5" />,
                                      label: "恢复",
                                      onClick: onRestore,
                                  },
                                  {
                                      key: "delete",
                                      danger: true,
                                      icon: <Trash2 className="size-3.5" />,
                                      label: "永久删除",
                                      onClick: onDelete,
                                  },
                              ]
                            : [
                                  {
                                      key: "rename",
                                      icon: <PencilLine className="size-3.5" />,
                                      label: "重命名",
                                      onClick: onRename,
                                  },
                                  {
                                      key: "edit",
                                      icon: <PencilLine className="size-3.5" />,
                                      label: "编辑信息",
                                      onClick: onEdit,
                                  },
                                  ...(asset.kind === "text"
                                      ? [
                                            {
                                                key: "copy",
                                                icon: <Copy className="size-3.5" />,
                                                label: "复制文本",
                                                onClick: () => void onCopy(asset),
                                            },
                                        ]
                                      : []),
                                  ...(asset.kind === "image" || asset.kind === "video" || asset.kind === "audio"
                                      ? [
                                            {
                                                key: "download",
                                                icon: <Download className="size-3.5" />,
                                                label: "下载",
                                                onClick: () => onDownload(asset),
                                            },
                                        ]
                                      : []),
                                  { type: "divider" as const },
                                  {
                                      key: "archive",
                                      danger: true,
                                      icon: <Trash2 className="size-3.5" />,
                                      label: "移入回收站",
                                      onClick: onArchive,
                                  },
                              ],
                    }}
                >
                    <button
                        type="button"
                        aria-label="更多操作"
                        className="absolute right-2 top-2 z-20 grid size-7 cursor-pointer place-items-center rounded-lg border border-black/5 !bg-white/90 !text-zinc-700 opacity-0 shadow-sm backdrop-blur transition-opacity hover:!bg-white group-hover/card:opacity-100 focus-visible:opacity-100 dark:border-white/10 dark:!bg-zinc-900/90 dark:!text-zinc-200 dark:hover:!bg-zinc-800"
                        onClick={(event) => event.stopPropagation()}
                    >
                        <Ellipsis className="size-4" />
                    </button>
                </Dropdown>
            )}

            <div
                role="button"
                tabIndex={0}
                className="relative aspect-[4/3] w-full shrink-0 cursor-pointer overflow-hidden bg-zinc-100 text-left dark:bg-zinc-900"
                onClick={selecting ? onSelectClick : onOpen}
                onKeyDown={(event) => {
                    if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        if (selecting) onToggleSelect(event.shiftKey);
                        else onOpen();
                    }
                }}
            >
                <div className="absolute inset-0 h-full w-full">
                    {asset.kind === "text" ? (
                        asset.coverUrl ? (
                            <img src={asset.coverUrl} alt={asset.title} className="h-full w-full object-cover" />
                        ) : (
                            emptyCover
                        )
                    ) : (
                        <AssetMediaPreview
                            asset={asset}
                            alt={asset.title}
                            className="h-full w-full object-cover"
                            fallback={emptyCover}
                            loadingFallback={loadingCover}
                        />
                    )}
                </div>
                {!selecting && asset.kind !== "image" ? (
                    <span className="pointer-events-none absolute left-2 top-2 z-10 inline-flex items-center rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white backdrop-blur-sm">
                        {assetKindLabel(asset.kind)}
                    </span>
                ) : null}
                {/* 悬停底部黑色渐变信息浮层 */}
                <div
                    className={cn(
                        "pointer-events-none absolute inset-x-0 bottom-0 z-10 flex flex-col gap-0.5 bg-gradient-to-t from-black/75 via-black/35 to-transparent px-3 pb-2.5 pt-8 transition-opacity duration-200",
                        selected
                            ? "opacity-100"
                            : "opacity-0 group-hover/card:opacity-100 group-focus-within/card:opacity-100",
                    )}
                >
                    <div className="truncate text-[13px] font-medium text-white">
                        {assetPrompt(asset)}
                    </div>
                    <div className="text-[11px] tabular-nums text-white/75">
                        {formatAssetDateTime(asset.createdAt)}
                    </div>
                </div>
            </div>
        </article>
    );
}

/** 素材详情抽屉：媒体预览 + 紧凑分组键值行，与个人中心视觉统一。 */
export function AssetDrawer({
    asset,
    onClose,
    onCopy,
    onDownload,
}: {
    asset: Asset | null;
    onClose: () => void;
    onCopy: (asset: Asset) => void;
    onDownload: (asset: Asset) => void;
}) {
    const facts = asset ? assetArchiveFacts(asset) : [];
    const generationFacts = asset ? assetGenerationSummary(asset.generation) : [];
    const mediaStorageKey = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.storageKey : undefined;
    const mediaFallback = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.url || "" : "";
    const mediaUrl = useResourceAccessUrl(mediaStorageKey, mediaFallback, {
        variant: asset?.kind === "video" ? "playback" : "original",
    });

    return (
        <Drawer title="素材详情" open={Boolean(asset)} size="large" onClose={onClose}>
            {asset ? (
                <div className="space-y-5">
                    <div className="space-y-1">
                        <h3 className="m-0 text-base font-semibold text-zinc-900 dark:text-zinc-100">{asset.title}</h3>
                        <p className="m-0 text-xs text-zinc-400 dark:text-zinc-500">
                            {asset.category || "未分类"} · {formatAssetDateTime(asset.createdAt)} 创建
                        </p>
                    </div>

                    {asset.kind === "text" ? (
                        <div className="space-y-3">
                            {asset.coverUrl ? (
                                <div className="overflow-hidden rounded-xl border border-zinc-200/80 bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900">
                                    <img
                                        src={asset.coverUrl}
                                        alt={asset.title}
                                        className="max-h-[45vh] w-full object-contain"
                                    />
                                </div>
                            ) : null}
                            <div className="rounded-xl border border-zinc-200/80 bg-zinc-50 p-4 text-sm leading-6 text-zinc-700 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300">
                                {asset.data.content}
                            </div>
                        </div>
                    ) : asset.kind === "audio" ? (
                        <audio src={mediaUrl} controls className="w-full" />
                    ) : asset.kind === "video" ? (
                        <video
                            src={mediaUrl}
                            controls
                            className="max-h-[60vh] w-full rounded-xl bg-black object-contain"
                        />
                    ) : (
                        <div className="overflow-hidden rounded-xl border border-zinc-200/80 bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900">
                            <AssetMediaPreview
                                asset={asset}
                                alt={asset.title}
                                className="max-h-[60vh] w-full object-contain"
                                fallback={<div className="p-5 text-sm text-zinc-500">暂无封面</div>}
                            />
                        </div>
                    )}

                    <Space size={[4, 4]} wrap>
                        <Tag className="m-0">{assetKindLabel(asset.kind)}</Tag>
                        {(asset.tags || []).map((tag) => (
                            <Tag key={tag} className="m-0">
                                {tag}
                            </Tag>
                        ))}
                        <AssetStorageTag asset={asset} />
                    </Space>

                    <DrawerFactGroup title="文件信息" facts={facts} />
                    {generationFacts.length ? <DrawerFactGroup title="生成信息" facts={generationFacts} /> : null}

                    {asset.note ? (
                        <div className="space-y-1.5">
                            <div className="text-xs font-medium text-zinc-400 dark:text-zinc-500">备注</div>
                            <p className="m-0 rounded-xl border border-zinc-200/80 bg-zinc-50/60 px-3.5 py-2.5 text-sm leading-6 text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900/50 dark:text-zinc-300">
                                {asset.note}
                            </p>
                        </div>
                    ) : null}

                    <div className="flex items-center gap-2 pt-1">
                        {asset.kind === "text" ? (
                            <Button type="primary" icon={<Copy className="size-4" />} onClick={() => onCopy(asset)}>
                                复制文本
                            </Button>
                        ) : null}
                        {asset.kind === "image" || asset.kind === "video" || asset.kind === "audio" ? (
                            <Button
                                type="primary"
                                icon={<Download className="size-4" />}
                                onClick={() => onDownload(asset)}
                            >
                                {asset.kind === "video"
                                    ? "下载视频"
                                    : asset.kind === "audio"
                                      ? "下载音频"
                                      : "下载图片"}
                            </Button>
                        ) : null}
                    </div>
                </div>
            ) : null}
        </Drawer>
    );
}

function DrawerFactGroup({ title, facts }: { title: string; facts: Array<{ label: string; value: string }> }) {
    if (!facts.length) return null;
    return (
        <div className="space-y-2">
            <div className="text-xs font-medium text-zinc-400 dark:text-zinc-500">{title}</div>
            <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200/80 dark:divide-zinc-800/80 dark:border-zinc-800">
                {facts.map((fact, index) => (
                    <div
                        key={`${fact.label}-${index}`}
                        className="flex items-center justify-between gap-4 px-3.5 py-2 text-xs"
                    >
                        <span className="shrink-0 text-zinc-400 dark:text-zinc-500">{fact.label}</span>
                        <span
                            className="min-w-0 truncate text-right text-zinc-800 dark:text-zinc-200"
                            title={fact.value}
                        >
                            {fact.value}
                        </span>
                    </div>
                ))}
            </div>
        </div>
    );
}

function AssetStorageTag({ asset }: { asset: Asset }) {
    if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return null;
    const storageKey = asset.data.storageKey;
    return (
        <Tag
            className="m-0 text-[11px]"
            color={resourceStorageTagColor(storageKey)}
            title={resourceStorageTitle(storageKey)}
        >
            {resourceStorageLabel(storageKey)}
        </Tag>
    );
}
