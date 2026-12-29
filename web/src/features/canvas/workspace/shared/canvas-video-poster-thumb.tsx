import { useEffect, useState, type CSSProperties, type ReactNode } from "react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { hydrateCanvasVideoPreview, peekCanvasVideoPreview } from "@/features/canvas/services/canvas-video-preview";

/** 供封面抓帧服务复用的稳定占位节点，避免缩略图组件每次渲染构造临时对象。 */
const VIDEO_POSTER_PLACEHOLDER_NODE: CanvasNodeData = {
    id: "__video-poster-thumb__",
    type: CanvasNodeType.Video,
    title: "视频",
    position: { x: 0, y: 0 },
    width: 160,
    height: 90,
};

type CanvasVideoPosterThumbProps = {
    storageKey?: string;
    fallbackUrl?: string;
    previewContent?: string;
    alt?: string;
    className: string;
    style?: CSSProperties;
    draggable?: boolean;
    width?: number;
    height?: number;
    fallbackIcon: ReactNode;
};

/**
 * 轻量静态视频封面缩略图组件（零常驻 <video> 解码器）：
 * - 优先直出 previewContent；否则解析播放地址后先同步查封面 LRU 缓存，
 * - 未命中再异步抓取单帧并立即释放临时 <video>，最终渲染懒加载静态 <img>；
 * - 当缓存的 blob: 封面因 64 条 LRU 淘汰 revokeObjectURL 触发 onError 时自动重抓恢复（每源最多 1 次），绝不裂图。
 */
export function CanvasVideoPosterThumb({
    storageKey,
    fallbackUrl,
    previewContent,
    alt = "",
    className,
    style,
    draggable,
    width,
    height,
    fallbackIcon,
}: CanvasVideoPosterThumbProps) {
    const directPreview = previewContent?.trim() || "";
    const hasStorageKey = Boolean(storageKey?.trim());
    const resolvedUrl = useResourceAccessUrl(storageKey, fallbackUrl || "", {
        variant: "playback",
        enabled: !directPreview,
        fallbackWhileLoading: !hasStorageKey,
    });
    const [retryState, setRetryState] = useState<{ source: string; attempt: number }>({ source: "", attempt: 0 });
    const retrying = retryState.source === resolvedUrl && retryState.attempt > 0;
    const cachedPoster = !directPreview && !retrying && resolvedUrl ? peekCanvasVideoPreview(resolvedUrl) : undefined;
    const [captured, setCaptured] = useState<{ source: string; url: string } | null>(null);
    const [failedSrc, setFailedSrc] = useState("");

    useEffect(() => {
        if (directPreview || !resolvedUrl || cachedPoster) return;
        let cancelled = false;
        void hydrateCanvasVideoPreview(VIDEO_POSTER_PLACEHOLDER_NODE, resolvedUrl)
            .then((url) => {
                if (!cancelled && url) {
                    setFailedSrc("");
                    setCaptured({ source: resolvedUrl, url });
                }
            })
            .catch(() => undefined);
        return () => {
            cancelled = true;
        };
    }, [cachedPoster, directPreview, resolvedUrl, retryState.attempt, retryState.source]);

    const posterSrc = directPreview || cachedPoster || (captured?.source === resolvedUrl ? captured.url : "");

    if (posterSrc && failedSrc !== posterSrc) {
        return (
            <img
                src={posterSrc}
                alt={alt}
                width={width}
                height={height}
                draggable={draggable}
                loading="lazy"
                decoding="async"
                className={className}
                style={style}
                onError={() => {
                    if (!directPreview && posterSrc.startsWith("blob:") && resolvedUrl && !retrying) {
                        setCaptured(null);
                        setFailedSrc("");
                        setRetryState({ source: resolvedUrl, attempt: 1 });
                        return;
                    }
                    setFailedSrc(posterSrc);
                }}
            />
        );
    }

    return <>{fallbackIcon}</>;
}
