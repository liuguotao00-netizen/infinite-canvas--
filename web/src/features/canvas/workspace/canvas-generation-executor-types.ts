import type { Dispatch, SetStateAction } from "react";

import type { CanvasReplacedMediaSnapshot } from "@/features/canvas/lib/canvas-media-versions";
import type { CanvasAudioTask } from "@/shared/api/audio";
import type { CanvasImageTask } from "@/shared/api/image";
import type { VideoResponse } from "@/shared/api/video";
import type { GenerationRuntimeRegistry } from "@/shared/generation-runtime";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasConnection, CanvasGenerationMode as CanvasNodeGenerationMode, CanvasNodeData } from "@/shared/types/canvas";

import type { CanvasNodeTaskRun } from "./canvas-generation-task-types";
import type { NodeGenerationContext } from "./components/canvas-node-generation";

/** 画布生成执行器宿主契约，独立成纯类型文件以断除 use-canvas-generation-executor 与各 executor 的互引环。 */
export type CanvasGenerationHost = {
    projectId: string;
    /** 与轮询/节点任务共享的唯一生成运行时（状态机/版本/ACK/取消）。 */
    generationRuntime: GenerationRuntimeRegistry;
    effectiveConfig: AiConfig;
    message: { error: (content: string) => void; warning: (content: string) => void };
    openConfigDialog: (shouldPromptContinue?: boolean) => void;
    isAiConfigReady: (config: AiConfig, model: string) => boolean;
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef: { current: CanvasConnection[] };
    runningRequestRef: { current: number | null };
    nodeTaskRunsRef: { current: Map<string, CanvasNodeTaskRun> };
    historyCommitTimerRef: { current: ReturnType<typeof setTimeout> | null };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections: Dispatch<SetStateAction<CanvasConnection[]>>;
    setSelectedNodeIds: Dispatch<SetStateAction<Set<string>>>;
    setSelectedConnectionId: Dispatch<SetStateAction<string | null>>;
    setDialogNodeId: Dispatch<SetStateAction<string | null>>;
    setRunningNodeId: Dispatch<SetStateAction<string | null>>;
    setAngleNodeId: Dispatch<SetStateAction<string | null>>;
    setLightingNodeId: Dispatch<SetStateAction<string | null>>;
    setEmotionNodeId?: Dispatch<SetStateAction<string | null>>;
    submitNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<T>, generation?: number) => Promise<T>;
    isNodeTaskActive: (nodeId: string, id?: string) => boolean;
    handleStopNode: (nodeId: string) => Promise<void>;
    rememberNodeTask: <T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string | undefined, task: T) => T;
};

export type CanvasGenerationRun = {
    nodeId: string;
    mode: CanvasNodeGenerationMode;
    prompt: string;
    sourceNode?: CanvasNodeData;
    generationConfig: AiConfig;
    workflowRun: boolean;
    overwriteExisting: boolean;
    runningRequest: number;
    preparingRun?: CanvasNodeTaskRun;
    generationContext: NodeGenerationContext;
    effectivePrompt: string;
    requestPrompt: string;
    markSourceStatus: boolean;
    editingTextNode: boolean;
    generationStartedAt: number;
    textTaskId: string;
    pendingChildIds: string[];
    submittedTask: { current?: { nodeId: string; id: string } };
    /** 覆盖已有结果前清空当前媒体时的旧媒体快照，失败/停止后用于恢复可找回。 */
    replacedMedia?: CanvasReplacedMediaSnapshot;
};
