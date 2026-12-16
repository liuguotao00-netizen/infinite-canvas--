import { nanoid } from "nanoid";

import { requestImageQuestion } from "@/services/api/image";
import type { AiConfig } from "@/stores/use-config-store";

import { buildNodeChatMessages } from "./components/canvas-node-generation";
import type { NodeGenerationContext } from "./components/canvas-node-generation";
import { getGenerationCount } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./use-canvas-generation-executor";
import { NODE_DEFAULT_SIZE } from "./constants";
import { CanvasNodeType, type CanvasNodeData } from "./types";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;

export async function executeTextGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, generationContext, effectivePrompt, generationStartedAt, textTaskId, overwriteExisting, runningRequest, editingTextNode } = run;
    let streamed = "";
    const isConfigNode = sourceNode?.type === CanvasNodeType.Config;
    const textCount = isConfigNode ? getGenerationCount(generationConfig.count) : 1;
    const parentConfig = NODE_DEFAULT_SIZE[isConfigNode ? CanvasNodeType.Config : CanvasNodeType.Text];
    const textConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Text];
    const parentPosition = sourceNode?.position || { x: 0, y: 0 };
    const childIds = isConfigNode || editingTextNode ? Array.from({ length: textCount }, () => nanoid()) : [];
    run.pendingChildIds.push(...childIds);
    if (isConfigNode || editingTextNode) {
        const childNodes: CanvasNodeData[] = childIds.map((id, index) => ({
            id,
            type: CanvasNodeType.Text,
            title: effectivePrompt.slice(0, 32) || "Generated Text",
            position: {
                x: parentPosition.x + parentConfig.width + 96,
                y: parentPosition.y + parentConfig.height / 2 - textConfig.height / 2 + (index - (textCount - 1) / 2) * (textConfig.height + 36),
            },
            width: textConfig.width,
            height: textConfig.height,
            metadata: { prompt: effectivePrompt, status: NODE_STATUS_LOADING, fontSize: 14, clientTaskId: textTaskId },
        }));
        host.setNodes((prev) => [...prev.map((node) => (node.id === nodeId && isConfigNode ? { ...node, metadata: { ...node.metadata, prompt: effectivePrompt, status: NODE_STATUS_LOADING, errorDetails: undefined } } : node)), ...childNodes]);
        host.setConnections((prev) => [...prev, ...childIds.map((childId) => ({ id: nanoid(), fromNodeId: nodeId, toNodeId: childId }))]);
    }
    const answers = await Promise.all((childIds.length ? childIds : [nodeId]).map((targetNodeId) => {
        let localStreamed = "";
        return host.submitNodeTask(targetNodeId, textTaskId, async (signal) => ({
            id: textTaskId,
            status: "completed",
            text: await requestImageQuestion(generationConfig, buildNodeChatMessages({ ...generationContext, prompt: effectivePrompt }), (text) => {
                localStreamed = text;
                streamed = text;
                host.setNodes((prev) => host.isNodeTaskActive(targetNodeId, textTaskId) && prev.some((node) => node.id === targetNodeId && node.metadata?.clientTaskId === textTaskId) ? prev.map((node) => (node.id === targetNodeId ? { ...node, type: CanvasNodeType.Text, metadata: { ...node.metadata, content: text, status: NODE_STATUS_LOADING } } : node)) : prev);
            }, signal, {
                referenceImages: generationContext.referenceImages,
                referenceVideos: generationContext.referenceVideos,
                source: "canvas",
                sourceId: host.projectId,
                nodeId: targetNodeId,
                clientTaskId: textTaskId,
            }),
        }), overwriteExisting ? runningRequest : undefined).then((task) => ({ nodeId: targetNodeId, content: task.text || localStreamed })).catch((error) => {
            if (!host.isNodeTaskActive(targetNodeId, textTaskId)) return { nodeId: targetNodeId, content: "" };
            throw error;
        });
    }));
    const answerByNodeId = new Map(answers.map((item) => [item.nodeId, item.content]));
    host.setNodes((prev) => prev.some((node) => (node.id === nodeId && isConfigNode) || (node.metadata?.clientTaskId === textTaskId && host.isNodeTaskActive(node.id, textTaskId))) ? prev.map((node) =>
        (node.id !== nodeId || !isConfigNode) && (node.metadata?.clientTaskId !== textTaskId || !host.isNodeTaskActive(node.id, textTaskId)) ? node
            : childIds.includes(node.id)
                ? { ...node, metadata: { ...node.metadata, content: answerByNodeId.get(node.id) || streamed, status: NODE_STATUS_SUCCESS } }
                : node.id === nodeId && isConfigNode
                    ? { ...node, metadata: { ...node.metadata, status: NODE_STATUS_SUCCESS } }
                    : node.id === nodeId && !editingTextNode
                        ? { ...node, type: CanvasNodeType.Text, title: prompt.slice(0, 32) || "Generated Text", metadata: { ...node.metadata, content: answerByNodeId.get(node.id) || streamed, status: NODE_STATUS_SUCCESS } }
                        : node,
    ) : prev);
}

export async function executeTextRetry(host: CanvasGenerationHost, input: {
    node: CanvasNodeData;
    retryClientTaskId: string;
    generationConfig: AiConfig;
    context: NodeGenerationContext;
    prompt: string;
}) {
    let streamed = "";
    const task = await host.submitNodeTask(input.node.id, input.retryClientTaskId, async (signal) => ({
        id: input.retryClientTaskId,
        status: "completed",
        text: await requestImageQuestion(input.generationConfig, buildNodeChatMessages({ ...input.context, prompt: input.prompt }), (text) => {
            streamed = text;
            host.setNodes((prev) => host.isNodeTaskActive(input.node.id, input.retryClientTaskId) && prev.some((item) => item.id === input.node.id && item.metadata?.clientTaskId === input.retryClientTaskId) ? prev.map((item) => (item.id === input.node.id ? { ...item, type: CanvasNodeType.Text, metadata: { ...item.metadata, content: text, status: NODE_STATUS_LOADING } } : item)) : prev);
        }, signal, {
            referenceImages: input.context.referenceImages,
            referenceVideos: input.context.referenceVideos,
            source: "canvas",
            sourceId: host.projectId,
            nodeId: input.node.id,
            clientTaskId: input.retryClientTaskId,
        }),
    }));
    host.setNodes((prev) => host.isNodeTaskActive(input.node.id, input.retryClientTaskId) && prev.some((item) => item.id === input.node.id && item.metadata?.clientTaskId === input.retryClientTaskId) ? prev.map((item) => (item.id === input.node.id ? { ...item, type: CanvasNodeType.Text, metadata: { ...item.metadata, content: task.text || streamed, prompt: input.prompt, status: NODE_STATUS_SUCCESS } } : item)) : prev);
}
