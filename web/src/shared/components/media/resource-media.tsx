import {
    useCallback,
    useLayoutEffect,
    useRef,
    useState,
    type ComponentPropsWithRef,
    type ImgHTMLAttributes,
    type Ref,
    type SyntheticEvent,
} from "react";

import { useResourceAccessUrl } from "@/shared/hooks/use-resource-access-url";
import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";
import type { ResourceAccessVariant } from "@/shared/api/resources";

type ResourceMediaSourceProps = {
    storageKey?: string | null;
    src?: string;
    variant?: ResourceAccessVariant;
    /** 解析签名直链期间是否先使用 fallback src；传入 false 时等待直链就绪后再加载，避免重复拉流。 */
    fallbackWhileLoading?: boolean;
};

type ManagedMediaLifecycleProps<T extends HTMLMediaElement> = {
    /** 附加重置令牌（例如节点/源标识变更、CORS 降级或手动重试时，强制释放旧解码器并重新挂载 src）。 */
    resetToken?: string;
    /** 写入 src 前同步回调（例如恢复节点历史播放进度基准）。 */
    onAttach?: (media: T, src: string) => void;
    /** 硬释放解码器前同步回调（例如在清空 src 前保存 currentTime）。 */
    onBeforeRelease?: (media: T) => void;
};

const VIDEO_THUMBNAIL_MAX_EDGE = 480;

function assignRef<T>(ref: Ref<T> | undefined, value: T | null) {
    if (typeof ref === "function") return ref(value);
    if (ref && "current" in ref) ref.current = value;
}

/**
 * 托管 HTMLMediaElement 的 src 生命周期（全仓唯一权威实现）：
 * - 通过 state 追踪真实 DOM 挂载，同时兼容同步挂载、条件渲染与 Modal Portal 延迟挂载；
 * - 在 useLayoutEffect 内对称写入 src 与调用 releaseMediaElementDecoder，彻底免疫 React StrictMode 双挂载及异步切源/续期误删 src；
 * - 切源、清空或组件卸载时统一硬释放硬件解码器槽位，防止浏览器解码器泄漏。
 */
function useManagedMediaSource<T extends HTMLMediaElement>(
    resolved: string,
    forwardedRef?: Ref<T>,
    options: ManagedMediaLifecycleProps<T> = {},
) {
    const { resetToken, onAttach, onBeforeRelease } = options;
    const [mediaElement, setMediaElement] = useState<T | null>(null);
    const callbacksRef = useRef({ onAttach, onBeforeRelease });

    useLayoutEffect(() => {
        callbacksRef.current = { onAttach, onBeforeRelease };
    });

    const setMediaRef = useCallback(
        (node: T | null) => {
            setMediaElement((prev) => (prev === node ? prev : node));
            return assignRef(forwardedRef, node);
        },
        [forwardedRef],
    );

    useLayoutEffect(() => {
        if (!mediaElement || !resolved) return;
        callbacksRef.current.onAttach?.(mediaElement, resolved);
        mediaElement.setAttribute("src", resolved);
        return () => {
            callbacksRef.current.onBeforeRelease?.(mediaElement);
            releaseMediaElementDecoder(mediaElement);
        };
    }, [mediaElement, resolved, resetToken]);

    return setMediaRef;
}

function isSameOriginOrLocalUrl(url: string) {
    const trimmed = url.trim();
    if (!trimmed) return true;
    if (trimmed.startsWith("/") || trimmed.startsWith("blob:") || trimmed.startsWith("data:")) return true;
    if (typeof window === "undefined") return false;
    try {
        return new URL(trimmed, window.location.origin).origin === window.location.origin;
    } catch {
        return false;
    }
}

/** 将已就绪的视频首帧绘制为轻量静态缩略图，供截帧后立即卸载 `<video>` 释放解码器。 */
function captureVideoFirstFrame(video: HTMLVideoElement): string | null {
    const width = video.videoWidth;
    const height = video.videoHeight;
    if (!width || !height) return null;
    try {
        const scale = Math.min(1, VIDEO_THUMBNAIL_MAX_EDGE / Math.max(width, height));
        const canvas = document.createElement("canvas");
        canvas.width = Math.max(1, Math.round(width * scale));
        canvas.height = Math.max(1, Math.round(height * scale));
        const context = canvas.getContext("2d");
        if (!context) return null;
        context.drawImage(video, 0, 0, canvas.width, canvas.height);
        const dataUrl = canvas.toDataURL("image/jpeg", 0.78);
        return dataUrl && dataUrl !== "data:," ? dataUrl : null;
    } catch {
        return null;
    }
}

/** `<img>` 包装：资源引用优先解析对象存储签名直链，失败时回退同源地址。 */
export function ResourceImage({ storageKey, src = "", variant = "original", ...props }: Omit<ImgHTMLAttributes<HTMLImageElement>, "src"> & ResourceMediaSourceProps) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant });
    return <img {...props} src={resolved || undefined} />;
}

/**
 * `<video>` 唯一权威组件：资源引用优先解析对象存储签名直链，默认使用 playback 变体，对称托管 src 并在切源/卸载时硬释放解码器。
 * 当调用方未提供自定义 `onBeforeRelease` 且传入非空 `storageKey` 时，内置轻量同资源续期记忆：
 * 签名 URL 刷新导致重载前自动记录 `currentTime` 与播放态，新直链 `loadedmetadata` 后自动恢复，避免工作台/素材抽屉重置进度。
 */
export function ResourceVideo({
    storageKey,
    src = "",
    variant = "playback",
    fallbackWhileLoading,
    resetToken,
    onAttach,
    onBeforeRelease,
    ref,
    ...props
}: Omit<ComponentPropsWithRef<"video">, "src"> & ResourceMediaSourceProps & ManagedMediaLifecycleProps<HTMLVideoElement>) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant, fallbackWhileLoading });
    const normalizedStorageKey = storageKey?.trim() || "";
    const resumeSnapshotRef = useRef<{ storageKey: string; currentTime: number; shouldPlay: boolean } | null>(null);
    const resumeCleanupRef = useRef<(() => void) | null>(null);

    const clearPendingResume = useCallback(() => {
        resumeCleanupRef.current?.();
        resumeCleanupRef.current = null;
    }, []);

    useLayoutEffect(() => clearPendingResume, [clearPendingResume]);

    const handleAttach = useCallback(
        (media: HTMLVideoElement, nextSrc: string) => {
            onAttach?.(media, nextSrc);
            clearPendingResume();
            if (onBeforeRelease) return;
            const snapshot = resumeSnapshotRef.current;
            resumeSnapshotRef.current = null;
            if (!snapshot || !normalizedStorageKey || snapshot.storageKey !== normalizedStorageKey) return;

            const restorePlayback = () => {
                clearPendingResume();
                if (snapshot.currentTime > 0) {
                    const maxTime = Number.isFinite(media.duration) && media.duration > 0 ? Math.max(0, media.duration - 0.05) : snapshot.currentTime;
                    try {
                        media.currentTime = Math.min(snapshot.currentTime, maxTime);
                    } catch {
                        // 忽略元数据尚未完全就绪时的 seek 异常
                    }
                }
                if (snapshot.shouldPlay) {
                    const playResult = media.play?.();
                    if (playResult && typeof playResult.catch === "function") {
                        void playResult.catch(() => undefined);
                    }
                }
            };
            media.addEventListener("loadedmetadata", restorePlayback, { once: true });
            resumeCleanupRef.current = () => media.removeEventListener("loadedmetadata", restorePlayback);
        },
        [clearPendingResume, normalizedStorageKey, onAttach, onBeforeRelease],
    );

    const handleBeforeRelease = useCallback(
        (media: HTMLVideoElement) => {
            clearPendingResume();
            if (onBeforeRelease) {
                onBeforeRelease(media);
                return;
            }
            if (!normalizedStorageKey) {
                resumeSnapshotRef.current = null;
                return;
            }
            const currentTime = Number.isFinite(media.currentTime) && media.currentTime > 0 ? media.currentTime : 0;
            const shouldPlay = !media.paused && !media.ended;
            resumeSnapshotRef.current =
                currentTime > 0 || shouldPlay ? { storageKey: normalizedStorageKey, currentTime, shouldPlay } : null;
        },
        [clearPendingResume, normalizedStorageKey, onBeforeRelease],
    );

    const setMediaRef = useManagedMediaSource(resolved, ref, {
        resetToken,
        onAttach: handleAttach,
        onBeforeRelease: handleBeforeRelease,
    });
    return <video {...props} ref={setMediaRef} />;
}

/** `<audio>` 唯一权威组件：资源引用优先解析对象存储签名直链，对称托管 src 并在切源/卸载时硬释放解码器。 */
export function ResourceAudio({
    storageKey,
    src = "",
    variant = "original",
    fallbackWhileLoading,
    resetToken,
    onAttach,
    onBeforeRelease,
    ref,
    ...props
}: Omit<ComponentPropsWithRef<"audio">, "src"> & ResourceMediaSourceProps & ManagedMediaLifecycleProps<HTMLAudioElement>) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant, fallbackWhileLoading });
    const setMediaRef = useManagedMediaSource(resolved, ref, { resetToken, onAttach, onBeforeRelease });
    return <audio {...props} ref={setMediaRef} />;
}

type ResourceVideoThumbnailProps = ResourceMediaSourceProps & {
    alt: string;
    className?: string;
    onLoad?: () => void;
    onError?: () => void;
};

/**
 * 轻量视频静态缩略图组件：
 * 首帧就绪后绘制到 `<canvas>` 转为静态 `<img>` 并立即硬释放 `<video>` 解码器，
 * 避免素材库/参考条同时常驻多路硬件解码器；若跨域未开 CORS 则自动降级单预览并在卸载时硬释放。
 */
export function ResourceVideoThumbnail({
    storageKey,
    src = "",
    variant = "playback",
    alt,
    className = "",
    onLoad,
    onError,
}: ResourceVideoThumbnailProps) {
    const resolved = useResourceAccessUrl(storageKey, src, { variant });
    const [captured, setCaptured] = useState<{ src: string; dataUrl: string } | null>(null);
    const [corsFallbackSrc, setCorsFallbackSrc] = useState("");
    const loadedSrcRef = useRef("");

    const activeCapturedUrl = captured?.src === resolved ? captured.dataUrl : "";
    const useAnonymousCors = Boolean(resolved && !isSameOriginOrLocalUrl(resolved) && corsFallbackSrc !== resolved);
    const setVideoRef = useManagedMediaSource<HTMLVideoElement>(
        activeCapturedUrl ? "" : resolved,
        undefined,
        { resetToken: useAnonymousCors ? "cors" : "plain" },
    );

    const notifyLoadedOnce = () => {
        if (!resolved || loadedSrcRef.current === resolved) return;
        loadedSrcRef.current = resolved;
        onLoad?.();
    };

    const tryCaptureFrame = (event: SyntheticEvent<HTMLVideoElement>) => {
        const video = event.currentTarget;
        const frameUrl = captureVideoFirstFrame(video);
        if (frameUrl) {
            releaseMediaElementDecoder(video);
            setCaptured({ src: resolved, dataUrl: frameUrl });
        }
        notifyLoadedOnce();
    };

    if (activeCapturedUrl) {
        return <img src={activeCapturedUrl} alt={alt} className={className} />;
    }

    return (
        <video
            ref={setVideoRef}
            aria-label={alt}
            muted
            playsInline
            preload="metadata"
            crossOrigin={useAnonymousCors ? "anonymous" : undefined}
            className={className}
            onLoadedMetadata={(event) => {
                const video = event.currentTarget;
                if (video.currentTime === 0 && Number.isFinite(video.duration) && video.duration > 0) {
                    video.currentTime = Math.min(0.001, video.duration);
                }
            }}
            onLoadedData={tryCaptureFrame}
            onSeeked={tryCaptureFrame}
            onError={(event) => {
                if (useAnonymousCors) {
                    releaseMediaElementDecoder(event.currentTarget);
                    setCorsFallbackSrc(resolved);
                    return;
                }
                onError?.();
            }}
        />
    );
}
