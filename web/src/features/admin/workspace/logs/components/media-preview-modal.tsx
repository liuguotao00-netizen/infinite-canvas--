import { useEffect, useState } from "react";
import { Modal } from "antd";

import { ResourceAudio, ResourceVideo } from "@/shared/components/media/resource-media";
import { adminApiLogMediaURL, type ApiCallLog } from "@/features/admin";

/**
 * 管理端日志媒体预览：同源 `/api/admin/...` 地址直接交给 img/video/audio，
 * 浏览器会随请求自动携带 HttpOnly Cookie，无需先抓 Blob 再转 objectURL。
 */
export function MediaPreviewModal({ log, onClose }: { log: ApiCallLog | null; onClose: () => void }) {
    const source = log?.mediaPreviewUrl ? (log.mediaPreviewUrl.startsWith("/api/admin/") ? adminApiLogMediaURL(log.id) : log.mediaPreviewUrl) : "";
    const [failed, setFailed] = useState(false);
    useEffect(() => setFailed(false), [source]);
    const title = log?.mediaPreviewKind === "video" ? "视频预览" : log?.mediaPreviewKind === "audio" ? "音频预览" : "图片预览";
    return (
        <Modal title={title} open={Boolean(log)} width={880} footer={null} onCancel={onClose} destroyOnHidden>
            {!log ? null : !source || failed ? (
                <div className="py-12 text-center text-sm text-zinc-500 dark:text-zinc-400">媒体读取失败，请稍后重试</div>
            ) : log.mediaPreviewKind === "video" ? (
                <ResourceVideo controls src={source} className="max-h-[72vh] w-full bg-black object-contain" onError={() => setFailed(true)} />
            ) : log.mediaPreviewKind === "audio" ? (
                <ResourceAudio controls src={source} className="w-full" onError={() => setFailed(true)} />
            ) : (
                <img src={source} alt="生成结果" className="max-h-[72vh] w-full object-contain" onError={() => setFailed(true)} />
            )}
        </Modal>
    );
}
