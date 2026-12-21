"use client";

import type { ReactNode } from "react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { CachedResourceImage } from "@/shared/components/media/cached-resource-image";
import { resourceIdFromUrl, resourceStorageKey } from "@/shared/api/resources";
import type { Asset } from "@/shared/types/asset";

type AssetMediaPreviewProps = {
    asset?: Asset | null;
    alt: string;
    className?: string;
    fallback?: ReactNode;
    /** 解析授权地址期间显示的内容，缺省与 fallback 相同。 */
    loadingFallback?: ReactNode;
    /** 图片或视频首帧可以显示时调用，供卡片结束加载骨架。 */
    onLoad?: () => void;
    onError?: () => void;
};

/** 素材库封面/预览（对齐影策 AssetMediaPreview）。 */
export function AssetMediaPreview({ asset, alt, className = "", fallback = null, loadingFallback = fallback, onLoad, onError }: AssetMediaPreviewProps) {
    const videoSrc = useResourceAccessUrl(asset?.kind === "video" ? asset.data.storageKey : undefined, asset?.kind === "video" ? asset.data.url || "" : "", { variant: "playback" });
    const rawCoverUrl = asset?.kind === "video" ? asset.coverUrl || "" : "";
    const coverResourceId = rawCoverUrl ? resourceIdFromUrl(rawCoverUrl) : "";
    const resolvedCoverUrl = useResourceAccessUrl(coverResourceId ? resourceStorageKey(coverResourceId) : undefined, rawCoverUrl);
    if (!asset) return fallback;

    if (asset.kind === "video" && (asset.data.url || asset.data.storageKey)) {
        const poster = asset.coverUrl && asset.coverUrl !== asset.data.url ? resolvedCoverUrl : undefined;
        return (
            <video
                src={videoSrc}
                poster={poster}
                aria-label={alt}
                muted
                playsInline
                preload="metadata"
                className={className}
                onLoadedMetadata={(event) => {
                    const video = event.currentTarget;
                    if (poster) onLoad?.();
                    else if (video.currentTime === 0 && video.duration > 0) video.currentTime = Math.min(0.001, video.duration);
                }}
                onLoadedData={onLoad}
                onError={onError}
            />
        );
    }

    const storageKey = asset.kind === "image" ? asset.data.storageKey : undefined;
    const imageUrl = asset.coverUrl || (asset.kind === "image" ? asset.data.dataUrl : "");
    if (!imageUrl && !storageKey) return fallback;
    return (
        <CachedResourceImage
            storageKey={storageKey}
            src={imageUrl}
            alt={alt}
            eager
            loading="lazy"
            decoding="async"
            className={className}
            fallback={fallback}
            loadingFallback={loadingFallback}
            onLoad={onLoad}
            onError={onError}
        />
    );
}
