import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";

export const VIDEO_HOVER_DELAY_MS = 350;
export const VIDEO_HOVER_PREVIEW_MS = 3000;
export const VIDEO_HOVER_DEADLINE_MS = 8000;

type CanvasVideoHoverPreviewOptions = {
    resolveSource: () => Promise<string | null> | string | null;
    canStart?: () => boolean;
};

/** 全画布唯一的悬停视频解码器租约清理器，确保同时最多 1 个悬停会话或解码器。 */
let stopCurrentPreview: (() => void) | undefined;

const GESTURE_INTERACTING_SELECTOR = '[data-canvas-viewport-interacting="true"], [data-canvas-node-dragging="true"]';

function prefersReducedMotion(): boolean {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
    try {
        return Boolean(window.matchMedia("(prefers-reduced-motion: reduce)").matches);
    } catch {
        return false;
    }
}

function hasOtherVideoElement(): boolean {
    if (typeof document === "undefined") return true;
    return Boolean(document.querySelector('video:not([data-canvas-hover-preview="true"])'));
}

function hasPlayingAudioElement(): boolean {
    if (typeof document === "undefined") return false;
    return Array.from(document.querySelectorAll("audio")).some((audio) => !audio.paused && !audio.ended);
}

function isCanvasInteracting(container: HTMLElement): boolean {
    if (container.closest(GESTURE_INTERACTING_SELECTOR)) return true;
    if (typeof document !== "undefined" && document.querySelector(GESTURE_INTERACTING_SELECTOR)) return true;
    return false;
}

function canRunHoverPreview(container: HTMLElement, canStart?: () => boolean): boolean {
    if (!container.isConnected) return false;
    if (typeof document === "undefined" || document.hidden) return false;
    if (prefersReducedMotion()) return false;
    if (canStart?.() === false) return false;
    if (isCanvasInteracting(container)) return false;
    // 严格守卫全画布单实例 <video> 解码器红线：主槽位任意 <video> 存在（无论播放或暂停）即抑制悬停预览。
    if (hasOtherVideoElement()) return false;
    if (hasPlayingAudioElement()) return false;
    return true;
}

/** 立即停止当前全画布悬停视频预览并同步硬释放解码器。 */
export function stopCanvasVideoHoverPreview(): void {
    stopCurrentPreview?.();
}

/**
 * 为未激活的视频封面容器绑定 350ms 延迟 / 3s 静音悬停速览。
 * 严格遵循单解码器租约，零进度记忆副作用，任何手势/离屏/主播放介入时同步硬释放解码器。
 */
export function bindCanvasVideoHoverPreview(
    container: HTMLElement,
    options: CanvasVideoHoverPreviewOptions,
): () => void {
    let stop: (() => void) | undefined;

    const handlePointerEnter = (event: PointerEvent) => {
        if (event.pointerType !== "mouse" || event.buttons !== 0) return;
        if (!canRunHoverPreview(container, options.canStart)) return;

        stopCurrentPreview?.();

        let disposed = false;
        let video: HTMLVideoElement | undefined;
        let playbackTimer: ReturnType<typeof setTimeout> | undefined;
        const listeners = new AbortController();

        const viewport =
            container.closest<HTMLElement>("[data-canvas-viewport]")
            || (typeof document !== "undefined" ? document.querySelector<HTMLElement>("[data-canvas-viewport]") : null);

        let intersectionObserver: IntersectionObserver | undefined;
        let mutationObserver: MutationObserver | undefined;

        const cancel = () => {
            if (disposed) return;
            disposed = true;
            clearTimeout(delayTimer);
            clearTimeout(deadlineTimer);
            clearTimeout(playbackTimer);
            listeners.abort();
            mutationObserver?.disconnect();
            intersectionObserver?.disconnect();
            if (video) {
                const target = video;
                video = undefined;
                releaseMediaElementDecoder(target);
                target.remove();
            }
            if (stopCurrentPreview === cancel) stopCurrentPreview = undefined;
            if (stop === cancel) stop = undefined;
        };

        const delayTimer = setTimeout(() => {
            if (disposed || !canRunHoverPreview(container, options.canStart)) {
                cancel();
                return;
            }
            let sourcePromise: Promise<string | null>;
            try {
                sourcePromise = Promise.resolve(options.resolveSource());
            } catch {
                cancel();
                return;
            }
            void sourcePromise
                .then((src) => {
                    if (disposed || !src || !canRunHoverPreview(container, options.canStart)) {
                        cancel();
                        return;
                    }
                    const nextVideo = document.createElement("video");
                    nextVideo.muted = true;
                    nextVideo.defaultMuted = true;
                    nextVideo.playsInline = true;
                    nextVideo.preload = "metadata";
                    nextVideo.dataset.canvasHoverPreview = "true";
                    nextVideo.setAttribute("aria-hidden", "true");
                    nextVideo.style.pointerEvents = "none";
                    nextVideo.style.position = "absolute";
                    nextVideo.style.inset = "0";
                    nextVideo.style.width = "100%";
                    nextVideo.style.height = "100%";
                    nextVideo.style.objectFit = "contain";
                    nextVideo.style.zIndex = "5";
                    nextVideo.className = "pointer-events-none absolute inset-0 size-full bg-black object-contain";

                    nextVideo.addEventListener("ended", cancel, { signal: listeners.signal });
                    nextVideo.addEventListener("error", cancel, { signal: listeners.signal });
                    nextVideo.addEventListener(
                        "timeupdate",
                        () => {
                            if (nextVideo.currentTime >= VIDEO_HOVER_PREVIEW_MS / 1000) cancel();
                        },
                        { signal: listeners.signal },
                    );
                    nextVideo.addEventListener(
                        "playing",
                        () => {
                            if (!playbackTimer) playbackTimer = setTimeout(cancel, VIDEO_HOVER_PREVIEW_MS);
                        },
                        { signal: listeners.signal },
                    );

                    video = nextVideo;
                    nextVideo.src = src;
                    container.appendChild(nextVideo);

                    const playPromise = typeof nextVideo.play === "function" ? nextVideo.play() : undefined;
                    if (playPromise && typeof playPromise.catch === "function") {
                        void playPromise.catch(() => cancel());
                    }
                })
                .catch(() => cancel());
        }, VIDEO_HOVER_DELAY_MS);

        const deadlineTimer = setTimeout(cancel, VIDEO_HOVER_DEADLINE_MS);

        stop = cancel;
        stopCurrentPreview = cancel;

        if (typeof IntersectionObserver === "function") {
            intersectionObserver = new IntersectionObserver((entries) => {
                if (entries.some((entry) => !entry.isIntersecting)) cancel();
            });
            intersectionObserver.observe(container);
        }

        if (viewport && typeof MutationObserver === "function") {
            mutationObserver = new MutationObserver(() => {
                if (
                    viewport.getAttribute("data-canvas-viewport-interacting") === "true"
                    || viewport.getAttribute("data-canvas-node-dragging") === "true"
                ) {
                    cancel();
                }
            });
            mutationObserver.observe(viewport, {
                attributes: true,
                attributeFilter: ["data-canvas-viewport-interacting", "data-canvas-node-dragging"],
            });
        }

        if (typeof window !== "undefined") {
            for (const type of ["pointerdown", "wheel", "keydown", "blur"] as const) {
                window.addEventListener(type, cancel, { capture: true, passive: true, signal: listeners.signal });
            }
        }
        if (typeof document !== "undefined") {
            document.addEventListener("visibilitychange", cancel, { signal: listeners.signal });
            document.addEventListener(
                "play",
                (playEvent) => {
                    if (playEvent.target !== video) cancel();
                },
                { capture: true, signal: listeners.signal },
            );
        }
    };

    const handlePointerLeave = () => {
        stop?.();
    };

    container.addEventListener("pointerenter", handlePointerEnter);
    container.addEventListener("pointerleave", handlePointerLeave);
    container.addEventListener("pointercancel", handlePointerLeave);

    return () => {
        handlePointerLeave();
        container.removeEventListener("pointerenter", handlePointerEnter);
        container.removeEventListener("pointerleave", handlePointerLeave);
        container.removeEventListener("pointercancel", handlePointerLeave);
    };
}
