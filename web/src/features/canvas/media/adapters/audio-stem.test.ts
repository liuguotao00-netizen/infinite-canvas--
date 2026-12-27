import { expect, test } from "vitest";
import type { AudioStemOutput, AudioStemWorkerMessage } from "../domain/audio-stem";
import { runAudioStemWorker } from "./audio-stem";

class FakeWorker {
    onmessage: ((event: MessageEvent<AudioStemWorkerMessage>) => void) | null = null;
    onerror: (() => void) | null = null;
    onmessageerror: (() => void) | null = null;
    terminated = false;
    sent = false;
    postMessage() {
        this.sent = true;
    }
    terminate() {
        this.terminated = true;
    }
    emit(message: AudioStemWorkerMessage) {
        this.onmessage?.({ data: message } as MessageEvent<AudioStemWorkerMessage>);
    }
}

const request = () => ({
    model: new ArrayBuffer(8),
    left: new Float32Array([0.1]),
    right: new Float32Array([0.2]),
    selection: "both" as const,
});

test("一次推理返回两轨并终止 Worker，进度限制在 0..1", async () => {
    const worker = new FakeWorker();
    const progress: number[] = [];
    const promise = runAudioStemWorker(worker as unknown as Worker, request(), new AbortController().signal, (value) => progress.push(value));
    worker.emit({ type: "progress", progress: 4 });
    worker.emit({ type: "progress", progress: Number.NaN });
    worker.emit({ type: "progress", progress: 0.4 });
    const outputs: AudioStemOutput[] = [
        { stem: "vocals", wav: new Uint8Array([1]) },
        { stem: "instrumental", wav: new Uint8Array([2]) },
    ];
    worker.emit({ type: "completed", outputs });
    expect((await promise).map((output) => output.stem)).toEqual(["vocals", "instrumental"]);
    expect(progress).toEqual([1, 0.4]);
    expect(worker.terminated).toBe(true);
});

test("运行中取消或预先取消均不遗留 Worker，取消后不发送请求", async () => {
    const worker = new FakeWorker();
    const controller = new AbortController();
    const promise = runAudioStemWorker(worker as unknown as Worker, request(), controller.signal, () => {});
    controller.abort();
    await expect(promise).rejects.toHaveProperty("name", "AbortError");
    expect(worker.terminated).toBe(true);

    const alreadyAborted = new AbortController();
    alreadyAborted.abort();
    const cancelled = new FakeWorker();
    await expect(runAudioStemWorker(cancelled as unknown as Worker, request(), alreadyAborted.signal, () => {})).rejects.toHaveProperty("name", "AbortError");
    expect(cancelled.sent).toBe(false);
    expect(cancelled.terminated).toBe(true);
});

test("失败、通信异常与运行错误都会结束推理并释放 Worker", async () => {
    for (const kind of ["failed", "onerror", "onmessageerror"] as const) {
        const worker = new FakeWorker();
        const promise = runAudioStemWorker(worker as unknown as Worker, request(), new AbortController().signal, () => {});
        if (kind === "failed") worker.emit({ type: "failed", error: "模型加载失败" });
        else worker[kind]?.();
        await expect(promise).rejects.toBeInstanceOf(Error);
        expect(worker.terminated).toBe(true);
    }
});
