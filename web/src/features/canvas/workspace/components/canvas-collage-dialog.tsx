import { useEffect, useMemo, useRef, useState } from "react";
import { Grid2x2, Loader2, X } from "lucide-react";

import { requestDisplayResourceAccess } from "@/shared/api/resource-access";
import { resourceIdFromStorageKey, resourceStorageKey } from "@/shared/api/resources";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassPanelSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { getProxyUrl } from "@/shared/media/image-storage";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export type CanvasCollageImageItem = {
    id: string;
    title: string;
    src: string;
    storageKey?: string;
    width?: number;
    height?: number;
};

type CanvasCollageDialogProps = {
    open: boolean;
    items: CanvasCollageImageItem[];
    onClose: () => void;
    onConfirmCollage: (blob: Blob, width: number, height: number) => void | Promise<void>;
    onSubmittingChange?: (submitting: boolean) => void;
};

type CollageColumns = 2 | 3 | 4;
type CollageBackground = "white" | "black" | "transparent";
type CollageAspectRatio = "auto" | "1:1" | "16:9" | "4:3" | "3:4" | "9:16";

const ASPECT_OPTIONS: Array<{ value: CollageAspectRatio; label: string; ratio?: number }> = [
    { value: "auto", label: "自适应" },
    { value: "1:1", label: "1:1", ratio: 1 },
    { value: "16:9", label: "16:9", ratio: 16 / 9 },
    { value: "4:3", label: "4:3", ratio: 4 / 3 },
    { value: "3:4", label: "3:4", ratio: 3 / 4 },
    { value: "9:16", label: "9:16", ratio: 9 / 16 },
];

const BACKGROUND_OPTIONS: Array<{ value: CollageBackground; label: string; fill?: string }> = [
    { value: "white", label: "白色", fill: "#ffffff" },
    { value: "black", label: "黑色", fill: "#09090b" },
    { value: "transparent", label: "透明" },
];

const EXPORT_BASE_WIDTH = 1600;
const PREVIEW_BASE_WIDTH = 720;

function isLocalUrl(url: string): boolean {
    return url.startsWith("data:") || url.startsWith("blob:");
}

async function resolveItemUrl(item: CanvasCollageImageItem): Promise<string> {
    const resourceId = resourceIdFromStorageKey(item.storageKey?.trim() || "");
    if (resourceId) {
        try {
            const access = await requestDisplayResourceAccess(resourceStorageKey(resourceId), "original", "display");
            if (access.url) return access.url;
        } catch {
            // 回退原 src
        }
    }
    return item.src;
}

function loadImage(url: string): Promise<HTMLImageElement> {
    return new Promise((resolve, reject) => {
        const img = new Image();
        if (!isLocalUrl(url)) {
            img.crossOrigin = "anonymous";
        }
        img.onload = () => resolve(img);
        img.onerror = () => reject(new Error(`加载图片失败：${url}`));
        img.src = isLocalUrl(url) ? url : getProxyUrl(url);
    });
}

function computeCollageDimensions(
    count: number,
    columns: CollageColumns,
    gap: number,
    aspectRatio: CollageAspectRatio,
    baseWidth: number,
): { width: number; height: number; rows: number; cellWidth: number; cellHeight: number } {
    const rows = Math.max(1, Math.ceil(count / columns));
    const width = baseWidth;
    const cellWidth = (width - gap * (columns + 1)) / columns;
    const aspectSpec = ASPECT_OPTIONS.find((item) => item.value === aspectRatio);

    if (aspectSpec?.ratio) {
        const height = Math.max(120, Math.round(width / aspectSpec.ratio));
        const cellHeight = Math.max(32, (height - gap * (rows + 1)) / rows);
        return { width, height, rows, cellWidth, cellHeight };
    }

    const cellHeight = cellWidth;
    const height = Math.max(120, Math.round(rows * cellHeight + gap * (rows + 1)));
    return { width, height, rows, cellWidth, cellHeight };
}

function drawCoverImage(
    ctx: CanvasRenderingContext2D,
    image: HTMLImageElement,
    dx: number,
    dy: number,
    dw: number,
    dh: number,
) {
    const sw = image.naturalWidth || image.width;
    const sh = image.naturalHeight || image.height;
    if (!sw || !sh || dw <= 0 || dh <= 0) return;

    const targetRatio = dw / dh;
    const sourceRatio = sw / sh;

    let sx = 0;
    let sy = 0;
    let cropW = sw;
    let cropH = sh;

    if (sourceRatio > targetRatio) {
        cropW = sh * targetRatio;
        sx = (sw - cropW) / 2;
    } else if (sourceRatio < targetRatio) {
        cropH = sw / targetRatio;
        sy = (sh - cropH) / 2;
    }

    ctx.drawImage(image, sx, sy, cropW, cropH, dx, dy, dw, dh);
}

function renderCollageToCanvas(
    canvas: HTMLCanvasElement,
    images: HTMLImageElement[],
    columns: CollageColumns,
    gap: number,
    background: CollageBackground,
    aspectRatio: CollageAspectRatio,
    baseWidth: number,
): { width: number; height: number } {
    const dims = computeCollageDimensions(images.length, columns, gap, aspectRatio, baseWidth);
    canvas.width = dims.width;
    canvas.height = dims.height;

    const ctx = canvas.getContext("2d");
    if (!ctx) throw new Error("无法创建拼图画布上下文");

    ctx.clearRect(0, 0, dims.width, dims.height);
    const bgFill = BACKGROUND_OPTIONS.find((item) => item.value === background)?.fill;
    if (bgFill) {
        ctx.fillStyle = bgFill;
        ctx.fillRect(0, 0, dims.width, dims.height);
    }

    images.forEach((image, index) => {
        const row = Math.floor(index / columns);
        const col = index % columns;
        const x = gap + col * (dims.cellWidth + gap);
        const y = gap + row * (dims.cellHeight + gap);
        drawCoverImage(ctx, image, x, y, dims.cellWidth, dims.cellHeight);
    });

    return { width: dims.width, height: dims.height };
}

/**
 * 跨节点多图拼图弹窗：
 * 支持列数（2/3/4 列）、间距（0–32px）、背景色（白/黑/透明）与输出比例，
 * 离屏 Canvas 实时预览并合成 PNG Blob 创建新图片节点。
 */
export function CanvasCollageDialog({ open, items, onClose, onConfirmCollage, onSubmittingChange }: CanvasCollageDialogProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];

    const defaultColumns: CollageColumns = items.length === 3 ? 3 : 2;
    const [columns, setColumns] = useState<CollageColumns>(defaultColumns);
    const [gap, setGap] = useState(12);
    const [background, setBackground] = useState<CollageBackground>("white");
    const [aspectRatio, setAspectRatio] = useState<CollageAspectRatio>("auto");
    const [loadedImages, setLoadedImages] = useState<HTMLImageElement[]>([]);
    const [loadingImages, setLoadingImages] = useState(false);
    const [submitting, setSubmitting] = useState(false);
    const [errorMsg, setErrorMsg] = useState<string | null>(null);
    const previewCanvasRef = useRef<HTMLCanvasElement>(null);

    useEffect(() => {
        onSubmittingChange?.(submitting);
        return () => {
            if (submitting) onSubmittingChange?.(false);
        };
    }, [onSubmittingChange, submitting]);

    useEffect(() => {
        if (!open) return;
        setColumns(items.length === 3 ? 3 : items.length >= 6 ? 3 : 2);
        setErrorMsg(null);
    }, [open, items.length]);

    // 有效图片数跌破 2 张时主动通知调用方关闭受控态，杜绝隐藏后遗留 open=true 导致后续僵尸重弹。
    useEffect(() => {
        if (open && items.length < 2) {
            onClose();
        }
    }, [items.length, onClose, open]);

    // 弹窗打开期间监听 Escape 关闭，并在捕获阶段拦截避免穿透到画布快捷键。
    useEffect(() => {
        if (!open || items.length < 2) return;
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopPropagation();
            if (!submitting) onClose();
        };
        window.addEventListener("keydown", handleKeyDown, true);
        return () => window.removeEventListener("keydown", handleKeyDown, true);
    }, [items.length, onClose, open, submitting]);

    useEffect(() => {
        if (!open || items.length < 2) return;
        let cancelled = false;
        setLoadingImages(true);
        setErrorMsg(null);

        void (async () => {
            try {
                const resolvedUrls = await Promise.all(items.map(resolveItemUrl));
                const images = await Promise.all(resolvedUrls.map(loadImage));
                if (!cancelled) {
                    setLoadedImages(images);
                }
            } catch (err) {
                if (!cancelled) {
                    setLoadedImages([]);
                    setErrorMsg(err instanceof Error ? err.message : "图片加载失败");
                }
            } finally {
                if (!cancelled) setLoadingImages(false);
            }
        })();

        return () => {
            cancelled = true;
        };
    }, [open, items]);

    const exportDims = useMemo(
        () => computeCollageDimensions(Math.max(items.length, 1), columns, gap, aspectRatio, EXPORT_BASE_WIDTH),
        [aspectRatio, columns, gap, items.length],
    );

    useEffect(() => {
        if (!open || loadedImages.length === 0 || !previewCanvasRef.current) return;
        const scaledGap = Math.round((gap * PREVIEW_BASE_WIDTH) / EXPORT_BASE_WIDTH);
        try {
            renderCollageToCanvas(previewCanvasRef.current, loadedImages, columns, scaledGap, background, aspectRatio, PREVIEW_BASE_WIDTH);
        } catch (err) {
            setErrorMsg(err instanceof Error ? err.message : "生成预览失败");
        }
    }, [aspectRatio, background, columns, gap, loadedImages, open]);

    if (!open || items.length < 2) return null;

    const handleConfirm = async () => {
        if (loadedImages.length === 0 || submitting) return;
        setSubmitting(true);
        setErrorMsg(null);
        try {
            const offscreen = document.createElement("canvas");
            const { width, height } = renderCollageToCanvas(offscreen, loadedImages, columns, gap, background, aspectRatio, EXPORT_BASE_WIDTH);
            const blob = await new Promise<Blob>((resolve, reject) => {
                offscreen.toBlob((result) => {
                    if (!result) reject(new Error("拼图 PNG 合成失败"));
                    else resolve(result);
                }, "image/png");
            });
            await onConfirmCollage(blob, width, height);
            onClose();
        } catch (err) {
            setErrorMsg(err instanceof Error ? err.message : "拼图合成失败");
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <div
            className="fixed inset-0 z-50 flex items-center justify-center p-4 backdrop-blur-xs"
            style={{
                background: colorTheme === "dark"
                    ? `color-mix(in srgb, ${theme.canvas.background} 76%, transparent)`
                    : `color-mix(in srgb, ${theme.node.text} 36%, transparent)`,
            }}
            data-canvas-no-zoom
            onMouseDown={(event) => {
                if (event.target === event.currentTarget && !submitting) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-label="多图拼图"
                className={`flex max-h-[88vh] w-full max-w-4xl flex-col overflow-hidden rounded-2xl border ${CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...canvasGlassPanelSurface(colorTheme),
                    background: theme.toolbar.panel,
                    borderColor: theme.toolbar.border,
                }}
            >
                <div className="flex items-center justify-between border-b px-4 py-3" style={{ borderColor: theme.toolbar.border }}>
                    <div className="flex items-center gap-2">
                        <Grid2x2 className="size-4" style={{ color: theme.node.muted }} />
                        <h2 className="text-sm font-semibold" style={{ color: theme.node.text }}>
                            多图拼图（{items.length} 张）
                        </h2>
                        <span className="text-xs" style={{ color: theme.node.muted }}>
                            输出 {exportDims.width} × {exportDims.height} px
                        </span>
                    </div>
                    <button
                        type="button"
                        aria-label="关闭拼图弹窗"
                        disabled={submitting}
                        onClick={onClose}
                        className="grid size-8 place-items-center rounded-lg transition-opacity hover:opacity-75 disabled:opacity-40"
                        style={{ color: theme.node.muted }}
                    >
                        <X className="size-4" />
                    </button>
                </div>

                <div className="grid min-h-0 flex-1 grid-cols-1 overflow-hidden md:grid-cols-[1fr_260px]">
                    <div
                        className="flex min-h-64 items-center justify-center overflow-auto p-5"
                        style={{
                            background:
                                background === "transparent"
                                    ? `repeating-conic-gradient(${theme.node.stroke} 0% 25%, ${theme.node.fill} 0% 50%) 50% / 16px 16px`
                                    : theme.node.fill,
                        }}
                    >
                        {loadingImages ? (
                            <div className="flex items-center gap-2 text-xs" style={{ color: theme.node.muted }}>
                                <Loader2 className="size-4 animate-spin" />
                                正在加载图片...
                            </div>
                        ) : loadedImages.length > 0 ? (
                            <canvas
                                ref={previewCanvasRef}
                                className="max-h-[58vh] max-w-full rounded-lg shadow-md"
                            />
                        ) : (
                            <div className="text-xs" style={{ color: theme.node.muted }}>
                                暂无可用预览
                            </div>
                        )}
                    </div>

                    <div className="flex flex-col gap-4 overflow-y-auto border-t p-4 md:border-l md:border-t-0" style={{ borderColor: theme.toolbar.border }}>
                        <div>
                            <div className="mb-1.5 text-xs font-medium" style={{ color: theme.node.text }}>列数</div>
                            <div className="grid grid-cols-3 gap-1.5">
                                {([2, 3, 4] as const).map((col) => (
                                    <button
                                        key={col}
                                        type="button"
                                        onClick={() => setColumns(col)}
                                        className="rounded-lg border py-1.5 text-xs font-medium transition-colors"
                                        style={{
                                            borderColor: columns === col ? theme.node.activeStroke : theme.toolbar.border,
                                            background: columns === col ? theme.toolbar.activeBg : "transparent",
                                            color: theme.node.text,
                                        }}
                                    >
                                        {col} 列
                                    </button>
                                ))}
                            </div>
                        </div>

                        <div>
                            <div className="mb-1.5 flex items-center justify-between text-xs font-medium" style={{ color: theme.node.text }}>
                                <span>间距</span>
                                <span style={{ color: theme.node.muted }}>{gap} px</span>
                            </div>
                            <input
                                type="range"
                                min={0}
                                max={32}
                                step={2}
                                value={gap}
                                aria-label="拼图间距"
                                onChange={(event) => setGap(Number(event.target.value))}
                                className="w-full"
                                style={{ accentColor: theme.node.activeStroke }}
                            />
                        </div>

                        <div>
                            <div className="mb-1.5 text-xs font-medium" style={{ color: theme.node.text }}>背景色</div>
                            <div className="grid grid-cols-3 gap-1.5">
                                {BACKGROUND_OPTIONS.map((option) => (
                                    <button
                                        key={option.value}
                                        type="button"
                                        onClick={() => setBackground(option.value)}
                                        className="rounded-lg border py-1.5 text-xs font-medium transition-colors"
                                        style={{
                                            borderColor: background === option.value ? theme.node.activeStroke : theme.toolbar.border,
                                            background: background === option.value ? theme.toolbar.activeBg : "transparent",
                                            color: theme.node.text,
                                        }}
                                    >
                                        {option.label}
                                    </button>
                                ))}
                            </div>
                        </div>

                        <div>
                            <div className="mb-1.5 text-xs font-medium" style={{ color: theme.node.text }}>输出比例</div>
                            <div className="grid grid-cols-3 gap-1.5">
                                {ASPECT_OPTIONS.map((option) => (
                                    <button
                                        key={option.value}
                                        type="button"
                                        onClick={() => setAspectRatio(option.value)}
                                        className="rounded-lg border py-1.5 text-xs font-medium transition-colors"
                                        style={{
                                            borderColor: aspectRatio === option.value ? theme.node.activeStroke : theme.toolbar.border,
                                            background: aspectRatio === option.value ? theme.toolbar.activeBg : "transparent",
                                            color: theme.node.text,
                                        }}
                                    >
                                        {option.label}
                                    </button>
                                ))}
                            </div>
                        </div>

                        {errorMsg ? (
                            <div
                                className="rounded-lg border px-2.5 py-2 text-xs"
                                style={{
                                    borderColor: `color-mix(in srgb, var(--destructive) 35%, ${theme.toolbar.border})`,
                                    background: `color-mix(in srgb, var(--destructive) 10%, ${theme.node.panel})`,
                                    color: "var(--destructive)",
                                }}
                            >
                                {errorMsg}
                            </div>
                        ) : null}

                        <div className="mt-auto flex items-center justify-end gap-2 pt-2">
                            <button
                                type="button"
                                disabled={submitting}
                                onClick={onClose}
                                className="rounded-lg border px-3 py-1.5 text-xs font-medium transition-opacity hover:opacity-80 disabled:opacity-40"
                                style={{ borderColor: theme.toolbar.border, color: theme.node.text }}
                            >
                                取消
                            </button>
                            <button
                                type="button"
                                disabled={loadingImages || submitting || loadedImages.length === 0}
                                onClick={() => void handleConfirm()}
                                className="inline-flex items-center gap-1.5 rounded-lg px-3.5 py-1.5 text-xs font-medium transition-opacity hover:opacity-90 disabled:opacity-40"
                                style={{ background: theme.node.activeStroke, color: theme.node.panel }}
                            >
                                {submitting ? <Loader2 className="size-3.5 animate-spin" /> : null}
                                生成拼图节点
                            </button>
                        </div>
                    </div>
                </div>
            </div>
        </div>
    );
}
