import { useSyncExternalStore, type CSSProperties } from "react";
import { AlertCircle, FileText, Film, ImageUp, Music2 } from "lucide-react";

import { uploadPreviewClarity, uploadVeilOpacity } from "@/features/canvas/lib/canvas-file-upload";
import type { CanvasTheme } from "@/shared/lib/canvas-theme";
import { setUploadPreviewThumb, subscribeUploadPreviews, UPLOAD_THUMB_FAILED, uploadPreviewThumb, uploadPreviewUrl } from "@/features/canvas/services/canvas-upload-preview";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import "./canvas-file-upload.css";

export function CanvasFileUploadContent({
    node,
    theme,
    onRetry,
    showInlineProgress = true,
}: {
    node: CanvasNodeData;
    theme: CanvasTheme;
    onRetry?: (node: CanvasNodeData) => void;
    /** 进度已展示在节点标题栏时，隐藏右下角角标避免重复。 */
    showInlineProgress?: boolean;
}) {
    const failed = node.metadata?.fileUpload === "error";
    const percent = node.metadata?.fileUploadProgress;
    const saving = !failed && percent === 100;
    const label = node.type === CanvasNodeType.Image ? "图片" : node.type === CanvasNodeType.Video ? "视频" : node.type === CanvasNodeType.Audio ? "音频" : "文件";
    const Icon = failed ? AlertCircle : node.type === CanvasNodeType.Video ? Film : node.type === CanvasNodeType.Audio ? Music2 : node.type === CanvasNodeType.Text ? FileText : ImageUp;
    const previewUrl = failed ? "" : uploadPreviewUrl(node.id);
    const thumb = useSyncExternalStore(subscribeUploadPreviews, () => (failed ? "" : uploadPreviewThumb(node.id)), () => "");
    const detail = failed ? node.metadata?.errorDetails || "请重新选择文件上传" : saving ? "正在保存" : percent !== undefined ? `已上传 ${percent}%` : "正在准备";
    const style = { "--upload-surface": theme.node.fill, "--upload-text": theme.node.text, "--upload-muted": theme.node.muted } as CSSProperties;
    const progressbar = !failed ? <span role="progressbar" aria-label={`${label}上传进度`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent} aria-valuetext={detail} className="sr-only" /> : null;

    if (previewUrl) {
        const thumbReady = Boolean(thumb) && thumb !== UPLOAD_THUMB_FAILED;
        const clarity = thumb === UPLOAD_THUMB_FAILED ? 1 : uploadPreviewClarity(percent);
        return (
            <div className="canvas-file-upload" data-preview="true" data-state={saving ? "saving" : "uploading"} style={style}>
                {thumbReady ? <img className="canvas-file-upload-thumb" src={thumb} alt="" aria-hidden="true" draggable={false} /> : null}
                {node.type === CanvasNodeType.Video ? (
                    <video
                        className="canvas-file-upload-preview"
                        style={{ opacity: clarity }}
                        src={previewUrl}
                        muted
                        playsInline
                        preload="metadata"
                        aria-hidden="true"
                        tabIndex={-1}
                        onLoadedData={(event) => setUploadPreviewThumb(node.id, event.currentTarget, event.currentTarget.videoWidth, event.currentTarget.videoHeight)}
                    />
                ) : (
                    <img className="canvas-file-upload-preview" style={{ opacity: clarity }} src={previewUrl} alt="" aria-hidden="true" decoding="async" draggable={false} />
                )}
                {showInlineProgress ? (
                    <span className="canvas-file-upload-chip" aria-hidden="true">
                        <span className="canvas-file-upload-chip-dot" />
                        {saving ? "处理中" : percent !== undefined ? `${percent}%` : "准备中"}
                    </span>
                ) : null}
                <span className="sr-only" role="status" aria-live="polite" aria-busy="true">{`${label}上传中，${detail}`}</span>
                {progressbar}
            </div>
        );
    }

    return (
        <div className="canvas-file-upload" data-state={failed ? "error" : saving ? "saving" : "uploading"} style={style}>
            <div className="canvas-file-upload-glow" aria-hidden="true" style={{ opacity: uploadVeilOpacity(percent) }} />
            <div className="canvas-file-upload-frost" aria-hidden="true" style={{ opacity: uploadVeilOpacity(percent) }} />
            <div className="canvas-file-upload-copy" role="status" aria-live="polite" aria-busy={!failed}>
                <Icon className="size-5" aria-hidden="true" />
                <span className="canvas-file-upload-label">{failed ? `${label}上传未完成` : `正在上传${label}`}</span>
                <span className="canvas-file-upload-detail">{detail}</span>
                {progressbar}
                {failed && onRetry ? <button type="button" data-canvas-no-zoom className="canvas-file-upload-retry" onPointerDown={(event) => event.stopPropagation()} onClick={(event) => { event.stopPropagation(); onRetry(node); }}>重新选择</button> : null}
            </div>
        </div>
    );
}
