import { Copy, Heart } from "lucide-react";
import { useEffect, useState } from "react";
import { Modal } from "antd";

import { formatPromptDate, type Prompt } from "@/shared/api/prompts";
import { cn } from "@/shared/lib/utils";

/** 提示词详情弹窗：左纯净完整图预览（懒加载 + 防破图） + 右固定高度可滚动提示词正文与底部常驻操作栏。 */
export function PromptDetailDialog({
    prompt,
    favorite = false,
    onClose,
    onCopy,
    onSaveAsset,
}: {
    prompt: Prompt | null;
    favorite?: boolean;
    onClose: () => void;
    onCopy: (prompt: string) => void;
    onSaveAsset?: (prompt: Prompt) => void;
}) {
    const [imgFailed, setImgFailed] = useState(false);

    useEffect(() => {
        setImgFailed(false);
    }, [prompt?.coverUrl]);

    const preview = prompt?.preview.replace(/!\[[^\]]*]\([^)]+\)/g, "").trim() || "";
    const showPreview = Boolean(preview && prompt && preview !== prompt.prompt.trim());

    return (
        <Modal
            open={Boolean(prompt)}
            onCancel={onClose}
            footer={null}
            centered
            width={1200}
            className="[&_.ant-modal-content]:!p-0 [&_.ant-modal-content]:overflow-hidden"
            styles={{ body: { padding: 0 } }}
        >
            {prompt ? (
                <div className="grid overflow-hidden md:h-[720px] md:grid-cols-[480px_minmax(0,1fr)]">
                    {/* 左侧：完整封面预览 + 简要说明 */}
                    <div className="flex flex-col justify-between gap-3 border-b border-zinc-200/70 bg-zinc-50/80 p-6 md:border-b-0 md:border-r dark:border-zinc-800/80 dark:bg-zinc-900/50">
                        <div className="flex min-h-[300px] flex-1 items-center justify-center overflow-hidden rounded-xl bg-zinc-100/80 dark:bg-zinc-900">
                            {prompt.coverUrl && !imgFailed ? (
                                <img
                                    src={prompt.coverUrl}
                                    alt={prompt.title}
                                    loading="lazy"
                                    decoding="async"
                                    referrerPolicy="no-referrer"
                                    className="max-h-[560px] w-full object-contain"
                                    onError={() => setImgFailed(true)}
                                />
                            ) : (
                                <span className="text-xs text-zinc-400 dark:text-zinc-500">暂无封面</span>
                            )}
                        </div>
                        {showPreview ? (
                            <p className="m-0 line-clamp-3 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                                {preview}
                            </p>
                        ) : null}
                    </div>

                    {/* 右侧：标题元信息 + 独立可滚动提示词框 + 固定底部操作栏 */}
                    <div className="flex min-h-0 flex-col p-5 pr-6">
                        <div className="pr-6">
                            <h3 className="m-0 text-base font-semibold leading-snug text-zinc-900 dark:text-zinc-100">
                                {prompt.title}
                            </h3>
                            <div className="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-zinc-400 dark:text-zinc-500">
                                {prompt.category ? (
                                    <span className="rounded-md bg-zinc-100 px-2 py-0.5 text-[11px] font-medium text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">
                                        {prompt.category}
                                    </span>
                                ) : null}
                                {prompt.tags.map((tag) => (
                                    <span
                                        key={tag}
                                        className="rounded-md bg-zinc-100/80 px-2 py-0.5 text-[11px] text-zinc-500 dark:bg-zinc-800/70 dark:text-zinc-400"
                                    >
                                        {tag}
                                    </span>
                                ))}
                                <span className="ml-auto text-[11px] tabular-nums">
                                    {formatPromptDate(prompt.updatedAt || prompt.createdAt)}
                                </span>
                            </div>
                        </div>

                        <div className="hover-scrollbar mt-4 min-h-0 flex-1 overflow-y-auto rounded-xl border border-zinc-200/80 bg-zinc-50/70 p-3.5 dark:border-zinc-800 dark:bg-zinc-900/60">
                            <div className="mb-1.5 text-[11px] font-medium text-zinc-400 dark:text-zinc-500">提示词</div>
                            <p className="m-0 whitespace-pre-wrap break-words text-[13px] leading-6 text-zinc-800 dark:text-zinc-200">
                                {prompt.prompt}
                            </p>
                        </div>

                        <div className="mt-4 flex flex-wrap items-center justify-end gap-2 pt-1">
                            {onSaveAsset ? (
                                <button
                                    type="button"
                                    className={cn(
                                        "inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-[13px] transition-colors",
                                        favorite
                                            ? "border-rose-200 !bg-rose-50 !text-rose-600 hover:!bg-rose-100/70 dark:border-rose-900/60 dark:!bg-rose-950/40 dark:!text-rose-400"
                                            : "border-zinc-200 !bg-white !text-zinc-700 hover:!bg-zinc-50 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-300 dark:hover:!bg-zinc-800",
                                    )}
                                    onClick={() => onSaveAsset(prompt)}
                                >
                                    <Heart className="size-3.5" fill={favorite ? "currentColor" : "none"} />
                                    <span>{favorite ? "已加入我的素材" : "加入我的素材"}</span>
                                </button>
                            ) : null}
                            <button
                                type="button"
                                className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border-0 !bg-zinc-900 px-3.5 text-[13px] font-medium !text-white transition-colors hover:!bg-zinc-800 dark:!bg-zinc-100 dark:!text-zinc-900 dark:hover:!bg-zinc-200"
                                onClick={() => onCopy(prompt.prompt)}
                            >
                                <Copy className="size-3.5" />
                                <span>复制提示词</span>
                            </button>
                        </div>
                    </div>
                </div>
            ) : null}
        </Modal>
    );
}
