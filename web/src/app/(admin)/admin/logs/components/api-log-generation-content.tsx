import { useId, useState } from "react";
import { Modal, Typography } from "antd";
import { FileImage, Film, ImageOff, Music2 } from "lucide-react";

import { adminApiLogReferenceMediaURL, type ApiLogGenerationContent as GenerationContent, type ApiLogGenerationReference } from "@/services/api/admin";
import { splitApiLogPrompt } from "../generation-content";
import { useAuthedMediaUrl } from "@/hooks/use-authed-media-url";

const mediaNames = { image: "图片", video: "视频", audio: "音频" } as const;
const mediaIcons = { image: FileImage, video: Film, audio: Music2 };

export function ApiLogGenerationContent({ logId, content }: { logId: string; content?: GenerationContent }) {
    const prefix = useId();
    const [preview, setPreview] = useState<ApiLogGenerationReference | null>(null);
    const references = content?.references || [];
    return (
        <section className="flex flex-col gap-3 rounded-lg border border-zinc-200 p-3 dark:border-zinc-700" aria-labelledby={`${prefix}-title`}>
            <div className="flex items-center justify-between gap-2">
                <h2 id={`${prefix}-title`} className="m-0 text-sm font-semibold text-zinc-800 dark:text-zinc-100">提示词</h2>
                {content?.prompt ? <Typography.Text copyable={{ text: content.prompt, tooltips: ["复制提示词", "已复制"] }} /> : null}
            </div>
            <div className="whitespace-pre-wrap break-words rounded-md bg-zinc-50 p-3 text-sm text-zinc-700 dark:bg-zinc-900/60 dark:text-zinc-200">
                {content?.prompt ? (
                    splitApiLogPrompt(content.prompt, references).map((part, index) =>
                        part.type === "text" ? (
                            <span key={index}>{part.text}</span>
                        ) : (
                            <span key={index} className="mx-0.5 inline-flex items-center gap-1 rounded bg-zinc-200 px-1 text-xs dark:bg-zinc-700">
                                <ReferenceIcon reference={part.reference} />
                                {part.text}
                            </span>
                        ),
                    )
                ) : (
                    <span className="text-zinc-400 dark:text-zinc-500">该历史请求未保存可还原的提示词</span>
                )}
            </div>
            {references.length ? (
                <>
                    <div className="flex items-center justify-between">
                        <h3 className="m-0 text-sm font-semibold text-zinc-800 dark:text-zinc-100">参考素材</h3>
                        <span className="text-xs text-zinc-500 dark:text-zinc-400">共 {references.length} 件</span>
                    </div>
                    <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                        {references.map((reference) => (
                            <div key={reference.id} className="flex flex-col gap-1.5 rounded-md border border-zinc-200 p-2 dark:border-zinc-700">
                                <ReferenceMedia logId={logId} reference={reference} onPreview={() => setPreview(reference)} />
                                <div className="flex min-w-0 items-center justify-between gap-1">
                                    <span className="rounded bg-zinc-100 px-1 text-xs text-zinc-600 dark:bg-zinc-800 dark:text-zinc-300">@{reference.label.replace(/^@/, "")}</span>
                                    <span className="truncate text-xs text-zinc-500 dark:text-zinc-400" title={reference.name}>{reference.name || mediaNames[reference.kind]}</span>
                                </div>
                            </div>
                        ))}
                    </div>
                    {(content?.incomplete || content?.note) && <p className="m-0 text-xs text-amber-600 dark:text-amber-400">{content.note || "部分原始参考素材未保存。"}</p>}
                </>
            ) : (
                <p className="m-0 text-xs text-zinc-500 dark:text-zinc-400">{content?.note || (!content || content.incomplete ? "没有保存可还原的原始参考素材" : "本次请求未使用参考素材")}</p>
            )}
            <ReferencePreviewModal logId={logId} reference={preview} onClose={() => setPreview(null)} />
        </section>
    );
}

function ReferencePreviewModal({ logId, reference, onClose }: { logId: string; reference: ApiLogGenerationReference | null; onClose: () => void }) {
    const source = reference ? adminApiLogReferenceMediaURL(logId, reference.id) : "";
    const media = useAuthedMediaUrl(source);
    return (
        <Modal open={Boolean(reference)} title={reference ? `${reference.label} · ${reference.name || "原始图片"}` : "原始图片"} footer={null} width="min(1000px, 92vw)" onCancel={onClose} destroyOnHidden>
            {!reference ? null : media.error ? (
                <p className="py-10 text-center text-sm text-zinc-500 dark:text-zinc-400">原始素材读取失败</p>
            ) : !media.url ? (
                <p className="py-10 text-center text-sm text-zinc-500 dark:text-zinc-400">正在加载原始素材…</p>
            ) : (
                <img src={media.url} alt={reference.name || reference.label} className="max-h-[75vh] w-full object-contain" />
            )}
        </Modal>
    );
}

function ReferenceIcon({ reference }: { reference: ApiLogGenerationReference }) {
    const Icon = mediaIcons[reference.kind];
    return <Icon aria-hidden="true" className="size-3" />;
}

function ReferenceMedia({ logId, reference, onPreview }: { logId: string; reference: ApiLogGenerationReference; onPreview: () => void }) {
    const [failed, setFailed] = useState(false);
    const source = reference.available && !failed ? adminApiLogReferenceMediaURL(logId, reference.id) : "";
    const media = useAuthedMediaUrl(source);
    if (!reference.available || failed || media.error) {
        return (
            <div className="flex h-24 flex-col items-center justify-center gap-1 rounded bg-zinc-100 text-xs text-zinc-400 dark:bg-zinc-800 dark:text-zinc-500">
                <ImageOff aria-hidden="true" className="size-5" />
                <span className="px-2 text-center">
                    {failed || media.error ? "原始素材读取失败" : reference.unavailableReason || "原始素材不可用"}
                </span>
            </div>
        );
    }
    if (!media.url) {
        return <div className="h-24 animate-pulse rounded bg-zinc-100 dark:bg-zinc-800" />;
    }
    if (reference.kind === "image") {
        return (
            <button type="button" className="h-24 overflow-hidden rounded bg-zinc-100 dark:bg-zinc-800" onClick={onPreview}>
                <img src={media.url} alt={reference.name || reference.label} className="h-full w-full object-cover" onError={() => setFailed(true)} />
            </button>
        );
    }
    if (reference.kind === "video") {
        return <video controls preload="none" playsInline src={media.url} className="h-24 w-full rounded bg-black object-contain" onError={() => setFailed(true)} />;
    }
    return (
        <div className="flex h-24 items-center justify-center rounded bg-zinc-100 dark:bg-zinc-800">
            <audio controls preload="none" src={media.url} onError={() => setFailed(true)} />
        </div>
    );
}
