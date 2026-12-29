import { AlertCircle, Check, ChevronDown, Copy, Download, Ellipsis, FolderPlus, Play, RotateCcw, Sparkles, Square, Trash2, VideoIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { Dropdown, type MenuProps } from "antd";
import { ResourceVideo, ResourceVideoThumbnail } from "@/shared/components/media/resource-media";
import { GenerationFailureDetailModal, ReferenceThumbnailOverlay } from "@/features/workbench/components/generation-history-shared";
import { formatDuration } from "@/shared/lib/image-utils";
import { formatVideoResolutionLabel, videoDraftCapabilityFor } from "@/shared/lib/catalog-capability";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { cn } from "@/shared/lib/utils";
import type { GeneratedVideo, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/video-workbench-types";
import { isClientVideoTaskId, videoLogIdentityKeys, videoResultIdentityKeys } from "@/features/workbench/services/generation-history/video-history";

type DraftFinalizeSpec = {
    draftTaskId: string;
    finalResolutions: string[];
};

/** 单源解析视频工作台结果/历史卡片的样片升成片能力与可选分辨率列表（与画布共用 videoDraftCapabilityFor）。 */
function resolveDraftFinalizeSpec(
    item: {
        model: string;
        config: GenerationLog["config"];
        task?: GenerationLog["task"];
        video?: GeneratedVideo;
        taskBackend?: GenerationLog["taskBackend"];
        status: string;
    },
    catalog: AiConfig,
): DraftFinalizeSpec | null {
    if (item.taskBackend === "workflow") return null;
    if (!item.video || !item.task?.draft) return null;
    if (item.status !== "成功" && item.status !== "success") return null;
    const draftTaskId = item.task.id || "";
    if (!draftTaskId || isClientVideoTaskId(draftTaskId)) return null;
    const capability = videoDraftCapabilityFor(
        catalog,
        item.model,
        item.config?.videoChannelId || item.config?.activeChannelId || catalog.videoChannelId,
    );
    if (!capability.supported) return null;
    return {
        draftTaskId,
        finalResolutions: capability.finalResolutions,
    };
}

function finalizeResolutionLabel(resolution: string) {
    const label = formatVideoResolutionLabel(resolution);
    return label ? `生成 ${label} 成片` : "生成成片";
}

function buildFinalizeDraftMenuItems(
    finalResolutions: readonly string[],
    onFinalize: (resolution: string) => void,
): NonNullable<MenuProps["items"]> {
    if (finalResolutions.length > 1) {
        return [
            {
                key: "finalize",
                icon: <Sparkles className="size-3.5" />,
                label: "生成成片",
                children: finalResolutions.map((resolution) => ({
                    key: `finalize-${resolution}`,
                    label: finalizeResolutionLabel(resolution),
                    onClick: () => onFinalize(resolution),
                })),
            },
        ];
    }
    const resolution = finalResolutions[0] || "";
    return [
        {
            key: "finalize",
            icon: <Sparkles className="size-3.5" />,
            label: finalizeResolutionLabel(resolution),
            onClick: () => onFinalize(resolution),
        },
    ];
}

function FinalizeDraftTrigger({
    finalResolutions,
    onFinalize,
}: {
    finalResolutions: readonly string[];
    onFinalize: (resolution: string) => void;
}) {
    if (finalResolutions.length > 1) {
        return (
            <Dropdown
                trigger={["click"]}
                placement="bottomLeft"
                menu={{
                    items: finalResolutions.map((resolution) => ({
                        key: resolution,
                        label: finalizeResolutionLabel(resolution),
                        onClick: () => onFinalize(resolution),
                    })),
                }}
            >
                <button
                    type="button"
                    onClick={(event) => event.stopPropagation()}
                    className="inline-flex cursor-pointer items-center gap-0.5 border-0 !bg-transparent p-0 font-medium !text-white underline"
                >
                    <span>生成成片</span>
                    <ChevronDown className="size-3" />
                </button>
            </Dropdown>
        );
    }
    const targetResolution = finalResolutions[0] || "";
    return (
        <button
            type="button"
            onClick={() => onFinalize(targetResolution)}
            className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-white underline"
        >
            {finalizeResolutionLabel(targetResolution)}
        </button>
    );
}

function resultToFallbackLog(result: GenerationResult): GenerationLog {
    return {
        id: result.taskLogId || result.id,
        createdAt: result.createdAt,
        title: (result.prompt || result.model || "视频任务").slice(0, 12) || "视频任务",
        prompt: result.prompt,
        time: new Date(result.createdAt).toLocaleString("zh-CN", { hour12: false }),
        model: result.model,
        config: result.config,
        references: result.references,
        firstFrame: result.firstFrame,
        lastFrame: result.lastFrame,
        videoReferences: result.videoReferences,
        audioReferences: result.audioReferences,
        taskCount: result.taskCount,
        durationMs: result.durationMs || 0,
        status: "成功",
        task: result.task,
        video: result.video,
        requestBody: result.requestBody,
        lastPolledAt: result.lastPolledAt,
    };
}

/** 视频创作台右侧通透无界沉浸画廊：无外框大盒子、无边框轻操作顶条、不遮挡播放条的悬停上浮层卡片。 */
export function ResultsPanel({
    className = "",
    results,
    logs,
    pendingCount,
    now,
    selectedLogIds,
    activeLogId,
    onSelectedLogIdsChange,
    onCreateSession,
    onDeleteSelected,
    onDeleteLog,
    onPreviewLog,
    onRetryLog,
    onPreviewResult,
    onRetryResult,
    onStopResult,
    onCopyPrompt,
    onDownload,
    onSaveAsset,
}: {
    className?: string;
    results: GenerationResult[];
    logs: GenerationLog[];
    pendingCount: number;
    now: number;
    selectedLogIds: string[];
    activeLogId?: string;
    onSelectedLogIdsChange: (ids: string[]) => void;
    onCreateSession: () => void;
    onDeleteSelected: () => void;
    onDeleteLog: (log: GenerationLog) => void;
    onPreviewLog: (log: GenerationLog) => void;
    onRetryLog: (log: GenerationLog, draftTaskId?: string, finalizeResolution?: string) => void;
    onPreviewResult: (result: GenerationResult) => void;
    onRetryResult: (result: GenerationResult) => void;
    onStopResult: (result: GenerationResult) => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    const [selecting, setSelecting] = useState(false);
    const [activeVideoKey, setActiveVideoKey] = useState<string | null>(null);
    const catalog = useConfigStore((state) => state.config);

    const visibleResults = results.filter((result) => result.status !== "failed" || pendingCount > 0);
    const liveResultKeys = new Set(visibleResults.flatMap(videoResultIdentityKeys));
    const liveLogIds = new Set(
        visibleResults.flatMap((result) => [result.taskLogId, result.id]).filter((id): id is string => Boolean(id)),
    );
    const visibleLogs = logs.filter(
        (log) => !liveLogIds.has(log.id) && !videoLogIdentityKeys(log).some((key) => liveResultKeys.has(key)),
    );
    const playableVideoKeys = new Set<string>();
    for (const result of visibleResults) {
        if (result.status === "success" && result.video) playableVideoKeys.add(`result:${result.id}`);
    }
    for (const log of visibleLogs) {
        if (log.video) playableVideoKeys.add(`log:${log.id}`);
    }
    const activeVideoExists = activeVideoKey !== null && playableVideoKeys.has(activeVideoKey);
    const effectiveActiveVideoKey = activeVideoExists ? activeVideoKey : null;

    useEffect(() => {
        if (activeVideoKey !== null && !activeVideoExists) {
            setActiveVideoKey(null);
        }
    }, [activeVideoKey, activeVideoExists]);
    const totalCount = visibleResults.length + visibleLogs.length;
    const allSelected = Boolean(visibleLogs.length) && visibleLogs.every((log) => selectedLogIds.includes(log.id));
    const selectedVideos = visibleLogs.flatMap((log) => (selectedLogIds.includes(log.id) && log.video ? [log.video] : []));
    const effectiveSelecting = selecting || selectedLogIds.length > 0;

    const toggleVisibleLogs = () =>
        onSelectedLogIdsChange(
            allSelected
                ? selectedLogIds.filter((id) => !visibleLogs.some((log) => log.id === id))
                : Array.from(new Set([...selectedLogIds, ...visibleLogs.map((log) => log.id)])),
        );

    const exitSelecting = () => {
        setSelecting(false);
        onSelectedLogIdsChange([]);
    };

    return (
        <section className={`flex min-h-0 flex-col overflow-hidden ${className}`}>
            {/* 极简通透顶条：无外框、无硬割线、无边框轻操作 */}
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 px-1 pb-4 pt-1">
                <div className="flex items-center gap-2.5 text-xs text-zinc-400 dark:text-zinc-500">
                    <span className="tabular-nums">{totalCount} 条记录</span>
                    {pendingCount ? (
                        <>
                            <span className="text-zinc-300 dark:text-zinc-700">·</span>
                            <span className="inline-flex items-center gap-1.5 text-zinc-600 dark:text-zinc-300">
                                <span className="size-1.5 animate-pulse rounded-full bg-zinc-900 dark:bg-white" />
                                <span>{pendingCount} 生成中</span>
                            </span>
                        </>
                    ) : null}
                </div>

                <div className="flex shrink-0 items-center gap-1 text-xs">
                    {effectiveSelecting ? (
                        <>
                            <button
                                type="button"
                                disabled={!visibleLogs.length}
                                onClick={toggleVisibleLogs}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 disabled:opacity-40 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-white"
                            >
                                {allSelected ? "取消全选" : "全选"}
                            </button>
                            <span className="px-1 tabular-nums text-zinc-400">已选 {selectedLogIds.length}</span>
                            {selectedVideos.length ? (
                                <button
                                    type="button"
                                    onClick={() => selectedVideos.forEach(onDownload)}
                                    className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-700 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 dark:!text-zinc-300 dark:hover:!bg-zinc-800 dark:hover:!text-white"
                                >
                                    下载
                                </button>
                            ) : null}
                            {selectedLogIds.length ? (
                                <button
                                    type="button"
                                    onClick={onDeleteSelected}
                                    className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-red-600 transition-colors hover:!bg-red-50 dark:!text-red-400 dark:hover:!bg-red-950/40"
                                >
                                    删除
                                </button>
                            ) : null}
                            <button
                                type="button"
                                onClick={exitSelecting}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 font-medium !text-zinc-900 transition-colors hover:!bg-zinc-200/60 dark:!text-zinc-100 dark:hover:!bg-zinc-800"
                            >
                                完成
                            </button>
                        </>
                    ) : (
                        <>
                            <button
                                type="button"
                                onClick={onCreateSession}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 dark:!text-zinc-400 dark:hover:!bg-zinc-800/80 dark:hover:!text-white"
                            >
                                + 新建
                            </button>
                            <button
                                type="button"
                                disabled={!visibleLogs.length}
                                onClick={() => setSelecting(true)}
                                className="h-7 cursor-pointer rounded-lg border-0 !bg-transparent px-2.5 !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 disabled:cursor-not-allowed disabled:opacity-40 dark:!text-zinc-400 dark:hover:!bg-zinc-800/80 dark:hover:!text-white"
                            >
                                批量
                            </button>
                        </>
                    )}
                </div>
            </div>

            {/* 宽敞通透视频画廊 */}
            <div className="hover-scrollbar min-h-0 flex-1 overflow-y-auto px-1 pb-6">
                {totalCount ? (
                    <div className="grid gap-5 [grid-template-columns:repeat(auto-fill,minmax(300px,1fr))]">
                        {visibleResults.map((result) => {
                            if (result.status === "success" && result.video) {
                                const resultKeys = videoResultIdentityKeys(result);
                                const matchedLog = logs.find(
                                    (item) =>
                                        item.id === (result.taskLogId || result.id) ||
                                        videoLogIdentityKeys(item).some((key) => resultKeys.includes(key)),
                                );
                                const draftSpec = resolveDraftFinalizeSpec(
                                    {
                                        model: result.model,
                                        config: result.config,
                                        task: result.task,
                                        video: result.video,
                                        taskBackend: matchedLog?.taskBackend,
                                        status: result.status,
                                    },
                                    catalog,
                                );
                                const videoKey = `result:${result.id}`;
                                return (
                                    <ResultVideoCard
                                        key={result.id}
                                        result={result}
                                        video={result.video}
                                        isPlaying={effectiveActiveVideoKey === videoKey}
                                        onPlay={() => setActiveVideoKey(videoKey)}
                                        finalizeResolutions={draftSpec?.finalResolutions}
                                        onFinalizeDraft={
                                            draftSpec
                                                ? (resolution) =>
                                                      onRetryLog(
                                                          matchedLog || resultToFallbackLog(result),
                                                          draftSpec.draftTaskId,
                                                          resolution || undefined,
                                                      )
                                                : undefined
                                        }
                                        onCopyPrompt={onCopyPrompt}
                                        onDownload={onDownload}
                                        onSaveAsset={onSaveAsset}
                                    />
                                );
                            }
                            if (result.status === "failed") {
                                return (
                                    <FailedVideoCard
                                        key={result.id}
                                        result={result}
                                        error={result.error || "生成失败"}
                                        onCopyPrompt={onCopyPrompt}
                                        onPreview={() => onPreviewResult(result)}
                                        onRetry={() => onRetryResult(result)}
                                    />
                                );
                            }
                            return (
                                <PendingVideoCard
                                    key={result.id}
                                    result={result}
                                    now={now}
                                    onCopyPrompt={onCopyPrompt}
                                    onStop={() => onStopResult(result)}
                                    onRetry={() => onRetryResult(result)}
                                    onDelete={() => {
                                        const log = logs.find((item) => item.id === (result.taskLogId || result.id));
                                        if (log) onDeleteLog(log);
                                    }}
                                />
                            );
                        })}
                        {visibleLogs.map((log) => {
                            const draftSpec = resolveDraftFinalizeSpec(log, catalog);
                            const videoKey = `log:${log.id}`;
                            return (
                                <HistoryLogCard
                                    key={log.id}
                                    log={log}
                                    selecting={effectiveSelecting}
                                    selected={selectedLogIds.includes(log.id)}
                                    active={activeLogId === log.id}
                                    isPlaying={effectiveActiveVideoKey === videoKey}
                                    onPlay={() => setActiveVideoKey(videoKey)}
                                    onSelectedChange={(checked) =>
                                        onSelectedLogIdsChange(
                                            checked
                                                ? Array.from(new Set([...selectedLogIds, log.id]))
                                                : selectedLogIds.filter((id) => id !== log.id),
                                        )
                                    }
                                    onDelete={() => onDeleteLog(log)}
                                    onPreview={() => onPreviewLog(log)}
                                    onRetry={() => onRetryLog(log)}
                                    finalizeResolutions={draftSpec?.finalResolutions}
                                    onFinalizeDraft={
                                        draftSpec
                                            ? (resolution) => onRetryLog(log, draftSpec.draftTaskId, resolution || undefined)
                                            : undefined
                                    }
                                    onCopyPrompt={onCopyPrompt}
                                    onDownload={onDownload}
                                    onSaveAsset={onSaveAsset}
                                />
                            );
                        })}
                    </div>
                ) : (
                    <div className="flex h-full min-h-[360px] flex-col items-center justify-center gap-2.5 text-center">
                        <VideoIcon className="size-7 text-zinc-300 dark:text-zinc-700" />
                        <span className="text-xs text-zinc-400 dark:text-zinc-500">还没有生成视频，在左侧输入描述开始创作</span>
                    </div>
                )}
            </div>
        </section>
    );
}

/** 卡片媒体槽位：默认态走轻量首帧静图防多路硬件解码器占用，点击播放后挂载唯一活跃 `<video>`。 */
function VideoCardMedia({
    video,
    alt,
    isPlaying,
    onPlay,
}: {
    video: GeneratedVideo;
    alt: string;
    isPlaying: boolean;
    onPlay: () => void;
}) {
    if (isPlaying) {
        return (
            <ResourceVideo
                storageKey={video.storageKey}
                src={video.url}
                controls
                autoPlay
                playsInline
                className="size-full bg-black object-contain"
            />
        );
    }
    return (
        <>
            <ResourceVideoThumbnail
                storageKey={video.storageKey}
                src={video.url}
                alt={alt}
                className="size-full bg-black object-contain"
            />
            <button
                type="button"
                aria-label="播放视频"
                onClick={onPlay}
                className="absolute inset-0 z-[5] flex cursor-pointer items-center justify-center border-0 !bg-black/15 transition-colors hover:!bg-black/30 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-white/80"
            >
                <span className="grid size-12 place-items-center rounded-full bg-black/60 text-white shadow-md backdrop-blur-xs transition-transform duration-150 group-hover/card:scale-105">
                    <Play className="ml-0.5 size-5 fill-current" />
                </span>
            </button>
        </>
    );
}

/** 即时生成成功视频卡：全铺 16:9 画面，悬停顶部轻浮层（不遮挡底部原生视频播放条）。 */
function ResultVideoCard({
    result,
    video,
    isPlaying,
    onPlay,
    finalizeResolutions,
    onFinalizeDraft,
    onCopyPrompt,
    onDownload,
    onSaveAsset,
}: {
    result: GenerationResult;
    video: GeneratedVideo;
    isPlaying: boolean;
    onPlay: () => void;
    finalizeResolutions?: readonly string[];
    onFinalizeDraft?: (resolution: string) => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    return (
        <article className="group/card relative aspect-video overflow-hidden rounded-lg border border-zinc-200/70 bg-black transition-colors hover:border-zinc-400 dark:border-zinc-800/80 dark:hover:border-zinc-600">
            <VideoCardMedia video={video} alt={result.prompt || "视频预览"} isPlaying={isPlaying} onPlay={onPlay} />

            {/* 静止态仅对样片显示极轻角标 */}
            {result.task?.draft ? (
                <span className="pointer-events-none absolute left-2.5 top-2.5 z-10 rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs transition-opacity group-hover/card:opacity-0">
                    样片
                </span>
            ) : null}

            {/* 顶部柔和渐变浮层：展示提示词与高频操作，留出底部完整空间给原生视频进度条 */}
            <div className="pointer-events-none absolute inset-x-0 top-0 z-10 flex items-start justify-between gap-3 bg-gradient-to-b from-black/80 via-black/35 to-transparent px-3.5 pb-8 pt-2.5 opacity-0 transition-opacity duration-200 group-hover/card:opacity-100 group-focus-within/card:opacity-100">
                <div className="min-w-0 flex-1 truncate text-xs text-white/95" title={result.prompt}>
                    {result.prompt}
                </div>
                <div className="pointer-events-auto flex shrink-0 items-center gap-2.5 text-[11px]">
                    {onFinalizeDraft ? (
                        <FinalizeDraftTrigger
                            finalResolutions={finalizeResolutions || []}
                            onFinalize={onFinalizeDraft}
                        />
                    ) : null}
                    <button
                        type="button"
                        onClick={() => void onCopyPrompt(result.prompt)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        复制
                    </button>
                    <button
                        type="button"
                        onClick={() => onSaveAsset(video)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        入库
                    </button>
                    <button
                        type="button"
                        onClick={() => onDownload(video)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        下载
                    </button>
                </div>
            </div>
        </article>
    );
}

/** 精密微点阵视频生成中卡片：去掉旧式亮蓝发光条，采用克制黑白细进度条。 */
function PendingVideoCard({
    result,
    now,
    onCopyPrompt,
    onStop,
    onRetry,
    onDelete,
}: {
    result: GenerationResult;
    now: number;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onStop: () => void;
    onRetry: () => void;
    onDelete: () => void;
}) {
    const progress = typeof result.progress === "number" ? Math.max(0, Math.min(100, Math.floor(result.progress))) : null;
    const stopping = result.status === "stopping";
    const stopped = result.status === "stopped";
    const durationMs = stopping || stopped ? result.durationMs || 0 : Math.max(0, now - result.createdAt);

    return (
        <article
            className="relative flex aspect-video flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border border-zinc-200/80 bg-zinc-50 px-5 text-center dark:border-zinc-800 dark:bg-[#111114]"
            style={{
                backgroundImage: "radial-gradient(rgba(120, 113, 108, 0.22) 1px, transparent 1px)",
                backgroundSize: "16px 16px",
            }}
        >
            {stopped || (stopping && result.error) ? (
                <button
                    type="button"
                    title="删除"
                    aria-label="删除"
                    onClick={onDelete}
                    className="absolute right-2.5 top-2.5 z-10 grid size-7 cursor-pointer place-items-center rounded-lg border-0 !bg-transparent !text-zinc-400 transition-colors hover:!bg-red-50 hover:!text-red-500 dark:hover:!bg-red-950/40"
                >
                    <Trash2 className="size-3.5" />
                </button>
            ) : null}

            {stopped ? (
                <Square className="size-5 text-zinc-400" />
            ) : (
                <div className="size-5 animate-spin rounded-full border-2 border-zinc-300 border-t-zinc-900 dark:border-zinc-700 dark:border-t-white" />
            )}

            <div className="text-xs font-medium text-zinc-700 dark:text-zinc-200">
                {stopped || stopping
                    ? stopped
                        ? "已停止"
                        : result.error
                          ? "停止未确认"
                          : "停止中"
                    : progress !== null
                      ? `创作中 ${progress}%`
                      : "正在创作"}
            </div>

            <div className="flex items-center gap-3 text-[11px] text-zinc-400">
                <span className="tabular-nums">{formatDuration(durationMs)}</span>
                <span className="text-zinc-300 dark:text-zinc-700">·</span>
                <button
                    type="button"
                    disabled={stopping && !result.error}
                    onClick={stopped ? onRetry : onStop}
                    aria-label={stopped ? "重新生成" : stopping ? (result.error ? "重试停止" : "停止中") : "停止"}
                    className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-zinc-700 transition-colors hover:!text-red-600 disabled:opacity-40 dark:!text-zinc-300 dark:hover:!text-red-400"
                >
                    {stopped ? "重新生成" : stopping && !result.error ? "停止中…" : "停止"}
                </button>
            </div>

            {result.prompt ? (
                <button
                    type="button"
                    title="点击复制提示词"
                    onClick={() => void onCopyPrompt(result.prompt)}
                    className="max-w-full cursor-pointer truncate border-0 !bg-transparent px-3 text-[11px] !text-zinc-400 transition-colors hover:!text-zinc-700 dark:hover:!text-zinc-200"
                >
                    {result.prompt}
                </button>
            ) : null}

            {progress !== null && !stopped ? (
                <div className="absolute inset-x-5 bottom-4 h-1 overflow-hidden rounded-full bg-zinc-200 dark:bg-zinc-800">
                    <div
                        className="h-full rounded-full bg-zinc-900 transition-all duration-300 dark:bg-white"
                        style={{ width: `${progress}%` }}
                    />
                </div>
            ) : null}
        </article>
    );
}

function FailedVideoCard({
    result,
    error,
    onCopyPrompt,
    onPreview,
    onRetry,
}: {
    result: GenerationResult;
    error: string;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onPreview: () => void;
    onRetry: () => void;
}) {
    const [detailOpen, setDetailOpen] = useState(false);
    const detail = result.errorDiagnostics || error;
    return (
        <article className="relative flex aspect-video flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border border-red-200/80 bg-red-50/40 px-5 text-center dark:border-red-950/80 dark:bg-red-950/20">
            <ReferenceThumbnailOverlay references={result.references} className="left-2.5 top-2.5" />
            <AlertCircle className="size-5 text-red-500" />
            <div className="text-xs font-medium text-red-600 dark:text-red-400">生成失败</div>
            <p className="m-0 line-clamp-2 text-[11px] leading-4 text-red-500/80 dark:text-red-300/80">{error}</p>
            <div className="mt-1 flex items-center gap-3 text-[11px]">
                <button
                    type="button"
                    onClick={onPreview}
                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                >
                    载入
                </button>
                <button
                    type="button"
                    onClick={() => void onCopyPrompt(result.prompt)}
                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                >
                    复制
                </button>
                <button
                    type="button"
                    onClick={() => setDetailOpen(true)}
                    className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                >
                    详情
                </button>
                <button
                    type="button"
                    onClick={onRetry}
                    className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-zinc-900 underline dark:!text-white"
                >
                    重试
                </button>
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={detail} onClose={() => setDetailOpen(false)} />
        </article>
    );
}

/** 历史视频沉浸卡片：无底部工单栏，悬停顶部轻渐变浮层与右上角完整菜单，底部完整留给视频播放条。 */
function HistoryLogCard({
    log,
    selecting,
    selected,
    active,
    isPlaying,
    onPlay,
    onSelectedChange,
    onDelete,
    onPreview,
    onRetry,
    finalizeResolutions,
    onFinalizeDraft,
    onCopyPrompt,
    onDownload,
    onSaveAsset,
}: {
    log: GenerationLog;
    selecting: boolean;
    selected: boolean;
    active: boolean;
    isPlaying: boolean;
    onPlay: () => void;
    onSelectedChange: (checked: boolean) => void;
    onDelete: () => void;
    onPreview: () => void;
    onRetry: () => void;
    finalizeResolutions?: readonly string[];
    onFinalizeDraft?: (resolution: string) => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    const [detailOpen, setDetailOpen] = useState(false);

    const selectToggle = (
        <button
            type="button"
            aria-label={selected ? "取消选择" : "选择此项"}
            aria-pressed={selected}
            onClick={(event) => {
                event.stopPropagation();
                onSelectedChange(!selected);
            }}
            className={cn(
                "absolute left-2.5 top-2.5 z-20 grid size-6 cursor-pointer place-items-center rounded-md border transition-opacity",
                selected
                    ? "border-white !bg-white !text-zinc-950 opacity-100 shadow-xs"
                    : selecting
                      ? "border-white/60 !bg-black/35 !text-transparent opacity-100 backdrop-blur-xs"
                      : "border-white/50 !bg-black/25 !text-transparent opacity-0 backdrop-blur-xs group-hover/card:opacity-100 focus-visible:opacity-100",
            )}
        >
            <Check className="size-3.5 stroke-[2.5]" />
        </button>
    );

    const moreMenu = (
        <Dropdown
            trigger={["click"]}
            placement="bottomRight"
            menu={{
                items: [
                    { key: "load", label: "载入到输入框", onClick: onPreview },
                    { key: "copy", icon: <Copy className="size-3.5" />, label: "复制提示词", onClick: () => void onCopyPrompt(log.prompt) },
                    { key: "retry", icon: <RotateCcw className="size-3.5" />, label: "重试", onClick: onRetry },
                    ...(onFinalizeDraft
                        ? buildFinalizeDraftMenuItems(finalizeResolutions || [], onFinalizeDraft)
                        : []),
                    ...(log.video
                        ? [
                              { type: "divider" as const },
                              { key: "save-asset", icon: <FolderPlus className="size-3.5" />, label: "保存素材", onClick: () => onSaveAsset(log.video!) },
                              { key: "download", icon: <Download className="size-3.5" />, label: "下载视频", onClick: () => onDownload(log.video!) },
                          ]
                        : []),
                    { type: "divider" as const },
                    { key: "delete", danger: true, icon: <Trash2 className="size-3.5" />, label: "删除记录", onClick: onDelete },
                ],
            }}
        >
            <button
                type="button"
                aria-label="更多操作"
                onClick={(event) => event.stopPropagation()}
                className="absolute right-2.5 top-2.5 z-20 grid size-7 cursor-pointer place-items-center rounded-lg border-0 !bg-black/45 !text-white opacity-0 backdrop-blur-xs transition-opacity hover:!bg-black/70 group-hover/card:opacity-100 focus-visible:opacity-100"
            >
                <Ellipsis className="size-4" />
            </button>
        </Dropdown>
    );

    if (!log.video) {
        const isStopped = log.status === "已停止";
        return (
            <article
                className={cn(
                    "group/card relative flex aspect-video flex-col items-center justify-center gap-2 overflow-hidden rounded-lg border px-5 text-center",
                    selected || active
                        ? "border-zinc-900 ring-1 ring-zinc-900 dark:border-white dark:ring-white"
                        : isStopped
                          ? "border-zinc-200/80 bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900/50"
                          : "border-red-200/80 bg-red-50/40 dark:border-red-950/80 dark:bg-red-950/20",
                )}
            >
                {selectToggle}
                {moreMenu}
                {isStopped ? (
                    <Square className="size-5 text-zinc-400" />
                ) : (
                    <AlertCircle className="size-5 text-red-500" />
                )}
                <div className={cn("text-xs font-medium", isStopped ? "text-zinc-600 dark:text-zinc-300" : "text-red-600 dark:text-red-400")}>
                    {isStopped ? "已停止" : log.status === "生成中" || log.status === "停止中" ? log.status : "生成失败"}
                </div>
                {log.error ? (
                    <p className="m-0 line-clamp-2 text-[11px] leading-4 text-red-500/80 dark:text-red-300/80">
                        {log.error}
                    </p>
                ) : null}
                <div className="mt-1 flex items-center gap-3 text-[11px]">
                    <button
                        type="button"
                        onClick={onPreview}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                    >
                        载入
                    </button>
                    {log.error ? (
                        <button
                            type="button"
                            onClick={() => setDetailOpen(true)}
                            className="cursor-pointer border-0 !bg-transparent p-0 !text-zinc-500 hover:!text-zinc-900 dark:!text-zinc-400 dark:hover:!text-white"
                        >
                            详情
                        </button>
                    ) : null}
                    <button
                        type="button"
                        onClick={onRetry}
                        className="cursor-pointer border-0 !bg-transparent p-0 font-medium !text-zinc-900 underline dark:!text-white"
                    >
                        重试
                    </button>
                </div>
                <GenerationFailureDetailModal
                    open={detailOpen}
                    detail={log.errorDiagnostics || log.error || "没有详情"}
                    onClose={() => setDetailOpen(false)}
                />
            </article>
        );
    }

    return (
        <article
            className={cn(
                "group/card relative aspect-video overflow-hidden rounded-lg border bg-black transition-colors",
                selected
                    ? "border-zinc-950 ring-2 ring-zinc-950 dark:border-white dark:ring-white"
                    : active
                      ? "border-zinc-900 ring-1 ring-zinc-900 dark:border-zinc-100 dark:ring-zinc-100"
                      : "border-zinc-200/70 hover:border-zinc-400 dark:border-zinc-800/80 dark:hover:border-zinc-600",
            )}
        >
            {selectToggle}
            {moreMenu}

            <VideoCardMedia video={log.video} alt={log.prompt || log.title || "视频预览"} isPlaying={isPlaying} onPlay={onPlay} />

            {/* 静止态仅对样片显示极轻角标 */}
            {log.task?.draft ? (
                <span className="pointer-events-none absolute left-2.5 top-2.5 z-10 rounded-md bg-black/55 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-xs transition-opacity group-hover/card:opacity-0">
                    样片
                </span>
            ) : null}

            {/* 悬停顶部柔和渐变浮层（居中避开左右角按钮，不遮挡底部原生视频播放条） */}
            <div className="pointer-events-none absolute inset-x-0 top-0 z-10 flex flex-col gap-1.5 bg-gradient-to-b from-black/85 via-black/45 to-transparent px-11 pb-8 pt-2.5 opacity-0 transition-opacity duration-200 group-hover/card:opacity-100 group-focus-within/card:opacity-100">
                <div className="truncate text-xs text-white/95" title={log.prompt}>
                    {log.prompt}
                </div>
                <div className="pointer-events-auto flex items-center gap-3 text-[11px]">
                    {onFinalizeDraft ? (
                        <FinalizeDraftTrigger
                            finalResolutions={finalizeResolutions || []}
                            onFinalize={onFinalizeDraft}
                        />
                    ) : null}
                    <button
                        type="button"
                        onClick={() => void onCopyPrompt(log.prompt)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        复制
                    </button>
                    <button
                        type="button"
                        onClick={onPreview}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        载入
                    </button>
                    <button
                        type="button"
                        onClick={() => onSaveAsset(log.video!)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        入库
                    </button>
                    <button
                        type="button"
                        onClick={() => onDownload(log.video!)}
                        className="cursor-pointer border-0 !bg-transparent p-0 !text-white/80 hover:!text-white"
                    >
                        下载
                    </button>
                </div>
            </div>

            <GenerationFailureDetailModal
                open={detailOpen}
                detail={log.errorDiagnostics || log.error || "没有详情"}
                onClose={() => setDetailOpen(false)}
            />
        </article>
    );
}
