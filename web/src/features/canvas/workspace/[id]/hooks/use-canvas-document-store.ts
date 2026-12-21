"use client";

import { useCallback, useRef, useState, type Dispatch, type SetStateAction } from "react";

import { useCanvasStore } from "@/features/canvas";
import type { CanvasAgentConfig, CanvasAssistantSession, CanvasConnection, CanvasNodeData } from "@/shared/types/canvas";
import { useCanvasImageLayerGroups } from "../../use-canvas-image-layer-groups";
import { useCanvasImageRotation } from "../use-canvas-image-rotation";
import type { CanvasHistoryEntry } from "../canvas-page-shared";

/** 画布文档域：节点/连线/会话/项目元信息与撤销历史持久化状态。 */
export function useCanvasDocumentStore(projectId: string) {
    const historyRef = useRef<{ past: CanvasHistoryEntry[]; future: CanvasHistoryEntry[] }>({ past: [], future: [] });
    const lastHistoryRef = useRef<CanvasHistoryEntry | null>(null);
    const historyCommitTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const historyCleanupTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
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
    const currentProject = useCanvasStore((state) => state.projects.find((project) => project.id === projectId));

    const nodesRef = useRef<CanvasNodeData[]>([]);
    const [nodes, setNodesState] = useState<CanvasNodeData[]>([]);
    const setNodes = useCallback<Dispatch<SetStateAction<CanvasNodeData[]>>>((update) => {
        setNodesState((prev) => {
            const next = typeof update === "function" ? update(prev) : update;
            nodesRef.current = next;
            return next;
        });
    }, []);
    const [connections, setConnections] = useState<CanvasConnection[]>([]);
    const [chatSessions, setChatSessions] = useState<CanvasAssistantSession[]>([]);
    const [activeChatId, setActiveChatId] = useState<string | null>(null);
    const [agentConfig, setAgentConfig] = useState<CanvasAgentConfig | null>(null);
    const [backgroundMode, setBackgroundMode] = useState<"dots" | "lines" | "blank">("lines");
    const [showImageInfo, setShowImageInfo] = useState(false);
    const [projectLoaded, setProjectLoaded] = useState(false);
    const [titleEditing, setTitleEditing] = useState(false);
    const [titleDraft, setTitleDraft] = useState("");
    const [historyState, setHistoryState] = useState({ canUndo: false, canRedo: false });
    const previewSourcesRef = useRef(new Map<string, string>());
    const consumedAgentRequestProjectRef = useRef<string | null>(null);

    useCanvasImageLayerGroups({ enabled: projectLoaded, nodes, nodesRef, setNodes });
    const { rotateImageNode } = useCanvasImageRotation({ projectId, nodesRef, setNodes });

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
        nodesRef,
        nodes,
        setNodesState,
        setNodes,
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
