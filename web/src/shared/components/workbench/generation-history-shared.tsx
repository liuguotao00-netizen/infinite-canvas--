"use client";

import { Modal } from "antd";

import { ResourceImage } from "@/shared/components/media/resource-media";
import type { ReferenceImage } from "@/shared/types/image";

/** 图片/视频生成历史共用展示组件：参考图浮层与失败详情弹窗。 */

export function ReferenceThumbnailOverlay({ references, className = "" }: { references?: ReferenceImage[]; className?: string }) {
    const visibleReferences = (references || []).filter((item) => Boolean(item.dataUrl)).slice(0, 3);
    if (!visibleReferences.length) return null;
    return (
        <div className={`absolute z-10 flex items-center gap-1 rounded-md bg-black/55 p-1 shadow-sm backdrop-blur ${className}`}>
            {visibleReferences.map((item) => (
                <ResourceImage key={item.id} storageKey={item.storageKey} src={item.dataUrl} alt={item.name} className="size-7 rounded border border-white/60 object-cover" />
            ))}
            {(references || []).length > visibleReferences.length ? <span className="px-1 text-[10px] text-white">+{(references || []).length - visibleReferences.length}</span> : null}
        </div>
    );
}

export function GenerationFailureDetailModal({
    open,
    detail,
    onClose,
    title = "失败详情",
}: {
    open: boolean;
    detail: string;
    onClose: () => void;
    title?: string;
}) {
    return (
        <Modal title={title} open={open} width={760} onCancel={onClose} footer={null}>
            <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap rounded-md bg-zinc-950 p-3 text-xs text-zinc-100">{detail}</pre>
        </Modal>
    );
}
