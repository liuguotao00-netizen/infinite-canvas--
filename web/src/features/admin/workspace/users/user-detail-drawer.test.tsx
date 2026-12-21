import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const fetchAdminUserDetail = vi.fn();
const fetchAdminUserStorage = vi.fn();
const fetchAdminUserLedger = vi.fn();
const fetchAdminUserTasks = vi.fn();
const fetchAdminUserAuditEvents = vi.fn();

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminUserDetail: (...args: unknown[]) => fetchAdminUserDetail(...args),
        fetchAdminUserStorage: (...args: unknown[]) => fetchAdminUserStorage(...args),
        fetchAdminUserLedger: (...args: unknown[]) => fetchAdminUserLedger(...args),
        fetchAdminUserTasks: (...args: unknown[]) => fetchAdminUserTasks(...args),
        fetchAdminUserAuditEvents: (...args: unknown[]) => fetchAdminUserAuditEvents(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import { UserDetailDrawer } from "./user-detail-drawer";

const adminUser = {
    id: "user-1",
    username: "tester",
    avatarUrl: "",
    role: "user" as const,
    credits: 0,
    phone: "13800138000",
    status: "active" as const,
    lastLoginAt: "",
    createdAt: "2026-12-20T00:00:00Z",
    updatedAt: "2026-12-20T00:00:00Z",
    userGroup: "default",
};

function cardContaining(text: string) {
    const cards = Array.from(document.querySelectorAll<HTMLElement>(".ant-card"))
        .filter((card) => card.textContent?.includes(text))
        .sort((a, b) => (a.textContent?.length || 0) - (b.textContent?.length || 0));
    if (!cards[0]) throw new Error(`未找到卡片：${text}`);
    return cards[0];
}

function renderDrawer() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <App>
                <UserDetailDrawer user={adminUser} groups={[]} onClose={vi.fn()} onAdjust={vi.fn()} />
            </App>
        </QueryClientProvider>,
    );
}

describe("UserDetailDrawer 详情分区错误", () => {
    beforeEach(() => {
        fetchAdminUserDetail.mockReset().mockResolvedValue({
            user: adminUser,
            creditAccount: { availableMicrocredits: 0, reservedMicrocredits: 0 },
            userGroup: { code: "default", name: "默认分组", badgeLabel: "", badgeStyle: "none" },
            storage: null,
            storageMetrics: undefined,
            counts: { ledger: 0, tasks: 0, apiCalls: 0, audit: 0, recharge: 0 },
            errors: { ledger: "流水聚合失败", storage: "存储查询超时" },
        });
        fetchAdminUserStorage.mockReset();
        fetchAdminUserLedger.mockReset();
        fetchAdminUserTasks.mockReset();
        fetchAdminUserAuditEvents.mockReset();
    });

    it("展示分区错误提示且失败分区不显示为 0", async () => {
        renderDrawer();

        expect(await screen.findByText("部分详情分区查询失败，对应数据不展示为 0")).toBeTruthy();
        expect(screen.getByText("算力流水：流水聚合失败")).toBeTruthy();
        expect(screen.getByText("存储空间：存储查询超时")).toBeTruthy();
        expect(screen.getByText("存储用量读取失败：存储查询超时")).toBeTruthy();

        // 算力流水卡片显示查询失败，而不是伪装成 0；其余正常分区仍展示 0。
        const ledgerCard = cardContaining("算力流水");
        expect(within(ledgerCard).getByText("查询失败")).toBeTruthy();
        expect(within(ledgerCard).queryByText("0")).toBeNull();
        const taskCard = cardContaining("生成任务");
        expect(within(taskCard).getByText("0")).toBeTruthy();
    });
});
