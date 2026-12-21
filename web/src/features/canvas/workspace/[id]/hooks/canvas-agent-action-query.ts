"use client";

import { getGenerationTask } from "@/shared/api/generation-task/generation-task";
import { CanvasNodeType } from "@/shared/types/canvas";
import type { CanvasAgentAction, CanvasAgentToolResult } from "../../agent/canvas-agent-tools";
import { canvasAgentNodeSummary, canvasAgentTaskSummary, canvasAgentVideoDurationHint } from "../../utils/canvas-agent-summaries";
import { canvasNodePrompt } from "../../utils/canvas-resource-references";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasAgentQueryDeps = Pick<CanvasPageState, "projectId" | "nodesRef" | "connectionsRef" | "selectedNodeIdsRef" | "agentEffectiveConfig" | "resolvedAgentConfig"> & { projectTitle: string };

function canvasAgentTaskStatus(taskStatus: string | undefined, fallback: string | undefined) {
    const status = (taskStatus || "").trim().toLowerCase();
    if (["succeeded", "success", "completed", "complete", "done"].includes(status)) return "success";
    if (["failed", "fail", "error"].includes(status)) return "error";
    if (["cancelled", "canceled", "stopped", "stopping"].includes(status)) return "stopped";
    if (status) return "loading";
    return fallback || "idle";
}

/**
 * 画布 Agent 的只读查询类工具（画布摘要、节点查询、配置与任务状态）。
 * 返回 undefined 表示该动作不属于查询类，交给写操作执行器处理。
 */
export async function runCanvasAgentQueryAction(deps: CanvasAgentQueryDeps, action: CanvasAgentAction, signal?: AbortSignal): Promise<CanvasAgentToolResult | undefined> {
    const { projectId, projectTitle, nodesRef, connectionsRef, selectedNodeIdsRef, agentEffectiveConfig, resolvedAgentConfig } = deps;
    const args = action.arguments;
    const stringValue = (key: string) => (typeof args[key] === "string" ? (args[key] as string).trim() : "");
    const stringValues = (key: string) =>
        Array.isArray(args[key])
            ? [...new Set((args[key] as unknown[]).filter((value): value is string => typeof value === "string").map((value) => value.trim()).filter(Boolean))]
            : [];
    const getNode = (nodeId: string) => nodesRef.current.find((node) => node.id === nodeId);
    const missingNodeResult = (nodeId: string): CanvasAgentToolResult => ({ ok: false, code: "node_not_found", message: "找不到节点 " + nodeId });
    const validateNodeIds = (nodeIds: string[]) => nodeIds.find((nodeId) => !getNode(nodeId)) || "";

    if (action.name === "set_agent_state") {
        const referencedNodeIds = [...stringValues("approvedNodeIds"), ...stringValues("referenceNodeIds")];
        const missingNodeId = validateNodeIds(referencedNodeIds);
        return missingNodeId ? missingNodeResult(missingNodeId) : { ok: true };
    }

    if (action.name === "get_canvas_summary") {
        return {
            ok: true,
            project: { id: projectId, title: projectTitle },
            selectedNodeIds: Array.from(selectedNodeIdsRef.current),
            nodes: nodesRef.current.slice(0, 120).map(canvasAgentNodeSummary),
            connections: connectionsRef.current.slice(0, 240),
        };
    }

    if (action.name === "get_selected_nodes") {
        return { ok: true, nodes: nodesRef.current.filter((node) => selectedNodeIdsRef.current.has(node.id)).map(canvasAgentNodeSummary) };
    }

    if (action.name === "query_canvas_nodes") {
        const nodeId = stringValue("nodeId");
        const keyword = stringValue("keyword").toLowerCase();
        const type = stringValue("type");
        const page = Math.max(1, Math.floor(Number(args.page) || 1));
        const pageSize = Math.max(1, Math.min(50, Math.floor(Number(args.pageSize) || 20)));
        const filtered = nodesRef.current.filter((node) => {
            if (nodeId && node.id !== nodeId) return false;
            if (type && node.type !== type) return false;
            if (!keyword) return true;
            const content = isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio ? "" : node.metadata?.content || "";
            return `${node.title} ${content} ${canvasNodePrompt(node)}`.toLowerCase().includes(keyword);
        });
        return {
            ok: true,
            items: filtered.slice((page - 1) * pageSize, page * pageSize).map((node) => ({
                id: node.id,
                type: node.type,
                title: node.title,
                status: node.metadata?.status,
                groupId: node.metadata?.groupId,
            })),
            total: filtered.length,
            page,
            pageSize,
        };
    }

    if (action.name === "get_generation_config") {
        const videoModel = agentEffectiveConfig.videoModel || "";
        return {
            ok: true,
            models: {
                text: agentEffectiveConfig.textModel || agentEffectiveConfig.model,
                image: agentEffectiveConfig.imageModel || "",
                video: videoModel,
                audio: agentEffectiveConfig.audioModel || "",
            },
            imageQuality: agentEffectiveConfig.quality,
            imageSize: agentEffectiveConfig.size,
            vquality: agentEffectiveConfig.vquality,
            videoSize: agentEffectiveConfig.videoSize,
            autoGenerateMedia: resolvedAgentConfig.autoGenerateMedia,
            imageCount: 1,
            videoSeconds: agentEffectiveConfig.videoSeconds,
            videoGenerateAudio: agentEffectiveConfig.videoGenerateAudio,
            videoDuration: videoModel ? canvasAgentVideoDurationHint(agentEffectiveConfig, videoModel) : { values: [], range: "当前未配置视频模型" },
            audioVoice: agentEffectiveConfig.audioVoice,
            audioLanguage: "",
            audioFormat: agentEffectiveConfig.audioFormat,
            audioSpeed: agentEffectiveConfig.audioSpeed,
        };
    }

    if (action.name === "get_node") {
        const nodeId = stringValue("nodeId");
        const node = getNode(nodeId);
        return node ? { ok: true, node: canvasAgentNodeSummary(node) } : missingNodeResult(nodeId);
    }

    if (action.name === "get_upstream_nodes" || action.name === "get_downstream_nodes" || action.name === "get_connected_nodes") {
        const nodeId = stringValue("nodeId");
        if (!getNode(nodeId)) return missingNodeResult(nodeId);
        const upstreamIds = connectionsRef.current.filter((connection) => connection.toNodeId === nodeId).map((connection) => connection.fromNodeId);
        const downstreamIds = connectionsRef.current.filter((connection) => connection.fromNodeId === nodeId).map((connection) => connection.toNodeId);
        const upstream = nodesRef.current.filter((node) => upstreamIds.includes(node.id)).map(canvasAgentNodeSummary);
        const downstream = nodesRef.current.filter((node) => downstreamIds.includes(node.id)).map(canvasAgentNodeSummary);
        if (action.name === "get_upstream_nodes") return { ok: true, nodes: upstream };
        if (action.name === "get_downstream_nodes") return { ok: true, nodes: downstream };
        return { ok: true, upstream, downstream };
    }

    if (action.name === "get_generation_task" || action.name === "get_media_task_status") {
        const nodeId = stringValue("nodeId");
        const node = getNode(nodeId);
        if (!node) return missingNodeResult(nodeId);
        if (![CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video, CanvasNodeType.Audio].includes(node.type)) {
            return { ok: false, code: "not_media_node", message: "节点 " + nodeId + " 不是媒体节点" };
        }
        const summary = canvasAgentTaskSummary(node);
        if (summary.taskId) {
            try {
                const { task } = await getGenerationTask(summary.taskId, signal);
                return {
                    ok: true,
                    type: node.type,
                    status: canvasAgentTaskStatus(task.status, summary.status),
                    taskId: task.id || summary.taskId,
                    progress: typeof task.progress === "number" ? task.progress : summary.progress,
                    ...(task.stage ? { stage: task.stage } : {}),
                    ...(task.error || summary.error ? { error: task.error || summary.error } : {}),
                    ...(summary.mediaUrl ? { mediaUrl: summary.mediaUrl } : {}),
                    ...(summary.assetId ? { assetId: summary.assetId } : {}),
                    ...(task.canRecoverMedia ? { canRecoverMedia: true } : {}),
                };
            } catch (error) {
                if (error instanceof DOMException && error.name === "AbortError") throw error;
            }
        }
        return { ok: true, ...summary };
    }

    return undefined;
}
