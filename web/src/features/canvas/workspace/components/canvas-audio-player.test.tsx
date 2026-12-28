import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { createAudioPlaybackService, type AudioPlaybackChannelEvent, type AudioPlaybackChannelPort } from "../../media/application/audio-playback";
import { createAudioWaveformService } from "../../media/application/audio-waveform";
import { AUDIO_WAVEFORM_BARS } from "../../media/domain/audio-waveform";
import { CanvasAudioPlayer } from "./canvas-audio-player";
import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "./canvas-media-runtime";

class FakeChannel implements AudioPlaybackChannelPort {
    listeners = new Set<(event: AudioPlaybackChannelEvent) => void>();
    loads: string[] = [];
    seeks: number[] = [];
    stops = 0;
    currentSeconds = 0;
    playGate: Promise<void> | null = null;

    subscribe(listener: (event: AudioPlaybackChannelEvent) => void) {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }
    load(url: string) {
        this.loads.push(url);
        this.currentSeconds = 0;
    }
    async play() {
        if (this.playGate) await this.playGate;
        this.emit({ type: "playing" });
    }
    pause() {
        this.emit({ type: "paused" });
    }
    stop() {
        this.stops += 1;
        this.currentSeconds = 0;
    }
    seek(timeMs: number) {
        this.seeks.push(timeMs);
        this.currentSeconds = timeMs / 1000;
    }
    currentTimeMs() {
        return Math.round(this.currentSeconds * 1000);
    }
    emit(event: AudioPlaybackChannelEvent) {
        this.listeners.forEach((listener) => listener(event));
    }
}

function audioNode(metadata: CanvasNodeData["metadata"] = {}): CanvasNodeData {
    return {
        id: "audio-node",
        type: CanvasNodeType.Audio,
        title: "访谈音频",
        position: { x: 0, y: 0 },
        width: 340,
        height: 160,
        metadata: { content: "data:audio/mpeg;base64,AAAA", mimeType: "audio/mpeg", durationMs: 10_000, ...metadata },
    };
}

function setup(node = audioNode()) {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    const decode = vi.fn(async () => ({ peaks: Array(AUDIO_WAVEFORM_BARS).fill(0.6), durationMs: 10_000 }));
    const waveform = createAudioWaveformService({ decode });
    const persistNodeMetadata = vi.fn(() => true);
    const runtime: CanvasMediaRuntime = { playback, waveform, persistNodeMetadata };
    const rendered = render(
        <CanvasMediaRuntimeProvider value={runtime}>
            <CanvasAudioPlayer node={node} theme={canvasThemes.light} />
        </CanvasMediaRuntimeProvider>,
    );
    return { ...rendered, channel, playback, decode, persistNodeMetadata, node };
}

test("播放按钮启动唯一音频通道，解码后持久化波形与版本", async () => {
    const { channel, decode, persistNodeMetadata } = setup();
    expect(screen.getByText("访谈音频")).toBeTruthy();
    expect(screen.getByRole("slider", { name: "访谈音频 波形进度" })).toBeTruthy();

    await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "播放 访谈音频" }));
    });
    expect(channel.loads).toEqual(["data:audio/mpeg;base64,AAAA"]);
    await waitFor(() => expect(screen.getByRole("button", { name: "暂停 访谈音频" })).toBeTruthy());
    await waitFor(() => expect(persistNodeMetadata).toHaveBeenCalledOnce());
    expect(decode).toHaveBeenCalledOnce();
    expect(persistNodeMetadata).toHaveBeenCalledWith(
        "audio-node",
        { waveform: Array(AUDIO_WAVEFORM_BARS).fill(0.6), waveformVersion: 2, durationMs: 10_000 },
        { storageKey: undefined, content: "data:audio/mpeg;base64,AAAA" },
    );
});

test("键盘方向键按当前时长跳转并同步无障碍进度值", async () => {
    const { channel } = setup();
    await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "播放 访谈音频" }));
    });
    const slider = screen.getByRole("slider", { name: "访谈音频 波形进度" });
    fireEvent.keyDown(slider, { key: "ArrowRight" });
    expect(channel.seeks).toContain(5000);
    expect(slider.getAttribute("aria-valuenow")).toBe("5000");
    fireEvent.keyDown(slider, { key: "Home" });
    expect(channel.seeks.at(-1)).toBe(0);
    expect(slider.getAttribute("aria-valuenow")).toBe("0");
    fireEvent.keyDown(slider, { key: "End" });
    expect(slider.getAttribute("aria-valuenow")).toBe("10000");
});

test("已有当前版本波形时复用元数据，不重复解码", async () => {
    const peaks = Array(AUDIO_WAVEFORM_BARS).fill(0.4);
    const { decode } = setup(audioNode({ waveform: peaks, waveformVersion: 2 }));
    await act(async () => {
        await Promise.resolve();
    });
    expect(decode).not.toHaveBeenCalled();
});

test("加载态禁用按钮，错误态给出明确提示；无原件时不冒充可播放", async () => {
    const { channel, unmount } = setup();
    let release!: () => void;
    channel.playGate = new Promise<void>((resolve) => { release = resolve; });
    await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "播放 访谈音频" }));
    });
    const loadingButton = screen.getByRole("button", { name: "播放 访谈音频" }) as HTMLButtonElement;
    expect(loadingButton.disabled).toBe(true);
    expect(screen.getByRole("slider").getAttribute("aria-busy")).toBe("true");
    await act(async () => {
        release();
        await Promise.resolve();
    });
    await waitFor(() => expect(screen.getByRole("button", { name: "暂停 访谈音频" })).toBeTruthy());
    act(() => channel.emit({ type: "error", message: "音频加载失败" }));
    expect(screen.getByRole("alert").textContent).toContain("音频加载失败");
    unmount();

    const missing = setup(audioNode({ content: undefined, storageKey: "audio:scope:missing" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("找不到音频原件");
    expect((screen.getByRole("button", { name: "播放 访谈音频" }) as HTMLButtonElement).disabled).toBe(true);
    expect(missing.decode).not.toHaveBeenCalled();
});

test("卸载音频节点时停止播放并释放唯一通道", async () => {
    const { channel, playback, unmount } = setup();
    await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "播放 访谈音频" }));
    });
    await waitFor(() => expect(playback.getSnapshot("audio-node").phase).toBe("playing"));
    unmount();
    expect(channel.stops).toBe(1);
    expect(playback.getSnapshot("audio-node").phase).toBe("idle");
});

test("节点无关 metadata 字段更新时不会中断并重复启动波形解码", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    let resolveDecode!: (value: { peaks: number[]; durationMs: number }) => void;
    const decode = vi.fn(
        () => new Promise<{ peaks: number[]; durationMs: number }>((resolve) => { resolveDecode = resolve; }),
    );
    const waveform = createAudioWaveformService({ decode });
    const runtime: CanvasMediaRuntime = { playback, waveform, persistNodeMetadata: vi.fn(() => true) };

    const first = audioNode({ prompt: "v1" });
    const { rerender } = render(
        <CanvasMediaRuntimeProvider value={runtime}>
            <CanvasAudioPlayer node={first} theme={canvasThemes.light} />
        </CanvasMediaRuntimeProvider>,
    );
    expect(decode).toHaveBeenCalledTimes(1);

    // 修改无关 metadata 引用（如 prompt/locked），波形解码不应被中断重启
    const updated = audioNode({ prompt: "v2", locked: true });
    rerender(
        <CanvasMediaRuntimeProvider value={runtime}>
            <CanvasAudioPlayer node={updated} theme={canvasThemes.light} />
        </CanvasMediaRuntimeProvider>,
    );
    expect(decode).toHaveBeenCalledTimes(1);
    await act(async () => {
        resolveDecode({ peaks: Array(AUDIO_WAVEFORM_BARS).fill(0.5), durationMs: 10_000 });
        await Promise.resolve();
    });
    expect(decode).toHaveBeenCalledTimes(1);
});

test("音频播放器顶栏内联展示上传与存储状态（已上传 / 仅本机 / 未上传）", () => {
    const uploaded = setup(audioNode({ storageKey: "resource:audio-1" }));
    expect(uploaded.container.querySelector("[data-audio-storage-status]")?.textContent).toBe("已上传");
    uploaded.unmount();

    const local = setup(audioNode({ storageKey: "idb:audio-1" }));
    expect(local.container.querySelector("[data-audio-storage-status]")?.textContent).toBe("仅本机");
    local.unmount();

    const unsaved = setup(audioNode({ storageKey: undefined }));
    expect(unsaved.container.querySelector("[data-audio-storage-status]")?.textContent).toBe("未上传");
});
