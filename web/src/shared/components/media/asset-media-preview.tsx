import { useState, type ReactNode } from "react";

import { CachedResourceImage } from "@/shared/components/media/cached-resource-image";
import { ResourceVideoThumbnail } from "@/shared/components/media/resource-media";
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

/** 素材库封面/预览：有封面视频直出静态封面零解码开销，无封面视频截首帧转静图并硬释放解码器。 */
export function AssetMediaPreview({ asset, alt, className = "", fallback = null, loadingFallback = fallback, onLoad, onError }: AssetMediaPreviewProps) {
    const [failedCoverUrl, setFailedCoverUrl] = useState("");
    if (!asset) return fallback;

    const rawCoverUrl = asset.coverUrl || "";
    const coverResourceId = rawCoverUrl ? resourceIdFromUrl(rawCoverUrl) : "";
    const coverStorageKey = coverResourceId ? resourceStorageKey(coverResourceId) : undefined;

    if (asset.kind === "video") {
        const hasDistinctCover = Boolean(rawCoverUrl && rawCoverUrl !== asset.data.url && failedCoverUrl !== rawCoverUrl);
        const hasVideoSource = Boolean(asset.data.url || asset.data.storageKey);
        if (hasDistinctCover) {
            return (
                <CachedResourceImage
                    storageKey={coverStorageKey}
                    src={rawCoverUrl}
                    alt={alt}
                    eager
                    loading="lazy"
                    decoding="async"
                    className={className}
                    fallback={fallback}
                    loadingFallback={loadingFallback}
                    onLoad={onLoad}
                    onError={() => {
                        if (hasVideoSource) setFailedCoverUrl(rawCoverUrl);
                        else onError?.();
                    }}
                />
            );
        }
        if (hasVideoSource) {
            return (
                <ResourceVideoThumbnail
                    storageKey={asset.data.storageKey}
                    src={asset.data.url || ""}
                    variant="playback"
                    alt={alt}
                    className={className}
                    onLoad={onLoad}
                    onError={onError}
                />
            );
        }
        return fallback;
    }

    const storageKey = coverStorageKey || (asset.kind === "image" ? asset.data.storageKey : undefined);
    const imageUrl = rawCoverUrl || (asset.kind === "image" ? asset.data.dataUrl : "");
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
