import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { nodeMediaPayload } from "../domain/media";
import {
    AUDIO_STEM_LABELS,
    AUDIO_STEM_MAX_BYTES,
    AUDIO_STEM_MAX_SECONDS,
    audioStemSelectionStems,
    audioStemSourceIdentity,
    type AudioStem,
    type AudioStemCapability,
    type AudioStemChannels,
    type AudioStemOutput,
    type AudioStemProgress,
    type AudioStemSelection,
    type AudioStemWorkerRequest,
} from "../domain/audio-stem";

type AudioStemUploadedResult = {
    url: string;
    storageKey: string;
    bytes: number;
    mimeType: string;
    durationMs?: number;
};

type AudioStemCreateNodeInput = {
    source: CanvasNodeData;
    stem: AudioStem;
    index: number;
    upload: AudioStemUploadedResult;
};

/**
 * 分离用例端口：模型下载、音频解码、Worker 推理、结果上传与文档原子提交
 * 均由组合根注入，应用层不依赖 DOM、Worker、ONNX 或 Store。
 */
export type AudioStemPorts = {
    capability(): AudioStemCapability;
    readSource(node: CanvasNodeData, signal: AbortSignal): Promise<ArrayBuffer>;
    decode(input: ArrayBuffer, signal: AbortSignal): Promise<AudioStemChannels>;
    loadModel(signal: AbortSignal, onProgress: (percent: number) => void): Promise<ArrayBuffer>;
    runInference(request: AudioStemWorkerRequest, signal: AbortSignal, onProgress: (progress: number) => void): Promise<AudioStemOutput[]>;
    uploadResult(input: { stem: AudioStem; bytes: Uint8Array; filename: string }, signal: AbortSignal): Promise<AudioStemUploadedResult>;
    createResultNode(input: AudioStemCreateNodeInput): CanvasNodeData;
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[]): boolean;
};

type AudioStemRunOptions = {
    selection: AudioStemSelection;
    signal: AbortSignal;
    onProgress?: (progress: AudioStemProgress) => void;
};

type AudioStemRunResult = {
    nodeIds: string[];
    detail: string;
};

function clampPercent(value: number) {
    if (!Number.isFinite(value)) return 0;
    return Math.min(100, Math.max(0, Math.round(value)));
}

function assertProcessable(node: CanvasNodeData | undefined, sourceKey?: string): CanvasNodeData {
    if (
        !node ||
        node.type !== CanvasNodeType.Audio ||
        node.metadata?.locked ||
        node.metadata?.status === "loading" ||
        node.metadata?.fileUpload
    ) {
        throw new Error("源音频当前不可处理，请重新选择可用音频");
    }
    if (!nodeMediaPayload(node)) throw new Error("找不到原始音频，请重新上传");
    if (sourceKey !== undefined && audioStemSourceIdentity(node.metadata) !== sourceKey) {
        throw new Error("画布或源音频已变化，请重新分离");
    }
    return node;
}

/**
 * 本机人声/伴奏分离应用服务：
 * - 每次会话一个实例，同一时间只运行一个分离任务；
 * - 阶段进度、取消信号、源音频锁定/换源校验全部在提交前重新执行；
 * - 全部音轨上传完成后通过派生文档端口一次提交节点与连线，原音频节点保持不变。
 */
export function createAudioStemService(ports: AudioStemPorts) {
    let busy = false;

    function capability() {
        return ports.capability();
    }

    function checkSource(nodeId: string, sourceKey: string) {
        return assertProcessable(ports.readCurrentNode(nodeId), sourceKey);
    }

    async function run(source: CanvasNodeData, options: AudioStemRunOptions): Promise<AudioStemRunResult> {
        if (busy) throw new Error("已有本机音频分离任务，请等待完成或取消后重试");
        const available = ports.capability();
        if (!available.available) throw new Error(available.reason || "当前环境不支持本机音频分离");
        const sourceKey = audioStemSourceIdentity(source.metadata);
        const initial = assertProcessable(ports.readCurrentNode(source.id), sourceKey);
        if ((initial.metadata?.durationMs || 0) > AUDIO_STEM_MAX_SECONDS * 1000 || (initial.metadata?.bytes || 0) > AUDIO_STEM_MAX_BYTES) {
            throw new Error("仅支持 3 分钟以内、128 MiB 以下的音频，请先裁剪");
        }

        const { signal } = options;
        signal.throwIfAborted();
        busy = true;
        const report = (phase: AudioStemProgress["phase"], percent: number) => {
            if (signal.aborted) return;
            options.onProgress?.({ phase, percent: clampPercent(percent) });
        };
        const ensure = () => {
            signal.throwIfAborted();
            return assertProcessable(ports.readCurrentNode(initial.id), sourceKey);
        };

        try {
            report("reading", 0);
            const input = await ports.readSource(ensure(), signal);
            ensure();
            if (!input.byteLength || input.byteLength > AUDIO_STEM_MAX_BYTES) throw new Error("请选择不超过 128 MiB 的非空音频文件");
            const channels = await ports.decode(input, signal);
            ensure();
            if (!channels.left.length || !channels.right.length) throw new Error("未能读取音频采样");
            report("model", 0);
            const model = await ports.loadModel(signal, (percent) => report("model", percent));
            ensure();
            report("inference", 0);
            const inference = await ports.runInference(
                { model, left: channels.left, right: channels.right, selection: options.selection },
                signal,
                (ratio) => report("inference", Math.min(99, Math.floor(Math.max(0, Math.min(1, ratio)) * 100))),
            );
            ensure();
            const expected = audioStemSelectionStems(options.selection);
            const outputs = expected.map((stem) => {
                const output = inference.find((item) => item.stem === stem);
                if (!output) throw new Error("分离结果缺少所需音轨");
                return output;
            });
            if (!outputs.length) throw new Error("分离没有产生有效音轨");

            report("saving", 0);
            const uploads: AudioStemUploadedResult[] = [];
            for (const [index, output] of outputs.entries()) {
                ensure();
                const label = AUDIO_STEM_LABELS[output.stem];
                const latest = ensure();
                const uploaded = await ports.uploadResult(
                    { stem: output.stem, bytes: output.wav, filename: `${latest.title || "音频"}-${label}.wav` },
                    signal,
                );
                ensure();
                uploads.push(uploaded);
                report("saving", ((index + 1) / outputs.length) * 100);
            }

            const finalSource = ensure();
            const children = outputs.map((output, index) =>
                ports.createResultNode({ source: finalSource, stem: output.stem, index, upload: uploads[index] }),
            );
            if (!ports.commitDerived(finalSource, children)) throw new Error("源音频已变化或已锁定，无法写入分离结果");
            return { nodeIds: children.map((node) => node.id), detail: "已在原音频右侧创建结果，原文件保持不变" };
        } finally {
            busy = false;
        }
    }

    return { capability, checkSource, run };
}

export type AudioStemService = ReturnType<typeof createAudioStemService>;
