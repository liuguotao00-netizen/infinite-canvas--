import { useCallback, useRef, useState, type Dispatch, type SetStateAction } from "react";

import { isCanvasDraftProject, selectCanvasProject, useCanvasStore } from "@/features/canvas";
import type { CanvasAgentConfig, CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";
import { normalizeCanvasConnectionStyle, type CanvasConnectionStyle } from "@/features/canvas/lib/canvas-connection-geometry";
import type { CanvasHistoryPatch } from "@/features/canvas/lib/canvas-history";
import { getCanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";
import {
    createCanvasDocumentCommands,
    type CanvasDocumentCommitOptions,
    type CanvasDocumentCommands,
    type CanvasDocumentCommitResult,
    type CanvasDocumentPatch,
} from "@/features/canvas/services/canvas-document-commands";
import { currentCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { useCanvasImageLayerGroups } from "../../use-canvas-image-layer-groups";
import { useCanvasImageRotation } from "../use-canvas-image-rotation";

const EMPTY_NODES: CanvasNodeData[] = [];
const EMPTY_CONNECTIONS: CanvasConnection[] = [];
const EMPTY_CHAT_SESSIONS: CanvasAssistantSession[] = [];

/**
 * 画布文档域：页面文档字段直接以 useCanvasStore 为唯一事实来源。
 * 所有节点/连线/项目字段写入统一经由 createCanvasDocumentCommands：
 * 携带来源、动作 ID、会话、基线与实际改动路径，并在节点写入边界自动完成媒体绑定。
 */
export function useCanvasDocumentStore(projectId: string) {
    const historyRef = useRef<{ past: CanvasHistoryPatch[]; future: CanvasHistoryPatch[] }>({ past: [], future: [] });
    const lastHistoryRef = useRef<CanvasHistoryPatch | null>(null);
    const historyCommitTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const historyCleanupTimerRef = useRef<number | null>(null);
    const historyCleanupKeysRef = useRef(new Map<string, string>());
    const viewportSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const sidePanelSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const applyingHistoryRef = useRef(false);
    const historyPausedRef = useRef(false);
    const didInitialCenterRef = useRef(false);
    const autoSavedTaskIdsRef = useRef(new Set<string>());

    const hydrated = useCanvasStore((state) => state.hydrated);
    const createProject = useCanvasStore((state) => state.createProject);
    const openProject = useCanvasStore((state) => state.openProject);
    const updateProject = useCanvasStore((state) => state.updateProject);
    const renameProject = useCanvasStore((state) => state.renameProject);
    const deleteProjects = useCanvasStore((state) => state.deleteProjects);
    const currentProject = useCanvasStore((state) => selectCanvasProject(state, projectId));
    const isDraftProject = useCanvasStore((state) => isCanvasDraftProject(state, projectId));

    const nodes = currentProject?.nodes ?? EMPTY_NODES;
    const connections = currentProject?.connections ?? EMPTY_CONNECTIONS;
    const chatSessions = currentProject?.chatSessions ?? EMPTY_CHAT_SESSIONS;
    const activeChatId = currentProject?.activeChatId ?? null;
    const agentConfig = currentProject?.agentConfig ?? null;
    const backgroundMode = currentProject?.backgroundMode ?? "lines";
    const connectionStyle = normalizeCanvasConnectionStyle(currentProject?.connectionStyle);
    const showImageInfo = currentProject?.showImageInfo ?? false;

    const nodesRef = useRef<CanvasNodeData[]>(nodes);
    nodesRef.current = nodes;

    // 组合根注入唯一媒体资产服务；未安装（隔离测试）时命令层只做文档提交。
    const commandsRef = useRef<CanvasDocumentCommands | null>(null);
    if (!commandsRef.current) {
        commandsRef.current = createCanvasDocumentCommands({
            readProject: (id) => selectCanvasProject(useCanvasStore.getState(), id),
            writeProject: (id, patch) => useCanvasStore.getState().updateProject(id, patch),
            getMediaAssets: () => getCanvasMediaAssetService(),
        });
    }

    const readCurrentProject = useCallback((): CanvasProject | undefined => {
        return selectCanvasProject(useCanvasStore.getState(), projectId);
    }, [projectId]);

    const commitProjectPatch = useCallback(
        (patch: CanvasDocumentPatch, options?: CanvasDocumentCommitOptions): CanvasDocumentCommitResult | null => {
            const result = commandsRef.current?.commit(projectId, patch, options) ?? null;
            if (result?.change.after.nodes) nodesRef.current = result.change.after.nodes;
            return result;
        },
        [projectId],
    );

    const setNodes = useCallback<Dispatch<SetStateAction<CanvasNodeData[]>>>((update) => {
        const result = commandsRef.current?.commitNodes(projectId, update, { origin: currentCanvasChangeOrigin() });
        if (result?.change.after.nodes) nodesRef.current = result.change.after.nodes;
    }, [projectId]);

    const setConnections = useCallback<Dispatch<SetStateAction<CanvasConnection[]>>>((update) => {
        commandsRef.current?.commitConnections(projectId, update, { origin: currentCanvasChangeOrigin() });
    }, [projectId]);

    const setChatSessions = useCallback<Dispatch<SetStateAction<CanvasAssistantSession[]>>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = project.chatSessions ?? [];
        const next = typeof update === "function" ? update(previous) : update;
        if (next === previous) return;
        updateProject(projectId, { chatSessions: next });
    }, [projectId, updateProject]);

    const setActiveChatId = useCallback<Dispatch<SetStateAction<string | null>>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = project.activeChatId ?? null;
        const next = typeof update === "function" ? update(previous) : update;
        if (next === previous) return;
        updateProject(projectId, { activeChatId: next });
    }, [projectId, updateProject]);

    const setAgentConfig = useCallback<Dispatch<SetStateAction<CanvasAgentConfig | null>>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = project.agentConfig ?? null;
        const next = typeof update === "function" ? update(previous) : update;
        if (next === previous) return;
        updateProject(projectId, { agentConfig: next });
    }, [projectId, updateProject]);

    const setBackgroundMode = useCallback<Dispatch<SetStateAction<"dots" | "lines" | "blank">>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = project.backgroundMode ?? "lines";
        const next = typeof update === "function" ? update(previous) : update;
        if (next === previous) return;
        commitProjectPatch({ backgroundMode: next }, { origin: { kind: "local-structure", entry: "other" }, skipMediaBinding: true });
    }, [commitProjectPatch, projectId]);

    const setConnectionStyle = useCallback<Dispatch<SetStateAction<CanvasConnectionStyle>>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = normalizeCanvasConnectionStyle(project.connectionStyle);
        const next = normalizeCanvasConnectionStyle(typeof update === "function" ? update(previous) : update);
        if (next === previous && project.connectionStyle === next) return;
        commitProjectPatch({ connectionStyle: next }, { origin: { kind: "local-structure", entry: "other" }, skipMediaBinding: true });
    }, [commitProjectPatch, projectId]);

    const setShowImageInfo = useCallback<Dispatch<SetStateAction<boolean>>>((update) => {
        const project = selectCanvasProject(useCanvasStore.getState(), projectId);
        if (!project) return;
        const previous = project.showImageInfo ?? false;
        const next = typeof update === "function" ? update(previous) : update;
        if (next === previous) return;
        commitProjectPatch({ showImageInfo: next }, { origin: { kind: "local-structure", entry: "other" }, skipMediaBinding: true });
    }, [commitProjectPatch, projectId]);

    const [projectLoaded, setProjectLoaded] = useState(false);
    const [titleEditing, setTitleEditing] = useState(false);
    const [titleDraft, setTitleDraft] = useState("");
    const [historyState, setHistoryState] = useState({ canUndo: false, canRedo: false });
    const previewSourcesRef = useRef(new Map<string, string>());
    const consumedAgentRequestProjectRef = useRef<string | null>(null);

    // 图层合成与旋转属于派生素材处理：标记来源避免进入用户历史与作者文本租约。
    const derivedSetNodes = useCallback<Dispatch<SetStateAction<CanvasNodeData[]>>>((update) => {
        const result = commandsRef.current?.commitNodes(projectId, update, { origin: { kind: "asset-repair" } });
        if (result?.change.after.nodes) nodesRef.current = result.change.after.nodes;
    }, [projectId]);
    useCanvasImageLayerGroups({ enabled: projectLoaded, projectId, nodes, nodesRef, setNodes: derivedSetNodes });
    const rotationSetNodes = useCallback<Dispatch<SetStateAction<CanvasNodeData[]>>>((update) => {
        const result = commandsRef.current?.commitNodes(projectId, update, { origin: { kind: "local-structure", entry: "other", label: "rotate-image" } });
        if (result?.change.after.nodes) nodesRef.current = result.change.after.nodes;
    }, [projectId]);
    const { rotateImageNode } = useCanvasImageRotation({ projectId, nodesRef, setNodes: rotationSetNodes });

    return {
        historyRef,
        lastHistoryRef,
        historyCommitTimerRef,
        historyCleanupTimerRef,
        historyCleanupKeysRef,
        viewportSaveTimerRef,
        sidePanelSaveTimerRef,
        applyingHistoryRef,
        historyPausedRef,
        didInitialCenterRef,
        autoSavedTaskIdsRef,
        hydrated,
        createProject,
        openProject,
        updateProject,
        renameProject,
        deleteProjects,
        currentProject,
        isDraftProject,
        nodesRef,
        nodes,
        setNodes,
        commitProjectPatch,
        readCurrentProject,
        connections,
        setConnections,
        chatSessions,
        setChatSessions,
        activeChatId,
        setActiveChatId,
        agentConfig,
        setAgentConfig,
        backgroundMode,
        setBackgroundMode,
        connectionStyle,
        setConnectionStyle,
        showImageInfo,
        setShowImageInfo,
        projectLoaded,
        setProjectLoaded,
        titleEditing,
        setTitleEditing,
        titleDraft,
        setTitleDraft,
        historyState,
        setHistoryState,
        previewSourcesRef,
        consumedAgentRequestProjectRef,
        rotateImageNode,
    } as const;
}

export type CanvasDocumentStore = ReturnType<typeof useCanvasDocumentStore>;
