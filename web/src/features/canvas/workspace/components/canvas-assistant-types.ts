"use client";

import type { ReactNode } from "react";

import type { CanvasAgentAction, CanvasAgentToolResult } from "../agent/canvas-agent-tools";
import type { CanvasAgentConfig, CanvasAgentSkillSelection, CanvasAgentState, CanvasAssistantReference, CanvasAssistantSession, CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasAgentContext } from "../agent/canvas-agent-context";

export type CanvasAssistantPanelProps = {
    canvasId: string;
    nodes: CanvasNodeData[];
    selectedNodeIds: Set<string>;
    referenceNodeClick: { nodeId: string | null; version: number };
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    agentConfig: CanvasAgentConfig;
    width: number;
    onWidthChange: (width: number) => void;
    onFocusNode: (nodeId: string) => void;
    onSessionsChange: (sessions: CanvasAssistantSession[], activeSessionId: string | null) => void;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    onPasteImage: (file: File) => void;
    onOpenUpload: () => void;
    onOpenAssets: () => void;
    getAgentContext: (state: CanvasAgentState) => CanvasAgentContext;
    onExecuteAction: (action: CanvasAgentAction, messageReferenceNodeIds: string[], signal?: AbortSignal) => Promise<CanvasAgentToolResult>;
    onCollapseStart: () => void;
    onCollapse: () => void;
    initialRequest?: { prompt: string; references: CanvasAssistantReference[]; skills: CanvasAgentSkillSelection[] } | null;
    onInitialRequestConsumed?: () => void;
};

export type PendingDeleteConfirmation = {
    title: string;
    resolve: (confirmed: boolean) => void;
};

export type PanelCardAction = { label: string; onClick: () => void | Promise<void>; danger?: boolean };
export type CodexConfirmation = { id: string; title: string; content: ReactNode; actions: PanelCardAction[] };
