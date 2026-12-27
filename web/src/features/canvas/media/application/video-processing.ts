import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import {
    planVideoProcessingRequest,
    type VideoDepthParams,
    type VideoEnhanceParams,
    type VideoProcessingPlan,
} from "../domain/video-processing";
import { assertProcessableVideoNode, videoSourceIdentity } from "./video-guards";

type VideoProcessingRequest =
    | { operation: "enhance"; params: VideoEnhanceParams }
    | { operation: "depth"; params: VideoDepthParams };

type VideoProcessingSubmitInput = {
    node: CanvasNodeData;
    source: CanvasNodeData;
    config: AiConfig;
    plan: VideoProcessingPlan;
    signal: AbortSignal;
    onTaskCreated?: (taskId: string) => void;
};

/**
 * 增强/深度处理端口：
 * - createResultNode 由组合根生成加载态结果节点（含生成合同、任务 ID、处理参数元数据）；
 * - submit 复用现有生成任务提交/运行时路径，失败由 fail 落回节点错误，不伪造成功。
 */
export type VideoProcessingPorts = {
    readCurrentNode(nodeId: string): CanvasNodeData | undefined;
    newTaskId(): string;
    createResultNode(source: CanvasNodeData, plan: VideoProcessingPlan, identity: { clientTaskId: string; startedAt: number }): CanvasNodeData;
    commitDerived(source: CanvasNodeData, children: CanvasNodeData[]): boolean;
    submit(input: VideoProcessingSubmitInput): Promise<void>;
    fail(nodeId: string, clientTaskId: string, error: unknown): void;
};

type VideoProcessingRunResult = { nodeId: string; clientTaskId: string; plan: VideoProcessingPlan };

/** 视频画质增强/相对深度应用服务：能力校验、结果节点原子派生提交与任务提交串行编排。 */
export function createVideoProcessingService(ports: VideoProcessingPorts) {
    async function run(
        source: CanvasNodeData,
        request: VideoProcessingRequest,
        config: AiConfig,
        options: { signal: AbortSignal; onNodeCreated?: (nodeId: string) => void },
    ): Promise<VideoProcessingRunResult> {
        const sourceKey = videoSourceIdentity(source.metadata);
        const initial = assertProcessableVideoNode(ports.readCurrentNode(source.id) ?? source, sourceKey);
        const plan = planVideoProcessingRequest(config, initial, request);
        options.signal.throwIfAborted();
        const clientTaskId = ports.newTaskId();
        const node = ports.createResultNode(initial, plan, { clientTaskId, startedAt: Date.now() });
        if (!ports.commitDerived(initial, [node])) throw new Error("源视频已变化或已锁定，无法写入处理节点");
        options.onNodeCreated?.(node.id);
        try {
            await ports.submit({ node, source: initial, config, plan, signal: options.signal });
            return { nodeId: node.id, clientTaskId, plan };
        } catch (error) {
            if (!options.signal.aborted) ports.fail(node.id, clientTaskId, error);
            throw error;
        }
    }

    return { run };
}
