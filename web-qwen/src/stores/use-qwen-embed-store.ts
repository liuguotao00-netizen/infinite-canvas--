"use client";

import { create } from "zustand";

type QwenEmbedState = {
    /** 是否处于千问嵌入会话（Portal/宿主已连接）。 */
    active: boolean;
    ready: boolean;
    error: string;
    hostConnected: boolean;
    setActive: (active: boolean) => void;
    setReady: (ready: boolean) => void;
    setError: (error: string) => void;
    setHostConnected: (connected: boolean) => void;
    reset: () => void;
};

export const useQwenEmbedStore = create<QwenEmbedState>((set) => ({
    active: false,
    ready: false,
    error: "",
    hostConnected: false,
    setActive: (active) => set({ active }),
    setReady: (ready) => set({ ready }),
    setError: (error) => set({ error }),
    setHostConnected: (hostConnected) => set({ hostConnected }),
    reset: () => set({ active: false, ready: false, error: "", hostConnected: false }),
}));

export function useIsQwenEmbed() {
    return useQwenEmbedStore((state) => state.active);
}
