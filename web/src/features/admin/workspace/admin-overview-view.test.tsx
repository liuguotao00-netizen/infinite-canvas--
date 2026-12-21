import { render, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AdminAnalytics } from "@/features/admin";

const state = vi.hoisted(() => ({ overview: null as ReturnType<typeof buildOverview> | null }));

vi.mock("./use-admin-overview", () => ({
    RANGE_PRESETS: [{ label: "近 7 天", value: 7 }],
    TREND_OPTIONS: [{ label: "任务与请求", value: "volume" }],
    useAdminOverview: () => state.overview,
}));

import { AdminOverviewView } from "./admin-overview-view";

function buildAnalytics(extras: AdminAnalytics["extras"]): AdminAnalytics {
    return {
        from: "2026-11-21T00:00:00Z",
        to: "2026-12-20T00:00:00Z",
        kpi: {
            activeUsers: 7,
            dau: 2,
            wau: 5,
            mau: 7,
            generationTasks: 4,
            upstreamRequests: 6,
            successRate: 0.83,
            p95DurationMs: 1200,
            currentQueuedTasks: 1,
            finance: { settledOrders: 1, costedOrders: 1, revenueMicrocredits: 3_000_000, costMicrocredits: 1_000_000, profitMicrocredits: 2_000_000, profitMargin: 66.7 },
            totalBalanceMicrocredits: 9_000_000,
        },
        trend: [],
        models: [],
        users: [
            {
                userId: "user-1",
                name: "tester",
                activeDays: 2,
                tasks: 3,
                agentMessages: 0,
                canvasDays: 1,
                assets: 2,
                resources: 4,
                commonModel: "gpt-image-2",
            },
        ],
        failures: [],
        extras,
    };
}

function buildOverview(options: { analytics: AdminAnalytics; analysisTab?: string }) {
    return {
        token: "admin-1",
        filters: { from: "2026-11-21", to: "2026-12-20", tz: "Asia/Shanghai" },
        fromDay: "",
        toDay: "",
        userId: "",
        modelFilter: "",
        channelId: "",
        capability: "",
        data: options.analytics,
        loading: false,
        refreshing: false,
        error: "",
        trendMetric: "volume",
        setTrendMetric: vi.fn(),
        analysisTab: options.analysisTab || "models",
        setAnalysisTab: vi.fn(),
        exporting: false,
        userOptions: [],
        searchUserOptions: vi.fn(),
        searchModelOptions: vi.fn(),
        channelOptions: [],
        modelOptions: [],
        smsStats: null,
        load: vi.fn(),
        refresh: vi.fn(),
        patchParams: vi.fn(),
        applyPreset: vi.fn(),
        runExport: vi.fn(),
        applyRange: vi.fn(),
    };
}

const allAvailable: AdminAnalytics["extras"] = {
    agentMessages: { available: true },
    canvasDays: { available: true },
    assets: { available: true },
    resources: { available: true },
};

describe("AdminOverviewView 用户扩展指标分区状态", () => {
    beforeEach(() => {
        state.overview = null;
    });

    it("分区不可用时显示错误提示，对应用户列以 -- 展示而不是 0，核心指标保持正常", () => {
        state.overview = buildOverview({
            analysisTab: "users",
            analytics: buildAnalytics({
                ...allAvailable,
                agentMessages: { available: false, error: "消息指标查询失败" },
            }),
        });

        render(<AdminOverviewView />);

        expect(screen.getByText("部分用户扩展指标分区暂不可用，对应列以 -- 显示；核心指标不受影响")).toBeTruthy();
        expect(screen.getByText("Agent 消息：消息指标查询失败")).toBeTruthy();
        expect(screen.queryByText("统计数据读取失败", { exact: false })).toBeNull();
        // 核心 KPI 卡片正常展示。
        expect(screen.getByText("活跃用户")).toBeTruthy();
        expect(screen.getByText("生成任务")).toBeTruthy();

        const row = screen.getByText("tester").closest("tr");
        expect(row).toBeTruthy();
        const cells = within(row as HTMLElement).getAllByRole("cell");
        // Agent 消息列（索引 4）失败时显示 --，不显示 0；画布活跃天数等正常分区继续显示真实值。
        expect(cells[4]?.textContent).toBe("--");
        expect(cells[5]?.textContent).toBe("1");
        expect(cells[6]?.textContent).toBe("2");
        expect(cells[7]?.textContent).toBe("4");
    });

    it("全部分区可用时不显示错误提示并正常展示 0 值", () => {
        state.overview = buildOverview({
            analysisTab: "users",
            analytics: buildAnalytics(allAvailable),
        });

        render(<AdminOverviewView />);

        expect(screen.queryByText("部分用户扩展指标分区暂不可用，对应列以 -- 显示；核心指标不受影响")).toBeNull();
        const row = screen.getByText("tester").closest("tr");
        expect(row).toBeTruthy();
        const cells = within(row as HTMLElement).getAllByRole("cell");
        expect(cells[4]?.textContent).toBe("0");
    });
});
