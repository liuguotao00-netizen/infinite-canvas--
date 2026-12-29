import { memo, useEffect, useMemo, useState } from "react";
import { Empty, Input, Pagination, Select, Spin, Tag } from "antd";
import { useQuery } from "@tanstack/react-query";
import { FileText, Music2, Plus, Search } from "lucide-react";

import { AssetMediaPreview } from "@/shared/components/media/asset-media-preview";
import { AssetFormModal } from "@/features/assets";
import { resourceStorageLabel, resourceStorageTagColor, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { fetchAssetLibrary, type AssetLibraryItem } from "@/features/assets";
import { resolveResourceUrl } from "@/shared/api/resources";
import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { loadAssetLibraryPage, localUnsyncedAssets } from "@/shared/runtime-bridge";
import { useAssetStore, type Asset } from "@/features/asset-state";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { InsertAssetPayload } from "@/features/assets";
import { ASSET_PAGE_SIZE, ASSET_TYPE_OPTIONS, CANVAS_ASSET_DRAG_TYPE } from "./canvas-side-panel-constants";
import { CanvasVideoPosterThumb } from "../shared/canvas-video-poster-thumb";

/** 画布侧栏“素材”页：我的素材（云端分页+本地未同步）与公共素材库拖拽/添加。 */
export const CanvasAssetsTab = memo(function CanvasAssetsTab({ theme, onAssetDragStart, onAssetDragEnd }: { theme: CanvasTheme; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    const [source, setSource] = useState<"mine" | "library">("mine");
    const [formOpen, setFormOpen] = useState(false);

    return (
        <div className="flex h-full flex-col">
            <div className="flex items-center gap-4 px-3 pb-2 pt-1">
                <AssetSourceTab label="我的素材" active={source === "mine"} theme={theme} onClick={() => setSource("mine")} />
                <AssetSourceTab label="素材库" active={source === "library"} theme={theme} onClick={() => setSource("library")} />
            </div>
            {source === "mine" ? (
                <MyAssetsTab theme={theme} onAdd={() => setFormOpen(true)} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />
            ) : (
                <LibraryAssetsTab theme={theme} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />
            )}
            <AssetFormModal open={formOpen} onClose={() => setFormOpen(false)} />
        </div>
    );
});

function AssetSourceTab({ label, active, theme, onClick }: { label: string; active: boolean; theme: CanvasTheme; onClick: () => void }) {
    return (
        <button type="button" onClick={onClick} className="relative pb-1 text-xs font-semibold transition-opacity" style={{ color: theme.node.text, opacity: active ? 1 : 0.45 }}>
            {label}
            {active ? <span className="absolute inset-x-0 -bottom-px h-0.5 rounded-full" style={{ background: theme.toolbar.activeText }} /> : null}
        </button>
    );
}

function MyAssetsTab({ theme, onAdd, onAssetDragStart, onAssetDragEnd }: { theme: CanvasTheme; onAdd: () => void; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    const token = useUserStore((state) => state.user?.id ?? "");
    const assets = useAssetStore((state) => state.assets);
    const [keyword, setKeyword] = useState("");
    const [type, setType] = useState("");
    const [category, setCategory] = useState("");
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const localSource = useMemo(() => (token ? localUnsyncedAssets(assets) : assets), [assets, token]);
    const tags = useMemo(() => Array.from(new Set(localSource.flatMap((asset) => asset.tags || []))), [localSource]);
    const remoteQuery = useQuery({
        queryKey: ["canvas-side-my-assets", token, page, type, category, keyword],
        queryFn: ({ signal }) =>
            loadAssetLibraryPage({
                page,
                pageSize: ASSET_PAGE_SIZE,
                status: "active",
                kind: type || undefined,
                category: category || undefined,
                query: keyword.trim() || undefined,
                signal,
            }),
        enabled: Boolean(token),
        placeholderData: (previous) => previous,
    });
    const categories = useMemo(() => {
        const remote = Object.keys(remoteQuery.data?.categoryCounts || {}).filter(Boolean);
        return Array.from(new Set([...remote, ...localSource.flatMap((asset) => (asset.category ? [asset.category] : []))]));
    }, [localSource, remoteQuery.data?.categoryCounts]);
    const filtered = useMemo(() => {
        const query = keyword.trim().toLowerCase();
        return localSource
            .filter((asset) => asset.status !== "archived")
            .filter((asset) => (!type || asset.kind === type) && (!category || asset.category === category) && (!selectedTags.length || selectedTags.some((tag) => asset.tags.includes(tag))) && (!query || [asset.title, asset.category || "", ...(asset.tags || [])].join(" ").toLowerCase().includes(query)));
    }, [localSource, keyword, type, category, selectedTags]);
    const remoteAssets = remoteQuery.data?.assets || [];
    // 已登录时只展示云端分页结果；本地池仅用于未登录 guest。
    const items = token ? remoteAssets : filtered.slice((page - 1) * ASSET_PAGE_SIZE, page * ASSET_PAGE_SIZE);
    const filteredCount = token ? remoteQuery.data?.total || 0 : filtered.length;

    useEffect(() => setPage((value) => Math.min(value, Math.max(1, Math.ceil(filteredCount / ASSET_PAGE_SIZE)))), [filteredCount]);
    useEffect(() => setPage(1), [keyword, type, category, selectedTags]);

    return (
        <>
            <div className="flex items-center gap-4 px-3 pb-2">
                {ASSET_TYPE_OPTIONS.map((option) => <AssetSourceTab key={option.value || "all"} label={option.label} active={type === option.value} theme={theme} onClick={() => setType(option.value)} />)}
            </div>
            <div className="grid grid-cols-2 gap-2 px-3 pb-2">
                <div className="min-w-0">
                    <div className="mb-1 text-xs opacity-50" style={{ color: theme.node.text }}>分类</div>
                    <Select size="small" className="w-full" value={category} onChange={setCategory} options={[{ label: "全部", value: "" }, ...categories.map((item) => ({ label: item, value: item }))]} />
                </div>
                <div className="min-w-0">
                    <div className="mb-1 text-xs opacity-50" style={{ color: theme.node.text }}>标签</div>
                    <Select mode="multiple" size="small" className="w-full" value={selectedTags} placeholder="全部" allowClear maxTagCount={1} onChange={(values) => setSelectedTags(values.includes("") ? [] : values)} options={[{ label: "全部", value: "" }, ...tags.map((tag) => ({ label: tag, value: tag }))]} />
                </div>
            </div>
            <div className="flex items-center gap-2 px-3 pb-2">
                <Input size="small" allowClear prefix={<Search className="size-3.5 text-zinc-400" />} placeholder="搜索素材" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
                <button type="button" onClick={onAdd} className="flex shrink-0 items-center gap-1 rounded-md px-2 py-1 text-xs font-semibold transition hover:bg-black/5 dark:hover:bg-white/10" style={{ color: theme.node.text }}>
                    <Plus className="size-3.5" />
                    添加
                </button>
            </div>
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto px-2 pb-3">
                {token && remoteQuery.isLoading ? (
                    <div className="flex justify-center pt-16"><Spin /></div>
                ) : items.length ? (
                    <div className="grid grid-cols-2 gap-2 px-1 pt-1">{items.map((asset) => <AssetDragCard key={asset.id} asset={asset} theme={theme} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />)}</div>
                ) : (
                    <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无素材" className="pt-16" />
                )}
                {filteredCount > ASSET_PAGE_SIZE ? <Pagination className="!mt-3 flex justify-center" size="small" current={page} pageSize={ASSET_PAGE_SIZE} total={filteredCount} showSizeChanger={false} onChange={setPage} /> : null}
            </div>
        </>
    );
}

function LibraryAssetsTab({ theme, onAssetDragStart, onAssetDragEnd }: { theme: CanvasTheme; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    const [keyword, setKeyword] = useState("");
    const [type, setType] = useState("");
    const [category, setCategory] = useState("");
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const query = useQuery({
        queryKey: ["canvas-side-library-assets", keyword, type, category, selectedTags, page],
        queryFn: () => fetchAssetLibrary({ keyword, type, category, tag: selectedTags, page, pageSize: ASSET_PAGE_SIZE }),
    });
    const items = query.data?.items || [];
    const categories = query.data?.categories || [];
    const tags = query.data?.tags || [];

    useEffect(() => setPage(1), [keyword, type, category, selectedTags]);

    return (
        <>
            <div className="grid grid-cols-2 gap-2 px-3 pb-2">
                <div className="min-w-0">
                    <div className="mb-1 text-xs opacity-50" style={{ color: theme.node.text }}>分类</div>
                    <Select size="small" className="w-full" value={category} onChange={setCategory} options={[{ label: "全部", value: "" }, ...categories.map((item) => ({ label: item, value: item }))]} />
                </div>
                <div className="min-w-0">
                    <div className="mb-1 text-xs opacity-50" style={{ color: theme.node.text }}>标签</div>
                    <Select mode="multiple" size="small" className="w-full" value={selectedTags} placeholder="全部" allowClear maxTagCount={1} onChange={(values) => setSelectedTags(values.includes("") ? [] : values)} options={[{ label: "全部", value: "" }, ...tags.map((tag) => ({ label: tag, value: tag }))]} />
                </div>
            </div>
            <div className="flex items-center gap-2 px-3 pb-2">
                <Input size="small" allowClear prefix={<Search className="size-3.5 text-zinc-400" />} placeholder="搜索素材" value={keyword} onChange={(event) => setKeyword(event.target.value)} />
                <Select size="small" variant="borderless" className="w-16" value={type} onChange={setType} options={ASSET_TYPE_OPTIONS} />
            </div>
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto px-2 pb-3">
                {query.isLoading ? <div className="flex justify-center pt-16"><Spin size="small" /></div> : items.length ? <div className="grid grid-cols-2 gap-2 px-1 pt-1">{items.map((asset) => <LibraryAssetDragCard key={asset.id} asset={asset} theme={theme} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />)}</div> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无素材" className="pt-16" />}
                {query.data?.total && query.data.total > ASSET_PAGE_SIZE ? <Pagination className="!mt-3 flex justify-center" size="small" current={page} pageSize={ASSET_PAGE_SIZE} total={query.data.total} showSizeChanger={false} onChange={setPage} /> : null}
            </div>
        </>
    );
}

function AssetDragCard({ asset, theme, onAssetDragStart, onAssetDragEnd }: { asset: Asset; theme: CanvasTheme; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    const payload = assetPayload(asset);
    const storageKey = payload.kind === "text" ? undefined : payload.storageKey;
    return (
        <div
            draggable
            title={asset.title}
            onDragStart={(event) => {
                event.dataTransfer.setData(CANVAS_ASSET_DRAG_TYPE, "asset");
                event.dataTransfer.effectAllowed = "copy";
                onAssetDragStart(payload);
            }}
            onDragEnd={onAssetDragEnd}
            className="group relative aspect-square cursor-grab overflow-hidden rounded-xl border transition duration-200 hover:-translate-y-0.5 hover:shadow-lg active:cursor-grabbing"
            style={{ borderColor: theme.node.stroke, background: theme.node.panel }}
        >
            {asset.kind === "text" ? (
                asset.coverUrl ? (
                    <div className="flex size-full flex-col">
                        <img src={asset.coverUrl} alt={asset.title} className="h-1/2 w-full object-cover" />
                        <div className="h-1/2 overflow-hidden whitespace-pre-wrap break-words p-2.5 text-[11px] leading-snug opacity-80">{asset.data.content}</div>
                    </div>
                ) : (
                    <div className="size-full overflow-hidden whitespace-pre-wrap break-words p-2.5 text-[11px] leading-snug opacity-80">{asset.data.content}</div>
                )
            ) : asset.kind === "audio" ? (
                <span className="grid size-full place-items-center">
                    <Music2 className="size-8 opacity-45" />
                </span>
            ) : (
                <AssetMediaPreview
                    asset={asset}
                    alt={asset.title}
                    className="size-full object-cover transition duration-300 group-hover:scale-[1.04]"
                    fallback={
                        <span className="grid size-full place-items-center">
                            <FileText className="size-8 opacity-45" />
                        </span>
                    }
                />
            )}
            {asset.kind !== "text" ? (
                <Tag className="absolute bottom-1.5 left-1.5 z-10 m-0 text-[10px]" color={resourceStorageTagColor(storageKey)} title={resourceStorageTitle(storageKey)}>
                    {resourceStorageLabel(storageKey)}
                </Tag>
            ) : null}
        </div>
    );
}

function LibraryAssetDragCard({ asset, theme, onAssetDragStart, onAssetDragEnd }: { asset: AssetLibraryItem; theme: CanvasTheme; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    return <DraggableAssetCard theme={theme} title={asset.title} payload={libraryPayload(asset)} kind={asset.type} imageUrl={asset.coverUrl || asset.url} videoUrl={asset.type === "video" ? asset.url : undefined} coverUrl={asset.coverUrl} text={asset.content || asset.description} onAssetDragStart={onAssetDragStart} onAssetDragEnd={onAssetDragEnd} />;
}

function DraggableAssetCard({ theme, title, payload, kind, imageUrl, videoUrl, coverUrl, text, onAssetDragStart, onAssetDragEnd }: { theme: CanvasTheme; title: string; payload: InsertAssetPayload; kind: "text" | "image" | "video" | "audio"; imageUrl: string; videoUrl?: string; coverUrl?: string; text: string; onAssetDragStart: (payload: InsertAssetPayload) => void; onAssetDragEnd: () => void }) {
    const storageKey = payload.kind === "text" ? undefined : payload.storageKey;
    const resolvedImageUrl = useResourceAccessUrl(storageKey, imageUrl, { variant: "original", enabled: kind !== "video" && kind !== "audio" });
    return (
        <div
            draggable
            title={title}
            onDragStart={(event) => {
                event.dataTransfer.setData(CANVAS_ASSET_DRAG_TYPE, "asset");
                event.dataTransfer.effectAllowed = "copy";
                onAssetDragStart(payload);
            }}
            onDragEnd={onAssetDragEnd}
            className="group relative aspect-square cursor-grab overflow-hidden rounded-xl border transition duration-200 hover:-translate-y-0.5 hover:shadow-lg active:cursor-grabbing"
            style={{ borderColor: theme.node.stroke, background: theme.node.panel }}
        >
            {kind === "text" ? imageUrl ? <div className="flex size-full flex-col"><img src={resolvedImageUrl} alt={title} className="h-1/2 w-full object-cover" /><div className="h-1/2 overflow-hidden whitespace-pre-wrap break-words p-2.5 text-[11px] leading-snug opacity-80">{text}</div></div> : <div className="size-full overflow-hidden whitespace-pre-wrap break-words p-2.5 text-[11px] leading-snug opacity-80">{text}</div> : kind === "audio" ? <span className="grid size-full place-items-center"><Music2 className="size-8 opacity-45" /></span> : kind === "video" ? <CanvasVideoPosterThumb storageKey={storageKey} fallbackUrl={videoUrl || imageUrl} previewContent={coverUrl} alt={title} className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" fallbackIcon={<span className="grid size-full place-items-center"><FileText className="size-8 opacity-45" /></span>} /> : resolvedImageUrl ? <img src={resolvedImageUrl} alt={title} className="size-full object-cover transition duration-300 group-hover:scale-[1.04]" /> : <span className="grid size-full place-items-center"><FileText className="size-8 opacity-45" /></span>}
            {kind !== "text" && payload.source !== "library" ? (
                <Tag className="absolute bottom-1.5 left-1.5 z-10 m-0 text-[10px]" color={resourceStorageTagColor(storageKey)} title={resourceStorageTitle(storageKey)}>
                    {resourceStorageLabel(storageKey)}
                </Tag>
            ) : null}
        </div>
    );
}

function assetPayload(asset: Asset): InsertAssetPayload {
    if (asset.kind === "text") return { kind: "text", content: asset.data.content, title: asset.title, assetId: asset.id, source: "asset" };
    if (asset.kind === "image") {
        const dataUrl = asset.data.dataUrl || resolveResourceUrl(asset.data.storageKey, asset.coverUrl);
        return { kind: "image", dataUrl, storageKey: asset.data.storageKey, title: asset.title, assetId: asset.id, width: asset.data.width, height: asset.data.height, bytes: asset.data.bytes, mimeType: asset.data.mimeType, source: "asset" };
    }
    if (asset.kind === "video") {
        const url = asset.data.url || resolveResourceUrl(asset.data.storageKey, "");
        return { kind: "video", url, storageKey: asset.data.storageKey, title: asset.title, assetId: asset.id, width: asset.data.width, height: asset.data.height, bytes: asset.data.bytes, mimeType: asset.data.mimeType, source: "asset" };
    }
    const url = asset.data.url || resolveResourceUrl(asset.data.storageKey, "");
    return { kind: "audio", url, storageKey: asset.data.storageKey, title: asset.title, assetId: asset.id, bytes: asset.data.bytes, mimeType: asset.data.mimeType, durationMs: asset.data.durationMs, source: "asset" };
}

function libraryPayload(asset: AssetLibraryItem): InsertAssetPayload {
    if (asset.type === "text") return { kind: "text", content: asset.content, title: asset.title, assetId: asset.id, source: "library" };
    if (asset.type === "image") return { kind: "image", dataUrl: asset.url, title: asset.title, assetId: asset.id, source: "library" };
    if (asset.type === "video") return { kind: "video", url: asset.url, title: asset.title, assetId: asset.id, source: "library" };
    return { kind: "audio", url: asset.url, title: asset.title, assetId: asset.id, source: "library" };
}
