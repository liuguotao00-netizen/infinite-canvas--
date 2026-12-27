import type { CanvasNodeMetadata } from "@/shared/types/canvas";

/** 选择器连续发出的尺寸/质量/分辨率事件合并为一次文档写入，只有选尺寸才停止跟随。 */
export function coalesceCanvasImageConfigChange(onPatch: (patch: Partial<CanvasNodeMetadata>) => void) {
    let pending: Partial<CanvasNodeMetadata> | undefined;
    const flush = () => {
        const patch = pending;
        pending = undefined;
        if (patch) onPatch(patch);
    };
    return (key: string, value: unknown) => {
        if (key === "size" || key === "quality" || key === "imageResolution") {
            if (!pending) queueMicrotask(flush);
            pending = { ...pending, [key]: value };
            if (key === "size") pending.imageSizeSource = "user";
            return;
        }
        flush();
        if (key === "count") onPatch({ count: Number(value) || 1 });
        else if (key === "imageParameters") onPatch({ imageParameters: value && typeof value === "object" ? JSON.stringify(value) : String(value ?? "") });
        else onPatch({ [key]: value });
    };
}
