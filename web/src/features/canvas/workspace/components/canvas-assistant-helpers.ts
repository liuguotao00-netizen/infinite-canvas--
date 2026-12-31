import type { CanvasAssistantReference, CanvasAssistantSession, CanvasNodeData } from "@/shared/types/canvas";
import type { NodeResourceLookupContext } from "../../generation/domain/node-input-expansion";
import { createApiCanvasAgentSession } from "../agent/core/canvas-agent-session";
import { assistantReferenceContentFromNode, type CanvasResourceReference } from "../utils/canvas-resource-references";

/** 画布节点转换为助手引用；无可用媒体内容时返回 null。 */
export function nodeToReference(
    node: CanvasNodeData,
    resource: CanvasResourceReference,
    context?: NodeResourceLookupContext,
): CanvasAssistantReference | null {
    const content = assistantReferenceContentFromNode(node, context);
    return content ? { id: node.id, type: node.type, title: node.title, label: resource.label, ...content } : null;
}

/** 创建全新空白 API 会话。 */
export function createSession(): CanvasAssistantSession {
    return createApiCanvasAgentSession();
}
