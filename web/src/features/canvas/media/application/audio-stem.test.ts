import { expect, test, vi } from "vitest";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { AudioStemOutput, AudioStemProgress } from "../domain/audio-stem";
import { createAudioStemService, type AudioStemPorts } from "./audio-stem";

function audioNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "audio-1",
        type: CanvasNodeType.Audio,
        title: "访谈",
        position: { x: 100, y: 80 },
        width: 340,
        height: 160,
        metadata: { storageKey: "resource:audio-1", content: "https://cdn.example/a.mp3", mimeType: "audio/mpeg", durationMs: 30_000, bytes: 1024, ...metadata },
    };
}

function wav(seed: number) {
    return new Uint8Array([seed, seed + 1, seed + 2]);
}

function fixture(source = audioNode()) {
    let latest: CanvasNodeData | undefined = source;
    const ports: AudioStemPorts = {
        capability: vi.fn(() => ({ available: true })),
        readSource: vi.fn(async () => new ArrayBuffer(16)),
        decode: vi.fn(async () => ({ left: new Float32Array([0.1, 0.2]), right: new Float32Array([0.1, 0.2]) })),
        loadModel: vi.fn(async (_signal, onProgress) => {
            onProgress(50);
            return new ArrayBuffer(8);
        }),
        runInference: vi.fn(async (_request, _signal, onProgress) => {
            onProgress(0.5);
            return [
                { stem: "vocals", wav: wav(1) },
                { stem: "instrumental", wav: wav(2) },
            ] as AudioStemOutput[];
        }),
        uploadResult: vi.fn(async ({ stem, bytes, filename }) => ({
            url: `https://cdn.example/${filename}`,
            storageKey: `audio:${stem}`,
            bytes: bytes.byteLength,
            mimeType: "audio/wav",
            durationMs: 30_000,
        })),
        createResultNode: vi.fn(({ source: origin, stem, index }): CanvasNodeData => ({
            id: `result-${stem}-${index}`,
            type: CanvasNodeType.Audio,
            title: `${origin.title} · ${stem}`,
            position: { x: origin.position.x + origin.width + 96, y: origin.position.y + origin.height / 2 },
            width: 340,
            height: 160,
            metadata: { status: "success" },
        })),
        readCurrentNode: vi.fn(() => latest),
        commitDerived: vi.fn(() => true),
    };
    return {
        ports,
        service: createAudioStemService(ports),
        source,
        setLatest: (node: CanvasNodeData | undefined) => { latest = node; },
    };
}

test("双轨分离按阶段汇报进度，上传两轨后只提交一次派生节点，原音频不变", async () => {
    const { service, ports, source } = fixture();
    const progress: AudioStemProgress[] = [];
    const result = await service.run(source, {
        selection: "both",
        signal: new AbortController().signal,
        onProgress: (item) => progress.push(item),
    });
    expect(result.nodeIds).toEqual(["result-vocals-0", "result-instrumental-1"]);
    expect(progress[0]).toEqual({ phase: "reading", percent: 0 });
    expect(progress).toEqual(expect.arrayContaining([
        { phase: "model", percent: 0 },
        { phase: "model", percent: 50 },
        { phase: "inference", percent: 0 },
        { phase: "inference", percent: 50 },
        { phase: "saving", percent: 0 },
        { phase: "saving", percent: 50 },
        { phase: "saving", percent: 100 },
    ]));
    expect(ports.uploadResult).toHaveBeenCalledTimes(2);
    expect(ports.uploadResult).toHaveBeenNthCalledWith(1, expect.objectContaining({ stem: "vocals", filename: "访谈-人声.wav" }), expect.any(AbortSignal));
    expect(ports.createResultNode).toHaveBeenCalledTimes(2);
    expect(ports.commitDerived).toHaveBeenCalledOnce();
    const [committedSource, children] = vi.mocked(ports.commitDerived).mock.calls[0];
    expect(committedSource).toBe(source);
    expect(children.map((node) => node.id)).toEqual(["result-vocals-0", "result-instrumental-1"]);
    expect(source.metadata).toEqual({ storageKey: "resource:audio-1", content: "https://cdn.example/a.mp3", mimeType: "audio/mpeg", durationMs: 30_000, bytes: 1024 });
});

test("单选音轨只输出一个节点；能力不可用、超限或源失效在提交前拒绝", async () => {
    const vocals = fixture();
    const single = await vocals.service.run(vocals.source, { selection: "vocals", signal: new AbortController().signal });
    expect(single.nodeIds).toEqual(["result-vocals-0"]);
    expect(vocals.ports.uploadResult).toHaveBeenCalledOnce();

    const unavailable = fixture();
    vi.mocked(unavailable.ports.capability).mockReturnValue({ available: false, reason: "本机分离需要 HTTPS 或 localhost 安全环境" });
    await expect(unavailable.service.run(unavailable.source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("HTTPS");
    expect(unavailable.ports.readSource).not.toHaveBeenCalled();

    const oversized = fixture(audioNode({ durationMs: 181_000 }));
    await expect(oversized.service.run(oversized.source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("3 分钟");
    expect(oversized.ports.readSource).not.toHaveBeenCalled();

    const changed = fixture();
    vi.mocked(changed.ports.runInference).mockImplementation(async () => {
        changed.setLatest(audioNode({ locked: true }));
        return [
            { stem: "vocals", wav: wav(1) },
            { stem: "instrumental", wav: wav(2) },
        ];
    });
    await expect(changed.service.run(changed.source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("不可处理");
    expect(changed.ports.uploadResult).not.toHaveBeenCalled();
    expect(changed.ports.commitDerived).not.toHaveBeenCalled();
});

test("取消立即中止后续阶段并释放忙碌状态；提交失败不会写入半成品", async () => {
    const controller = new AbortController();
    const cancelled = fixture();
    vi.mocked(cancelled.ports.loadModel).mockImplementation(async () => {
        controller.abort(new DOMException("已取消分离", "AbortError"));
        controller.signal.throwIfAborted();
        return new ArrayBuffer(8);
    });
    await expect(cancelled.service.run(cancelled.source, { selection: "both", signal: controller.signal })).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.ports.runInference).not.toHaveBeenCalled();
    expect(cancelled.ports.commitDerived).not.toHaveBeenCalled();
    vi.mocked(cancelled.ports.loadModel).mockImplementation(async () => new ArrayBuffer(8));
    await expect(cancelled.service.run(cancelled.source, { selection: "vocals", signal: new AbortController().signal })).resolves.toMatchObject({ nodeIds: ["result-vocals-0"] });

    const failedCommit = fixture();
    vi.mocked(failedCommit.ports.commitDerived).mockReturnValue(false);
    await expect(failedCommit.service.run(failedCommit.source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("无法写入");
    expect(failedCommit.ports.commitDerived).toHaveBeenCalledOnce();
});

test("同一时间只允许一个分离任务，推理结果缺轨或失败后重试可恢复", async () => {
    const { service, ports, source } = fixture();
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    vi.mocked(ports.runInference).mockImplementation(async () => {
        await gate;
        return [
            { stem: "vocals", wav: wav(1) },
            { stem: "instrumental", wav: wav(2) },
        ];
    });
    const first = service.run(source, { selection: "both", signal: new AbortController().signal });
    await expect(service.run(source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("已有本机音频分离任务");
    release();
    await expect(first).resolves.toMatchObject({ nodeIds: ["result-vocals-0", "result-instrumental-1"] });

    const missing = fixture();
    vi.mocked(missing.ports.runInference).mockResolvedValueOnce([{ stem: "vocals", wav: wav(1) }]);
    await expect(missing.service.run(missing.source, { selection: "both", signal: new AbortController().signal })).rejects.toThrow("缺少所需音轨");
    expect(missing.ports.commitDerived).not.toHaveBeenCalled();
    await expect(missing.service.run(missing.source, { selection: "both", signal: new AbortController().signal })).resolves.toMatchObject({ nodeIds: ["result-vocals-0", "result-instrumental-1"] });
});
