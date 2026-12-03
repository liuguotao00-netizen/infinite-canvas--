"use client";

import { CANVAS_AGENT_TOOLS, type CanvasAgentActionName, type CanvasAgentToolResult } from "@/app/(user)/canvas/agent/canvas-agent-tools";
import { QWEN_BILLABLE_TOOL_NAMES } from "@/lib/qwen/config";
import { qwenHostBridge } from "@/lib/qwen/host-bridge";

export type QwenMcpToolExecutor = (
    name: CanvasAgentActionName,
    args: Record<string, unknown>,
) => Promise<CanvasAgentToolResult>;

const registeredHandles: Array<{ remove: () => void }> = [];

/** 控制台应按下列名字配置按次定价（计费工具）。 */
export const QWEN_MCP_PRICING_TOOL_NAMES = [...QWEN_BILLABLE_TOOL_NAMES];

function toMcpToolName(action: string): string {
    return action.startsWith("canvas.") ? action : `canvas.${action}`;
}

function fromMcpToolName(name: string): CanvasAgentActionName | null {
    const raw = name.startsWith("canvas.") ? name.slice("canvas.".length) : name;
    const match = CANVAS_AGENT_TOOLS.find((tool) => tool.function.name === raw);
    return match ? match.function.name : null;
}

function toolResultToMcp(result: CanvasAgentToolResult) {
    const ok = result.ok !== false;
    return {
        content: [
            {
                type: "text" as const,
                text: JSON.stringify(result),
            },
        ],
        structuredContent: result as Record<string, unknown>,
        isError: !ok,
    };
}

/**
 * 向宿主注册画布 MCP tools。
 * 计费单价配在开放平台控制台，须与 canvas.* 工具名一致。
 */
export function registerQwenCanvasMcpTools(executor: QwenMcpToolExecutor) {
    unregisterQwenCanvasMcpTools();
    for (const tool of CANVAS_AGENT_TOOLS) {
        const mcpName = toMcpToolName(tool.function.name);
        const handle = qwenHostBridge.registerTool(
            mcpName,
            {
                title: tool.function.name,
                description: tool.function.description,
                inputSchema: tool.function.parameters,
            } as Parameters<typeof qwenHostBridge.registerTool>[1],
            (async (args: Record<string, unknown>) => {
                const action = fromMcpToolName(mcpName);
                if (!action) {
                    return toolResultToMcp({ ok: false, code: "unknown_tool", message: `未知工具: ${mcpName}` });
                }
                try {
                    const result = await executor(action, args || {});
                    return toolResultToMcp(result);
                } catch (error) {
                    return toolResultToMcp({
                        ok: false,
                        code: "tool_failed",
                        message: error instanceof Error ? error.message : String(error),
                    });
                }
            }) as Parameters<typeof qwenHostBridge.registerTool>[2],
        );
        registeredHandles.push(handle);
    }
    void qwenHostBridge.sendToolListChanged();
}

export function unregisterQwenCanvasMcpTools() {
    while (registeredHandles.length) {
        registeredHandles.pop()?.remove();
    }
}
