/**
 * 角色卡 Studio 影策同款媒体直选库（L3 组件，归属 features/assets）：
 * - 形象选择：3 列 3:4 缩略图网格，首格本地上传，合并展示「当前画布图片 + 云端素材库分页图片」；
 * - 声音选择：单行试听列表，合并展示「个人音色库 + 当前画布音频 + 云端素材库分页音频」，
 *   严守全仓媒体解码器单源门禁：试听统一经唯一隐藏 ResourceAudio 受控播放与硬释放。
 */
import { useEffect, useMemo, useRef, useState } from "react";
import { Check, ImagePlus, Loader2, Mic, Pause, Play, Search, Upload } from "lucide-react";
import { Input } from "antd";
import { useInfiniteQuery } from "@tanstack/react-query";

import type { UserVoiceItem } from "@/shared/api/user-voices";
import { ResourceAudio } from "@/shared/components/media/resource-media";
import { useResourceAccessState } from "@/shared/hooks/use-resource-access-url";
import { cn } from "@/shared/lib/utils";
import { loadAssetLibraryPage } from "@/shared/runtime-bridge";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { AudioAsset, ImageAsset } from "@/shared/types/asset";

export type AnchorCardCanvasMediaOption = {
    id: string;
    title: string;
    storageKey?: string;
    previewUrl?: string;
    durationMs?: number;
};

type PickedMedia = {
    storageKey?: string;
    previewUrl?: string;
    title: string;
    voiceId?: string;
};

const PAGE_SIZE = { image: 18, audio: 20 } as const;
const VOICE_SOURCE_LABEL: Record<string, string> = { favorite: "收藏", designed: "设计", cloned: "克隆", reference: "参考" };

function useDebouncedText(raw: string, delayMs = 250): string {
    const [debounced, setDebounced] = useState(raw);
    useEffect(() => {
        const timer = window.setTimeout(() => setDebounced(raw), delayMs);
        return () => window.clearTimeout(timer);
    }, [delayMs, raw]);
    return debounced;
}

/** 分页拉取云端素材库中的图片或音频（显式暴露加载错误并支持用户手动重试，仅在未装配运行时测试环境安全降级）。 */
function useAnchorCardMediaPages<K extends "image" | "audio">(kind: K, keyword: string, enabled: boolean) {
    const userId = useUserStore((state) => state.user?.id ?? "");
    const query = useDebouncedText(keyword.trim(), 250);
    const pages = useInfiniteQuery({
        queryKey: ["anchor-card-media-library", kind, userId, query],
        initialPageParam: 1,
        retry: false,
        enabled: enabled && Boolean(userId),
        queryFn: async ({ signal, pageParam }) => {
            try {
                return await loadAssetLibraryPage({
                    page: pageParam,
                    pageSize: PAGE_SIZE[kind],
                    kind,
                    status: "active",
                    query: query || undefined,
                    signal,
                });
            } catch (error) {
                const msg = error instanceof Error ? error.message : String(error ?? "");
                if (msg.includes("客户端运行时未安装")) {
                    return { assets: [], kindCounts: {}, categoryCounts: {}, folderCounts: {}, page: pageParam, pageSize: PAGE_SIZE[kind], total: 0, hasMore: false };
                }
                throw error;
            }
        },
        getNextPageParam: (lastPage) => (lastPage.hasMore ? lastPage.page + 1 : undefined),
    });

    const items = useMemo(
        () =>
            (pages.data?.pages.flatMap((page) => page.assets) || []).filter(
                (asset): asset is K extends "image" ? ImageAsset : AudioAsset =>
                    asset.kind === kind && Boolean((asset as ImageAsset | AudioAsset).data?.storageKey || asset.coverUrl || (asset as AudioAsset).data?.url),
            ),
        [kind, pages.data?.pages],
    );

    const sentinelRef = useRef<HTMLDivElement>(null);
    const { hasNextPage, isFetchingNextPage, fetchNextPage } = pages;
    useEffect(() => {
        const target = sentinelRef.current;
        if (!target || !hasNextPage || typeof IntersectionObserver === "undefined") return;
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting) && !isFetchingNextPage) void fetchNextPage();
            },
            { rootMargin: "160px" },
        );
        observer.observe(target);
        return () => observer.disconnect();
    }, [fetchNextPage, hasNextPage, isFetchingNextPage]);

    const errorMessage = pages.isError ? (pages.error instanceof Error ? pages.error.message : "素材库加载失败") : "";
    return {
        items,
        query,
        loading: pages.isLoading,
        loadingMore: isFetchingNextPage,
        errorMessage,
        retry: () => {
            void pages.refetch();
        },
        sentinelRef,
    };
}

function ImageLibraryTile({
    title,
    storageKey,
    previewUrl,
    badge,
    selected,
    disabled,
    onPick,
}: {
    title: string;
    storageKey?: string;
    previewUrl?: string;
    badge?: string;
    selected: boolean;
    disabled: boolean;
    onPick: () => void;
}) {
    const { url, missing } = useResourceAccessState(storageKey, previewUrl || "");
    return (
        <button
            type="button"
            title={title}
            aria-pressed={selected}
            disabled={disabled || missing}
            onClick={onPick}
            className={cn(
                "group relative aspect-[3/4] cursor-pointer overflow-hidden rounded-lg border-0 bg-zinc-100 p-0 text-left outline-none transition dark:bg-zinc-900 disabled:cursor-default",
                selected
                    ? "ring-2 ring-zinc-900 ring-offset-2 ring-offset-white dark:ring-zinc-100 dark:ring-offset-[#16161a]"
                    : "hover:ring-1 hover:ring-zinc-400/70 dark:hover:ring-zinc-500/70",
            )}
        >
            {url && !missing ? (
                <img src={url} alt={title} loading="lazy" draggable={false} className="h-full w-full object-cover" />
            ) : (
                <span className="grid h-full w-full place-items-center text-[11px] text-zinc-400">加载中</span>
            )}
            {badge ? (
                <span className="pointer-events-none absolute left-1.5 top-1.5 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs">
                    {badge}
                </span>
            ) : null}
            <span className="pointer-events-none absolute inset-x-0 bottom-0 bg-gradient-to-t from-black/80 to-transparent px-2 pb-1.5 pt-6 text-[11px] text-white opacity-0 transition-opacity duration-150 group-hover:opacity-100">
                <span className="block truncate">{title}</span>
            </span>
            {selected ? (
                <span className="absolute right-1.5 top-1.5 grid size-5 place-items-center rounded-full bg-zinc-900 text-white shadow-sm dark:bg-zinc-100 dark:text-zinc-900">
                    <Check className="size-3" />
                </span>
            ) : null}
        </button>
    );
}

/** 影策同款形象选择网格：首格本地上传，合并当前画布图片与素材库分页图片，点选即绑定。 */
export function AnchorCardImagePickerGrid({
    currentStorageKey,
    currentPreviewUrl,
    canvasImages = [],
    uploading = false,
    disabled = false,
    onPick,
    onUpload,
}: {
    currentStorageKey?: string;
    currentPreviewUrl?: string;
    canvasImages?: readonly AnchorCardCanvasMediaOption[];
    uploading?: boolean;
    disabled?: boolean;
    onPick: (picked: PickedMedia) => void;
    onUpload?: (file: File) => void;
}) {
    const [keyword, setKeyword] = useState("");
    const fileInputRef = useRef<HTMLInputElement>(null);
    const { items: remoteAssets, query, loading, loadingMore, errorMessage, retry, sentinelRef } = useAnchorCardMediaPages("image", keyword, !disabled);

    const canvasTitleByKey = useMemo(() => {
        const map = new Map<string, string>();
        for (const item of canvasImages) {
            if (item.storageKey && item.title.trim() && !map.has(item.storageKey)) {
                map.set(item.storageKey, item.title.trim());
            }
        }
        return map;
    }, [canvasImages]);

    const entries = useMemo(() => {
        const lowerQuery = query.toLowerCase();
        const seenKeys = new Set<string>();
        const list: Array<{ id: string; title: string; storageKey?: string; previewUrl?: string; badge?: string }> = [];

        for (const item of canvasImages) {
            const key = item.storageKey?.trim() || item.previewUrl?.trim() || "";
            if (!key || seenKeys.has(key)) continue;
            if (lowerQuery && !item.title.toLowerCase().includes(lowerQuery)) continue;
            seenKeys.add(key);
            list.push({
                id: `canvas:${item.id}`,
                title: item.title || "画布图片",
                storageKey: item.storageKey,
                previewUrl: item.previewUrl,
                badge: "画布",
            });
        }

        for (const asset of remoteAssets) {
            const storageKey = asset.data.storageKey?.trim() || "";
            const previewUrl = asset.coverUrl || asset.data.dataUrl || "";
            const key = storageKey || previewUrl;
            if (!key || seenKeys.has(key)) continue;
            seenKeys.add(key);
            list.push({
                id: `asset:${asset.id}`,
                title: (storageKey && canvasTitleByKey.get(storageKey)) || asset.title || "素材图片",
                storageKey: storageKey || undefined,
                previewUrl: previewUrl || undefined,
            });
        }

        return list;
    }, [canvasImages, canvasTitleByKey, query, remoteAssets]);

    return (
        <div className="space-y-3.5">
            <Input
                allowClear
                variant="filled"
                value={keyword}
                prefix={<Search className="size-3.5 text-zinc-400" />}
                placeholder="搜索画布或素材库图片"
                onChange={(event) => setKeyword(event.target.value)}
            />

            <div className="grid grid-cols-3 gap-2">
                {!disabled && onUpload ? (
                    <>
                        <button
                            type="button"
                            disabled={uploading}
                            onClick={() => fileInputRef.current?.click()}
                            className="grid aspect-[3/4] cursor-pointer place-items-center rounded-lg border border-dashed border-zinc-300 bg-transparent text-zinc-500 outline-none transition-colors hover:border-zinc-500 hover:text-zinc-800 dark:border-zinc-700 dark:text-zinc-400 dark:hover:border-zinc-500 dark:hover:text-zinc-200 disabled:cursor-wait"
                        >
                            <span className="flex flex-col items-center gap-1.5 text-xs">
                                {uploading ? <Loader2 className="size-5 animate-spin" /> : <ImagePlus className="size-5 stroke-[1.5]" />}
                                <span>上传本地图片</span>
                            </span>
                        </button>
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept="image/*"
                            className="hidden"
                            onChange={(event) => {
                                const file = event.target.files?.[0];
                                event.target.value = "";
                                if (file) onUpload(file);
                            }}
                        />
                    </>
                ) : null}

                {entries.map((entry) => {
                    const selected = Boolean(
                        (currentStorageKey && entry.storageKey && currentStorageKey === entry.storageKey) ||
                            (!currentStorageKey && currentPreviewUrl && entry.previewUrl && currentPreviewUrl === entry.previewUrl),
                    );
                    return (
                        <ImageLibraryTile
                            key={entry.id}
                            title={entry.title}
                            storageKey={entry.storageKey}
                            previewUrl={entry.previewUrl}
                            badge={entry.badge}
                            selected={selected}
                            disabled={disabled || uploading}
                            onPick={() =>
                                onPick({
                                    storageKey: entry.storageKey,
                                    previewUrl: entry.previewUrl,
                                    title: entry.title,
                                })
                            }
                        />
                    );
                })}
            </div>

            {loading ? <p className="py-6 text-center text-xs text-zinc-400">正在读取素材库图片…</p> : null}
            {!loading && errorMessage ? (
                <div className="flex flex-col items-center gap-2 py-5 text-center text-xs text-rose-500">
                    <span>素材库图片加载失败：{errorMessage}</span>
                    <button
                        type="button"
                        onClick={retry}
                        className="cursor-pointer rounded-md border border-zinc-300 bg-transparent px-2.5 py-1 text-xs text-zinc-700 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                    >
                        重新加载
                    </button>
                </div>
            ) : null}
            {!loading && !errorMessage && !entries.length ? (
                <p className="py-6 text-center text-xs text-zinc-400">
                    {query ? "没有匹配的图片" : "当前画布和素材库暂无可选图片，可直接上传本地图片"}
                </p>
            ) : null}
            {loadingMore ? <p className="py-3 text-center text-xs text-zinc-400">正在加载更多…</p> : null}
            <div ref={sentinelRef} />
        </div>
    );
}

type AudioRowEntry = {
    key: string;
    title: string;
    subtitle: string;
    voiceId?: string;
    storageKey?: string;
    previewUrl?: string;
    canAudition: boolean;
};

/** 影策同款声音直选列表：融合个人音色库 + 画布音频 + 素材库音频，支持单行受控试听与一键绑定。 */
export function AnchorCardAudioPickerList({
    currentVoiceId,
    currentSampleResourceKey,
    currentSampleUrl,
    voices = [],
    canvasAudios = [],
    uploading = false,
    disabled = false,
    onPick,
    onUpload,
}: {
    currentVoiceId?: string;
    currentSampleResourceKey?: string;
    currentSampleUrl?: string;
    voices?: readonly UserVoiceItem[];
    canvasAudios?: readonly AnchorCardCanvasMediaOption[];
    uploading?: boolean;
    disabled?: boolean;
    onPick: (picked: PickedMedia) => void;
    onUpload?: (file: File) => void;
}) {
    const [keyword, setKeyword] = useState("");
    const [playingEntry, setPlayingEntry] = useState<AudioRowEntry | null>(null);
    const [isPlaying, setIsPlaying] = useState(false);
    const audioRef = useRef<HTMLAudioElement>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);
    const { items: remoteAssets, query, loading, loadingMore, errorMessage, retry, sentinelRef } = useAnchorCardMediaPages("audio", keyword, !disabled);

    const canvasTitleByKey = useMemo(() => {
        const map = new Map<string, string>();
        for (const item of canvasAudios) {
            if (item.storageKey && item.title.trim() && !map.has(item.storageKey)) {
                map.set(item.storageKey, item.title.trim());
            }
        }
        return map;
    }, [canvasAudios]);

    const entries = useMemo<AudioRowEntry[]>(() => {
        const lowerQuery = query.toLowerCase();
        const seenSamples = new Set<string>();
        const list: AudioRowEntry[] = [];

        for (const voice of voices) {
            const voiceId = voice.voiceId || voice.id;
            const title = voice.name || voiceId;
            if (lowerQuery && !title.toLowerCase().includes(lowerQuery)) continue;
            const sampleKey = voice.sampleResourceKey?.trim() || "";
            const sampleUrl = voice.sampleUrl?.trim() || "";
            if (sampleKey) seenSamples.add(sampleKey);
            else if (sampleUrl) seenSamples.add(sampleUrl);
            const sourceTag = VOICE_SOURCE_LABEL[voice.sourceType] || "音色库";
            list.push({
                key: `voice:${voice.id}`,
                title,
                subtitle: `个人音色 · ${sourceTag}`,
                voiceId,
                storageKey: sampleKey || undefined,
                previewUrl: sampleUrl || undefined,
                canAudition: Boolean(sampleKey || sampleUrl),
            });
        }

        for (const item of canvasAudios) {
            const sampleKey = item.storageKey?.trim() || "";
            const sampleUrl = item.previewUrl?.trim() || "";
            const dedup = sampleKey || sampleUrl;
            if (!dedup || seenSamples.has(dedup)) continue;
            if (lowerQuery && !item.title.toLowerCase().includes(lowerQuery)) continue;
            seenSamples.add(dedup);
            const seconds = item.durationMs ? Math.max(1, Math.round(item.durationMs / 1000)) : 0;
            list.push({
                key: `canvas:${item.id}`,
                title: item.title || "画布音频",
                subtitle: seconds ? `当前画布 · ${seconds} 秒` : "当前画布音频",
                storageKey: sampleKey || undefined,
                previewUrl: sampleUrl || undefined,
                canAudition: true,
            });
        }

        for (const asset of remoteAssets) {
            const sampleKey = asset.data.storageKey?.trim() || "";
            const sampleUrl = asset.data.url?.trim() || "";
            const dedup = sampleKey || sampleUrl;
            if (!dedup || seenSamples.has(dedup)) continue;
            seenSamples.add(dedup);
            const seconds = asset.data.durationMs ? Math.max(1, Math.round(asset.data.durationMs / 1000)) : 0;
            list.push({
                key: `asset:${asset.id}`,
                title: (sampleKey && canvasTitleByKey.get(sampleKey)) || asset.title || "素材音频",
                subtitle: seconds ? `素材库 · ${seconds} 秒` : "素材库音频",
                storageKey: sampleKey || undefined,
                previewUrl: sampleUrl || undefined,
                canAudition: true,
            });
        }

        return list;
    }, [canvasAudios, canvasTitleByKey, query, remoteAssets, voices]);

    useEffect(() => {
        if (!playingEntry) return;
        const audio = audioRef.current;
        if (!audio) return;
        let cancelled = false;
        const attemptPlay = () => {
            if (cancelled) return;
            void audio.play().then(
                () => { if (!cancelled) setIsPlaying(true); },
                () => { if (!cancelled) setIsPlaying(false); },
            );
        };
        if (audio.src) attemptPlay();
        const timer = window.setTimeout(() => {
            if (!cancelled && audio.src && audio.paused) attemptPlay();
        }, 120);
        return () => {
            cancelled = true;
            window.clearTimeout(timer);
        };
    }, [playingEntry]);

    const toggleAudition = (entry: AudioRowEntry) => {
        if (!entry.canAudition) return;
        if (playingEntry?.key === entry.key && isPlaying) {
            audioRef.current?.pause();
            setIsPlaying(false);
            return;
        }
        if (playingEntry?.key === entry.key && !isPlaying && audioRef.current) {
            void audioRef.current.play().then(
                () => setIsPlaying(true),
                () => setIsPlaying(false),
            );
            return;
        }
        audioRef.current?.pause();
        setIsPlaying(false);
        setPlayingEntry(entry);
    };

    return (
        <div className="space-y-3.5">
            <div className="flex gap-2">
                <div className="min-w-0 flex-1">
                    <Input
                        allowClear
                        variant="filled"
                        value={keyword}
                        prefix={<Search className="size-3.5 text-zinc-400" />}
                        placeholder="搜索音色库、画布或素材库音频"
                        onChange={(event) => setKeyword(event.target.value)}
                    />
                </div>
                {!disabled && onUpload ? (
                    <>
                        <button
                            type="button"
                            disabled={uploading}
                            aria-label="上传本地音频"
                            title="上传本地音频"
                            onClick={() => fileInputRef.current?.click()}
                            className="grid size-8 shrink-0 cursor-pointer place-items-center rounded-md border-0 bg-zinc-100 text-zinc-600 transition-colors hover:bg-zinc-200 hover:text-zinc-900 dark:bg-zinc-800/90 dark:text-zinc-300 dark:hover:bg-zinc-700 dark:hover:text-zinc-100 disabled:cursor-wait"
                        >
                            {uploading ? <Loader2 className="size-4 animate-spin" /> : <Upload className="size-4" />}
                        </button>
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept="audio/*,.mp3,.wav,.m4a,.ogg"
                            className="hidden"
                            onChange={(event) => {
                                const file = event.target.files?.[0];
                                event.target.value = "";
                                if (file) onUpload(file);
                            }}
                        />
                    </>
                ) : null}
            </div>

            {playingEntry ? (
                <ResourceAudio
                    ref={audioRef}
                    storageKey={playingEntry.storageKey}
                    src={playingEntry.previewUrl || ""}
                    onCanPlay={() => {
                        if (audioRef.current?.paused) {
                            void audioRef.current.play().then(
                                () => setIsPlaying(true),
                                () => setIsPlaying(false),
                            );
                        }
                    }}
                    onEnded={() => setIsPlaying(false)}
                    onError={() => setIsPlaying(false)}
                    className="hidden"
                />
            ) : null}

            {entries.length > 0 ? (
                <ul className="m-0 list-none divide-y divide-zinc-200/70 p-0 dark:divide-zinc-800/80">
                    {entries.map((entry) => {
                        const active = Boolean(
                            (currentVoiceId && entry.voiceId && currentVoiceId === entry.voiceId) ||
                                (currentSampleResourceKey && entry.storageKey && currentSampleResourceKey === entry.storageKey) ||
                                (!currentSampleResourceKey && currentSampleUrl && entry.previewUrl && currentSampleUrl === entry.previewUrl),
                        );
                        const rowPlaying = playingEntry?.key === entry.key && isPlaying;
                        return (
                            <li key={entry.key} className="group flex items-center gap-3 py-2.5">
                                <button
                                    type="button"
                                    disabled={!entry.canAudition}
                                    onClick={() => toggleAudition(entry)}
                                    aria-label={entry.canAudition ? `${rowPlaying ? "暂停" : "试听"} ${entry.title}` : `${entry.title} 暂无样本音频`}
                                    className={cn(
                                        "grid size-8 shrink-0 place-items-center rounded-full border-0 transition-colors",
                                        !entry.canAudition
                                            ? "cursor-default bg-zinc-100 text-zinc-400 dark:bg-zinc-900 dark:text-zinc-600"
                                            : rowPlaying
                                              ? "cursor-pointer bg-zinc-900 text-white dark:bg-zinc-100 dark:text-zinc-900"
                                              : "cursor-pointer bg-zinc-100 text-zinc-700 hover:bg-zinc-200 dark:bg-zinc-800 dark:text-zinc-200 dark:hover:bg-zinc-700",
                                    )}
                                >
                                    {rowPlaying ? (
                                        <Pause className="size-3.5" />
                                    ) : entry.canAudition ? (
                                        <Play className="size-3.5 translate-x-px" />
                                    ) : (
                                        <Mic className="size-3.5" />
                                    )}
                                </button>
                                <div className="min-w-0 flex-1">
                                    <div className="truncate text-[13px] font-medium text-zinc-800 dark:text-zinc-100">{entry.title}</div>
                                    <div className="text-[11px] text-zinc-400 dark:text-zinc-500">{entry.subtitle}</div>
                                </div>
                                {active ? (
                                    <span className="inline-flex shrink-0 items-center gap-1 text-xs font-medium text-emerald-600 dark:text-emerald-400">
                                        <Check className="size-3.5" />
                                        使用中
                                    </span>
                                ) : !disabled ? (
                                    <button
                                        type="button"
                                        disabled={uploading}
                                        onClick={() =>
                                            onPick({
                                                voiceId: entry.voiceId,
                                                storageKey: entry.storageKey,
                                                previewUrl: entry.previewUrl,
                                                title: entry.title,
                                            })
                                        }
                                        className="shrink-0 cursor-pointer rounded-md border-0 bg-transparent px-2.5 py-1 text-xs font-medium text-zinc-500 opacity-0 transition hover:bg-zinc-100 hover:text-zinc-900 focus-visible:opacity-100 group-hover:opacity-100 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
                                    >
                                        使用
                                    </button>
                                ) : null}
                            </li>
                        );
                    })}
                </ul>
            ) : null}

            {loading ? <p className="py-6 text-center text-xs text-zinc-400">正在读取素材库音频…</p> : null}
            {!loading && errorMessage ? (
                <div className="flex flex-col items-center gap-2 py-5 text-center text-xs text-rose-500">
                    <span>素材库音频加载失败：{errorMessage}</span>
                    <button
                        type="button"
                        onClick={retry}
                        className="cursor-pointer rounded-md border border-zinc-300 bg-transparent px-2.5 py-1 text-xs text-zinc-700 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                    >
                        重新加载
                    </button>
                </div>
            ) : null}
            {!loading && !errorMessage && !entries.length ? (
                <p className="py-6 text-center text-xs text-zinc-400">
                    {query ? "没有匹配的音频" : "暂无可选音色或音频，可直接点击右上角上传本地音频"}
                </p>
            ) : null}
            {loadingMore ? <p className="py-3 text-center text-xs text-zinc-400">正在加载更多…</p> : null}
            <div ref={sentinelRef} />
        </div>
    );
}
