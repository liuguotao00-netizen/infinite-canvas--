import { AlertCircle, CheckSquare, ChevronDown, ChevronUp, Copy, Download, FolderPlus, LoaderCircle, Plus, RotateCcw, Square, Trash2, VideoIcon } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button, Checkbox, Tag, Typography } from "antd";
import { resourceStorageLabel, resourceStorageTagColor, resourceStorageTitle } from "@/shared/lib/resource-storage-status";
import { ResourceVideo } from "@/shared/components/media/resource-media";
import { GenerationFailureDetailModal, ReferenceThumbnailOverlay } from "@/features/workbench/components/generation-history-shared";
import { formatDuration } from "@/shared/lib/image-utils";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { useConfigStore } from "@/shared/stores/use-config-store";
import type { GeneratedVideo, GenerationLog, GenerationResult } from "@/features/workbench/services/generation-history/video-workbench-types";
import { isClientVideoTaskId, videoLogIdentityKeys, videoResultIdentityKeys } from "@/features/workbench/services/generation-history/video-history";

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
    onRetryLog: (log: GenerationLog, draftTaskId?: string) => void;
    onPreviewResult: (result: GenerationResult) => void;
    onRetryResult: (result: GenerationResult) => void;
    onStopResult: (result: GenerationResult) => void;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    const visibleResults = results.filter((result) => result.status !== "failed" || pendingCount > 0);
    const liveResultKeys = new Set(visibleResults.flatMap(videoResultIdentityKeys));
    const liveLogIds = new Set(visibleResults.flatMap((result) => [result.taskLogId, result.id]).filter((id): id is string => Boolean(id)));
    const visibleLogs = logs.filter((log) => !liveLogIds.has(log.id) && !videoLogIdentityKeys(log).some((key) => liveResultKeys.has(key)));
    const totalCount = visibleResults.length + visibleLogs.length;
    const allSelected = Boolean(visibleLogs.length) && visibleLogs.every((log) => selectedLogIds.includes(log.id));
    const selectedVideos = visibleLogs.flatMap((log) => (selectedLogIds.includes(log.id) && log.video ? [log.video] : []));
    const toggleVisibleLogs = () => onSelectedLogIdsChange(allSelected ? selectedLogIds.filter((id) => !visibleLogs.some((log) => log.id === id)) : Array.from(new Set([...selectedLogIds, ...visibleLogs.map((log) => log.id)])));

    return (
        <section className={`flex min-h-0 flex-col overflow-hidden rounded-md border border-zinc-200/80 bg-card dark:border-zinc-800/80 lg:min-h-0 ${className}`}>
            <div className="flex min-h-14 shrink-0 flex-wrap items-center justify-between gap-3 border-b border-zinc-200/70 px-5 py-2 dark:border-zinc-800/70">
                <div className="flex min-w-0 items-center gap-2">
                    <h2 className="truncate text-base font-semibold tracking-tight">全部成果</h2>
                    <span className="text-xs tabular-nums text-zinc-500">{totalCount}</span>
                    {pendingCount ? <span className="rounded-full bg-zinc-100 px-2 py-0.5 text-[11px] text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">{pendingCount} 个生成中</span> : null}
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                    <Button size="small" icon={<Plus className="size-3.5" />} className="!h-8" onClick={onCreateSession}>
                        新建
                    </Button>
                    <Button size="small" type="text" icon={<CheckSquare className="size-3.5" />} aria-label={allSelected ? "取消全选" : "全选"} title={allSelected ? "取消全选" : "全选"} disabled={!visibleLogs.length} onClick={toggleVisibleLogs} />
                    <Button size="small" type="text" icon={<Download className="size-3.5" />} aria-label="下载所选" title="下载所选" disabled={!selectedVideos.length} onClick={() => selectedVideos.forEach(onDownload)} />
                    <Button size="small" danger type="text" icon={<Trash2 className="size-3.5" />} aria-label="删除所选" title="删除所选" disabled={!selectedLogIds.length} onClick={onDeleteSelected} />
                </div>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto p-4 lg:p-5">
                {totalCount ? (
                    <div className="grid gap-3 md:grid-cols-2 2xl:grid-cols-3">
                    {visibleResults.map((result, index) =>
                        result.status === "success" && result.video ? (
                            <ResultVideoCard
                                key={result.id}
                                result={result}
                                video={result.video}
                                index={index}
                                onCopyPrompt={onCopyPrompt}
                                onDownload={onDownload}
                                onSaveAsset={onSaveAsset}
                            />
                        ) : result.status === "failed" ? (
                            <FailedVideoCard key={result.id} result={result} error={result.error || "生成失败"} onCopyPrompt={onCopyPrompt} onPreview={() => onPreviewResult(result)} onRetry={() => onRetryResult(result)} />
                        ) : (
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
                        ),
                    )}
                    {visibleLogs.map((log, index) => {
                        const draftTaskId = log.task?.draft && log.task?.id && !isClientVideoTaskId(log.task.id) ? log.task.id : "";
                        const catalog = useConfigStore.getState().config;
                        const supportsDraft = videoSupportsDraftFinalize(catalogVideoCapability(catalog, log.model, log.config?.videoChannelId || log.config?.activeChannelId || catalog.videoChannelId));
                        return (
                            <HistoryLogCard
                                key={log.id}
                                log={log}
                                index={index}
                                selected={selectedLogIds.includes(log.id)}
                                active={activeLogId === log.id}
                                onSelectedChange={(checked) => onSelectedLogIdsChange(checked ? [...selectedLogIds, log.id] : selectedLogIds.filter((id) => id !== log.id))}
                                onDelete={() => onDeleteLog(log)}
                                onPreview={() => onPreviewLog(log)}
                                onRetry={() => onRetryLog(log)}
                                onCopyPrompt={onCopyPrompt}
                                onDownload={onDownload}
                                onSaveAsset={onSaveAsset}
                                draftAction={
                                    log.taskBackend !== "workflow" && supportsDraft && log.status === "成功" && log.video && log.task?.draft && draftTaskId && !isClientVideoTaskId(draftTaskId) ? (
                                        <Button size="small" onClick={() => onRetryLog(log, draftTaskId)}>
                                            生成正片
                                        </Button>
                                    ) : null
                                }
                            />
                        );
                    })}
                </div>
                ) : (
                    <div className="flex min-h-[320px] flex-col items-center justify-center gap-2 rounded-md bg-zinc-50/70 text-center dark:bg-zinc-900/30 lg:min-h-[480px]">
                        <VideoIcon className="size-8 text-zinc-300 dark:text-zinc-600" />
                        <span className="text-sm text-zinc-500">还没有生成视频</span>
                    </div>
                )}
            </div>
        </section>
    );
}

function ResultVideoCard({
    result,
    video,
    index,
    onCopyPrompt,
    onDownload,
    onSaveAsset,
}: {
    result: GenerationResult;
    video: GeneratedVideo;
    index: number;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    return (
        <div className="overflow-hidden rounded-md border border-zinc-200 bg-background dark:border-zinc-800">
            <div className="relative aspect-video bg-black">
                <div className="absolute right-1.5 top-1.5 z-10 flex gap-1">
                    <VideoSourceTag video={video} />
                    <Tag className="m-0 text-[10px]" color="blue">
                        成功
                    </Tag>
                </div>
                <ReferenceThumbnailOverlay references={result.references} className="left-1.5 top-1.5" />
                <ResourceVideo storageKey={video.storageKey} src={video.url} controls className="size-full object-contain" />
            </div>
            <TaskInfo item={result} onCopyPrompt={onCopyPrompt} />
            <VideoMetaBar video={video} index={index} onDownload={onDownload} onSaveAsset={onSaveAsset} />
        </div>
    );
}

function PendingVideoCard({ result, now, onCopyPrompt, onStop, onRetry, onDelete }: { result: GenerationResult; now: number; onCopyPrompt: (text: string) => void | Promise<void>; onStop: () => void; onRetry: () => void; onDelete: () => void }) {
    const progress = typeof result.progress === "number" ? Math.max(0, Math.min(100, Math.floor(result.progress))) : null;
    const stopping = result.status === "stopping";
    const stopped = result.status === "stopped";
    const durationMs = stopping || stopped ? result.durationMs || 0 : Math.max(0, now - result.createdAt);
    return (
        <div className="overflow-hidden rounded-md border border-dashed border-zinc-300 bg-zinc-50 dark:border-zinc-700 dark:bg-zinc-900">
            <div className="relative aspect-video">
                <div className="absolute inset-0 opacity-60" style={{ backgroundImage: "radial-gradient(circle, rgba(120,113,108,0.35) 1.4px, transparent 1.6px)", backgroundSize: "16px 16px" }} />
                <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-sm text-zinc-500 dark:text-zinc-400">
                    {stopped ? <Square className="size-6" /> : <LoaderCircle className="size-6 animate-spin" />}
                    {stopped || stopping ? <span>{stopped ? "已停止" : result.error ? "停止未确认" : "停止中"}</span> : progress !== null ? <span className="animate-pulse font-semibold text-sky-500">正在创作 {progress}%</span> : <span>生成中</span>}
                    <span className="rounded-full bg-white/80 px-2 py-1 text-xs text-zinc-600 shadow-sm dark:bg-zinc-950/70 dark:text-zinc-300">{formatDuration(durationMs)}</span>
                    <Button
                        type={stopped ? "default" : "primary"}
                        danger={!stopped}
                        disabled={stopping && !result.error}
                        onClick={stopped ? onRetry : onStop}
                        aria-label={stopped ? "重新生成" : stopping ? (result.error ? "重试停止" : "停止中") : "停止"}
                        className="!h-6 !min-w-12 !rounded-md !px-3"
                    >
                        {stopped ? <RotateCcw className="size-3" /> : stopping && !result.error ? <LoaderCircle className="size-3.5 animate-spin" /> : <Square className="size-3" fill="currentColor" />}
                        {stopped ? "重新生成" : null}
                    </Button>
                </div>
                {progress !== null && !stopped ? (
                    <div className="absolute inset-x-4 bottom-4 z-10 flex flex-col gap-1">
                        <div className="flex items-center justify-between text-[10px] font-medium text-zinc-500 dark:text-zinc-400">
                            <span>当前创作进度</span>
                            <span>{progress}%</span>
                        </div>
                        <div className="h-1.5 w-full overflow-hidden rounded-full bg-zinc-200 dark:bg-zinc-800">
                            <div className="h-full rounded-full bg-sky-500 shadow-[0_0_8px_rgba(14,165,233,0.5)] transition-all duration-300" style={{ width: `${progress}%` }} />
                        </div>
                    </div>
                ) : null}
                {stopped || (stopping && result.error) ? <Button size="small" type="text" danger title="删除" className="!absolute right-1.5 top-1.5 z-10 !h-6 !w-6 !p-0" icon={<Trash2 className="size-3.5" />} onClick={onDelete} /> : null}
            </div>
            <TaskInfo item={{ ...result, durationMs }} onCopyPrompt={onCopyPrompt} />
        </div>
    );
}

function FailedVideoCard({ result, error, onCopyPrompt, onPreview, onRetry }: { result: GenerationResult; error: string; onCopyPrompt: (text: string) => void | Promise<void>; onPreview: () => void; onRetry: () => void }) {
    const [detailOpen, setDetailOpen] = useState(false);
    const detail = result.errorDiagnostics || error;
    return (
        <div className="overflow-hidden rounded-md border border-red-200 bg-red-50 dark:border-red-950 dark:bg-red-950/20">
            <div className="relative flex aspect-video flex-col items-center justify-center gap-3 p-5 text-center">
                <ReferenceThumbnailOverlay references={result.references} className="left-1.5 top-1.5" />
                <AlertCircle className="size-7 text-red-500" />
                <div className="text-sm font-medium text-red-600 dark:text-red-300">生成失败</div>
                <Typography.Paragraph ellipsis={{ rows: 4 }} className="!mb-0 !text-xs !text-red-500 dark:!text-red-300">
                    {error}
                </Typography.Paragraph>
            </div>
            <TaskInfo item={result} error={error} onCopyPrompt={onCopyPrompt} />
            <div className="flex justify-between gap-2 border-t border-red-200 p-3 dark:border-red-950">
                <Button size="small" onClick={onPreview}>
                    载入
                </Button>
                <div className="flex gap-2">
                    <Button size="small" onClick={() => setDetailOpen(true)}>
                        详情
                    </Button>
                    <Button size="small" danger onClick={onRetry}>
                        重试
                    </Button>
                </div>
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={detail} onClose={() => setDetailOpen(false)} />
        </div>
    );
}

function HistoryLogCard({
    log,
    index,
    selected,
    active,
    onSelectedChange,
    onDelete,
    onPreview,
    onRetry,
    draftAction,
    onCopyPrompt,
    onDownload,
    onSaveAsset,
}: {
    log: GenerationLog;
    index: number;
    selected: boolean;
    active: boolean;
    onSelectedChange: (checked: boolean) => void;
    onDelete: () => void;
    onPreview: () => void;
    onRetry: () => void;
    draftAction?: ReactNode;
    onCopyPrompt: (text: string) => void | Promise<void>;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    const [expanded, setExpanded] = useState(false);
    const [detailOpen, setDetailOpen] = useState(false);
    return (
        <div className={`overflow-hidden rounded-md border bg-background dark:bg-zinc-950 ${active ? "border-zinc-900 dark:border-zinc-100" : "border-zinc-200 dark:border-zinc-800"}`}>
            <div className="relative aspect-video bg-zinc-100 dark:bg-zinc-900">
                <div className="absolute left-1.5 top-1.5 z-10 flex items-center gap-1 rounded-md bg-white/85 px-1.5 py-1 shadow-sm dark:bg-zinc-950/80">
                    <Checkbox checked={selected} onChange={(event) => onSelectedChange(event.target.checked)} />
                    <Button size="small" type="text" danger title="删除" className="!h-6 !w-6 !p-0" icon={<Trash2 className="size-3.5" />} onClick={onDelete} />
                </div>
                <div className="absolute right-1.5 top-1.5 z-10 flex gap-1">
                    {log.video ? <VideoSourceTag video={log.video} /> : null}
                    <Tag className="m-0 text-[10px]" color={log.status === "成功" ? "blue" : log.status === "生成中" || log.status === "停止中" ? "processing" : log.status === "已停止" ? undefined : "red"}>
                        {log.status}
                    </Tag>
                </div>
                {log.video ? (
                    <ResourceVideo storageKey={log.video.storageKey} src={log.video.url} controls className="size-full bg-black object-contain" />
                ) : log.status === "已停止" ? (
                    <div className="flex size-full flex-col items-center justify-center gap-2 text-sm">
                        <Square className="size-7" />
                        <span>已停止</span>
                    </div>
                ) : (
                    <div className="flex size-full flex-col items-center justify-center gap-2 p-5 text-center text-sm text-red-500">
                        <AlertCircle className="size-7" />
                        <span>{log.error || "没有可显示的视频"}</span>
                    </div>
                )}
                <ReferenceThumbnailOverlay references={log.references} className="bottom-1.5 right-1.5" />
            </div>
            <div className="space-y-2 border-t border-zinc-200 p-2.5 text-xs dark:border-zinc-800">
                <div className={`${expanded ? "" : "line-clamp-2"} whitespace-pre-wrap text-zinc-700 dark:text-zinc-200`}>{log.prompt}</div>
                <div className="flex items-center justify-end gap-1">
                    <Button size="small" type="text" icon={<Copy className="size-3.5" />} onClick={() => void onCopyPrompt(log.prompt)}>
                        复制
                    </Button>
                    <Button size="small" type="text" icon={expanded ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />} onClick={() => setExpanded((value) => !value)}>
                        {expanded ? "收起" : "展开"}
                    </Button>
                </div>
                {log.error ? (
                    <div className="flex items-start justify-between gap-2 rounded-md bg-red-100 px-2 py-1 text-red-600 dark:bg-red-950/40 dark:text-red-300">
                        <span className="line-clamp-2 min-w-0">{log.error}</span>
                        <Button size="small" type="text" className="!h-auto !p-0 text-xs" onClick={() => setDetailOpen(true)}>
                            详情
                        </Button>
                    </div>
                ) : null}
            </div>
            <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-2 border-t border-zinc-200 px-2.5 py-2 dark:border-zinc-800">
                <div className="flex flex-wrap gap-1">
                    <Button size="small" onClick={onPreview}>
                        载入
                    </Button>
                    <Button size="small" icon={<RotateCcw className="size-3.5" />} onClick={onRetry}>
                        重试
                    </Button>
                    {draftAction}
                </div>
                {log.video ? (
                    <div className="flex shrink-0 gap-1">
                        <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onSaveAsset(log.video!)} />
                        <Button size="small" icon={<Download className="size-3.5" />} onClick={() => onDownload(log.video!)} />
                    </div>
                ) : null}
            </div>
            <GenerationFailureDetailModal open={detailOpen} detail={log.errorDiagnostics || log.error || "没有详情"} onClose={() => setDetailOpen(false)} />
        </div>
    );
}

function VideoMetaBar({
    video,
    onDownload,
    onSaveAsset,
}: {
    video: GeneratedVideo;
    index: number;
    onDownload: (video: GeneratedVideo) => void;
    onSaveAsset: (video: GeneratedVideo) => void;
}) {
    return (
        <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-2 border-t border-zinc-200 px-2.5 py-2 dark:border-zinc-800">
            <div className="flex shrink-0 gap-1">
                <Button size="small" icon={<FolderPlus className="size-3.5" />} onClick={() => onSaveAsset(video)} />
                <Button size="small" icon={<Download className="size-3.5" />} onClick={() => onDownload(video)} />
            </div>
        </div>
    );
}

function VideoSourceTag({ video }: { video: GeneratedVideo }) {
    return (
        <Tag className="m-0 text-[10px]" color={resourceStorageTagColor(video.storageKey)} title={resourceStorageTitle(video.storageKey)}>
            {resourceStorageLabel(video.storageKey)}
        </Tag>
    );
}

function TaskInfo({ item, error, onCopyPrompt }: { item: GenerationResult; error?: string; onCopyPrompt: (text: string) => void | Promise<void> }) {
    const [expanded, setExpanded] = useState(false);
    return (
        <div className="space-y-2 border-t border-zinc-200 px-3 py-2.5 text-xs text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
            <div className="rounded-md bg-zinc-50 p-2 dark:bg-zinc-900">
                <div className={`${expanded ? "" : "line-clamp-2"} whitespace-pre-wrap text-zinc-700 dark:text-zinc-200`}>{item.prompt}</div>
                <div className="mt-2 flex justify-end gap-1">
                    <Button size="small" type="text" icon={<Copy className="size-3.5" />} onClick={() => void onCopyPrompt(item.prompt)}>
                        复制
                    </Button>
                    <Button size="small" type="text" icon={expanded ? <ChevronUp className="size-3.5" /> : <ChevronDown className="size-3.5" />} onClick={() => setExpanded((value) => !value)}>
                        {expanded ? "收起" : "展开"}
                    </Button>
                </div>
            </div>
            {error ? <div className="rounded-md bg-red-100 px-2 py-1.5 text-red-600 dark:bg-red-950/40 dark:text-red-300">{error}</div> : null}
        </div>
    );
}
