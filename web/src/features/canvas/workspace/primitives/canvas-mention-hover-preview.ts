import { canvasThemes, CANVAS_GLASS_BACKDROP_CLASS } from "@/shared/lib/canvas-theme";
import { stripLeadingAt } from "@/features/canvas/lib/canvas-prompt-tokens";

/** 首次悬停冷启动延迟（毫秒），避免鼠标划过输入框时闪烁。 */
const HOVER_PREVIEW_DELAY_MS = 180;
/** 相邻胶囊快速扫过热切换窗口（毫秒），窗口内切到下一个胶囊即时展示无需重等延迟。 */
const HOVER_PREVIEW_WARM_WINDOW_MS = 400;

type CanvasThemeTokens = (typeof canvasThemes)[keyof typeof canvasThemes];

type ReferenceChipHoverPreviewKind = "image" | "video" | "audio" | "text";

type ScheduleReferenceChipHoverPreviewInput = {
    anchor: HTMLElement;
    getPreviewUrl?: () => string;
    textPreview?: string;
    kind?: ReferenceChipHoverPreviewKind;
    label: string;
    subtitle?: string;
    theme: CanvasThemeTokens;
};

type DismissReferenceChipHoverPreviewOptions = {
    /** 标记该锚点已被点击/交互抑制，在指针离开前不再重弹。 */
    suppressAnchor?: boolean;
    /** 显式清空热切换窗口（交互关闭/滚动/卸载时使用）。 */
    resetWarm?: boolean;
};

type HoverPreviewState = {
    anchor: HTMLElement | null;
    timer: number | null;
    overlay: HTMLDivElement | null;
    image: HTMLImageElement | null;
    detachListeners: (() => void) | null;
    observer: MutationObserver | null;
    lastShownAt: number;
    suppressedAnchor: HTMLElement | null;
};

const hoverPreviewState: HoverPreviewState = {
    anchor: null,
    timer: null,
    overlay: null,
    image: null,
    detachListeners: null,
    observer: null,
    lastShownAt: 0,
    suppressedAnchor: null,
};

function clamp(value: number, min: number, max: number) {
    return Math.min(Math.max(value, min), Math.max(min, max));
}

function formatHoverCaption(displayLabel: string, rawTitle?: string) {
    const subtitle = rawTitle?.trim() || "";
    if (!subtitle) return displayLabel;
    const bareLabel = stripLeadingAt(displayLabel);
    if (!bareLabel || subtitle === bareLabel || subtitle === displayLabel) return displayLabel;
    if (subtitle.startsWith(bareLabel)) return `${displayLabel}${subtitle.slice(bareLabel.length)}`;
    return `${displayLabel} · ${subtitle}`;
}

function cleanupOverlayAndObservers() {
    if (hoverPreviewState.timer !== null) {
        window.clearTimeout(hoverPreviewState.timer);
        hoverPreviewState.timer = null;
    }
    if (hoverPreviewState.observer) {
        hoverPreviewState.observer.disconnect();
        hoverPreviewState.observer = null;
    }
    if (hoverPreviewState.overlay) {
        hoverPreviewState.overlay.remove();
        hoverPreviewState.overlay = null;
    }
    if (hoverPreviewState.detachListeners) {
        hoverPreviewState.detachListeners();
        hoverPreviewState.detachListeners = null;
    }
    hoverPreviewState.image = null;
    hoverPreviewState.anchor = null;
}

/**
 * 立即销毁芯片悬停实时预览浮层与全局监听，杜绝弹窗滚动、DOM 重绘或卸载后遗留孤儿 DOM。
 * - 传入 `onlyAnchor` 时视为锚点自身离开或交互：若浮层刚处于展示态且未要求 `resetWarm`，保留 400ms 热切换窗口；
 * - 无参调用时作为全局硬重置，同时清空热切换窗口与锚点抑制态。
 */
export function dismissReferenceChipHoverPreview(
    onlyAnchor?: HTMLElement,
    options?: DismissReferenceChipHoverPreviewOptions,
) {
    if (onlyAnchor) {
        if (options?.suppressAnchor) {
            hoverPreviewState.suppressedAnchor = onlyAnchor;
        } else if (hoverPreviewState.suppressedAnchor === onlyAnchor) {
            hoverPreviewState.suppressedAnchor = null;
        }
    } else {
        hoverPreviewState.suppressedAnchor = null;
    }

    if (onlyAnchor && hoverPreviewState.anchor && hoverPreviewState.anchor !== onlyAnchor) {
        if (options?.resetWarm) hoverPreviewState.lastShownAt = 0;
        return;
    }

    const wasVisible = Boolean(hoverPreviewState.overlay);
    cleanupOverlayAndObservers();

    if (options?.resetWarm || !onlyAnchor) {
        hoverPreviewState.lastShownAt = 0;
    } else if (wasVisible) {
        hoverPreviewState.lastShownAt = Date.now();
    }
}

/**
 * 调度 `@引用` 胶囊悬停实时缩略图/文本预览卡：
 * - 首次冷启动延迟 180ms，热切换窗口（400ms）内移入相邻胶囊 0ms 即时切换；
 * - 展示期间通过 `MutationObserver` 监听锚点是否脱离 DOM，一旦卸载立即自动清理；
 * - 响应滚动、滚轮、按键、窗口缩放/失焦自动收起，严防孤儿浮层残留。
 */
export function scheduleReferenceChipHoverPreview({
    anchor,
    getPreviewUrl,
    textPreview,
    kind,
    label,
    subtitle,
    theme,
}: ScheduleReferenceChipHoverPreviewInput) {
    if (hoverPreviewState.suppressedAnchor === anchor) return;

    const initialUrl = getPreviewUrl?.().trim() || "";
    const normalizedText = textPreview?.trim() || "";
    if (!initialUrl && !normalizedText) return;

    const now = Date.now();
    const isWarmSwitch = Boolean(hoverPreviewState.overlay)
        || (hoverPreviewState.lastShownAt > 0 && now - hoverPreviewState.lastShownAt <= HOVER_PREVIEW_WARM_WINDOW_MS);

    cleanupOverlayAndObservers();
    hoverPreviewState.anchor = anchor;

    const dismissHard = () => dismissReferenceChipHoverPreview(undefined, { resetWarm: true });
    window.addEventListener("scroll", dismissHard, { capture: true, passive: true });
    window.addEventListener("wheel", dismissHard, { capture: true, passive: true });
    window.addEventListener("resize", dismissHard);
    window.addEventListener("blur", dismissHard);
    window.addEventListener("keydown", dismissHard);
    hoverPreviewState.detachListeners = () => {
        window.removeEventListener("scroll", dismissHard, true);
        window.removeEventListener("wheel", dismissHard, true);
        window.removeEventListener("resize", dismissHard);
        window.removeEventListener("blur", dismissHard);
        window.removeEventListener("keydown", dismissHard);
    };

    const mountOverlay = () => {
        hoverPreviewState.timer = null;
        if (hoverPreviewState.anchor !== anchor || !anchor.isConnected) {
            dismissHard();
            return;
        }
        const previewUrl = getPreviewUrl?.().trim() || "";
        if (!previewUrl && !normalizedText) {
            dismissHard();
            return;
        }

        const overlay = document.createElement("div");
        overlay.dataset.canvasRefHoverPreview = "true";
        if (kind) overlay.dataset.canvasRefHoverKind = kind;
        overlay.setAttribute("role", "tooltip");
        overlay.className = `pointer-events-none fixed z-[1400] flex flex-col gap-1.5 rounded-xl border p-2 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`;
        overlay.style.background = theme.toolbar.glass;
        overlay.style.borderColor = theme.toolbar.glassBorder;
        overlay.style.color = theme.node.text;

        let img: HTMLImageElement | null = null;
        if (previewUrl) {
            const mediaBox = document.createElement("div");
            mediaBox.className = "relative flex items-center justify-center overflow-hidden rounded-lg bg-black/15";

            img = document.createElement("img");
            img.src = previewUrl;
            img.alt = subtitle || label;
            img.draggable = false;
            img.className = "block max-h-[180px] max-w-[220px] rounded-lg object-contain";
            img.addEventListener("error", () => {
                dismissReferenceChipHoverPreview(anchor, { resetWarm: true });
            });
            mediaBox.appendChild(img);

            if (kind === "video") {
                const badge = document.createElement("span");
                badge.className = "absolute right-1.5 top-1.5 rounded bg-black/70 px-1.5 py-0.5 text-[10px] font-medium leading-none text-white";
                badge.textContent = "视频封面";
                mediaBox.appendChild(badge);
            }

            overlay.appendChild(mediaBox);
        } else if (normalizedText) {
            overlay.classList.add("w-[224px]");
            const excerpt = document.createElement("div");
            excerpt.dataset.canvasRefHoverText = "true";
            excerpt.className = "line-clamp-4 whitespace-pre-wrap break-words rounded-lg bg-black/5 px-2 py-1.5 text-[11px] leading-4 opacity-85 dark:bg-white/5";
            excerpt.textContent = normalizedText.length > 220 ? `${normalizedText.slice(0, 220)}…` : normalizedText;
            overlay.appendChild(excerpt);
        }

        const caption = document.createElement("div");
        caption.className = "max-w-[220px] truncate px-0.5 text-[11px] font-medium leading-tight";
        caption.textContent = formatHoverCaption(label, subtitle);
        overlay.appendChild(caption);

        document.body.appendChild(overlay);
        hoverPreviewState.overlay = overlay;
        hoverPreviewState.image = img;
        hoverPreviewState.lastShownAt = Date.now();

        const positionOverlay = () => {
            if (!anchor.isConnected || !overlay.isConnected) return;
            const rect = anchor.getBoundingClientRect();
            const overlayRect = overlay.getBoundingClientRect();
            const width = overlayRect.width || 220;
            const height = overlayRect.height || (previewUrl ? 212 : 120);
            const gap = 8;
            const left = clamp(rect.left + rect.width / 2 - width / 2, 8, window.innerWidth - width - 8);
            const showAbove = rect.top - gap - height >= 8 || rect.bottom + gap + height > window.innerHeight;
            const top = clamp(showAbove ? rect.top - gap - height : rect.bottom + gap, 8, window.innerHeight - height - 8);
            overlay.style.left = `${left}px`;
            overlay.style.top = `${top}px`;
        };
        img?.addEventListener("load", positionOverlay);
        positionOverlay();

        if (typeof MutationObserver !== "undefined" && document.body) {
            const observer = new MutationObserver(() => {
                if (hoverPreviewState.anchor && !hoverPreviewState.anchor.isConnected) {
                    dismissHard();
                }
            });
            observer.observe(document.body, { childList: true, subtree: true });
            hoverPreviewState.observer = observer;
        }
    };

    if (isWarmSwitch) {
        mountOverlay();
        return;
    }

    hoverPreviewState.timer = window.setTimeout(mountOverlay, HOVER_PREVIEW_DELAY_MS);
}

/** 异步解析签名 URL 或视频首帧完成后，若对应胶囊预览卡处于激活状态则原地刷新图片。 */
export function updateHoverPreviewImageIfActive(anchor: HTMLElement, url: string) {
    if (hoverPreviewState.anchor === anchor && hoverPreviewState.image && url) {
        hoverPreviewState.image.src = url;
    }
}
