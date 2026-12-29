import { releaseMediaElementDecoder } from "@/shared/lib/media-decoder";
import type { AudioPlaybackChannelEvent, AudioPlaybackChannelPort } from "../application/audio-playback";

/**
 * 单例音频通道适配器：全画布复用一个 HTMLAudioElement，只在首次播放时创建；
 * 元素事件转换为纯通道事件，由播放仲裁服务统一维护快照与切换。
 */
export function createBrowserAudioPlaybackChannel(): AudioPlaybackChannelPort {
    const listeners = new Set<(event: AudioPlaybackChannelEvent) => void>();
    let audio: HTMLAudioElement | null = null;

    const emit = (event: AudioPlaybackChannelEvent) => {
        listeners.forEach((listener) => listener(event));
    };

    const hasSource = (element: HTMLAudioElement) => Boolean(element.getAttribute("src"));

    const ensureAudio = () => {
        if (audio) return audio;
        if (typeof Audio === "undefined") throw new Error("当前环境不支持音频播放");
        const element = new Audio();
        element.preload = "auto";
        const durationMs = () => (Number.isFinite(element.duration) && element.duration > 0 ? Math.round(element.duration * 1000) : 0);
        element.addEventListener("loadedmetadata", () => {
            if (hasSource(element)) emit({ type: "loaded", durationMs: durationMs() });
        });
        element.addEventListener("durationchange", () => {
            if (hasSource(element) && durationMs() > 0) emit({ type: "loaded", durationMs: durationMs() });
        });
        element.addEventListener("timeupdate", () => {
            if (hasSource(element)) emit({ type: "time", currentTimeMs: Math.round(Math.max(0, element.currentTime) * 1000) });
        });
        element.addEventListener("playing", () => {
            if (hasSource(element)) emit({ type: "playing" });
        });
        element.addEventListener("pause", () => {
            if (hasSource(element) && !element.ended) emit({ type: "paused" });
        });
        element.addEventListener("ended", () => {
            emit({ type: "ended", durationMs: durationMs() });
        });
        element.addEventListener("error", () => {
            if (hasSource(element)) emit({ type: "error", message: "音频加载失败" });
        });
        audio = element;
        return element;
    };

    return {
        subscribe(listener) {
            listeners.add(listener);
            return () => listeners.delete(listener);
        },
        load(url) {
            const element = ensureAudio();
            element.src = url;
            element.load();
        },
        async play() {
            await ensureAudio().play();
        },
        pause() {
            audio?.pause();
        },
        stop() {
            if (!audio) return;
            releaseMediaElementDecoder(audio);
        },
        seek(timeMs) {
            if (!audio) return;
            audio.currentTime = Math.max(0, timeMs) / 1000;
        },
        currentTimeMs() {
            return audio ? Math.round(Math.max(0, audio.currentTime) * 1000) : 0;
        },
    };
}
