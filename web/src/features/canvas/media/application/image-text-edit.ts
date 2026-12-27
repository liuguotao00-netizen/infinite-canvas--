import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    buildImageTextEditPrompt,
    imageTextEditSourceError,
    imageTextSourceIdentity,
    normalizeImageTextEditLines,
    parseImageTextDetectionResult,
    type CanvasImageTextEditPayload,
    type CanvasImageTextLine,
} from "../domain/image-text-edit";

type ImageTextEditTaskStatus = "loading" | "success" | "error" | "stopped";

type ImageTextEditSubmitResult = { status: ImageTextEditTaskStatus; detail?: string };

/**
 * 图内文字编辑端口：
 * - detectText 负责文本模型识图（参考图输入），返回原始 JSON 文本；
 * - createResultNode / commitDerived 负责结果节点与边的原子派生提交；
 * - submitEdit 复用现有图片任务执行与 generation-runtime，失败/取消由调用方落回节点状态。
 */
export type ImageTextEditPorts = {
    capability(): { available: boolean; reason?: string };
    detectText(node: CanvasNodeData, signal: AbortSignal): Promise<string>;
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    newTaskId(): string;
    createResultNode(input: { source: CanvasNodeData; prompt: string; clientTaskId: string; startedAt: number }): CanvasNodeData;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[]): boolean;
    submitEdit(input: {
        node: CanvasNodeData;
        source: CanvasNodeData;
        prompt: string;
        clientTaskId: string;
        startedAt: number;
        signal: AbortSignal;
    }): Promise<ImageTextEditSubmitResult>;
    fail(nodeId: string, clientTaskId: string, error: unknown): void;
    cancelled?(nodeId: string, clientTaskId: string): void;
};

function assertEditableSource(node: CanvasNodeData | undefined, sourceKey?: string) {
    const error = imageTextEditSourceError(node);
    if (error || !node) throw new Error(error || "找不到图片节点");
    if (sourceKey !== undefined && imageTextSourceIdentity(node.metadata) !== sourceKey) {
        throw new Error("原图已变化，请重新打开文字编辑");
    }
    return node;
}

function isAbortError(error: unknown, signal: AbortSignal) {
    return signal.aborted || (error instanceof Error && error.name === "AbortError") || (typeof DOMException !== "undefined" && error instanceof DOMException && error.name === "AbortError");
}

/**
 * 图内文字编辑应用服务：
 * 编排“文字模型识图 → 展示识别列表 → 用户编辑 → 图片 edit 生成新节点”，
 * 不依赖 DOM、React、Store 或 HTTP；并发提交与换源校验在提交前重新执行。
 */
export function createImageTextEditService(ports: ImageTextEditPorts) {
    const inFlight = new Map<string, symbol>();

    function requireCapability() {
        const capability = ports.capability();
        if (!capability.available) throw new Error(capability.reason || "当前文字模型不支持识图");
    }

    async function detect(nodeId: string, signal: AbortSignal): Promise<CanvasImageTextLine[]> {
        signal.throwIfAborted();
        const node = assertEditableSource(ports.readCurrentNode(nodeId));
        requireCapability();
        signal.throwIfAborted();
        const raw = await ports.detectText(node, signal);
        if (signal.aborted) throw new DOMException("文字识别已取消", "AbortError");
        return parseImageTextDetectionResult(raw);
    }

    async function run(source: CanvasNodeData, payload: CanvasImageTextEditPayload, options: { signal: AbortSignal; onNodeCreated?: (nodeId: string) => void }) {
        options.signal.throwIfAborted();
        const sourceKey = imageTextSourceIdentity(source.metadata);
        const initial = assertEditableSource(ports.readCurrentNode(source.id) ?? source, sourceKey);
        requireCapability();
        const lines = normalizeImageTextEditLines(payload.lines);
        const prompt = buildImageTextEditPrompt(lines);
        if (inFlight.has(initial.id)) throw new Error("正在生成文字编辑结果，请等待完成或取消");
        const token = Symbol(initial.id);
        inFlight.set(initial.id, token);
        try {
            options.signal.throwIfAborted();
            const clientTaskId = ports.newTaskId();
            const startedAt = Date.now();
            const child = ports.createResultNode({ source: initial, prompt, clientTaskId, startedAt });
            if (!ports.commitDerived(initial, [child])) throw new Error("原图已变化或已锁定，无法写入文字编辑结果");
            options.onNodeCreated?.(child.id);
            try {
                const result = await ports.submitEdit({ node: child, source: initial, prompt, clientTaskId, startedAt, signal: options.signal });
                if (result.status === "error") throw new Error(result.detail || "文字编辑失败");
                return { nodeId: child.id, clientTaskId, status: result.status };
            } catch (error) {
                if (isAbortError(error, options.signal)) ports.cancelled?.(child.id, clientTaskId);
                else ports.fail(child.id, clientTaskId, error);
                throw error;
            }
        } finally {
            if (inFlight.get(initial.id) === token) inFlight.delete(initial.id);
        }
    }

    return { detect, run };
}
