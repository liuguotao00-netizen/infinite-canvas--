import { useEffect, useMemo, useState } from "react";
import { Alert, Button, Modal, Progress } from "antd";
import { ArrowDown, ArrowUp, Film } from "lucide-react";

import type { VideoMergeProgress } from "../../media/application/video-merge";
import { reorderMergeItems, type CanvasVideoMergeItem } from "../../media/domain/video-merge";

type CanvasVideoMergeDialogProps = {
    open: boolean;
    items: CanvasVideoMergeItem[];
    merging: boolean;
    progress: VideoMergeProgress | null;
    error: string | null;
    onClose: () => void;
    onCancelMerge: () => void;
    onConfirm: (orderedItems: CanvasVideoMergeItem[]) => void | Promise<void>;
};

function formatSecondsLabel(durationMs?: number): string {
    if (!durationMs || !Number.isFinite(durationMs) || durationMs <= 0) return "时长未知";
    return `${(durationMs / 1000).toFixed(1)} 秒`;
}

/** 多视频拼接轻量排序确认弹窗：调整片段顺序、查看总时长与实时合并进度。 */
export function CanvasVideoMergeDialog({
    open,
    items,
    merging,
    progress,
    error,
    onClose,
    onCancelMerge,
    onConfirm,
}: CanvasVideoMergeDialogProps) {
    const itemsKey = useMemo(() => items.map((item) => item.id).join("|"), [items]);
    const [ordered, setOrdered] = useState<CanvasVideoMergeItem[]>(items);

    useEffect(() => {
        if (open) {
            setOrdered(items);
        }
    }, [items, itemsKey, open]);

    const totalDurationMs = useMemo(
        () => ordered.reduce((sum, item) => sum + (item.durationMs && item.durationMs > 0 ? item.durationMs : 0), 0),
        [ordered],
    );

    return (
        <Modal
            title={
                <span className="inline-flex items-center gap-2 text-sm font-semibold">
                    <Film className="size-4" />
                    <span>拼接视频（{ordered.length} 段）</span>
                </span>
            }
            open={open && ordered.length >= 2}
            onCancel={merging ? onCancelMerge : onClose}
            footer={null}
            width={560}
            centered
            destroyOnHidden
            mask={{ closable: !merging }}
        >
            <div className="space-y-4">
                <p className="text-xs opacity-65">
                    按下方顺序在浏览器本机使用 FFmpeg 标准化并无损拼接为新 MP4 视频节点（零额度消耗），原视频节点保留。
                </p>

                <ol className="max-h-72 space-y-2 overflow-y-auto pr-1">
                    {ordered.map((item, index) => (
                        <li
                            key={item.id}
                            className="flex items-center justify-between gap-3 rounded-lg border border-black/10 px-3 py-2 dark:border-white/10"
                        >
                            <div className="flex min-w-0 items-center gap-2.5">
                                <span className="inline-flex size-5 shrink-0 items-center justify-center rounded-full bg-blue-500/15 text-xs font-semibold text-blue-500">
                                    {index + 1}
                                </span>
                                <div className="min-w-0">
                                    <div className="truncate text-sm font-medium">{item.title}</div>
                                    <div className="text-[11px] opacity-60">
                                        {formatSecondsLabel(item.durationMs)}
                                        {item.width && item.height ? ` · ${item.width}×${item.height}` : ""}
                                    </div>
                                </div>
                            </div>
                            <div className="flex shrink-0 items-center gap-1">
                                <Button
                                    size="small"
                                    type="text"
                                    aria-label={`上移第 ${index + 1} 段`}
                                    disabled={merging || index === 0}
                                    icon={<ArrowUp className="size-3.5" />}
                                    onClick={() => setOrdered((prev) => reorderMergeItems(prev, index, index - 1))}
                                />
                                <Button
                                    size="small"
                                    type="text"
                                    aria-label={`下移第 ${index + 1} 段`}
                                    disabled={merging || index === ordered.length - 1}
                                    icon={<ArrowDown className="size-3.5" />}
                                    onClick={() => setOrdered((prev) => reorderMergeItems(prev, index, index + 1))}
                                />
                            </div>
                        </li>
                    ))}
                </ol>

                {merging && progress ? (
                    <div className="space-y-1.5 rounded-lg bg-black/5 px-3 py-2.5 dark:bg-white/5">
                        <div className="flex items-center justify-between text-xs">
                            <span>{progress.label}</span>
                            <span className="tabular-nums opacity-70">{progress.percent}%</span>
                        </div>
                        <Progress percent={progress.percent} showInfo={false} size="small" />
                    </div>
                ) : null}

                {error ? <Alert type="error" showIcon title={error} /> : null}

                <div className="flex items-center justify-between gap-3 pt-1">
                    <span className="text-xs opacity-65">
                        {totalDurationMs > 0 ? `预计总时长：${(totalDurationMs / 1000).toFixed(1)} 秒` : `共 ${ordered.length} 段视频`}
                    </span>
                    <div className="flex items-center gap-2">
                        {merging ? (
                            <Button danger onClick={onCancelMerge}>
                                取消拼接
                            </Button>
                        ) : (
                            <>
                                <Button onClick={onClose}>取消</Button>
                                <Button type="primary" onClick={() => void onConfirm(ordered)}>
                                    开始拼接
                                </Button>
                            </>
                        )}
                    </div>
                </div>
            </div>
        </Modal>
    );
}
