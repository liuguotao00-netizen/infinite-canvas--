import type { ReactNode } from "react";
import type {
    CanvasAgentConfig,
    CanvasAssistantReference,
    CanvasAssistantSession,
    CanvasConnection,
    CanvasNodeData,
} from "@/shared/types/canvas";

export type CanvasAssistantPanelProps = {
    canvasId: string;
    isDraftProject?: boolean;
    nodes: CanvasNodeData[];
    connections?: CanvasConnection[];
    selectedNodeIds: Set<string>;
    referenceNodeClick: { nodeId: string | null; nodeIds?: string[]; insertDirectly?: boolean; version: number };
    sessions: CanvasAssistantSession[];
    activeSessionId: string | null;
    agentConfig: CanvasAgentConfig;
    width: number;
    onWidthChange: (width: number) => void;
    onFocusNode: (nodeId: string) => void;
    onFocusNodes?: (nodeIds: string[]) => void;
    onSessionsChange: (sessions: CanvasAssistantSession[], activeSessionId: string | null) => void;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    onPasteImage: (file: File) => void;
    onOpenUpload: () => void;
    onOpenAssets: () => void;
    onCollapseStart: () => void;
    onCollapse: () => void;
    initialRequest?: { prompt: string; references: CanvasAssistantReference[]; pinnedSkillIds: string[] } | null;
    onInitialRequestConsumed?: () => void;
    /** L4 组合根注入的底栏本地连接器胶囊插槽，保持 L3 零外部 feature 直连。 */
    bridgeControl?: ReactNode;
};
