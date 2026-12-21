import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/shared/api/client", () => ({
    apiGet: vi.fn(),
}));

import { apiGet } from "@/shared/api/client";
import { listAdminChannelModelBindableProtocols } from "./bindable-protocols";

const mockedApiGet = vi.mocked(apiGet);

describe("listAdminChannelModelBindableProtocols", () => {
    beforeEach(() => {
        mockedApiGet.mockReset();
    });

    it("直读后台 bindable-protocols 的 data.protocols，并透传 capability 与 AbortSignal", async () => {
        const protocols = [
            {
                providerId: "openai-image",
                pluginId: "openai-image-plugin",
                label: "OpenAI 图片",
                capabilities: ["image"],
                enabled: true,
                version: "1.2.0",
                imageParameters: [{ name: "size", label: "尺寸" }],
            },
            {
                providerId: "runninghub-workflow-image",
                pluginId: "runninghub-workflow-provider",
                label: "RunningHub 图片工作流",
                capabilities: ["image"],
                enabled: false,
                unavailableReason: "RunningHub 工作流插件未启用",
            },
            {
                providerId: "comfyui-workflow-image",
                pluginId: "",
                label: "ComfyUI 图片工作流",
                capabilities: ["image"],
                enabled: true,
            },
        ];
        mockedApiGet.mockResolvedValue({ protocols });
        const signal = new AbortController().signal;

        await expect(listAdminChannelModelBindableProtocols("image", signal)).resolves.toEqual(protocols);
        expect(mockedApiGet).toHaveBeenCalledWith(
            "/api/admin/channels/models/bindable-protocols",
            { capability: "image" },
            signal,
        );
    });

    it("未传 capability 时不带查询参数，缺省 protocols 视为空列表", async () => {
        mockedApiGet.mockResolvedValue({});
        const signal = new AbortController().signal;
        await expect(listAdminChannelModelBindableProtocols(undefined, signal)).resolves.toEqual([]);
        expect(mockedApiGet).toHaveBeenCalledWith("/api/admin/channels/models/bindable-protocols", undefined, signal);
    });

    it("请求失败原样抛出，不回退本地拼装", async () => {
        mockedApiGet.mockRejectedValue(new Error("forbidden"));
        await expect(listAdminChannelModelBindableProtocols("video")).rejects.toThrow("forbidden");
    });
});
