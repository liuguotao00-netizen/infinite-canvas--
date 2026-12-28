import type { CanvasAgentConfig, CanvasAgentSkillSelection, CanvasAgentState, CanvasAssistantReference, CanvasAssistantSession, CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasAgentContext } from "../agent/canvas-agent-context";

export type CanvasAssistantPanelProps = {
    canvasId: string;
    isDraftProject?: boolean;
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
    onCollapseStart: () => void;
    onCollapse: () => void;
    initialRequest?: { prompt: string; references: CanvasAssistantReference[]; skills: CanvasAgentSkillSelection[] } | null;
    onInitialRequestConsumed?: () => void;
};

export type PanelCardAction = { label: string; onClick: () => void | Promise<void>; danger?: boolean };
