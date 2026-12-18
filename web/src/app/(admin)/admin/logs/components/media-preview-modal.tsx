import { Modal } from "antd";

import { adminApiLogMediaURL, type ApiCallLog } from "@/services/api/admin";
import { useAuthedMediaUrl } from "@/hooks/use-authed-media-url";

export function MediaPreviewModal({ log, onClose }: { log: ApiCallLog | null; onClose: () => void }) {
    const source = log?.mediaPreviewUrl ? (log.mediaPreviewUrl.startsWith("/api/admin/") ? adminApiLogMediaURL(log.id) : log.mediaPreviewUrl) : "";
    const media = useAuthedMediaUrl(source);
    const title = log?.mediaPreviewKind === "video" ? "视频预览" : log?.mediaPreviewKind === "audio" ? "音频预览" : "图片预览";
    return (
        <Modal title={title} open={Boolean(log)} width={880} footer={null} onCancel={onClose} destroyOnHidden>
            {!log ? null : media.error ? (
                <div className="py-12 text-center text-sm text-zinc-500 dark:text-zinc-400">媒体读取失败，请稍后重试</div>
            ) : !media.url ? (
                <div className="py-12 text-center text-sm text-zinc-500 dark:text-zinc-400">正在加载媒体…</div>
            ) : log.mediaPreviewKind === "video" ? (
                <video controls src={media.url} className="max-h-[72vh] w-full bg-black object-contain" />
            ) : log.mediaPreviewKind === "audio" ? (
                <audio controls src={media.url} className="w-full" />
            ) : (
                <img src={media.url} alt="生成结果" className="max-h-[72vh] w-full object-contain" />
            )}
        </Modal>
    );
}
