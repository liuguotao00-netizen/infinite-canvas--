import { createAbortError } from "@/shared/lib/abort-error";
import { getProxyUrl, loadCorsSafeImageElement } from "@/shared/media/image-storage";
import {
    blendEmotionPixels,
    clampEditRegion,
    clampFaceBox,
    emotionEditEllipse,
    resolveEmotionEditRegion,
    sampleEdgeColorGains,
    type PortraitEmotionEditRegion,
    type PortraitEmotionImageArtifacts,
    type PortraitFaceBox,
} from "../domain/portrait-emotion";

type DetectFaceResponse = {
    id: number;
    faces?: PortraitFaceBox[];
    imageWidth?: number;
    imageHeight?: number;
    error?: string;
};

type PendingRequest = {
    resolve: (result: { faces: PortraitFaceBox[]; imageWidth: number; imageHeight: number }) => void;
    reject: (error: Error) => void;
    cleanup: () => void;
};

const DETECTOR_IDLE_MS = 30_000;
let detectorWorker: Worker | null = null;
let idleTimer: ReturnType<typeof setTimeout> | undefined;
let requestSequence = 0;
const pendingRequests = new Map<number, PendingRequest>();

function stopDetectorWorker(worker: Worker) {
    if (detectorWorker !== worker) return;
    clearTimeout(idleTimer);
    idleTimer = undefined;
    detectorWorker = null;
    worker.onmessage = null;
    worker.onerror = null;
    worker.onmessageerror = null;
    worker.terminate();
}

function scheduleIdleRelease(worker: Worker) {
    if (detectorWorker !== worker || pendingRequests.size) return;
    clearTimeout(idleTimer);
    idleTimer = setTimeout(() => {
        idleTimer = undefined;
        if (!pendingRequests.size) stopDetectorWorker(worker);
    }, DETECTOR_IDLE_MS);
}

function getDetectorWorker() {
    clearTimeout(idleTimer);
    idleTimer = undefined;
    if (detectorWorker) return detectorWorker;
    const worker = new Worker(new URL("../workers/face-detector.worker.ts", import.meta.url), { type: "module" });
    worker.onmessage = (event: MessageEvent<DetectFaceResponse>) => {
        if (detectorWorker !== worker) return;
        const request = pendingRequests.get(event.data.id);
        if (!request) return;
        pendingRequests.delete(event.data.id);
        request.cleanup();
        if (event.data.error) request.reject(new Error(event.data.error));
        else {
            request.resolve({
                faces: event.data.faces || [],
                imageWidth: event.data.imageWidth || 0,
                imageHeight: event.data.imageHeight || 0,
            });
        }
        scheduleIdleRelease(worker);
    };
    const fail = (message: string) => {
        if (detectorWorker !== worker) return;
        const error = new Error(message);
        pendingRequests.forEach((request) => {
            request.cleanup();
            request.reject(error);
        });
        pendingRequests.clear();
        stopDetectorWorker(worker);
    };
    worker.onerror = (event) => fail(event.message || "人脸识别服务初始化失败");
    worker.onmessageerror = () => fail("人脸识别结果读取失败");
    detectorWorker = worker;
    return worker;
}

function toSafeMediaUrl(url: string) {
    return url.startsWith("/") || url.startsWith("data:") || url.startsWith("blob:") ? url : getProxyUrl(url);
}

/**
 * 离屏 Worker 运行本地 MediaPipe 人脸检测：
 * - 经共享媒体适配器 `loadCorsSafeImageElement` 免疫 OSS 无 CORS；
 * - 30s 空闲自动终止 Worker 归还内存。
 */
export async function detectPortraitFaces(
    sourceUrl: string,
    signal?: AbortSignal,
): Promise<{ faces: PortraitFaceBox[]; imageWidth: number; imageHeight: number }> {
    const controller = new AbortController();
    const onParentAbort = () => controller.abort();
    if (signal) {
        if (signal.aborted) throw createAbortError();
        signal.addEventListener("abort", onParentAbort, { once: true });
    }
    try {
        const img = await loadCorsSafeImageElement(toSafeMediaUrl(sourceUrl), controller.signal);
        const image = await createImageBitmap(img);
        if (controller.signal.aborted) {
            image.close();
            throw createAbortError();
        }
        let worker: Worker;
        try {
            worker = getDetectorWorker();
        } catch (error) {
            image.close();
            throw error;
        }
        const id = ++requestSequence;
        return await new Promise((resolve, reject) => {
            let transferred = false;
            const abort = () => {
                const request = pendingRequests.get(id);
                if (!request) return;
                pendingRequests.delete(id);
                request.cleanup();
                if (!transferred) image.close();
                reject(createAbortError());
                if (!pendingRequests.size) stopDetectorWorker(worker);
            };
            const cleanup = () => controller.signal.removeEventListener("abort", abort);
            pendingRequests.set(id, { resolve, reject, cleanup });
            controller.signal.addEventListener("abort", abort, { once: true });
            try {
                worker.postMessage({ id, image }, [image]);
                transferred = true;
            } catch (error) {
                pendingRequests.delete(id);
                cleanup();
                image.close();
                reject(error instanceof Error ? error : new Error("人脸识别派发失败"));
                scheduleIdleRelease(worker);
            }
        });
    } finally {
        signal?.removeEventListener("abort", onParentAbort);
    }
}

/** 构造局部表情重绘三件套：头部编辑区裁切图、透明椭圆蒙版、384×384 人物脸部参考图。 */
export async function buildPortraitEmotionArtifacts(
    sourceUrl: string,
    box: PortraitFaceBox,
    imageWidth: number,
    imageHeight: number,
    signal?: AbortSignal,
): Promise<PortraitEmotionImageArtifacts> {
    const controller = new AbortController();
    const onAbort = () => controller.abort();
    if (signal) {
        if (signal.aborted) throw createAbortError();
        signal.addEventListener("abort", onAbort, { once: true });
    }
    try {
        const img = await loadCorsSafeImageElement(toSafeMediaUrl(sourceUrl), controller.signal);
        const width = img.naturalWidth || imageWidth;
        const height = img.naturalHeight || imageHeight;
        const normalized = clampFaceBox(box, width, height);
        const editRegion = resolveEmotionEditRegion(normalized, width, height);

        // 1. 头部局部编辑区裁切图
        const cropCanvas = document.createElement("canvas");
        cropCanvas.width = editRegion.width;
        cropCanvas.height = editRegion.height;
        const cropCtx = cropCanvas.getContext("2d");
        if (!cropCtx) throw new Error("浏览器无法裁切头部编辑区域");
        cropCtx.drawImage(img, editRegion.x, editRegion.y, editRegion.width, editRegion.height, 0, 0, editRegion.width, editRegion.height);
        const sourceDataUrl = cropCanvas.toDataURL("image/png");
        cropCanvas.width = 0;
        cropCanvas.height = 0;

        // 2. 透明椭圆蒙版（透明处可编辑，白色处保护）
        const maskCanvas = document.createElement("canvas");
        maskCanvas.width = editRegion.width;
        maskCanvas.height = editRegion.height;
        const maskCtx = maskCanvas.getContext("2d");
        if (!maskCtx) throw new Error("浏览器无法创建人脸编辑蒙版");
        maskCtx.fillStyle = "#fff";
        maskCtx.fillRect(0, 0, editRegion.width, editRegion.height);
        const ellipse = emotionEditEllipse(normalized, editRegion);
        maskCtx.globalCompositeOperation = "destination-out";
        maskCtx.beginPath();
        maskCtx.ellipse(ellipse.centerX, ellipse.centerY, ellipse.radiusX, ellipse.radiusY, 0, 0, Math.PI * 2);
        maskCtx.fill();
        const maskDataUrl = maskCanvas.toDataURL("image/png");
        maskCanvas.width = 0;
        maskCanvas.height = 0;

        // 3. 384×384 人物脸部身份参考图
        const padX = normalized.width * 0.45;
        const padTop = normalized.height * 0.35;
        const padBottom = normalized.height * 0.65;
        const sx = Math.max(0, Math.floor(normalized.x - padX));
        const sy = Math.max(0, Math.floor(normalized.y - padTop));
        const sw = Math.max(1, Math.min(width - sx, Math.ceil(normalized.width + padX * 2)));
        const sh = Math.max(1, Math.min(height - sy, Math.ceil(normalized.height + padTop + padBottom)));
        const charCanvas = document.createElement("canvas");
        charCanvas.width = 384;
        charCanvas.height = 384;
        const charCtx = charCanvas.getContext("2d");
        if (!charCtx) throw new Error("浏览器无法创建人物参考图");
        charCtx.fillStyle = "#111";
        charCtx.fillRect(0, 0, 384, 384);
        const scale = Math.min(384 / sw, 384 / sh);
        const dw = sw * scale;
        const dh = sh * scale;
        charCtx.drawImage(img, sx, sy, sw, sh, (384 - dw) / 2, (384 - dh) / 2, dw, dh);
        const characterDataUrl = charCanvas.toDataURL("image/jpeg", 0.9);
        charCanvas.width = 0;
        charCanvas.height = 0;

        return { sourceDataUrl, maskDataUrl, characterDataUrl, editRegion, imageWidth: width, imageHeight: height };
    } finally {
        signal?.removeEventListener("abort", onAbort);
    }
}

/** 将模型生成的局部人脸重绘结果做边缘色彩增益校准，并在羽化椭圆内无痕融合回原图。 */
export async function compositePortraitEmotionImage(
    sourceUrl: string,
    generatedUrl: string,
    region: PortraitEmotionEditRegion,
    faceBox: PortraitFaceBox,
    signal?: AbortSignal,
): Promise<Blob> {
    const controller = new AbortController();
    const onAbort = () => controller.abort();
    if (signal) {
        if (signal.aborted) throw createAbortError();
        signal.addEventListener("abort", onAbort, { once: true });
    }
    try {
        const [source, generated] = await Promise.all([
            loadCorsSafeImageElement(toSafeMediaUrl(sourceUrl), controller.signal),
            loadCorsSafeImageElement(toSafeMediaUrl(generatedUrl), controller.signal),
        ]);
        const srcW = source.naturalWidth || source.width;
        const srcH = source.naturalHeight || source.height;
        const normalizedRegion = clampEditRegion(region, srcW, srcH);
        const normalizedFace = clampFaceBox(faceBox, srcW, srcH);

        const canvas = document.createElement("canvas");
        canvas.width = srcW;
        canvas.height = srcH;
        const ctx = canvas.getContext("2d", { willReadFrequently: true });
        if (!ctx) throw new Error("浏览器无法合成表情编辑结果");
        ctx.drawImage(source, 0, 0, srcW, srcH);

        const genCanvas = document.createElement("canvas");
        genCanvas.width = normalizedRegion.width;
        genCanvas.height = normalizedRegion.height;
        const genCtx = genCanvas.getContext("2d", { willReadFrequently: true });
        if (!genCtx) throw new Error("浏览器无法读取表情生成结果");
        genCtx.imageSmoothingEnabled = true;
        genCtx.imageSmoothingQuality = "high";
        genCtx.drawImage(generated, 0, 0, generated.naturalWidth || generated.width, generated.naturalHeight || generated.height, 0, 0, normalizedRegion.width, normalizedRegion.height);

        const sourcePixels = ctx.getImageData(normalizedRegion.x, normalizedRegion.y, normalizedRegion.width, normalizedRegion.height);
        const generatedPixels = genCtx.getImageData(0, 0, normalizedRegion.width, normalizedRegion.height);
        const ellipse = emotionEditEllipse(normalizedFace, normalizedRegion);
        const gains = sampleEdgeColorGains(sourcePixels.data, generatedPixels.data, normalizedRegion.width, normalizedRegion.height, ellipse);
        blendEmotionPixels(sourcePixels.data, generatedPixels.data, normalizedRegion.width, normalizedRegion.height, ellipse, gains);
        ctx.putImageData(sourcePixels, normalizedRegion.x, normalizedRegion.y);

        const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
        canvas.width = 0;
        canvas.height = 0;
        genCanvas.width = 0;
        genCanvas.height = 0;
        if (!blob) throw new Error("表情融合图像编码失败");
        return blob;
    } finally {
        signal?.removeEventListener("abort", onAbort);
    }
}
