import { canonicalize } from "json-canonicalize";

import { parseImageParameters } from "@/shared/lib/image-parameters";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasGenerationInputSnapshot } from "@/shared/types/canvas";
import { readNodeGenerationSpec } from "../../lib/generation-contract";
import { nodeReferencedIds } from "../../lib/canvas-node-references";
import { effectiveInputCandidateFromNode, resolveGenerationInputs, type EffectiveInputCandidate } from "./effective-inputs";
import { analyzeDependencyImpact, createGenerationInputSnapshot, type DependencyNodeState, type GenerationInputSnapshotContext } from "./input-dependencies";

/** 节点级依赖分析：从画布真实连线、@ 引用和上一轮消费快照构造影响，不修改文档、不发起生成。 */

function nodePrompt(node: CanvasNodeData) {
    return node.metadata?.panoramaSourcePrompt || node.metadata?.composerContent || node.metadata?.prompt || "";
}

function hasWorkflowFieldValues(value: Record<string, unknown> | undefined): value is Record<string, unknown> {
    return Boolean(value && typeof value === "object" && Object.keys(value).length > 0);
}

function nodeGenerationContext(node: CanvasNodeData): GenerationInputSnapshotContext {
    const metadata = node.metadata;
    const model = metadata?.logicalModelId ? `logical:${metadata.logicalModelId}` : `${metadata?.model || ""}@${metadata?.channelId || ""}`;
    const workflowFieldValues = metadata?.workflowFieldValues;
    const tuple: unknown[] = [
        metadata?.size || "",
        metadata?.quality || "",
        metadata?.imageResolution || "",
        metadata?.count ?? "",
        metadata?.mode || "",
        metadata?.generationMode || "",
        metadata?.generationType || "",
        metadata?.transparentBackground || "",
        metadata?.imageParameters ? parseImageParameters(metadata.imageParameters) : "",
        metadata?.seconds || "",
        metadata?.vquality || "",
        metadata?.generateAudio || "",
        metadata?.watermark || "",
        metadata?.audioVoice || "",
        metadata?.audioFormat || "",
        metadata?.audioSpeed || "",
        metadata?.audioInstructions || "",
        metadata?.audioMode || "",
        metadata?.generationSpec?.options || null,
    ];
    // 仅当存在非空工作流动态参数时追加至参数元组，既保证 workflowFieldValues 变更可被精确感知，
    // 又保持普通节点 19 元素元组与后端 effectiveinput.BuildNodeInputSnapshot 逐字节一致。
    if (hasWorkflowFieldValues(workflowFieldValues)) {
        tuple.push(workflowFieldValues);
    }
    const parameters = canonicalize(tuple);
    return { prompt: nodePrompt(node).trim(), model, parameters };
}

function resolveNodeGenerationInputs(nodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[], nodeId: string) {
    const node = nodes.find((item) => item.id === nodeId);
    if (!node) return undefined;
    const byId = new Map(nodes.map((item) => [item.id, item]));
    const seen = new Set<string>([node.id]);
    const candidates: EffectiveInputCandidate[] = [];
    const addNode = (candidateNode: CanvasNodeData | undefined) => {
        if (!candidateNode || seen.has(candidateNode.id)) return;
        seen.add(candidateNode.id);
        const candidate = effectiveInputCandidateFromNode(candidateNode, { allNodes: nodes, connections });
        if (candidate) candidates.push(candidate);
    };
    for (const connection of connections) {
        if (connection.toNodeId === nodeId) addNode(byId.get(connection.fromNodeId));
    }
    const prompt = nodePrompt(node);
    for (const match of prompt.matchAll(/@\[node:([^\]]+)\]/g)) addNode(byId.get(match[1]));
    const spec = readNodeGenerationSpec(node);
    const mode = node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : "image";
    const resolved = resolveGenerationInputs({
        prompt,
        candidates,
        ...(spec ? { spec } : {}),
        ...(node.metadata?.firstFrameNodeId ? { firstFrameNodeId: node.metadata.firstFrameNodeId } : {}),
        ...(node.metadata?.lastFrameNodeId ? { lastFrameNodeId: node.metadata.lastFrameNodeId } : {}),
        ...(mode === "video" && (node.metadata?.videoReferenceMode === "text" || node.metadata?.videoReferenceMode === "frames")
            ? { videoReferenceMode: node.metadata.videoReferenceMode }
            : {}),
    });
    return { node, resolved, upstreamNodeIds: nodeDependencyUpstreamIds(nodes, connections, nodeId), context: nodeGenerationContext(node) };
}

function createNodeInputSnapshot(nodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[], nodeId: string): CanvasGenerationInputSnapshot | undefined {
    const resolvedInfo = resolveNodeGenerationInputs(nodes, connections, nodeId);
    if (!resolvedInfo) return undefined;
    return createGenerationInputSnapshot(resolvedInfo.resolved, resolvedInfo.context);
}

function hasGenerationResult(node: CanvasNodeData) {
    const metadata = node.metadata;
    if (!metadata || metadata.status === "loading" || metadata.status === "error" || metadata.status === "stopped") return false;
    if (metadata.imageLayer || metadata.imageLayerGroup || metadata.isBatchRoot || metadata.batchRootId) return false;
    const hasPayload = node.type === CanvasNodeType.Text ? Boolean(metadata.content?.trim() || metadata.richText || metadata.prompt?.trim()) : Boolean(metadata.content?.trim() || metadata.storageKey?.trim());
    if (!hasPayload) return false;
    return Boolean(metadata.inputSnapshot || metadata.taskId || metadata.generationType || metadata.generationSpec || metadata.generationMode || metadata.model);
}

/** 生成结果写入节点时持久化消费输入快照，保留用户/远端位置与其他元数据。 */
export function stampNodeInputSnapshot(appliedNodes: CanvasNodeData[], previousNodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[], nodeId: string): CanvasNodeData[] {
    const snapshot = createNodeInputSnapshot(previousNodes, connections, nodeId);
    if (!snapshot) return appliedNodes;
    return appliedNodes.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, inputSnapshot: snapshot } } : node));
}

/** 按真实连线与消费快照分析画布影响：直接失效、潜在传递、缺少快照与环路分别给出。 */
export function analyzeProjectDependencyImpact(nodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[]) {
    const states: DependencyNodeState[] = [];
    for (const node of nodes) {
        const resolvedInfo = resolveNodeGenerationInputs(nodes, connections, node.id);
        if (!resolvedInfo) continue;
        states.push({
            nodeId: node.id,
            title: node.title,
            hasResult: hasGenerationResult(node),
            ...(node.metadata?.inputSnapshot ? { consumed: node.metadata.inputSnapshot } : {}),
            current: resolvedInfo.resolved,
            currentContext: resolvedInfo.context,
            upstreamNodeIds: resolvedInfo.upstreamNodeIds,
        });
    }
    return analyzeDependencyImpact(states);
}

/** 节点依赖上游集合（真实连线与统一节点引用契约声明的帧/蒙版/音频/结构化绑定/图层/派生来源/提示词引用），只返回仍存在的节点。 */
export function nodeDependencyUpstreamIds(nodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[], nodeId: string): string[] {
    const node = nodes.find((item) => item.id === nodeId);
    if (!node) return [];
    const existing = new Set(nodes.map((item) => item.id));
    const ids = new Set<string>();
    for (const connection of connections) {
        if (connection.toNodeId === nodeId && connection.fromNodeId !== nodeId) ids.add(connection.fromNodeId);
    }
    for (const referenceId of nodeReferencedIds(node, "dependency")) {
        if (referenceId !== nodeId) ids.add(referenceId);
    }
    return [...ids].filter((id) => existing.has(id));
}

/** 受控重算顺序：选中节点按上游优先排列（含 @ 引用与帧/蒙版引用）；环路节点保留但不会无限循环。 */
export function orderDependencyRecompute(nodes: readonly CanvasNodeData[], connections: readonly CanvasConnection[], selectedIds: Iterable<string>): string[] {
    const existing = new Set(nodes.map((node) => node.id));
    const selected = new Set(Array.from(selectedIds).filter((id) => existing.has(id)));
    const upstream = new Map<string, string[]>();
    for (const node of nodes) {
        upstream.set(node.id, nodeDependencyUpstreamIds(nodes, connections, node.id));
    }
    const ordered: string[] = [];
    const visited = new Set<string>();
    const visiting = new Set<string>();
    const visit = (id: string) => {
        if (visited.has(id) || visiting.has(id)) return;
        visiting.add(id);
        for (const source of upstream.get(id) || []) {
            if (selected.has(source)) visit(source);
        }
        visiting.delete(id);
        visited.add(id);
        ordered.push(id);
    };
    for (const id of selected) visit(id);
    return ordered;
}
