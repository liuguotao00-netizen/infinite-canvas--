import type { CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";
import { generationFailure, generationPrompt, generationRunAdmission, isModerationFailure, summarizeBatch, unchangedModeratedPrompt, type GenerationRunIntent } from "../domain/batch";

export type GenerationSubmitReceipt = {
    status: "submitted" | "recovered" | "skipped" | "failed" | "cancelled";
    reason?: string;
    taskId?: string;
};

export type GenerationRunReceipt = {
    nodeId: string;
    intent: GenerationRunIntent;
} & GenerationSubmitReceipt;

type RetryPorts = {
    nodes(): readonly CanvasNodeData[];
    inspect(id: string): Promise<{ status: string; canRecoverMedia?: boolean; error?: unknown; taskFacts?: { code?: string; canRetry?: boolean; retryClass?: string; promptFingerprint?: string } }>;
    recover(id: string): Promise<unknown>;
    patch(node: CanvasNodeData, patch: CanvasNodeMetadata): void;
    submit(node: CanvasNodeData): Promise<GenerationSubmitReceipt | void>;
};

/** 失败重试与依赖重算共用同一执行器，只按真实任务/恢复回执返回提交、恢复、跳过、失败或取消结果。 */
export async function retryGeneration(
    target: CanvasNodeData,
    ports: RetryPorts,
    options: { intent?: GenerationRunIntent } | GenerationRunIntent = {},
): Promise<GenerationRunReceipt[]> {
    const intent = typeof options === "string" ? options : options.intent ?? "retry";
    const batch = intent === "retry" && target.metadata?.isBatchRoot;
    const items = batch ? summarizeBatch(target, ports.nodes()).retryable : [target];
    if (!items.length) return [{ nodeId: target.id, intent, status: "skipped", reason: "没有可重试的失败项" }];
    const results = await Promise.all(items.map(async (item): Promise<GenerationRunReceipt> => {
        const skipped = (reason: string): GenerationRunReceipt => ({ nodeId: item.id, intent, status: "skipped", reason });
        const current = () => {
            const nodes = ports.nodes();
            const node = nodes.find((n) => n.id === item.id);
            if (!node || item.metadata?.taskId !== node.metadata?.taskId || item.metadata?.clientTaskId !== node.metadata?.clientTaskId) return;
            const admission = generationRunAdmission(node, intent);
            if (!admission.allowed) return;
            if (batch) {
                const root = nodes.find((n) => n.id === target.id);
                if (!root || !summarizeBatch(root, nodes).retryable.includes(node)) return;
            }
            return node;
        };
        const initial = ports.nodes().find((n) => n.id === item.id);
        const initialAdmission = generationRunAdmission(initial, intent);
        if (!initialAdmission.allowed) return skipped(initialAdmission.reason || "当前节点不可执行");
        const node = current();
        if (!node) return skipped("节点状态已变化");
        const prompt = generationPrompt(node);
        const id = node.metadata?.taskId?.trim();
        if (intent === "retry" && id && !id.startsWith("client_") && node.metadata?.taskBackend !== "workflow" && node.metadata?.status === "error") {
            const task = await ports.inspect(id);
            if (!current()) return skipped("节点状态已变化");
            const storedFailure = node.metadata?.generationFailure;
            const failure = generationFailure(task.taskFacts || task.error, prompt);
            if (task.canRecoverMedia) {
                await ports.recover(id);
                const live = current();
                if (live) {
                    ports.patch(live, { status: "loading", generationFailure: undefined, errorDetails: undefined, progress: 0 });
                    return { nodeId: item.id, intent, status: "recovered", taskId: id };
                }
                return skipped("节点状态已变化");
            }
            const moderationBlocked =
                failure.retryable === false &&
                isModerationFailure(failure) &&
                unchangedModeratedPrompt(
                    { generationFailure: { ...failure, promptFingerprint: storedFailure?.promptFingerprint ?? failure.promptFingerprint } },
                    prompt,
                );
            if (failure.retryable === false && (!isModerationFailure(failure) || moderationBlocked)) {
                ports.patch(node, {
                    generationFailure: {
                        ...failure,
                        retryable: false,
                        ...(failure.promptFingerprint ? { promptFingerprint: storedFailure?.promptFingerprint ?? failure.promptFingerprint } : {}),
                    },
                });
                return skipped("当前失败不可自动重试");
            }
            if (task.status !== "failed") {
                ports.patch(node, { generationFailure: { ...failure, retryable: false } });
                return skipped("任务尚未失败或需先核对原结果");
            }
        }
        const latest = current();
        if (!latest) return skipped("节点状态已变化");
        const receipt = await ports.submit(latest);
        if (!receipt) return { nodeId: item.id, intent, status: "submitted" };
        return { nodeId: item.id, intent, ...receipt };
    }));
    return results;
}
