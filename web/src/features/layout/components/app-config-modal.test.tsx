import { App } from "antd";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

const syncUserModelConfig = vi.fn();
vi.mock("@/shared/api/user-config", () => ({
    fetchUserConfig: vi.fn(async () => ({ modelConfig: null, syncCapabilities: { userData: true } })),
    syncUserModelConfig: (...args: unknown[]) => syncUserModelConfig(...args),
}));
vi.mock("@/shared/media/image-storage", () => ({ clearStorageConfigCache: vi.fn() }));
vi.mock("@/shared/components/workbench/model-picker", () => ({ ModelPicker: () => <div data-testid="model-picker" /> }));
vi.mock("@/shared/components/workbench/grok-tts-voice-select", () => ({ GrokTtsVoiceSelect: () => null }));
vi.mock("@/shared/components/workbench/minimax-tts-voice-select", () => ({ MiniMaxTtsVoiceSelect: () => null }));

import { AppPreferencesPanel } from "./app-config-modal";
import { useAccountCenterStore } from "@/shared/stores/use-account-center-store";
import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

describe("AppPreferencesPanel 保存关闭偏好分区", () => {
    beforeEach(() => {
        syncUserModelConfig.mockReset().mockResolvedValue({});
        useAccountCenterStore.setState({ open: true, section: "preferences" });
        useConfigStore.setState({ shouldPromptContinue: true });
        useUserStore.setState({ user: { id: "user-1", username: "tester", role: "user" } as never, status: "authenticated", isReady: true, isLoading: false });
    });

    it("保存成功后关闭偏好分区并清除继续提示，保留已保存提示文案", async () => {
        const successSpy = vi.spyOn(App, "useApp").mockReturnValue({ message: { success: vi.fn(), warning: vi.fn(), error: vi.fn() }, modal: {}, notification: {} } as never);
        render(
            <QueryClientProvider client={new QueryClient()}>
                <App>
                    <AppPreferencesPanel active />
                </App>
            </QueryClientProvider>,
        );
        await act(async () => {
            await vi.waitFor(() => expect(screen.getAllByTestId("model-picker").length).toBeGreaterThan(0));
        });
        await act(async () => {
            fireEvent.click(screen.getByRole("button", { name: /完\s*成/ }));
        });
        await vi.waitFor(() => expect(syncUserModelConfig).toHaveBeenCalledTimes(1));
        await vi.waitFor(() => expect(useAccountCenterStore.getState().open).toBe(false));
        expect(useConfigStore.getState().shouldPromptContinue).toBe(false);
        successSpy.mockRestore();
    });

    it("已移除失效生图兼容开关，保留视频同步音频偏好", async () => {
        render(
            <QueryClientProvider client={new QueryClient()}>
                <App>
                    <AppPreferencesPanel active />
                </App>
            </QueryClientProvider>,
        );
        expect(screen.queryByText("流式传输")).toBeNull();
        expect(screen.queryByText("返回 Base64")).toBeNull();
        expect(screen.queryByText("Codex CLI 兼容")).toBeNull();
        expect(screen.getByText("视频同步音频")).toBeTruthy();
        const switches = screen.getAllByRole("switch");
        expect(switches).toHaveLength(1);
        await act(async () => { useConfigStore.getState().updateConfig("videoGenerateAudio", "true"); });
        await vi.waitFor(() => expect(screen.getByRole("switch").getAttribute("aria-checked")).toBe("true"));
        await act(async () => {
            fireEvent.click(screen.getByRole("switch"));
        });
        await vi.waitFor(() => expect(useConfigStore.getState().config.videoGenerateAudio).toBe("false"));
    });
});
