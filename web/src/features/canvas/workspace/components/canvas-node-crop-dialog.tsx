import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Button, Modal } from "antd";
import { Check, Lock, LockOpen, RotateCcw, X } from "lucide-react";

import { readImageMeta } from "@/shared/lib/image-utils";
import type { ImageCropRect } from "../../media/domain/media";
import { centeredAspectSelection, resizeSelection, selectAspect, translateSelection, type CropGrip } from "../../media/domain/image-crop-selection";

export type CanvasImageCropRect = ImageCropRect;

type CropHandleSpec = {
    name: "nw" | "n" | "ne" | "e" | "se" | "s" | "sw" | "w";
    grip: CropGrip;
};

const CROP_HANDLES: readonly CropHandleSpec[] = [
    { name: "nw", grip: [-1, -1] },
    { name: "n", grip: [0, -1] },
    { name: "ne", grip: [1, -1] },
    { name: "e", grip: [1, 0] },
    { name: "se", grip: [1, 1] },
    { name: "s", grip: [0, 1] },
    { name: "sw", grip: [-1, 1] },
    { name: "w", grip: [-1, 0] },
];

const ASPECT_PRESETS: ReadonlyArray<{ key: string; label: string; ratio?: number }> = [
    { key: "original", label: "原图" },
    { key: "1:1", label: "1:1", ratio: 1 },
    { key: "3:2", label: "3:2", ratio: 3 / 2 },
    { key: "2:3", label: "2:3", ratio: 2 / 3 },
    { key: "4:3", label: "4:3", ratio: 4 / 3 },
    { key: "3:4", label: "3:4", ratio: 3 / 4 },
    { key: "16:9", label: "16:9", ratio: 16 / 9 },
    { key: "9:16", label: "9:16", ratio: 9 / 16 },
];

const DEFAULT_CROP: CanvasImageCropRect = { x: 0.1, y: 0.1, width: 0.8, height: 0.8 };

type DragGesture = {
    pointerId: number;
    originX: number;
    originY: number;
    boxWidth: number;
    boxHeight: number;
    initialCrop: CanvasImageCropRect;
    grip: CropGrip | null;
};

export function CanvasNodeCropDialog({
    dataUrl,
    open,
    onClose,
    onConfirm,
}: {
    dataUrl: string;
    open: boolean;
    onClose: () => void;
    onConfirm: (crop: CanvasImageCropRect) => Promise<void> | void;
}) {
    const boxRef = useRef<HTMLDivElement>(null);
    const gestureRef = useRef<DragGesture | null>(null);
    const [crop, setCrop] = useState<CanvasImageCropRect>(DEFAULT_CROP);
    const [aspectLocked, setAspectLocked] = useState(false);
    const [activePreset, setActivePreset] = useState<string>("");
    const [loading, setLoading] = useState(false);
    const [image, setImage] = useState<{ width: number; height: number } | null>(null);

    const cropSize = image
        ? {
              width: Math.max(1, Math.round(crop.width * image.width)),
              height: Math.max(1, Math.round(crop.height * image.height)),
          }
        : null;

    useEffect(() => {
        if (open) {
            gestureRef.current = null;
            setCrop(DEFAULT_CROP);
            setAspectLocked(false);
            setActivePreset("");
        }
    }, [dataUrl, open]);

    useEffect(() => {
        if (!open) return;
        let active = true;
        void readImageMeta(dataUrl)
            .then((meta) => {
                if (active) setImage(meta);
            })
            .catch(() => {
                if (active) setImage(null);
            });
        return () => {
            active = false;
        };
    }, [dataUrl, open]);

    const beginDrag = (event: ReactPointerEvent<HTMLElement>, grip: CropGrip | null) => {
        if (loading || event.button !== 0 || gestureRef.current) return;
        const box = boxRef.current?.getBoundingClientRect();
        if (!box || !box.width || !box.height) return;
        event.preventDefault();
        event.stopPropagation();
        event.currentTarget.setPointerCapture(event.pointerId);
        gestureRef.current = {
            pointerId: event.pointerId,
            originX: event.clientX,
            originY: event.clientY,
            boxWidth: box.width,
            boxHeight: box.height,
            initialCrop: crop,
            grip,
        };
    };

    const handlePointerMove = (event: ReactPointerEvent<HTMLDivElement>) => {
        const gesture = gestureRef.current;
        if (loading || !gesture || gesture.pointerId !== event.pointerId) return;
        const dx = (event.clientX - gesture.originX) / gesture.boxWidth;
        const dy = (event.clientY - gesture.originY) / gesture.boxHeight;
        setCrop(
            gesture.grip
                ? resizeSelection(gesture.initialCrop, gesture.grip, dx, dy, aspectLocked)
                : translateSelection(gesture.initialCrop, dx, dy),
        );
    };

    const endDrag = (event: ReactPointerEvent<HTMLElement>) => {
        if (event.pointerId !== gestureRef.current?.pointerId) return;
        gestureRef.current = null;
        if (event.target instanceof HTMLElement && event.target.hasPointerCapture(event.pointerId)) {
            event.target.releasePointerCapture(event.pointerId);
        }
    };

    const handleSelectionKeyDown = (event: ReactKeyboardEvent<HTMLElement>, grip: CropGrip | null) => {
        if (loading || !image) return;
        const vectors: Record<string, readonly [number, number]> = {
            ArrowLeft: [-1, 0],
            ArrowRight: [1, 0],
            ArrowUp: [0, -1],
            ArrowDown: [0, 1],
        };
        const dir = vectors[event.key];
        if (!dir) return;
        event.preventDefault();
        event.stopPropagation();
        const stepPx = event.shiftKey ? 10 : 1;
        const dx = (dir[0] * stepPx) / Math.max(1, image.width);
        const dy = (dir[1] * stepPx) / Math.max(1, image.height);
        setCrop((current) => (grip ? resizeSelection(current, grip, dx, dy, aspectLocked) : translateSelection(current, dx, dy)));
    };

    const applyPreset = (key: string, ratio?: number) => {
        if (!image) return;
        const targetRatio = key === "original" ? image.width / Math.max(1, image.height) : ratio;
        if (!targetRatio) return;
        setCrop((current) => selectAspect(current, image, targetRatio));
        setActivePreset(key);
        setAspectLocked(true);
    };

    const handleReset = () => {
        setCrop(image && activePreset === "original" ? centeredAspectSelection(image, image.width / Math.max(1, image.height)) : DEFAULT_CROP);
        setAspectLocked(false);
        setActivePreset("");
    };

    const handleConfirm = async () => {
        setLoading(true);
        try {
            await onConfirm(crop);
        } finally {
            setLoading(false);
        }
    };

    return (
        <Modal
            title="裁剪图片"
            open={open && Boolean(dataUrl)}
            onCancel={loading ? undefined : onClose}
            footer={null}
            width={780}
            centered
            destroyOnHidden
            closable={!loading}
            mask={{ closable: !loading }}
        >
            <div className="space-y-4">
                <div className="flex justify-center">
                    <div
                        ref={boxRef}
                        className="relative inline-block max-w-full touch-none select-none overflow-hidden rounded-lg bg-black"
                        onPointerMove={handlePointerMove}
                        onPointerUp={endDrag}
                        onPointerCancel={endDrag}
                        onLostPointerCapture={endDrag}
                    >
                        <img src={dataUrl} alt="待裁剪图片" className="block max-h-[58vh] max-w-full opacity-90" draggable={false} />
                        <CropMask crop={crop} />
                        <div
                            role="group"
                            aria-label="裁剪区域（方向键微调 1px，Shift+方向键 10px）"
                            tabIndex={0}
                            className="absolute cursor-move border-2 border-white shadow-[0_0_0_1px_rgba(0,0,0,.3),0_0_28px_rgba(0,0,0,.28)] outline-none focus-visible:ring-2 focus-visible:ring-blue-500"
                            style={cropStyle(crop)}
                            onPointerDown={(event) => beginDrag(event, null)}
                            onKeyDown={(event) => handleSelectionKeyDown(event, null)}
                        >
                            <div className="pointer-events-none absolute inset-x-0 top-1/3 border-t border-white/50" />
                            <div className="pointer-events-none absolute inset-x-0 top-2/3 border-t border-white/50" />
                            <div className="pointer-events-none absolute inset-y-0 left-1/3 border-l border-white/50" />
                            <div className="pointer-events-none absolute inset-y-0 left-2/3 border-l border-white/50" />
                            {CROP_HANDLES.map(({ name, grip }) => (
                                <button
                                    key={name}
                                    type="button"
                                    className="absolute size-3 rounded-full border border-black bg-white outline-none focus-visible:ring-2 focus-visible:ring-blue-500"
                                    style={handleStyle(name)}
                                    onPointerDown={(event) => beginDrag(event, grip)}
                                    onKeyDown={(event) => handleSelectionKeyDown(event, grip)}
                                    aria-label={`调整裁剪框 ${name}`}
                                />
                            ))}
                        </div>
                    </div>
                </div>

                <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="常用裁剪比例">
                    {ASPECT_PRESETS.map((preset) => (
                        <Button
                            key={preset.key}
                            size="small"
                            type={activePreset === preset.key ? "primary" : "default"}
                            disabled={loading || !image}
                            aria-pressed={activePreset === preset.key}
                            onClick={() => applyPreset(preset.key, preset.ratio)}
                        >
                            {preset.label}
                        </Button>
                    ))}
                </div>

                <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2">
                    <div className="flex flex-wrap items-center gap-3 text-sm opacity-80">
                        <span>输出 {cropSize ? `${cropSize.width} × ${cropSize.height} px` : "未知"}</span>
                        <span>比例 {cropSize ? formatRatio(cropSize.width, cropSize.height) : "未知"}</span>
                        {image ? (
                            <span className="opacity-70">
                                原图 {image.width} × {image.height}
                            </span>
                        ) : null}
                    </div>
                    <Button
                        size="small"
                        disabled={loading || !image}
                        aria-pressed={aspectLocked}
                        icon={aspectLocked ? <Lock className="size-3.5" /> : <LockOpen className="size-3.5" />}
                        onClick={() => {
                            setAspectLocked((prev) => !prev);
                            setActivePreset("");
                        }}
                    >
                        {aspectLocked ? "已锁定当前比例" : "锁定当前比例"}
                    </Button>
                </div>

                <div className="flex items-center justify-between gap-2">
                    <span className="text-xs opacity-55">提示：选中裁剪框或手柄后可用方向键精调 1px（Shift 键 10px）。</span>
                    <div className="flex items-center gap-2">
                        <Button disabled={loading} icon={<RotateCcw className="size-3.5" />} onClick={handleReset}>
                            重置
                        </Button>
                        <Button disabled={loading} icon={<X className="size-4" />} onClick={onClose}>
                            取消
                        </Button>
                        <Button type="primary" loading={loading} icon={!loading && <Check className="size-4" />} onClick={handleConfirm}>
                            {loading ? "正在裁剪..." : "确认裁剪"}
                        </Button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}

function CropMask({ crop }: { crop: CanvasImageCropRect }) {
    return (
        <>
            <div className="pointer-events-none absolute inset-x-0 top-0 bg-black/55" style={{ height: `${crop.y * 100}%` }} />
            <div className="pointer-events-none absolute inset-x-0 bottom-0 bg-black/55" style={{ height: `${(1 - crop.y - crop.height) * 100}%` }} />
            <div className="pointer-events-none absolute bg-black/55" style={{ left: 0, top: `${crop.y * 100}%`, width: `${crop.x * 100}%`, height: `${crop.height * 100}%` }} />
            <div className="pointer-events-none absolute bg-black/55" style={{ right: 0, top: `${crop.y * 100}%`, width: `${(1 - crop.x - crop.width) * 100}%`, height: `${crop.height * 100}%` }} />
        </>
    );
}

function cropStyle(crop: CanvasImageCropRect) {
    return {
        left: `${crop.x * 100}%`,
        top: `${crop.y * 100}%`,
        width: `${crop.width * 100}%`,
        height: `${crop.height * 100}%`,
    };
}

function handleStyle(handle: CropHandleSpec["name"]) {
    const top = handle.includes("n") ? "-6px" : handle.includes("s") ? "calc(100% - 6px)" : "calc(50% - 6px)";
    const left = handle.includes("w") ? "-6px" : handle.includes("e") ? "calc(100% - 6px)" : "calc(50% - 6px)";
    return { top, left, cursor: `${handle}-resize` };
}

function formatRatio(width: number, height: number) {
    const divisor = gcd(width, height);
    return `${Math.round(width / divisor)}:${Math.round(height / divisor)}`;
}

function gcd(a: number, b: number): number {
    return b ? gcd(b, a % b) : Math.max(1, a);
}
