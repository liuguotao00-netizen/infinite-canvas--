import { requestResponse } from "@/shared/api/client";
import { getMediaBlob, resolveMediaUrl, uploadMediaFile } from "@/shared/media/file-storage";
import { mediaSource } from "../domain/media";
import {
    AUDIO_STEM_MAX_BYTES,
    AUDIO_STEM_MAX_SECONDS,
    AUDIO_STEM_MODEL,
    AUDIO_STEM_SAMPLE_RATE,
    AUDIO_STEM_WORKER_TIMEOUT_MS,
    evaluateAudioStemCapability,
    type AudioStemCapability,
    type AudioStemChannels,
    type AudioStemOutput,
    type AudioStemWorkerMessage,
    type AudioStemWorkerRequest,
} from "../domain/audio-stem";
import type { AudioStemPorts } from "../application/audio-stem";

const DEFAULT_MODEL_BASE_URL = "https://hf-mirror.com";
const MODEL_CACHE_NAME = "mfncanvas-audio-stem-v1";
const MODEL_CACHE_KEY = `/__audio-stem-model__/${AUDIO_STEM_MODEL.sha256}`;

function resolveAudioStemModelUrl() {
    const raw = (import.meta.env.VITE_AUDIO_STEM_MODEL_BASE_URL || DEFAULT_MODEL_BASE_URL).trim() || DEFAULT_MODEL_BASE_URL;
    const url = new URL(`${raw.replace(/\/+$/, "")}/${AUDIO_STEM_MODEL.path}`);
    if (url.protocol !== "https:" || url.username || url.password) throw new Error("分离模型下载源必须使用无凭据的 HTTPS 地址");
    return url.href;
}

function detectAudioStemCapability(): AudioStemCapability {
    let modelUrlError: string | undefined;
    try {
        resolveAudioStemModelUrl();
    } catch (error) {
        modelUrlError = error instanceof Error ? error.message : "分离模型下载地址无效";
    }
    return evaluateAudioStemCapability({
        secureContext: typeof window !== "undefined" && window.isSecureContext === true,
        subtleCrypto: Boolean(globalThis.crypto?.subtle),
        worker: typeof Worker !== "undefined",
        audioContext: typeof AudioContext !== "undefined",
        offlineAudioContext: typeof OfflineAudioContext !== "undefined",
        webAssembly: typeof WebAssembly !== "undefined",
        modelUrlError,
    });
}

async function validateAudioStemModel(buffer: ArrayBuffer) {
    if (buffer.byteLength !== AUDIO_STEM_MODEL.bytes) throw new Error("分离模型下载不完整，请重试");
    if (!globalThis.crypto?.subtle) throw new Error("当前浏览器不支持模型完整性校验");
    const digest = await globalThis.crypto.subtle.digest("SHA-256", buffer);
    const actual = Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, "0")).join("");
    if (actual !== AUDIO_STEM_MODEL.sha256) throw new Error("分离模型校验失败，请重试");
    return buffer;
}

async function readAudioStemModel(signal: AbortSignal, onProgress: (percent: number) => void): Promise<ArrayBuffer> {
    signal.throwIfAborted();
    let cache: Cache | undefined;
    try {
        if (typeof caches !== "undefined") {
            cache = await caches.open(MODEL_CACHE_NAME);
            const cached = await cache.match(MODEL_CACHE_KEY);
            if (cached) {
                try {
                    const model = await validateAudioStemModel(await cached.arrayBuffer());
                    signal.throwIfAborted();
                    onProgress(100);
                    return model;
                } catch (error) {
                    if (signal.aborted) throw error;
                    await cache.delete(MODEL_CACHE_KEY);
                }
            }
        }
    } catch (error) {
        if (signal.aborted) throw error;
        // 缓存被禁用或配额不足时继续走本次下载，校验通过后仍可推理。
    }
    signal.throwIfAborted();
    const url = resolveAudioStemModelUrl();
    const downloadSignal = AbortSignal.any([signal, AbortSignal.timeout(10 * 60_000)]);
    const response = await requestResponse(url, { signal: downloadSignal, credentials: "omit" });
    if (!response.ok || !response.body) throw new Error(`分离模型下载失败（${response.status}）`);
    const reader = response.body.getReader();
    const bytes = new Uint8Array(AUDIO_STEM_MODEL.bytes);
    let offset = 0;
    try {
        while (true) {
            const { done, value } = await reader.read();
            if (done) break;
            if (offset + value.length > bytes.length) throw new Error("分离模型大小异常");
            bytes.set(value, offset);
            offset += value.length;
            onProgress(Math.floor((offset / bytes.length) * 100));
        }
    } finally {
        await reader.cancel().catch(() => undefined);
        reader.releaseLock();
    }
    const model = await validateAudioStemModel(bytes.buffer);
    signal.throwIfAborted();
    try {
        await cache?.put(MODEL_CACHE_KEY, new Response(model, { headers: { "Content-Type": "application/octet-stream" } }));
    } catch {
        // 模型校验已通过，持久缓存失败不阻断本次处理。
    }
    signal.throwIfAborted();
    return model;
}

async function readAudioStemSource(node: Parameters<AudioStemPorts["readSource"]>[0], signal: AbortSignal): Promise<ArrayBuffer> {
    signal.throwIfAborted();
    const source = mediaSource(node);
    if (source.kind !== "audio") throw new Error("源节点不是音频");
    if (source.storageKey) {
        try {
            const blob = await getMediaBlob(source.storageKey);
            if (blob) {
                signal.throwIfAborted();
                return await blob.arrayBuffer();
            }
        } catch (error) {
            if (signal.aborted) throw error;
        }
    }
    const url = await resolveMediaUrl(source.storageKey, source.content, source.mimeType);
    if (!url) throw new Error("找不到原始音频，请重新上传");
    const response = await requestResponse(url, { signal });
    if (!response.ok) throw new Error(`音频读取失败（${response.status}）`);
    const buffer = await response.arrayBuffer();
    signal.throwIfAborted();
    return buffer;
}

async function decodeAudioStemInput(input: ArrayBuffer, signal: AbortSignal): Promise<AudioStemChannels> {
    signal.throwIfAborted();
    if (!input.byteLength || input.byteLength > AUDIO_STEM_MAX_BYTES) throw new Error("请选择不超过 128 MiB 的非空音频文件");
    if (typeof AudioContext === "undefined" || typeof OfflineAudioContext === "undefined") throw new Error("当前浏览器不支持 Web Audio 音频解码");
    const context = new AudioContext({ sampleRate: AUDIO_STEM_SAMPLE_RATE });
    try {
        const decoded = await context.decodeAudioData(input.slice(0));
        signal.throwIfAborted();
        if (!decoded.length || decoded.duration > AUDIO_STEM_MAX_SECONDS) throw new Error("仅支持 3 分钟以内的音频，请先裁剪后重试");
        let audio = decoded;
        if (audio.sampleRate !== AUDIO_STEM_SAMPLE_RATE) {
            const offline = new OfflineAudioContext(2, Math.ceil(audio.duration * AUDIO_STEM_SAMPLE_RATE), AUDIO_STEM_SAMPLE_RATE);
            const source = offline.createBufferSource();
            source.buffer = audio;
            source.connect(offline.destination);
            source.start();
            audio = await offline.startRendering();
        }
        signal.throwIfAborted();
        return {
            left: new Float32Array(audio.getChannelData(0)),
            right: new Float32Array(audio.getChannelData(audio.numberOfChannels > 1 ? 1 : 0)),
        };
    } finally {
        await context.close().catch(() => undefined);
    }
}

/** 单次推理 Worker 生命周期：进度限制在 0..1，完成/失败/取消都终止 Worker。 */
export async function runAudioStemWorker(
    worker: Worker,
    request: AudioStemWorkerRequest,
    signal: AbortSignal,
    onProgress: (progress: number) => void,
): Promise<AudioStemOutput[]> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let abort: (() => void) | undefined;
    try {
        return await new Promise<AudioStemOutput[]>((resolve, reject) => {
            abort = () => reject(signal.reason || new DOMException("操作已取消", "AbortError"));
            signal.addEventListener("abort", abort, { once: true });
            if (signal.aborted) {
                abort();
                return;
            }
            timer = setTimeout(() => reject(new Error("本机分离超过 15 分钟，请使用更短的音频重试")), AUDIO_STEM_WORKER_TIMEOUT_MS);
            worker.onerror = () => reject(new Error("本机分离引擎运行失败，请检查浏览器支持或设备内存"));
            worker.onmessageerror = () => reject(new Error("本机分离引擎通信失败"));
            worker.onmessage = (event: MessageEvent<AudioStemWorkerMessage>) => {
                const message = event.data;
                if (message.type === "progress" && Number.isFinite(message.progress)) onProgress(Math.min(1, Math.max(0, message.progress)));
                else if (message.type === "completed") resolve(message.outputs);
                else if (message.type === "failed") reject(new Error(message.error));
            };
            worker.postMessage(request, [request.model, request.left.buffer as ArrayBuffer, request.right.buffer as ArrayBuffer]);
        });
    } finally {
        clearTimeout(timer);
        if (abort) signal.removeEventListener("abort", abort);
        worker.terminate();
    }
}

async function runAudioStemInference(
    request: AudioStemWorkerRequest,
    signal: AbortSignal,
    onProgress: (progress: number) => void,
): Promise<AudioStemOutput[]> {
    if (typeof Worker === "undefined") throw new Error("当前浏览器不支持 Web Worker");
    const worker = new Worker(new URL("../workers/audio-stem.worker.ts", import.meta.url), { type: "module" });
    return runAudioStemWorker(worker, request, signal, onProgress);
}

async function uploadAudioStemResult(input: { stem: "vocals" | "instrumental"; bytes: Uint8Array; filename: string }, signal: AbortSignal) {
    signal.throwIfAborted();
    const uploaded = await uploadMediaFile(new File([input.bytes.slice().buffer], input.filename, { type: "audio/wav" }), "audio");
    signal.throwIfAborted();
    return {
        url: uploaded.url,
        storageKey: uploaded.storageKey,
        bytes: uploaded.bytes,
        mimeType: uploaded.mimeType || "audio/wav",
        durationMs: uploaded.durationMs,
    };
}

/** 组合根装配的音频分离运行时端口：Worker、ONNX 模型、Web Audio 与上传实现只出现在适配器层。 */
export function browserAudioStemRuntimePorts(): Pick<
    AudioStemPorts,
    "capability" | "readSource" | "decode" | "loadModel" | "runInference" | "uploadResult"
> {
    return {
        capability: detectAudioStemCapability,
        readSource: readAudioStemSource,
        decode: decodeAudioStemInput,
        loadModel: readAudioStemModel,
        runInference: runAudioStemInference,
        uploadResult: uploadAudioStemResult,
    };
}
