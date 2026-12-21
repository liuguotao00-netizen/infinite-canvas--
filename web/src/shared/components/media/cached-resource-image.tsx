"use client";

import { useEffect, useRef, useState, type ImgHTMLAttributes, type ReactNode, type SyntheticEvent } from "react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { resourceFileUrl, resourceIdFromStorageKey, type ResourceAccessVariant } from "@/shared/api/resources";
import { resolveImageUrl } from "@/shared/media/image-storage";

type CachedResourceImageProps = Omit<ImgHTMLAttributes<HTMLImageElement>, "src"> & {
    storageKey?: string;
    src?: string;
    fallback?: ReactNode;
    loadingFallback?: ReactNode;
    eager?: boolean;
    variant?: ResourceAccessVariant;
};

/**
 * 远程资源图片优先使用资源访问接口返回的对象存储签名直链（对齐影策 CachedResourceImage）；
 * 未登录或解析失败时回退同源 `/api/resources/{id}/file`。
 * Blob 缓存可用于导出/抽帧，但不作为媒体展示 src，避免 blob: 泄露到素材库。
 */
export function CachedResourceImage({
    storageKey,
    src = "",
    fallback = null,
    loadingFallback = fallback,
    eager = false,
    variant = "original",
    onError,
    ...props
}: CachedResourceImageProps) {
    const resourceId = resourceIdFromStorageKey(storageKey);
    const remoteResource = Boolean(resourceId);
    const localImageResource = Boolean(storageKey && storageKey.startsWith("image:"));
    const scope = getActiveUserScope();
    const identity = `${scope}:${resourceId || storageKey || src}:${variant}`;
    const targetRef = useRef<HTMLSpanElement>(null);
    const [nearViewport, setNearViewport] = useState(eager || !remoteResource);
    const [useOriginalVariant, setUseOriginalVariant] = useState(false);
    const effectiveVariant = useOriginalVariant ? "original" : variant;
    const remoteSrc = useResourceAccessUrl(remoteResource ? storageKey : undefined, remoteResource && resourceId ? resourceFileUrl(resourceId, effectiveVariant) : src, {
        variant: effectiveVariant,
        enabled: nearViewport,
        fallbackWhileLoading: false,
    });
    const [localSrc, setLocalSrc] = useState("");
    const [failedIdentity, setFailedIdentity] = useState("");

    useEffect(() => {
        setUseOriginalVariant(false);
        setFailedIdentity("");
        setLocalSrc("");
    }, [identity]);

    useEffect(() => {
        if (!remoteResource || eager) {
            setNearViewport(true);
            return;
        }
        const shell = targetRef.current;
        if (!shell || typeof IntersectionObserver === "undefined") {
            setNearViewport(true);
            return;
        }
        const observer = new IntersectionObserver(
            (entries) => {
                if (entries.some((entry) => entry.isIntersecting)) {
                    setNearViewport(true);
                    observer.disconnect();
                }
            },
            { rootMargin: "240px" },
        );
        observer.observe(shell);
        return () => observer.disconnect();
    }, [eager, remoteResource]);

    useEffect(() => {
        if (!localImageResource || !storageKey || !nearViewport) return;
        let cancelled = false;
        void resolveImageUrl(storageKey, src)
            .then((url) => {
                if (!cancelled && getActiveUserScope() === scope) setLocalSrc(url || src);
            })
            .catch(() => {
                if (!cancelled) setFailedIdentity(identity);
            });
        return () => {
            cancelled = true;
        };
    }, [identity, localImageResource, nearViewport, scope, src, storageKey]);

    const candidate = remoteResource ? remoteSrc : localImageResource ? localSrc || src : src;

    const handleImgError = (event: SyntheticEvent<HTMLImageElement, Event>) => {
        if (remoteResource && variant !== "original" && !useOriginalVariant) {
            setUseOriginalVariant(true);
            return;
        }
        if (localImageResource && storageKey && candidate.startsWith("blob:")) {
            void resolveImageUrl(storageKey)
                .then((url) => {
                    if (url && url !== candidate) setLocalSrc(url);
                    else {
                        setFailedIdentity(identity);
                        onError?.(event);
                    }
                })
                .catch(() => {
                    setFailedIdentity(identity);
                    onError?.(event);
                });
            return;
        }
        setFailedIdentity(identity);
        onError?.(event);
    };

    if (failedIdentity === identity && fallback) return <>{fallback}</>;
    if (!remoteResource) {
        if (localImageResource && storageKey && !localSrc && loadingFallback) {
            return <>{loadingFallback}</>;
        }
        return <img {...props} src={candidate || undefined} onError={handleImgError} />;
    }
    return (
        <span ref={targetRef} className="cached-resource-image-shell block h-full w-full">
            {candidate ? <img {...props} src={candidate} onError={handleImgError} /> : failedIdentity === identity ? fallback : loadingFallback}
        </span>
    );
}
