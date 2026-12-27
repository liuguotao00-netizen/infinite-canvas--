import type { CanvasAgentConfig, CanvasAssistantSession, CanvasPendingAgentRequest } from "./canvas-assistant-session";
import type { CanvasConnection, CanvasNodeData } from "./canvas-node";

export type ViewportTransform = {
    x: number;
    y: number;
    k: number;
};

type CanvasBackgroundMode = "dots" | "lines" | "blank";

export type ConnectionHandle = {
    nodeId: string;
    handleType: "source" | "target";
};

export type CanvasSelectionStrategy = "replace" | "add" | "toggle" | "subtract";
export type CanvasSelectionHitMode = "contain" | "intersect";

export type SelectionBox = {
    startWorldX: number;
    startWorldY: number;
    currentWorldX: number;
    currentWorldY: number;
    strategy: CanvasSelectionStrategy;
    hitMode: CanvasSelectionHitMode;
    initialSelectedNodeIds: string[];
};

export type ContextMenuState =
    | {
          type: "node";
          x: number;
          y: number;
          nodeId: string;
      }
    | {
          type: "connection";
          x: number;
          y: number;
          connectionId: string;
      };

export type CanvasSidePanelState = {
    open: boolean;
    width: number;
};

export type CanvasProject = {
    id: string;
    title: string;
    createdAt: string;
    updatedAt: string;
    /** 云端 revision；本地新建未入云前可缺省，首次 ops 成功后写入。 */
    revision?: number;
    /** 已核对的远端内容哈希；增量会话用它判断本地缓存是否干净。 */
    remoteContentHash?: string;
    nodes: CanvasNodeData[];
    connections: CanvasConnection[];
    chatSessions: CanvasAssistantSession[];
    activeChatId: string | null;
    agentConfig: CanvasAgentConfig | null;
    autoTitlePending: boolean;
    pendingAgentRequest?: CanvasPendingAgentRequest;
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
    viewport: ViewportTransform;
    sidePanel: CanvasSidePanelState;
    agentPanel: CanvasSidePanelState;
};

export type CanvasProjectSaveStatus = "idle" | "pending" | "saving" | "uploading" | "saved" | "error" | "conflict";
