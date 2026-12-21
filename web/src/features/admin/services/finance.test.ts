import { beforeEach, describe, expect, it, vi } from "vitest";

const { apiPostMock } = vi.hoisted(() => ({ apiPostMock: vi.fn() }));

vi.mock("@/shared/api/client", () => ({
    apiPost: apiPostMock,
    apiGet: vi.fn(),
    apiPut: vi.fn(),
    apiDelete: vi.fn(),
    apiDownloadBlob: vi.fn(),
    compactApiParams: (params: Record<string, unknown>) => params,
}));

import {
    createAdminRedeemBatch,
    fetchAdminBillingOrders,
    reconcileAdminBillingOrder,
    refundAdminUncertainBillingOrder,
    restoreAdminRefundedBillingOrder,
    reviewAdminBillingOrders,
    settleAdminUncertainBillingOrder,
} from "./finance";

describe("createAdminRedeemBatch 兑换码 strict 契约", () => {
    beforeEach(() => {
        apiPostMock.mockReset();
    });

    it("提交仅包含整数微积分字段的 strict DTO", async () => {
        apiPostMock.mockResolvedValue({ batch: { id: "rdb-1" }, codes: ["CODE-1"] });
        await createAdminRedeemBatch({
            amountMicrocredits: 1_500_000,
            count: 2,
            note: "测试批次",
            onePerUser: true,
            allowedCapability: "image",
            expiresAt: "2026-12-31T00:00:00Z",
        });
        expect(apiPostMock).toHaveBeenCalledWith("/api/admin/redeem-batches", {
            amountMicrocredits: 1_500_000,
            count: 2,
            note: "测试批次",
            onePerUser: true,
            allowedCapability: "image",
            expiresAt: "2026-12-31T00:00:00Z",
        });
        const body = apiPostMock.mock.calls[0]?.[1] as Record<string, unknown>;
        expect(Object.keys(body).sort()).toEqual(["allowedCapability", "amountMicrocredits", "count", "expiresAt", "note", "onePerUser"]);
        expect(Number.isSafeInteger(body.amountMicrocredits)).toBe(true);
    });

    it("拒绝非正整数与超出上限的 amountMicrocredits", async () => {
        await expect(createAdminRedeemBatch({ amountMicrocredits: 0, count: 1 })).rejects.toThrow("大于 0");
        await expect(createAdminRedeemBatch({ amountMicrocredits: 1.5, count: 1 })).rejects.toThrow("大于 0");
        await expect(createAdminRedeemBatch({ amountMicrocredits: 1_000_000_000_000_001, count: 1 })).rejects.toThrow("超出上限");
        expect(apiPostMock).not.toHaveBeenCalled();
    });
});

describe("账单人工核对请求契约", () => {
    beforeEach(() => {
        apiPostMock.mockReset();
    });

    it("单条核查/结算/退款/补扣走新路径并携带 reviewVersion", async () => {
        apiPostMock.mockResolvedValue({ id: "bo-1", outcome: "settled", status: "settled" });
        await reconcileAdminBillingOrder("bo-1", { reviewVersion: "v1", note: "核查" });
        await settleAdminUncertainBillingOrder("bo-1", { reviewVersion: "v1", note: "结算", amountMicrocredits: 600 });
        await refundAdminUncertainBillingOrder("bo-1", { reviewVersion: "v1", note: "退款" });
        await restoreAdminRefundedBillingOrder("bo-1", { reviewVersion: "v2", note: "补扣", amountMicrocredits: 600, action: "charge" });
        expect(apiPostMock.mock.calls.map((call) => call[0])).toEqual([
            "/api/admin/billing-orders/bo-1/reconcile",
            "/api/admin/billing-orders/bo-1/settle-uncertain",
            "/api/admin/billing-orders/bo-1/refund-uncertain",
            "/api/admin/billing-orders/bo-1/restore-refunded",
        ]);
        expect(apiPostMock.mock.calls[0]?.[1]).toEqual({ reviewVersion: "v1", note: "核查" });
        expect(apiPostMock.mock.calls[3]?.[1]).toMatchObject({ reviewVersion: "v2", action: "charge" });
    });

    it("批量核对提交 items 而不是旧 ids/action", async () => {
        apiPostMock.mockResolvedValue({ items: [], succeededCount: 0, processingCount: 0, failedCount: 0 });
        await reviewAdminBillingOrders([{ id: "bo-1", action: "reconcile", reviewVersion: "v1", note: "批量核查" }], "批量核查");
        expect(apiPostMock).toHaveBeenCalledWith("/api/admin/billing-orders/batch-review", {
            items: [{ id: "bo-1", action: "reconcile", reviewVersion: "v1", note: "批量核查" }],
            note: "批量核查",
        });
    });

    it("列表请求保持 review 筛选", async () => {
        const { apiGet } = await import("@/shared/api/client");
        vi.mocked(apiGet).mockResolvedValue({ orders: [], total: 0 });
        await fetchAdminBillingOrders({ status: "review", page: 1, pageSize: 20 });
        expect(apiGet).toHaveBeenCalled();
    });
});
