import type { ReactNode } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { App } from "antd";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, test, vi } from "vitest";

import type { AdminAuditEvent } from "@/features/admin";

const mocks = vi.hoisted(() => ({
    fetchAdminAuditEvents: vi.fn(),
}));

vi.mock("@ant-design/pro-components", () => ({
    ProTable: ({
        columns,
        dataSource,
    }: {
        columns?: Array<{
            key?: string;
            dataIndex?: string;
            render?: (dom: ReactNode, record: AdminAuditEvent) => ReactNode;
        }>;
        dataSource?: AdminAuditEvent[];
    }) => (
        <div data-testid="pro-table">
            {(dataSource || []).map((row) => (
                <div key={row.id} data-testid={`audit-row-${row.id}`}>
                    {(columns || []).map((col, idx) => {
                        const raw = col.dataIndex ? row[col.dataIndex as keyof AdminAuditEvent] : null;
                        return (
                            <span key={col.key ?? col.dataIndex ?? idx}>
                                {col.render ? col.render(raw, row) : raw}
                            </span>
                        );
                    })}
                </div>
            ))}
        </div>
    ),
}));

vi.mock("@/features/admin", async () => {
    const actual = await vi.importActual<typeof import("@/features/admin")>("@/features/admin");
    return {
        ...actual,
        fetchAdminAuditEvents: (...args: unknown[]) => mocks.fetchAdminAuditEvents(...args),
    };
});

vi.mock("@/shared/stores/use-user-store", () => ({
    useUserStore: (selector: (state: { user: { id: string } }) => unknown) => selector({ user: { id: "admin-1" } }),
}));

import AdminAuditEventsPage from "./page";
import { AUDIT_TARGET_TYPE_OPTIONS } from "./audit-detail-drawer";

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <App>
                <AdminAuditEventsPage />
            </App>
        </QueryClientProvider>,
    );
}

const SAMPLE_EVENTS: AdminAuditEvent[] = [
    {
        id: "audit-diff-1",
        actorUserId: "admin-1",
        actorUsername: "运维主管 (@root_ops)",
        action: "user.save",
        targetType: "user",
        targetId: "u-100",
        targetLabel: "alice_user",
        summary: "修改用户状态与分组",
        metadataJson: JSON.stringify({
            before: { status: "active", userGroup: "default", oldFlag: true, nested: { quota: 10, keep: "same" } },
            after: { status: "ban", userGroup: "default", newNote: "vip", nested: { quota: 20, keep: "same" } },
            operatorNote: "风控封禁",
        }),
        createdAt: "2026-05-01T10:00:00Z",
    },
    {
        id: "audit-json-2",
        actorUserId: "admin-2",
        actorUsername: "admin",
        action: "settings.storage.update",
        targetType: "system_setting",
        targetId: "storage",
        targetLabel: "对象存储设置",
        summary: "保存存储配置",
        metadataJson: JSON.stringify({ provider: "s3", bucket: "prod-bucket" }),
        createdAt: "2026-05-02T12:00:00Z",
    },
    {
        id: "audit-raw-3",
        actorUserId: "admin-3",
        action: "legacy.import",
        targetType: "plugin",
        targetId: "legacy-p1",
        summary: "导入旧日志",
        metadataJson: "not-valid-json{broken",
        createdAt: "2026-05-03T14:00:00Z",
    },
];

describe("AdminAuditEventsPage 多维筛选与 Before/After Diff 抽屉", () => {
    beforeEach(() => {
        Object.defineProperty(window, "matchMedia", {
            writable: true,
            value: (query: string) => ({
                matches: false,
                media: query,
                onchange: null,
                addListener: () => undefined,
                removeListener: () => undefined,
                addEventListener: () => undefined,
                removeEventListener: () => undefined,
                dispatchEvent: () => false,
            }),
        });
        mocks.fetchAdminAuditEvents.mockReset();
        mocks.fetchAdminAuditEvents.mockResolvedValue({ items: SAMPLE_EVENTS, total: SAMPLE_EVENTS.length });
        vi.spyOn(App, "useApp").mockReturnValue({
            message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
            modal: { confirm: vi.fn() },
            notification: {},
        } as never);
    });

    test("多维筛选条件查询与重置准确传递至 fetchAdminAuditEvents", async () => {
        renderPage();

        await screen.findByText("修改用户状态与分组");
        expect(mocks.fetchAdminAuditEvents).toHaveBeenCalledWith(
            expect.objectContaining({ page: 1, pageSize: 20 }),
            expect.anything(),
        );

        // 列表主表直接展示中文事件名称、操作者用户名、目标对象名称与变更要点（不再只露 ID）
        expect(screen.getByText("编辑用户")).toBeTruthy();
        expect(screen.getByText("运维主管 (@root_ops)")).toBeTruthy();
        expect(screen.getByText("alice_user")).toBeTruthy();
        expect(screen.getByText(/状态: active → ban/)).toBeTruthy();
        expect(screen.getByText("保存存储设置")).toBeTruthy();
        expect(screen.getByText("对象存储设置")).toBeTruthy();
        expect(screen.getByText(/服务商: s3/)).toBeTruthy();

        // 填写操作者 ID、关键字、动作类型与对象类型后点击查询
        fireEvent.change(screen.getByPlaceholderText("操作者 ID"), { target: { value: "admin-1" } });
        fireEvent.change(screen.getByPlaceholderText("关键字（操作者/摘要/动作/对象 ID）"), { target: { value: "u-100" } });
        const actionInput = screen.getByRole("combobox", { name: "动作类型" });
        fireEvent.change(actionInput, { target: { value: "user.save" } });
        const targetTypeSelect = screen.getByRole("combobox", { name: "对象类型" });
        fireEvent.mouseDown(targetTypeSelect);
        const userOption = await screen.findByTitle("用户 (user)");
        fireEvent.click(userOption);
        fireEvent.click(screen.getByRole("button", { name: /查\s*询/ }));

        await waitFor(() =>
            expect(mocks.fetchAdminAuditEvents).toHaveBeenLastCalledWith(
                expect.objectContaining({
                    action: "user.save",
                    targetType: "user",
                    actorUserId: "admin-1",
                    keyword: "u-100",
                    page: 1,
                    pageSize: 20,
                }),
                expect.anything(),
            ),
        );

        // 点击重置应清空所有筛选条件并重新查询
        fireEvent.click(screen.getByRole("button", { name: /重\s*置/ }));
        await waitFor(() =>
            expect(mocks.fetchAdminAuditEvents).toHaveBeenLastCalledWith(
                {
                    startAt: undefined,
                    endAt: undefined,
                    action: undefined,
                    targetType: undefined,
                    actorUserId: undefined,
                    keyword: undefined,
                    page: 1,
                    pageSize: 20,
                },
                expect.anything(),
            ),
        );
    });

    test("含 before/after 的审计事件在详情抽屉渲染逐键 Diff 表格并支持仅看变更字段", async () => {
        renderPage();
        await screen.findByText("修改用户状态与分组");

        const detailButtons = screen.getAllByRole("button", { name: "详情" });
        fireEvent.click(detailButtons[0]);

        const diffTable = await screen.findByTestId("audit-diff-table");
        // 覆盖修改、新增、删除、嵌套修改与未变更
        expect(within(diffTable).getByText("status")).toBeTruthy();
        expect(within(diffTable).getByText("active")).toBeTruthy();
        expect(within(diffTable).getByText("ban")).toBeTruthy();
        expect(within(diffTable).getByText("oldFlag")).toBeTruthy();
        expect(within(diffTable).getByText("newNote")).toBeTruthy();
        expect(within(diffTable).getByText("nested.quota")).toBeTruthy();
        expect(within(diffTable).getByText("userGroup")).toBeTruthy();
        expect(within(diffTable).getByText("新增")).toBeTruthy();
        expect(within(diffTable).getByText("删除")).toBeTruthy();
        expect(within(diffTable).getAllByText("修改").length).toBeGreaterThanOrEqual(2);
        expect(within(diffTable).getAllByText("未变更").length).toBeGreaterThanOrEqual(2);

        // 其余附加字段展示在 extra 区域
        expect(screen.getByTestId("audit-metadata-extra").textContent).toContain("风控封禁");

        // 切换「仅看变更字段」后，未变更键 userGroup 与 nested.keep 应隐藏
        fireEvent.click(screen.getByRole("switch", { name: "仅看变更字段" }));
        await waitFor(() => {
            expect(within(diffTable).queryByText("userGroup")).toBeNull();
            expect(within(diffTable).queryByText("nested.keep")).toBeNull();
        });
        expect(within(diffTable).getByText("status")).toBeTruthy();
    });

    test("无 before/after 的 JSON 元数据格式化展示，非法 JSON 纯文本安全兜底不崩溃", async () => {
        renderPage();
        await screen.findByText("保存存储配置");

        // 打开普通 JSON 事件
        const detailButtons = screen.getAllByRole("button", { name: "详情" });
        fireEvent.click(detailButtons[1]);

        const jsonBlock = await screen.findByTestId("audit-metadata-json");
        expect(jsonBlock.textContent).toContain('"provider": "s3"');
        expect(jsonBlock.textContent).toContain('"bucket": "prod-bucket"');

        // 关闭并打开非法 JSON 事件
        fireEvent.click(screen.getByRole("button", { name: "Close" }));
        await waitFor(() => expect(screen.queryByTestId("audit-metadata-json")).toBeNull());

        fireEvent.click(screen.getAllByRole("button", { name: "详情" })[2]);
        expect(await screen.findByText("原始元数据非标准 JSON，已按纯文本安全展示")).toBeTruthy();
        expect(screen.getByTestId("audit-metadata-raw").textContent).toBe("not-valid-json{broken");
    });

    test("AUDIT_TARGET_TYPE_OPTIONS 与后端权威 audit.TargetType 28 项 100% 精确对齐", () => {
        const expected = [
            "api_call_log",
            "banner_announcement",
            "billing_order",
            "capability_template",
            "channel_model",
            "client_diagnostic_report",
            "gateway_policy",
            "knowledge_entry",
            "knowledge_source",
            "logical_model",
            "membership",
            "model_channel",
            "payment_anomaly",
            "payment_provider",
            "payment_reconciliation_run",
            "plugin",
            "pose_library_item",
            "pose_library_source",
            "prompt",
            "prompt_category",
            "redeem_batch",
            "resource",
            "resource_offload_job",
            "storage",
            "system_setting",
            "topup_product",
            "user",
            "user_group",
        ];
        const actual = AUDIT_TARGET_TYPE_OPTIONS.map((item) => item.value).sort();
        expect(actual).toHaveLength(28);
        expect(actual).toEqual(expected);
    });
});
