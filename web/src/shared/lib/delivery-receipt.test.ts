import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, test } from "vitest";
import { createDeliveryReceipt, deliveryReceiptKey } from "./delivery-receipt";

test("交付回执键忽略签名/时间，按来源、输出、目标与意图独立去重", () => {
    const first = createDeliveryReceipt({ sourceKind: "task", taskId: "task-1", outputIndex: 0, targetNodeId: "node-a", intent: "replace", resourceKey: "resource:r1?sig=old" });
    const replay = createDeliveryReceipt({ sourceKind: "task", taskId: "task-1", outputIndex: 0, targetNodeId: "node-a", intent: "replace", resourceKey: "resource:r1?sig=new", now: "2030-01-01T00:00:00Z" });
    expect(replay.receiptKey).toBe(first.receiptKey);
    expect(deliveryReceiptKey({ sourceKind: "task", taskId: "task-1", outputIndex: 1, targetNodeId: "node-a", intent: "replace", resourceKey: "resource:r1" })).not.toBe(first.receiptKey);
    expect(deliveryReceiptKey({ sourceKind: "task", taskId: "task-1", outputIndex: 0, targetNodeId: "node-b", intent: "replace", resourceKey: "resource:r1" })).not.toBe(first.receiptKey);
    expect(deliveryReceiptKey({ sourceKind: "task", taskId: "task-1", outputIndex: 0, targetNodeId: "node-a", intent: "append-version", resourceKey: "resource:r1" })).not.toBe(first.receiptKey);
});

test("同一组回执样例在 Go 与 TS 生成完全一致的交付键", () => {
    type CaseItem = { name: string; input: Parameters<typeof deliveryReceiptKey>[0]; expectedKey: string };
    const cases = JSON.parse(readFileSync(resolve(process.cwd(), "../internal/shared/deliveryreceipt/testdata/receipt_cases.json"), "utf8")) as CaseItem[];
    expect(cases.length).toBeGreaterThan(0);
    for (const item of cases) expect(deliveryReceiptKey(item.input), item.name).toBe(item.expectedKey);
});
