import { createContext, useContext, type ReactNode } from "react";
import type { CanvasNodeMetadata } from "@/shared/types/canvas";
import type { AudioPlaybackService } from "../../media/application/audio-playback";
import type { AudioWaveformService } from "../../media/application/audio-waveform";

/** 媒体运行端口由项目会话组合根注入；组件只消费显式端口，不直接访问适配器或全局单例。 */
export type CanvasMediaRuntime = {
    playback: AudioPlaybackService;
    waveform: AudioWaveformService;
    persistNodeMetadata(
        nodeId: string,
        patch: Partial<CanvasNodeMetadata>,
        identity: { storageKey?: string; content?: string },
    ): boolean;
};

const CanvasMediaRuntimeContext = createContext<CanvasMediaRuntime | null>(null);

export function CanvasMediaRuntimeProvider({ value, children }: { value: CanvasMediaRuntime; children: ReactNode }) {
    return <CanvasMediaRuntimeContext.Provider value={value}>{children}</CanvasMediaRuntimeContext.Provider>;
}

export function useCanvasMediaRuntime() {
    const runtime = useContext(CanvasMediaRuntimeContext);
    if (!runtime) throw new Error("画布媒体运行时尚未装配");
    return runtime;
}
