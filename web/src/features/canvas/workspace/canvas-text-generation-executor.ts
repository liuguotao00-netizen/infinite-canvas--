import { nanoid } from "nanoid";

import { requestImageQuestion } from "@/shared/api/image";
import { refreshCurrentUser } from "@/shared/auth/auth-session";
import type { AiConfig } from "@/shared/lib/model-config-pure";

import { buildNodeChatMessages } from "./components/canvas-node-generation";
import type { NodeGenerationContext } from "./components/canvas-node-generation";
import { getGenerationCount } from "./canvas-generation-task-sync";
import type { CanvasGenerationHost, CanvasGenerationRun } from "./canvas-generation-executor-types";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import { commitCanvasGenerationResult } from "@/features/canvas/lib/canvas-generation-result";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";

const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;

export async function executeTextGeneration(host: CanvasGenerationHost, run: CanvasGenerationRun) {
    const { nodeId, prompt, sourceNode, generationConfig, generationContext, effectivePrompt, textTaskId, overwriteExisting, runningRequest, editingTextNode } = run;
    let streamed = "";
    const isConfigNode = sourceNode?.type === CanvasNodeType.Config;
    const textCount = getGenerationCount(generationConfig.count);
    const parentConfig = NODE_DEFAULT_SIZE[isConfigNode ? CanvasNodeType.Config : CanvasNodeType.Text];
    const textConfig = NODE_DEFAULT_SIZE[CanvasNodeType.Text];
    const parentPosition = sourceNode?.position || { x: 0, y: 0 };
    const shouldSpawnChildren = isConfigNode || editingTextNode || textCount > 1;
    const childIds = shouldSpawnChildren ? Array.from({ length: textCount }, () => nanoid()) : [];
    run.pendingChildIds.push(...childIds);
    if (shouldSpawnChildren) {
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
                host.setNodes((prev) => host.isNodeTaskActive(targetNodeId, textTaskId) && prev.some((node) => node.id === targetNodeId && node.metadata?.clientTaskId === textTaskId) ? prev.map((node) => (node.id === targetNodeId ? { ...node, type: CanvasNodeType.Text, metadata: { ...node.metadata, content: text, richText: undefined, status: NODE_STATUS_LOADING } } : node)) : prev);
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
    await refreshCurrentUser().catch(() => undefined);
    const answerByNodeId = new Map(answers.map((item) => [item.nodeId, item.content]));
    const commitTextResult = () => host.setNodes((prev) => {
        if (!prev.some((node) => (node.id === nodeId && isConfigNode) || (node.metadata?.clientTaskId === textTaskId && host.isNodeTaskActive(node.id, textTaskId)))) return prev;
        let next = prev;
        for (const node of prev) {
            if ((node.id !== nodeId || !isConfigNode) && (node.metadata?.clientTaskId !== textTaskId || !host.isNodeTaskActive(node.id, textTaskId))) continue;
            if (node.id === nodeId && isConfigNode) {
                next = next.map((item) => (item.id === nodeId ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_SUCCESS } } : item));
                continue;
            }
            const live = next.find((item) => item.id === node.id);
            if (!live) continue;
            const before = { ...live, metadata: { ...live.metadata, taskId: textTaskId } };
            next = next.map((item) => (item.id === live.id ? before : item));
            const result: CanvasNodeData = childIds.includes(node.id)
                ? { ...before, metadata: { ...before.metadata, content: answerByNodeId.get(node.id) || streamed, richText: undefined, status: NODE_STATUS_SUCCESS, taskId: textTaskId } }
                : node.id === nodeId && !editingTextNode
                    ? { ...before, type: CanvasNodeType.Text, title: before.metadata?.manualTitle ? before.title : prompt.slice(0, 32) || "Generated Text", metadata: { ...before.metadata, content: answerByNodeId.get(node.id) || streamed, richText: undefined, status: NODE_STATUS_SUCCESS, taskId: textTaskId } }
                    : before;
            if (result === before) continue;
            next = commitCanvasGenerationResult(next, before, result, textTaskId);
        }
        return next;
    });
    // 文本结果最终落盘通过共享运行时 complete/ACK 结算，提交时返回的文本任务同样登记版本。
    const runtime = host.generationRuntime;
    const sourceKey = `${host.projectId}:${nodeId}`;
    const sourceEntry = runtime.get(sourceKey);
    if (sourceEntry && sourceEntry.version !== undefined && sourceEntry.status !== "stopped") {
        await runtime.complete({
            key: sourceKey,
            version: sourceEntry.version,
            taskId: textTaskId,
            result: { id: textTaskId, status: "completed" },
            status: () => "completed",
            effectKey: `${textTaskId}:${nodeId}`,
            apply: () => { commitTextResult(); },
        });
        for (const target of childIds) {
            const key = `${host.projectId}:${target}`;
            const entry = runtime.get(key);
            if (entry?.status === "loading") runtime.commit(key, entry.version, textTaskId);
        }
    } else {
        commitTextResult();
    }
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
            host.setNodes((prev) => host.isNodeTaskActive(input.node.id, input.retryClientTaskId) && prev.some((item) => item.id === input.node.id && item.metadata?.clientTaskId === input.retryClientTaskId) ? prev.map((item) => (item.id === input.node.id ? { ...item, type: CanvasNodeType.Text, metadata: { ...item.metadata, content: text, richText: undefined, status: NODE_STATUS_LOADING } } : item)) : prev);
        }, signal, {
            referenceImages: input.context.referenceImages,
            referenceVideos: input.context.referenceVideos,
            source: "canvas",
            sourceId: host.projectId,
            nodeId: input.node.id,
            clientTaskId: input.retryClientTaskId,
        }),
    }));
    const commitRetryResult = () => host.setNodes((prev) => {
        if (!host.isNodeTaskActive(input.node.id, input.retryClientTaskId)) return prev;
        const live = prev.find((item) => item.id === input.node.id && item.metadata?.clientTaskId === input.retryClientTaskId);
        if (!live) return prev;
        const before = { ...live, metadata: { ...live.metadata, taskId: input.retryClientTaskId } };
        const primed = prev.map((item) => (item.id === live.id ? before : item));
        const result: CanvasNodeData = { ...before, type: CanvasNodeType.Text, metadata: { ...before.metadata, content: task.text || streamed, richText: undefined, prompt: input.prompt, status: NODE_STATUS_SUCCESS, taskId: input.retryClientTaskId } };
        return commitCanvasGenerationResult(primed, before, result, input.retryClientTaskId);
    });
    const retryKey = `${host.projectId}:${input.node.id}`;
    const retryEntry = host.generationRuntime.get(retryKey);
    if (retryEntry?.status === "loading") {
        await host.generationRuntime.complete({
            key: retryKey,
            version: retryEntry.version,
            taskId: input.retryClientTaskId,
            result: { id: input.retryClientTaskId, status: "completed" },
            status: () => "completed",
            effectKey: `${input.retryClientTaskId}:${input.node.id}`,
            apply: () => { commitRetryResult(); },
        });
    } else {
        commitRetryResult();
    }
}
