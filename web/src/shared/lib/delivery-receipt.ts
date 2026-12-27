import type { CanvasDeliveryReceipt } from "@/shared/types/canvas";

/** 统一交付回执纯规则：产物按账号/任务/步骤/输出身份幂等物化，按目标与交付意图独立去重。 */

type DeliveryReceiptInput = {
    sourceKind: CanvasDeliveryReceipt["sourceKind"];
    taskId?: string;
    stepId?: string;
    outputIndex: number;
    targetNodeId: string;
    intent: CanvasDeliveryReceipt["intent"];
    resourceKey?: string;
    versionId?: string;
    now?: string;
};

/** 归一化稳定资源身份：剥离临时签名查询参数，忽略外链与 data URL。 */
export function stableResourceIdentity(value?: string) {
    const raw = (value || "").trim();
    if (!raw) return "";
    const base = raw.split("?")[0];
    if (base.startsWith("resource:")) return base;
    if (/^https?:\/\//i.test(base) || base.startsWith("data:")) return "";
    return raw;
}

/** 交付回执键：临时 URL/签名不参与，同一产物重放得到相同键，不同目标/意图互不覆盖。 */
export function deliveryReceiptKey(
    input: Pick<DeliveryReceiptInput, "sourceKind" | "taskId" | "stepId" | "outputIndex" | "targetNodeId" | "intent" | "resourceKey" | "versionId">,
) {
    const sourceId = input.sourceKind === "task" ? input.taskId || "" : input.stepId || input.taskId || "";
    const resource = stableResourceIdentity(input.resourceKey) || (input.resourceKey || "").split("?")[0];
    return [input.sourceKind, sourceId, input.outputIndex, input.intent, input.targetNodeId, input.versionId || "", resource].join("|");
}

/** 构造幂等交付回执：供画布与工作台共享，确保跨端交付键一致。 */
export function createDeliveryReceipt(input: DeliveryReceiptInput): CanvasDeliveryReceipt {
    return {
        receiptKey: deliveryReceiptKey(input),
        sourceKind: input.sourceKind,
        outputIndex: input.outputIndex,
        targetNodeId: input.targetNodeId,
        intent: input.intent,
        createdAt: input.now || new Date().toISOString(),
        ...(input.taskId ? { taskId: input.taskId } : {}),
        ...(input.stepId ? { stepId: input.stepId } : {}),
        ...(input.resourceKey ? { resourceKey: input.resourceKey } : {}),
        ...(input.versionId ? { versionId: input.versionId } : {}),
    };
}
