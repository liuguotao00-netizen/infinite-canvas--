"use client";

import { Copy, Download, Ellipsis, PencilLine, RotateCcw, Trash2 } from "lucide-react";
import { Button, Checkbox, Drawer, Dropdown, Space, Tag, Typography } from "antd";

import { AssetMediaPreview } from "@/shared/components/media/asset-media-preview";
import { assetGenerationSummary } from "@/shared/lib/asset-generation";
import { resourceStorageLabel, resourceStorageTagColor, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import { formatAssetDateTime } from "@/shared/lib/media-spec";
import { cn } from "@/shared/lib/utils";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import type { Asset } from "@/features/asset-state";
import { assetArchiveFacts, assetKindLabel, assetPrompt } from "../lib/asset-library-helpers";

export function AssetCard({
    asset, selecting, selected, trash, onToggleSelect, onOpen, onRename, onEdit, onCopy, onDownload, onArchive, onRestore, onDelete,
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
        <div className="flex h-full items-center justify-center p-5 text-center text-sm leading-6 text-zinc-600 dark:text-zinc-300">
            {asset.kind === "text" ? asset.data.content : "暂无封面"}
        </div>
    );
    const loadingCover = <div className="h-full w-full bg-zinc-100 dark:bg-zinc-900" />;
    const onSelectClick = (event: { shiftKey: boolean }) => onToggleSelect(event.shiftKey);
    return (
        <article className={cn("asset-library-card", selected && "ring-2 ring-zinc-900 dark:ring-zinc-100")}>
            {selecting ? (
                <div className="absolute left-0 top-0 z-10 p-2">
                    <Checkbox checked={selected} onChange={(event) => onToggleSelect((event.nativeEvent as MouseEvent).shiftKey)} />
                </div>
            ) : (
                <Dropdown
                    trigger={["click"]}
                    placement="bottomRight"
                    menu={{
                        items: trash
                            ? [
                                  { key: "restore", icon: <RotateCcw className="size-3.5" />, label: "恢复", onClick: onRestore },
                                  { key: "delete", danger: true, icon: <Trash2 className="size-3.5" />, label: "永久删除", onClick: onDelete },
                              ]
                            : [
                                  { key: "edit", icon: <PencilLine className="size-3.5" />, label: "编辑", onClick: onEdit },
                                  ...(asset.kind === "text" ? [{ key: "copy", icon: <Copy className="size-3.5" />, label: "复制", onClick: () => void onCopy(asset) }] : []),
                                  ...(asset.kind === "image" || asset.kind === "video" || asset.kind === "audio"
                                      ? [{ key: "download", icon: <Download className="size-3.5" />, label: "下载", onClick: () => onDownload(asset) }]
                                      : []),
                                  { type: "divider" as const },
                                  { key: "archive", danger: true, icon: <Trash2 className="size-3.5" />, label: "删除", onClick: onArchive },
                              ],
                    }}
                >
                    <button
                        type="button"
                        aria-label="更多操作"
                        className="absolute right-2 top-2 z-20 grid size-8 place-items-center rounded-full border border-black/5 bg-white/85 text-zinc-700 shadow-sm backdrop-blur transition hover:bg-white dark:border-white/10 dark:bg-zinc-950/80 dark:text-zinc-200 dark:hover:bg-zinc-900"
                        onClick={(event) => event.stopPropagation()}
                    >
                        <Ellipsis className="size-4" />
                    </button>
                </Dropdown>
            )}
            <button type="button" className="asset-library-card-media relative block w-full text-left" onClick={selecting ? onSelectClick : onOpen}>
                {asset.kind === "text" ? emptyCover : <AssetMediaPreview asset={asset} alt={asset.title} className="h-full w-full object-cover" fallback={emptyCover} loadingFallback={loadingCover} />}
                {!selecting ? (
                    <span className="pointer-events-none absolute left-1.5 top-1.5 z-10 inline-flex items-center rounded-md border border-white/40 bg-black/55 px-2 py-0.5 text-[11px] font-medium leading-none text-white backdrop-blur-sm">
                        {assetKindLabel(asset.kind)}
                    </span>
                ) : null}
            </button>
            <button type="button" className="block w-full text-left" onClick={selecting ? onSelectClick : onOpen}>
                <div className="space-y-1 p-3">
                    <div className="line-clamp-2 text-sm text-zinc-900 dark:text-zinc-100">{assetPrompt(asset)}</div>
                    <div className="text-xs text-zinc-500 dark:text-zinc-400">{formatAssetDateTime(asset.createdAt)}</div>
                </div>
            </button>
        </article>
    );
}

export function AssetDrawer({ asset, onClose, onCopy, onDownload }: { asset: Asset | null; onClose: () => void; onCopy: (asset: Asset) => void; onDownload: (asset: Asset) => void }) {
    const facts = asset ? assetArchiveFacts(asset) : [];
    const generationFacts = asset ? assetGenerationSummary(asset.generation) : [];
    const mediaStorageKey = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.storageKey : undefined;
    const mediaFallback = asset?.kind === "video" || asset?.kind === "audio" ? asset.data.url || "" : "";
    const mediaUrl = useResourceAccessUrl(mediaStorageKey, mediaFallback, { variant: asset?.kind === "video" ? "playback" : "original" });
    return (
        <Drawer title="素材详情" open={Boolean(asset)} size="large" onClose={onClose}>
            {asset ? (
                <div className="space-y-5">
                    <div>
                        <Typography.Title level={4} className="!mb-1">{asset.title}</Typography.Title>
                        <p className="m-0 text-sm text-zinc-500 dark:text-zinc-400">
                            {asset.category || "未分类"} · {formatAssetDateTime(asset.createdAt)} 创建
                        </p>
                    </div>
                    {asset.kind === "text" ? (
                        <div className="rounded-lg border border-zinc-200 bg-zinc-50 p-5 text-sm leading-6 text-zinc-600 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300">{asset.data.content}</div>
                    ) : asset.kind === "audio" ? (
                        <audio src={mediaUrl} controls className="w-full" />
                    ) : asset.kind === "video" ? (
                        <video src={mediaUrl} controls className="max-h-[65vh] w-full rounded-lg bg-black object-contain" />
                    ) : (
                        <div className="overflow-hidden rounded-lg border border-zinc-200 dark:border-zinc-800">
                            <AssetMediaPreview asset={asset} alt={asset.title} className="max-h-[65vh] w-full object-contain" fallback={<div className="p-5 text-sm text-zinc-500">暂无封面</div>} />
                        </div>
                    )}
                    <Space size={[4, 4]} wrap>
                        <Tag>{assetKindLabel(asset.kind)}</Tag>
                        {(asset.tags || []).map((tag) => <Tag key={tag}>{tag}</Tag>)}
                        <AssetStorageTag asset={asset} />
                    </Space>
                    <div>
                        <div className="mb-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">文件信息</div>
                        <div className="grid grid-cols-2 gap-x-4 gap-y-3">
                            {facts.map((fact) => (
                                <div key={fact.label} className="min-w-0">
                                    <div className="text-xs text-zinc-400">{fact.label}</div>
                                    <div className="truncate text-sm text-zinc-800 dark:text-zinc-200" title={fact.value}>{fact.value}</div>
                                </div>
                            ))}
                        </div>
                    </div>
                    {generationFacts.length ? (
                        <div>
                            <div className="mb-2 text-xs font-medium text-zinc-500 dark:text-zinc-400">生成信息</div>
                            <div className="grid grid-cols-2 gap-x-4 gap-y-3">
                                {generationFacts.map((fact, index) => (
                                    <div key={`${fact.label}-${index}`} className="min-w-0">
                                        <div className="text-xs text-zinc-400">{fact.label}</div>
                                        <div className="truncate text-sm text-zinc-800 dark:text-zinc-200" title={fact.value}>{fact.value}</div>
                                    </div>
                                ))}
                            </div>
                        </div>
                    ) : null}
                    {asset.note ? (
                        <div>
                            <div className="mb-1 text-xs text-zinc-400">备注</div>
                            <p className="m-0 text-sm leading-6 text-zinc-600 dark:text-zinc-300">{asset.note}</p>
                        </div>
                    ) : null}
                    <Space>
                        {asset.kind === "text" ? <Button type="primary" icon={<Copy className="size-4" />} onClick={() => onCopy(asset)}>复制文本</Button> : null}
                        {asset.kind === "image" || asset.kind === "video" || asset.kind === "audio" ? (
                            <Button type="primary" icon={<Download className="size-4" />} onClick={() => onDownload(asset)}>
                                {asset.kind === "video" ? "下载视频" : asset.kind === "audio" ? "下载音频" : "下载图片"}
                            </Button>
                        ) : null}
                    </Space>
                </div>
            ) : null}
        </Drawer>
    );
}

function AssetStorageTag({ asset }: { asset: Asset }) {
    if (asset.kind !== "image" && asset.kind !== "video" && asset.kind !== "audio") return null;
    const storageKey = asset.data.storageKey;
    return (
        <Tag className="m-0 text-[11px]" color={resourceStorageTagColor(storageKey)} title={resourceStorageTitle(storageKey)}>
            {resourceStorageLabel(storageKey)}
        </Tag>
    );
}
