"use client";

import { nanoid } from "nanoid";

import { createCanvasAgentState } from "../agent/canvas-agent-runtime";
import type { CanvasAssistantReference, CanvasAssistantSession, CanvasNodeData } from "@/shared/types/canvas";
import { assistantReferenceContentFromNode, type CanvasResourceReference } from "../utils/canvas-resource-references";

/** 画布节点转换为助手引用；无可用媒体内容时返回 null。 */
export function nodeToReference(node: CanvasNodeData, resource: CanvasResourceReference): CanvasAssistantReference | null {
    const content = assistantReferenceContentFromNode(node);
    return content ? { id: node.id, type: node.type, title: node.title, label: resource.label, ...content } : null;
}

/** 按当前 Agent 提供方创建空白会话。 */
export function createSession(provider: "api" | "codex"): CanvasAssistantSession {
    const now = new Date().toISOString();
    return {
        id: nanoid(),
        provider,
        title: "新对话",
        messages: [],
        agentState: createCanvasAgentState(),
        protocolMessages: [],
        createdAt: now,
        updatedAt: now,
    };
}
