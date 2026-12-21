"use client";

import { create } from "zustand";
import { createJSONStorage, persist } from "zustand/middleware";

import { indexedDbStorage } from "@/shared/lib/indexed-db-storage";
import type { PluginInstallation, PluginManifest, UserPluginState } from "@/shared/types/plugin-types";
import type { PluginStatePort } from "@/shared/types/state-ports";

export const PLUGIN_STORE_KEY = "mfncanvas:plugin-store";

type PluginStore = {
    hydrated: boolean;
    installations: PluginInstallation[];
    runtimeStatuses: Record<string, string>;
    pluginStates: Record<string, UserPluginState>;
    ensurePlugin: (manifest: PluginManifest) => void;
    setRuntimeStatuses: (statuses: Record<string, string>) => void;
    setPluginStates: (states: Record<string, UserPluginState>) => void;
    setEnabled: (pluginId: string, enabled: boolean) => void;
    updateConfig: (pluginId: string, config: Record<string, string | number | boolean>) => void;
    setError: (pluginId: string, error?: string) => void;
};

function now() {
    return new Date().toISOString();
}

export const usePluginStore = create<PluginStore>()(
    persist(
        (set) => ({
            hydrated: false,
            installations: [],
            runtimeStatuses: {},
            pluginStates: {},
            ensurePlugin: (manifest) =>
                set((state) => {
                    const current = state.installations.find((item) => item.manifest.id === manifest.id);
                    if (current && current.manifest.version === manifest.version) return { hydrated: true };
                    const timestamp = now();
                    const next: PluginInstallation = current
                        ? { ...current, manifest, updatedAt: timestamp }
                        : { manifest, enabled: false, config: {}, installedAt: timestamp, updatedAt: timestamp };
                    return { hydrated: true, installations: [...state.installations.filter((item) => item.manifest.id !== manifest.id), next] };
                }),
            setEnabled: (pluginId, enabled) =>
                set((state) => ({
                    installations: state.installations.map((item) =>
                        item.manifest.id === pluginId ? { ...item, enabled, updatedAt: now(), lastError: undefined } : item,
                    ),
                })),
            setRuntimeStatuses: (runtimeStatuses) => set({ runtimeStatuses }),
            setPluginStates: (pluginStates) => set({ pluginStates }),
            updateConfig: (pluginId, config) =>
                set((state) => ({
                    installations: state.installations.map((item) =>
                        item.manifest.id === pluginId ? { ...item, config: { ...item.config, ...config }, updatedAt: now() } : item,
                    ),
                })),
            setError: (pluginId, error) =>
                set((state) => ({
                    installations: state.installations.map((item) => (item.manifest.id === pluginId ? { ...item, lastError: error, updatedAt: now() } : item)),
                })),
        }),
        {
            name: PLUGIN_STORE_KEY,
            storage: createJSONStorage(() => indexedDbStorage),
            partialize: (state) => ({ installations: state.installations }),
            onRehydrateStorage: () => (state) => {
                if (state) usePluginStore.setState({ hydrated: true });
            },
        },
    ),
);

function isPluginEffectivelyEnabled(pluginId: string) {
    const state = usePluginStore.getState();
    const serverState = state.pluginStates[pluginId];
    if (serverState) return serverState.effectiveEnabled;
    if (pluginId in state.runtimeStatuses) return state.runtimeStatuses[pluginId] === "enabled";
    return Boolean(state.installations.find((item) => item.manifest.id === pluginId)?.enabled);
}
/** 插件状态端口：由组合根显式注入到外部资源同步服务，不依赖全局注册表。 */
export const pluginStatePort: PluginStatePort = {
    getInstallations: () => usePluginStore.getState().installations,
    isEffectivelyEnabled: isPluginEffectivelyEnabled,
};
