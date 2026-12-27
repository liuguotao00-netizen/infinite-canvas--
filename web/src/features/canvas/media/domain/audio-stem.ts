export type AudioStem = "vocals" | "instrumental";
export type AudioStemSelection = AudioStem | "both";
export type StereoStem = { left: Float32Array; right: Float32Array };
export type SeparationResult = Record<"vocals" | "drums" | "bass" | "other", StereoStem>;
export type AudioStemChannels = { left: Float32Array; right: Float32Array };
export type AudioStemProgress = { phase: "reading" | "model" | "inference" | "saving"; percent: number };
export type AudioStemOutput = { stem: AudioStem; wav: Uint8Array };
type AudioStemTaskStatus = "running" | "cancelling" | "succeeded" | "failed" | "cancelled";
export type AudioStemTask = {
    id: string;
    nodeId: string;
    title: string;
    selection: AudioStemSelection;
    status: AudioStemTaskStatus;
    progress: AudioStemProgress;
    resultIds: string[];
    detail?: string;
};
export type AudioStemCapability = { available: boolean; reason?: string };

export const AUDIO_STEM_LABELS: Record<AudioStem, string> = { vocals: "人声", instrumental: "伴奏" };
export const AUDIO_STEM_SAMPLE_RATE = 44_100;
export const AUDIO_STEM_MAX_BYTES = 128 * 1024 * 1024;
export const AUDIO_STEM_MAX_SECONDS = 180;

// 固定上游提交和可信摘要，避免上游更新后误用旧缓存或加载不同权重。
export const AUDIO_STEM_MODEL = {
    revision: "92e33df61cfc9eb820272aaa62d2ef6dcf4d950d",
    bytes: 180_534_758,
    sha256: "e5e425c17683f163a472462eb5f5a4ffcd11c31858d57fbd0833b012d8b88077",
    path: "timcsy/demucs-web-onnx/resolve/92e33df61cfc9eb820272aaa62d2ef6dcf4d950d/htdemucs_embedded.onnx",
} as const;

export const AUDIO_STEM_WORKER_TIMEOUT_MS = 15 * 60_000;

export type AudioStemWorkerRequest = {
    model: ArrayBuffer;
    left: Float32Array;
    right: Float32Array;
    selection: AudioStemSelection;
};
export type AudioStemWorkerMessage =
    | { type: "progress"; progress: number }
    | { type: "completed"; outputs: AudioStemOutput[] }
    | { type: "failed"; error: string };

type AudioStemCapabilityEnv = {
    secureContext: boolean;
    subtleCrypto: boolean;
    worker: boolean;
    audioContext: boolean;
    offlineAudioContext: boolean;
    webAssembly: boolean;
    modelUrlError?: string;
};

/** 本机分离能力判定：模型地址、安全上下文或浏览器能力缺失时给出明确原因，不假装可用。 */
export function evaluateAudioStemCapability(env: AudioStemCapabilityEnv): AudioStemCapability {
    if (!env.secureContext) return { available: false, reason: "本机分离需要 HTTPS 或 localhost 安全环境" };
    if (!env.subtleCrypto) return { available: false, reason: "当前浏览器不支持模型完整性校验" };
    if (!env.worker) return { available: false, reason: "当前浏览器不支持 Web Worker" };
    if (!env.audioContext || !env.offlineAudioContext) return { available: false, reason: "当前浏览器不支持 Web Audio 音频解码" };
    if (!env.webAssembly) return { available: false, reason: "当前浏览器不支持 WebAssembly" };
    if (env.modelUrlError) return { available: false, reason: env.modelUrlError };
    return { available: true };
}

/** 音频来源身份：storageKey 与临时地址一起参与校验，任一变化都视为换源。 */
export function audioStemSourceIdentity(metadata: { storageKey?: string; content?: string } | undefined) {
    return JSON.stringify([metadata?.storageKey || "", metadata?.content || ""]);
}

export function audioStemSelectionStems(selection: AudioStemSelection): AudioStem[] {
    return selection === "both" ? ["vocals", "instrumental"] : [selection];
}
