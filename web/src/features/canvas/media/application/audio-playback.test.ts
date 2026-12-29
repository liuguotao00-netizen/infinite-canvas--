import { expect, test, vi } from "vitest";
import { createAudioPlaybackService, type AudioPlaybackChannelEvent, type AudioPlaybackChannelPort } from "./audio-playback";
import type { AudioPlaybackSource } from "../domain/audio-playback";

class FakeChannel implements AudioPlaybackChannelPort {
    listeners = new Set<(event: AudioPlaybackChannelEvent) => void>();
    loads: string[] = [];
    plays = 0;
    pauses = 0;
    stops = 0;
    seeks: number[] = [];
    currentSeconds = 0;
    currentDurationMs = 3000;
    playDelay: Promise<void> | null = null;

    subscribe(listener: (event: AudioPlaybackChannelEvent) => void) {
        this.listeners.add(listener);
        return () => this.listeners.delete(listener);
    }
    load(url: string) {
        this.loads.push(url);
        this.currentSeconds = 0;
    }
    async play() {
        this.plays += 1;
        if (this.playDelay) await this.playDelay;
        this.emit({ type: "playing" });
    }
    pause() {
        this.pauses += 1;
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

const source = (nodeId: string, extra: Partial<AudioPlaybackSource> = {}): AudioPlaybackSource => ({
    nodeId,
    url: `https://cdn.example/${nodeId}.mp3`,
    storageKey: `resource:${nodeId}`,
    ...extra,
});

test("单例音频通道切换节点时上一节点回到 idle，只通知活动节点", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    let aUpdates = 0;
    let bUpdates = 0;
    const offA = playback.subscribe("a", () => { aUpdates += 1; });
    const offB = playback.subscribe("b", () => { bUpdates += 1; });

    expect(playback.getSnapshot("a")).toEqual({ nodeId: "a", phase: "idle", currentTimeMs: 0, durationMs: 0 });
    await playback.toggle(source("a"));
    expect(channel.loads).toEqual(["https://cdn.example/a.mp3"]);
    expect(playback.getSnapshot("a").phase).toBe("playing");
    await playback.toggle(source("b"));
    expect(channel.loads).toEqual(["https://cdn.example/a.mp3", "https://cdn.example/b.mp3"]);
    expect(playback.getSnapshot("a").phase).toBe("idle");
    expect(playback.getSnapshot("b").phase).toBe("playing");

    const before = aUpdates;
    channel.currentSeconds = 1.25;
    channel.emit({ type: "time", currentTimeMs: 1250 });
    expect(playback.getSnapshot("b").currentTimeMs).toBe(1250);
    expect(aUpdates).toBe(before);
    expect(bUpdates).toBeGreaterThan(0);
    offA();
    offB();
});

test("未播放前 seek 不自动播放，加载后停在目标位置", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    const pending = playback.seek("seek", 1200, source("seek", { durationMs: 3000 }));
    await pending;
    expect(channel.plays).toBe(0);
    expect(channel.loads).toHaveLength(1);
    expect(playback.getSnapshot("seek").phase).toBe("loading");
    channel.currentDurationMs = 3000;
    channel.emit({ type: "loaded", durationMs: 3000 });
    expect(channel.seeks).toEqual([1200]);
    expect(playback.getSnapshot("seek")).toMatchObject({ phase: "paused", currentTimeMs: 1200, durationMs: 3000 });
});

test("支持暂停、恢复、结束重播与 seek 边界限制", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    const audio = source("a");
    await playback.toggle(audio);
    channel.emit({ type: "loaded", durationMs: 3000 });
    await playback.toggle(audio);
    expect(playback.getSnapshot("a").phase).toBe("paused");
    await playback.toggle(audio);
    expect(channel.plays).toBe(2);
    expect(playback.getSnapshot("a").phase).toBe("playing");

    await playback.seek("a", 1500);
    expect(playback.getSnapshot("a").currentTimeMs).toBe(1500);
    expect(channel.seeks).toEqual([1500]);

    channel.currentSeconds = 3;
    channel.emit({ type: "ended", durationMs: 3000 });
    expect(playback.getSnapshot("a")).toMatchObject({ phase: "ended", currentTimeMs: 3000 });

    await playback.seek("a", 1200);
    expect(playback.getSnapshot("a")).toMatchObject({ phase: "paused", currentTimeMs: 1200 });

    await playback.seek("a", 99_000);
    expect(playback.getSnapshot("a").currentTimeMs).toBe(3000);
});

test("全画布仲裁：开始音频时暂停视频，开始视频时停止音频并暂停其他视频", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    const pauseVideoA = vi.fn();
    const pauseVideoB = vi.fn();
    const offA = playback.registerExternal("video:a", pauseVideoA);
    playback.registerExternal("video:b", pauseVideoB);

    await playback.toggle(source("audio"));
    expect(playback.getSnapshot("audio").phase).toBe("playing");
    expect(pauseVideoA).toHaveBeenCalledOnce();
    expect(pauseVideoB).toHaveBeenCalledOnce();

    pauseVideoA.mockClear();
    pauseVideoB.mockClear();
    playback.claimExternal("video:a");
    expect(playback.getSnapshot("audio").phase).toBe("idle");
    expect(channel.stops).toBe(1);
    expect(pauseVideoB).toHaveBeenCalledOnce();
    expect(pauseVideoA).not.toHaveBeenCalled();

    pauseVideoA.mockClear();
    pauseVideoB.mockClear();
    await playback.toggle(source("audio2"));
    expect(pauseVideoA).toHaveBeenCalledOnce();
    expect(pauseVideoB).toHaveBeenCalledOnce();
    offA();
});

test("同一 storageKey 的解析地址刷新不会打断暂停与恢复", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    const first = source("refresh", { url: "/api/resources/r/file", mimeType: "audio/mpeg" });
    const refreshed = source("refresh", { url: "https://cdn.example/signed.mp3", mimeType: "audio/mpeg" });
    await playback.toggle(first);
    channel.emit({ type: "loaded", durationMs: 3000 });
    await playback.toggle(refreshed);
    expect(channel.loads).toHaveLength(1);
    expect(playback.getSnapshot("refresh").phase).toBe("paused");
    await playback.toggle(refreshed);
    expect(playback.getSnapshot("refresh").phase).toBe("playing");
    expect(channel.plays).toBe(2);
});

test("加载播放中被暂停/取消后，迟到完成的 play 不会把快照改回播放", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    let release!: () => void;
    channel.playDelay = new Promise<void>((resolve) => { release = resolve; });
    const pending = playback.toggle(source("cancel"));
    expect(playback.getSnapshot("cancel").phase).toBe("loading");
    playback.pause("cancel");
    expect(playback.getSnapshot("cancel").phase).toBe("paused");
    release();
    await pending;
    expect(playback.getSnapshot("cancel").phase).toBe("paused");
    await playback.toggle(source("cancel"));
    expect(playback.getSnapshot("cancel").phase).toBe("playing");
    expect(channel.plays).toBe(2);
});

test("空地址报错不加载通道；dispose 释放通道与监听", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);
    await playback.toggle(source("missing", { url: "" }));
    expect(channel.loads).toHaveLength(0);
    expect(playback.getSnapshot("missing")).toMatchObject({ phase: "error", error: "找不到音频原件" });

    await playback.toggle(source("a"));
    const listener = vi.fn();
    playback.subscribe("a", listener);
    playback.dispose();
    expect(channel.stops).toBe(1);
    expect(playback.getSnapshot("a").phase).toBe("idle");
    listener.mockClear();
    channel.emit({ type: "time", currentTimeMs: 2000 });
    expect(listener).not.toHaveBeenCalled();
});

test("hasActiveAudio 权威反映音频通道播放/加载与暂停/结束/抢占/释放状态", async () => {
    const channel = new FakeChannel();
    const playback = createAudioPlaybackService(channel);

    expect(playback.hasActiveAudio()).toBe(false);

    let release!: () => void;
    channel.playDelay = new Promise<void>((resolve) => { release = resolve; });
    const pending = playback.toggle(source("a"));
    // loading 阶段即视为音频活跃，抑制视频悬停速览
    expect(playback.hasActiveAudio()).toBe(true);

    release();
    await pending;
    expect(playback.getSnapshot("a").phase).toBe("playing");
    expect(playback.hasActiveAudio()).toBe(true);

    playback.pause("a");
    expect(playback.hasActiveAudio()).toBe(false);

    channel.playDelay = null;
    channel.emit({ type: "loaded", durationMs: 3000 });
    await playback.toggle(source("a"));
    expect(playback.hasActiveAudio()).toBe(true);

    channel.emit({ type: "ended", durationMs: 3000 });
    expect(playback.hasActiveAudio()).toBe(false);

    await playback.toggle(source("b"));
    expect(playback.hasActiveAudio()).toBe(true);
    playback.claimExternal("video:v1");
    expect(playback.hasActiveAudio()).toBe(false);

    await playback.toggle(source("c"));
    expect(playback.hasActiveAudio()).toBe(true);
    playback.dispose();
    expect(playback.hasActiveAudio()).toBe(false);
});
