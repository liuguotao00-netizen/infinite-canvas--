import { useEffect, useMemo, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { App, Button, Empty, Input, Modal, Pagination, Spin, Tag } from "antd";
import { ImagePlus, Plus, Search } from "lucide-react";

import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { isLoggedIn } from "@/shared/auth/auth-gate";
import { cn } from "@/shared/lib/utils";
import { requestBlob } from "@/shared/api/client";
import { resolveResourceUrl } from "@/shared/api/resources";
import { loadAssetLibraryPage, localUnsyncedAssets, saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { localSavedRemotePendingMessage } from "@/shared/lib/sync-pending-message";
import { uploadAssetMediaFile } from "@/shared/media/file-storage";
import { getProxyUrl, uploadImage } from "@/shared/media/image-storage";
import { flushAssetStorePersistence, useAssetStore, type Asset, type ImageAsset } from "@/features/asset-state";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { InsertAssetPayload } from "@/shared/types/canvas";
import { AssetFilters, handlePickerGridKeyDown, PAGE_SIZE, PickerCard, kindOptions } from "./asset-picker-parts";

export function MyAssetsTab({ onInsert }: { onInsert: (payload: InsertAssetPayload) => void }) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const assets = useAssetStore((state) => state.assets);
    const addAsset = useAssetStore((state) => state.addAsset);
    const [keyword, setKeyword] = useState("");
    const [kindFilter, setKindFilter] = useState("all");
    const [category, setCategory] = useState("");
    const [selectedTags, setSelectedTags] = useState<string[]>([]);
    const [page, setPage] = useState(1);
    const [createOpen, setCreateOpen] = useState(false);
    const [createKind, setCreateKind] = useState<"text" | "image" | "video" | "audio">("image");
    const [createTitle, setCreateTitle] = useState("");
    const [createText, setCreateText] = useState("");
    const [createUrl, setCreateUrl] = useState("");
    const [saving, setSaving] = useState(false);
    const [syncError, setSyncError] = useState("");
    const [syncing, setSyncing] = useState(false);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const [selectedFile, setSelectedFile] = useState<File | null>(null);

    const localSource = useMemo(() => (token ? localUnsyncedAssets(assets) : assets), [assets, token]);
    const tags = useMemo(() => Array.from(new Set(localSource.flatMap((asset) => asset.tags || []))), [localSource]);

    const remoteQuery = useQuery({
        queryKey: ["asset-picker", token, page, kindFilter, category, keyword],
        queryFn: ({ signal }) =>
            loadAssetLibraryPage({
                page,
                pageSize: PAGE_SIZE,
                status: "active",
                kind: kindFilter === "all" ? undefined : kindFilter,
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
            .filter((a) => a.status !== "archived")
            .filter((a) => a.kind === "text" || a.kind === "image" || a.kind === "video" || a.kind === "audio")
            .filter((a) => kindFilter === "all" || a.kind === kindFilter)
            .filter((a) => !category || a.category === category)
            .filter((a) => !selectedTags.length || selectedTags.some((tag) => (a.tags || []).includes(tag)))
            .filter((a) => !query || [a.title, ...(a.tags || [])].join(" ").toLowerCase().includes(query));
    }, [localSource, keyword, kindFilter, category, selectedTags]);

    const remoteAssets = remoteQuery.data?.assets || [];
    // 选择器合并本地可插入 pending 与远端分页，远端 total=0 时仍展示本地待同步素材。
    const pendingAssets = token ? filtered : [];
    const visible = token ? remoteAssets : filtered.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);
    const filteredCount = token ? remoteQuery.data?.total || 0 : filtered.length;
    const syncPending = async () => {
        if (!token || syncing) return;
        setSyncing(true);
        try {
            await saveRemoteUserDataNow();
            setSyncError("");
            await remoteQuery.refetch();
        } catch (error) {
            setSyncError(error instanceof Error ? error.message : "云端同步失败");
        } finally {
            setSyncing(false);
        }
    };

    useEffect(() => {
        const maxPage = Math.max(1, Math.ceil(filteredCount / PAGE_SIZE));
        setPage((v) => Math.min(v, maxPage));
    }, [filteredCount]);

    const handleInsert = (asset: Asset) => {
        if (asset.status === "archived") {
            message.warning("此素材已在回收站，请先恢复");
            return;
        }
        if (asset.kind === "text") {
            onInsert({ kind: "text", content: asset.data.content, title: asset.title, assetId: asset.id, source: "asset" });
            return;
        }
        if (asset.kind === "video") {
            onInsert({
                kind: "video",
                url: asset.data.url || resolveResourceUrl(asset.data.storageKey, ""),
                storageKey: asset.data.storageKey,
                title: asset.title,
                assetId: asset.id,
                width: asset.data.width,
                height: asset.data.height,
                bytes: asset.data.bytes,
                mimeType: asset.data.mimeType,
                source: "asset",
            });
            return;
        }
        if (asset.kind === "audio") {
            onInsert({
                kind: "audio",
                url: asset.data.url || resolveResourceUrl(asset.data.storageKey, ""),
                storageKey: asset.data.storageKey,
                title: asset.title,
                assetId: asset.id,
                bytes: asset.data.bytes,
                mimeType: asset.data.mimeType,
                durationMs: asset.data.durationMs,
                source: "asset",
            });
            return;
        }
        onInsert({
            kind: "image",
            dataUrl: asset.data.dataUrl || resolveResourceUrl(asset.data.storageKey, asset.coverUrl),
            storageKey: asset.data.storageKey,
            title: asset.title,
            assetId: asset.id,
            width: asset.data.width,
            height: asset.data.height,
            bytes: asset.data.bytes,
            mimeType: asset.data.mimeType,
            source: "asset",
        });
    };

    const resetCreateForm = () => {
        setCreateTitle("");
        setCreateText("");
        setCreateUrl("");
        setSelectedFile(null);
        if (fileInputRef.current) fileInputRef.current.value = "";
    };

    const createAsset = async () => {
        const title = createTitle.trim();
        if (!title) {
            message.error("请输入素材名称");
            return;
        }
        if (createKind !== "text" && selectedFile && !isLoggedIn()) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            return;
        }
        setSaving(true);
        try {
            if (createKind === "text") {
                const content = createText.trim();
                if (!content) {
                    message.error("请输入文本内容");
                    return;
                }
                addAsset({ kind: "text", title, coverUrl: "", tags: [], source: "素材选择器", data: { content } });
            } else if (createKind === "image") {
                if (!selectedFile && !createUrl.trim()) {
                    message.error("请选择图片或填写图片 URL");
                    return;
                }
                let data: ImageAsset["data"];
                if (selectedFile) {
                    const stored = await uploadImage(selectedFile);
                    data = { dataUrl: stored.url, storageKey: stored.storageKey, width: stored.width, height: stored.height, bytes: stored.bytes, mimeType: stored.mimeType };
                } else {
                    const url = createUrl.trim();
                    try {
                        const blob = await requestBlob(getProxyUrl(url));
                        const bitmap = await createImageBitmap(blob);
                        const mimeType = blob.type && blob.type !== "image/*" ? blob.type : "image/png";
                        data = { dataUrl: url, width: bitmap.width, height: bitmap.height, bytes: blob.size, mimeType };
                        bitmap.close();
                    } catch {
                        message.error("无法读取图片，请直接上传文件");
                        return;
                    }
                    if (!data.width || !data.height) {
                        message.error("图片缺少有效尺寸，请直接上传文件");
                        return;
                    }
                }
                addAsset({
                    kind: "image",
                    title,
                    coverUrl: data.dataUrl,
                    tags: [],
                    source: "素材选择器",
                    data,
                });
            } else if (createKind === "video") {
                if (!selectedFile && !createUrl.trim()) {
                    message.error("请选择视频或填写视频 URL");
                    return;
                }
                const stored = selectedFile ? await uploadAssetMediaFile(selectedFile, "asset-video") : null;
                addAsset({
                    kind: "video",
                    title,
                    coverUrl: "",
                    tags: [],
                    source: "素材选择器",
                    data: stored
                        ? { url: stored.url, storageKey: stored.storageKey, width: stored.width || 0, height: stored.height || 0, bytes: stored.bytes, mimeType: stored.mimeType }
                        : { url: createUrl.trim(), width: 0, height: 0, bytes: 0, mimeType: "video/mp4" },
                });
            } else {
                if (!selectedFile && !createUrl.trim()) {
                    message.error("请选择音频或填写音频 URL");
                    return;
                }
                const stored = selectedFile ? await uploadAssetMediaFile(selectedFile, "asset-audio") : null;
                addAsset({
                    kind: "audio",
                    title,
                    coverUrl: "",
                    tags: [],
                    source: "素材选择器",
                    data: stored ? { url: stored.url, storageKey: stored.storageKey, bytes: stored.bytes, mimeType: stored.mimeType, durationMs: stored.durationMs } : { url: createUrl.trim(), mimeType: "audio/mpeg" },
                });
            }
            // 先 durable 写入本地 IndexedDB 更新列表，再异步同步云端；失败保留 pending 可重试。
            await flushAssetStorePersistence();
            message.success("素材已新增");
            setCreateOpen(false);
            resetCreateForm();
            if (token) {
                void saveRemoteUserDataNow()
                    .then(() => {
                        setSyncError("");
                        return remoteQuery.refetch();
                    })
                    .catch((error) => {
                        setSyncError(error instanceof Error ? error.message : "云端同步失败");
                        message.warning(localSavedRemotePendingMessage("已保存到本地", error));
                    });
            }
        } catch (error) {
            message.error(error instanceof Error ? error.message : "新增素材失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-center gap-3">
                <Input
                    className="w-56"
                    size="small"
                    prefix={<Search className="size-3.5 text-zinc-400" />}
                    placeholder="搜索素材"
                    autoFocus
                    value={keyword}
                    allowClear
                    onChange={(e) => {
                        setPage(1);
                        setKeyword(e.target.value);
                    }}
                />
                <div className="flex gap-1.5">
                    {kindOptions.map((opt) => (
                        <Tag.CheckableTag
                            key={opt.value}
                            checked={kindFilter === opt.value}
                            className={cn("prompt-filter-tag", kindFilter === opt.value && "is-active")}
                            onChange={() => {
                                setPage(1);
                                setKindFilter(opt.value);
                            }}
                        >
                            {opt.label}
                        </Tag.CheckableTag>
                    ))}
                </div>
                <Button size="small" icon={<Plus className="size-3.5" />} onClick={() => setCreateOpen(true)}>
                    新增素材
                </Button>
            </div>
            <AssetFilters categories={categories} tags={tags} category={category} selectedTags={selectedTags} onCategoryChange={(value) => { setPage(1); setCategory(value); }} onTagsChange={(values) => { setPage(1); setSelectedTags(values); }} />

            {token && (pendingAssets.length || syncError) ? (
                <section aria-label="待同步本地素材" className="space-y-2 rounded-lg border border-dashed border-amber-300 p-2.5 dark:border-amber-800">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-amber-700 dark:text-amber-400">
                        <span>待同步本地素材（{pendingAssets.length}）{syncError ? `：${syncError}` : ""}</span>
                        <Button size="small" loading={syncing} onClick={() => void syncPending()}>
                            重试同步
                        </Button>
                    </div>
                    {pendingAssets.length ? (
                        <div className="grid grid-cols-4 gap-3" role="group" aria-label="待同步本地素材" onKeyDown={handlePickerGridKeyDown}>
                            {pendingAssets.map((asset) => (
                                <PickerCard key={`pending-${asset.id}`} title={asset.title} kind={asset.kind} asset={asset} onClick={() => handleInsert(asset)} />
                            ))}
                        </div>
                    ) : null}
                </section>
            ) : null}
            {token && remoteQuery.isLoading && !pendingAssets.length ? (
                <div className="flex justify-center py-16">
                    <Spin />
                </div>
            ) : visible.length ? (
                <div className="grid grid-cols-4 gap-3" role="group" aria-label="我的素材" onKeyDown={handlePickerGridKeyDown}>
                    {visible.map((asset) => (
                        <PickerCard key={asset.id} title={asset.title} kind={asset.kind} asset={asset} onClick={() => handleInsert(asset)} />
                    ))}
                </div>
            ) : !(token && pendingAssets.length) ? (
                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有素材" className="py-12" />
            ) : null}

            {filteredCount > PAGE_SIZE && (
                <div className="flex justify-center">
                    <Pagination size="small" current={page} pageSize={PAGE_SIZE} total={filteredCount} onChange={setPage} showSizeChanger={false} />
                </div>
            )}
            <Modal
                title="新增素材"
                open={createOpen}
                onCancel={() => {
                    setCreateOpen(false);
                    resetCreateForm();
                }}
                onOk={() => void createAsset()}
                okText="保存"
                confirmLoading={saving}
                destroyOnHidden
            >
                <div className="space-y-3 pt-2">
                    <div className="flex gap-2">
                        {[
                            { value: "image" as const, label: "图片" },
                            { value: "text" as const, label: "文本" },
                            { value: "video" as const, label: "视频" },
                            { value: "audio" as const, label: "音频" },
                        ].map((item) => (
                            <Tag.CheckableTag key={item.value} checked={createKind === item.value} className={cn("prompt-filter-tag", createKind === item.value && "is-active")} onChange={() => setCreateKind(item.value)}>
                                {item.label}
                            </Tag.CheckableTag>
                        ))}
                    </div>
                    <Input value={createTitle} placeholder="素材名称" onChange={(event) => setCreateTitle(event.target.value)} />
                    {createKind === "text" ? (
                        <Input.TextArea value={createText} autoSize={{ minRows: 5, maxRows: 10 }} placeholder="文本内容" onChange={(event) => setCreateText(event.target.value)} />
                    ) : (
                        <div className="space-y-2">
                            <input ref={fileInputRef} type="file" accept={createKind === "image" ? "image/*" : createKind === "video" ? "video/*" : "audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav"} className="hidden" onChange={(event) => setSelectedFile(event.target.files?.[0] || null)} />
                            <Input value={createUrl} placeholder={createKind === "image" ? "图片 URL" : createKind === "video" ? "视频 URL" : "音频 URL"} onChange={(event) => setCreateUrl(event.target.value)} />
                            <Button className="!h-8 !w-full" icon={<ImagePlus className="size-4" />} onClick={() => {
                                if (!isLoggedIn()) {
                                    message.warning(LOGIN_REQUIRED_MESSAGE);
                                    return;
                                }
                                fileInputRef.current?.click();
                            }}>
                                <span className="min-w-0 truncate">
                                    {selectedFile ? selectedFile.name : createKind === "image" ? "选择图片" : createKind === "video" ? "选择视频" : "选择音频"}
                                </span>
                            </Button>
                        </div>
                    )}
                </div>
            </Modal>
        </div>
    );
}
