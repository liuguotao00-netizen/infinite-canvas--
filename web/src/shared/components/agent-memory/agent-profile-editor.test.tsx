import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App as AntdApp, ConfigProvider } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { AgentProfileView } from "@/shared/api/agent-profile";
import { ApiError } from "@/shared/api/client";

const mocks = vi.hoisted(() => ({ fetchProfile: vi.fn(), saveProfile: vi.fn() }));

vi.mock("@/shared/api/agent-profile", async () => {
    const actual = await vi.importActual<typeof import("@/shared/api/agent-profile")>("@/shared/api/agent-profile");
    return {
        ...actual,
        fetchAgentProfile: (...args: unknown[]) => mocks.fetchProfile(...args),
        saveAgentProfile: (...args: unknown[]) => mocks.saveProfile(...args),
    };
});

import { AgentProfileEditor } from "./agent-profile-editor";

const view: AgentProfileView = {
    revision: "user::1|canvas:p1:1",
    hash: "h",
    layers: [
        { scope: "user", content: "历史内容", revision: 1 },
        { scope: "canvas", canvasId: "p1", content: "画布偏好", revision: 1 },
    ],
};

function renderEditor() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    const view = render(
        <QueryClientProvider client={client}>
            <ConfigProvider>
                <AntdApp>
                    <AgentProfileEditor userId="u1" canvasId="p1" scope="canvas" title="当前画布长期偏好" />
                </AntdApp>
            </ConfigProvider>
        </QueryClientProvider>,
    );
    return { ...view, client };
}

describe("AgentProfileEditor", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({ matches: false, media: query, onchange: null, addListener: () => undefined, removeListener: () => undefined, addEventListener: () => undefined, removeEventListener: () => undefined, dispatchEvent: () => false }),
        });
        mocks.fetchProfile.mockReset();
        mocks.saveProfile.mockReset();
        mocks.fetchProfile.mockResolvedValue(view);
    });

    test("saves canvas profile with expectedRevision and refreshes revision", async () => {
        mocks.saveProfile.mockResolvedValue({
            ...view,
            layers: [
                { scope: "user", content: "历史内容", revision: 1 },
                { scope: "canvas", canvasId: "p1", content: "新画布偏好", revision: 2 },
            ],
        });
        renderEditor();
        const textarea = await screen.findByLabelText("当前画布长期偏好");
        await waitFor(() => expect((textarea as HTMLTextAreaElement).value).toBe("画布偏好"));
        fireEvent.change(textarea, { target: { value: "新画布偏好" } });
        fireEvent.click(screen.getByRole("button", { name: /保存偏好/ }));
        await waitFor(() => expect(mocks.saveProfile).toHaveBeenCalledWith({
            scope: "canvas", canvasId: "p1", content: "新画布偏好", expectedRevision: 1,
        }));
        expect(await screen.findByText("版本 2")).toBeTruthy();
    });

    test("shows a conflict hint when profile revision is stale", async () => {
        mocks.saveProfile.mockRejectedValue(new ApiError("revision conflict", 409));
        renderEditor();
        const textarea = await screen.findByLabelText("当前画布长期偏好");
        await waitFor(() => expect((textarea as HTMLTextAreaElement).value).toBe("画布偏好"));
        fireEvent.change(textarea, { target: { value: "并发修改" } });
        fireEvent.click(screen.getByRole("button", { name: /保存偏好/ }));
        await waitFor(() => expect(mocks.saveProfile).toHaveBeenCalledWith({
            scope: "canvas", canvasId: "p1", content: "并发修改", expectedRevision: 1,
        }));
        expect((await screen.findAllByText("长期偏好已被其他操作修改，请刷新后重新编辑")).length).toBeGreaterThan(0);
    });

    test("preserves unsaved dirty draft on background refetch until user explicitly refreshes", async () => {
        const { client } = renderEditor();
        const textarea = (await screen.findByLabelText("当前画布长期偏好")) as HTMLTextAreaElement;
        await waitFor(() => expect(textarea.value).toBe("画布偏好"));

        fireEvent.change(textarea, { target: { value: "尚未保存的画布草稿" } });
        expect(textarea.value).toBe("尚未保存的画布草稿");

        // 后台 refetch 返回新服务端内容时，不应覆写用户正在编辑的草稿
        mocks.fetchProfile.mockResolvedValue({
            ...view,
            revision: "user::1|canvas:p1:2",
            layers: [
                { scope: "user", content: "历史内容", revision: 1 },
                { scope: "canvas", canvasId: "p1", content: "远端新偏好", revision: 2 },
            ],
        });
        await client.refetchQueries();
        await waitFor(() => expect(mocks.fetchProfile).toHaveBeenCalledTimes(2));
        expect((screen.getByLabelText("当前画布长期偏好") as HTMLTextAreaElement).value).toBe("尚未保存的画布草稿");

        // 用户主动点击“刷新”后才显式同步最新远端内容
        fireEvent.click(screen.getByRole("button", { name: /刷\s*新/ }));
        await waitFor(() => expect((screen.getByLabelText("当前画布长期偏好") as HTMLTextAreaElement).value).toBe("远端新偏好"));
    });
});
