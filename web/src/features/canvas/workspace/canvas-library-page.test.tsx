import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "antd";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useCanvasStore } from "@/features/canvas";
import { useCanvasUiStore } from "./stores/use-canvas-ui-store";
import { useUserStore } from "@/shared/stores/use-user-store";

vi.mock("@/shared/api/user-data", async (importOriginal) => {
    const actual = await importOriginal<typeof import("@/shared/api/user-data")>();
    return {
        ...actual,
        listRemoteCanvasProjectsPage: vi.fn(async () => ({
            projects: [],
            page: 1,
            pageSize: 40,
            total: 0,
            hasMore: false,
        })),
    };
});

vi.mock("./components/canvas-project-card", () => ({
    CanvasProjectCard: ({ project }: { project: { id: string; title: string } }) => (
        <div data-testid={`project-card-${project.id}`}>{project.title}</div>
    ),
}));

vi.mock("./components/canvas-recovery-panel", () => ({
    CanvasRecoveryPanel: () => null,
}));

vi.mock("./components/canvas-delete-projects-dialog", () => ({
    CanvasDeleteProjectsDialog: () => null,
}));

import CanvasLibraryPage from "./canvas-library-page";

function renderLibraryPage() {
    const queryClient = new QueryClient({
        defaultOptions: { queries: { retry: false } },
    });
    return render(
        <QueryClientProvider client={queryClient}>
            <MemoryRouter>
                <App>
                    <CanvasLibraryPage />
                </App>
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

function makeProject(id: string, title: string) {
    const now = "2026-12-29T08:00:00.000Z";
    return {
        id,
        title,
        createdAt: now,
        updatedAt: now,
        nodes: [],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "dots" as const,
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 320 },
        agentPanel: { open: false, width: 360 },
    };
}

beforeEach(() => {
    useUserStore.setState({ user: null, isReady: true });
    useCanvasStore.setState({
        hydrated: true,
        projects: [makeProject("p1", "画布一"), makeProject("p2", "画布二")],
    });
    useCanvasUiStore.setState({
        selectedProjectIds: [],
        deleteProjectIds: [],
    });
});

afterEach(() => {
    useCanvasStore.setState({ projects: [] });
    useCanvasUiStore.setState({ selectedProjectIds: [], deleteProjectIds: [] });
});

describe("CanvasLibraryPage（无「删除已加载」常驻按钮 + 勾选后浮现批量操作条）", () => {
    it("常态顶栏只保留「新建画布」与「导入画布」，绝不显示「删除已加载」高危按钮", () => {
        renderLibraryPage();
        expect(screen.queryByRole("button", { name: /删除已加载/ })).toBeNull();
        expect(screen.getAllByRole("button", { name: /新建画布/ }).length).toBeGreaterThanOrEqual(1);
        expect(screen.getByRole("button", { name: /导入画布/ })).toBeInTheDocument();
        expect(screen.queryByLabelText("已选画布批量操作")).toBeNull();
    });

    it("选中画布后浮现上下文批量操作条，支持全选当前列表、取消选择与删除所选", () => {
        useCanvasUiStore.setState({ selectedProjectIds: ["p1"] });
        renderLibraryPage();

        expect(screen.getByLabelText("已选画布批量操作")).toBeInTheDocument();
        expect(screen.getByText("已选 1 个画布")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "全选当前列表" }));
        expect(useCanvasUiStore.getState().selectedProjectIds).toEqual(["p1", "p2"]);
        expect(screen.getByText("已选 2 个画布")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "删除" }));
        expect(useCanvasUiStore.getState().deleteProjectIds).toEqual(["p1", "p2"]);

        fireEvent.click(screen.getByRole("button", { name: "取消选择" }));
        expect(useCanvasUiStore.getState().selectedProjectIds).toEqual([]);
        expect(screen.queryByLabelText("已选画布批量操作")).toBeNull();
    });
});
