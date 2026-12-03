"use client";

import { useEffect, useRef } from "react";

import type { CanvasAgentAction, CanvasAgentActionName, CanvasAgentToolResult } from "@/app/(user)/canvas/agent/canvas-agent-tools";
import { withQwenHostGeneration } from "@/lib/qwen/generation-gate";
import { qwenHostBridge } from "@/lib/qwen/host-bridge";
import { registerQwenCanvasMcpTools, unregisterQwenCanvasMcpTools } from "@/lib/qwen/mcp-tools";
import { useQwenEmbedStore } from "@/stores/use-qwen-embed-store";

type UseQwenCanvasHostOptions = {
    getContextText: () => string;
    executeAction: (action: CanvasAgentAction, messageReferenceNodeIds: string[]) => Promise<CanvasAgentToolResult>;
};

/**
 * 千问嵌入下：向宿主注册 MCP tools，并同步画布上下文到千问 Chat。
 */
export function useQwenCanvasHost({ getContextText, executeAction }: UseQwenCanvasHostOptions) {
    const active = useQwenEmbedStore((state) => state.active);
    const hostConnected = useQwenEmbedStore((state) => state.hostConnected);
    const executeRef = useRef(executeAction);
    const contextRef = useRef(getContextText);
    executeRef.current = executeAction;
    contextRef.current = getContextText;

    useEffect(() => {
        if (!active || !hostConnected) return;
        registerQwenCanvasMcpTools(async (name: CanvasAgentActionName, args) => {
            return withQwenHostGeneration(() =>
                executeRef.current(
                    { id: `qwen-${name}`, name, arguments: args },
                    [],
                ),
            );
        });
        return () => unregisterQwenCanvasMcpTools();
    }, [active, hostConnected]);

    useEffect(() => {
        if (!active || !hostConnected) return;
        let canceled = false;
        const push = () => {
            const text = contextRef.current();
            if (!text.trim()) return;
            void qwenHostBridge.updateModelContextText(text).catch(() => undefined);
        };
        push();
        const timer = window.setInterval(() => {
            if (!canceled) push();
        }, 8000);
        return () => {
            canceled = true;
            window.clearInterval(timer);
        };
    }, [active, hostConnected]);
}
