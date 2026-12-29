import { useCallback, useEffect, useLayoutEffect, useRef } from "react";

import {
    useCanvasStore,
    DEFAULT_CANVAS_AGENT_PANEL,
    DEFAULT_CANVAS_SIDE_PANEL,
    ensureCanvasDraftProject,
    isCanvasDraftProject,
    selectCanvasProject,
    type CanvasProject,
} from "@/features/canvas";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { appQueryClient } from "@/shared/lib/query-client";
import { DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS } from "@/features/canvas/lib/canvas-agent-config";
import { deleteImagePreviews, deleteUnusedImagePreviews, ensureImagePreview } from "@/shared/media/image-storage";
import { runWithCanvasChangeOrigin } from "@/features/canvas/services/canvas-change-context";
import { canvasResourceIds, clearMissingCanvasResources, findMissingCanvasResources } from "@/features/canvas/services/canvas-missing-resources";
import { retryCanvasAssetSyncAfterRateLimit } from "@/features/canvas";
import { hasRemoteUserDataSyncSession, loadAssetsForUse, loadCanvasProjectForEditing, subscribeRemoteUserDataReady } from "@/shared/runtime-bridge";
import { createCanvasGenerationLiveProjectAdapter, ensureCanvasNodeAsset, registerCanvasGenerationLiveProject } from "@/shared/runtime-bridge";
import { waitForCanvasSync } from "@/features/canvas/lib/sync-recovery";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import type { CanvasNodeTaskRun } from "../../canvas-generation-task-types";
import { syncAssistantReferences } from "../../utils/canvas-node-helpers";
import { canvasProjectRestoreContextKey, hasActiveAssistantRun, pickRestoredChatSessions } from "../../utils/canvas-project-restore-helpers";
import { normalizeAssistantSessions } from "../../agent/core/canvas-agent-session";
import { resetInterruptedGeneration } from "../../utils/canvas-agent-summaries";
import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";
import { isCanvasImageNodeType } from "../../utils/canvas-panorama";
import { formatCanvasBrowserTitle } from "@/features/canvas/lib/canvas-mention-display";
import { BRAND_NAME } from "@/shared/constant/brand";
import { NODE_STATUS_SUCCESS, hydrateCanvasImages } from "../canvas-page-shared";
import { useCanvasSyncPolling } from "../use-canvas-sync-polling";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasProjectRestoreDeps = Pick<
    CanvasPageState,
    | "message"
    | "authReady"
    | "authUser"
    | "navigate"
    | "historyRef"
    | "lastHistoryRef"
    | "historyCommitTimerRef"
    | "viewportSaveTimerRef"
    | "sidePanelSaveTimerRef"
    | "historyPausedRef"
    | "autoSavedTaskIdsRef"
    | "hydrated"
    | "openProject"
    | "updateProject"
    | "currentProject"
    | "nodesRef"
    | "projectReloadToken"
    | "nodes"
    | "setNodes"
    | "connections"
    | "setConnections"
    | "chatSessions"
    | "setChatSessions"
    | "activeChatId"
    | "setActiveChatId"
    | "agentConfig"
    | "setAgentConfig"
    | "setInitialAgentRequest"
    | "viewport"
    | "setViewport"
    | "size"
    | "selectedNodeIds"
    | "selectionBox"
    | "backgroundMode"
    | "setBackgroundMode"
    | "showImageInfo"
    | "setShowImageInfo"
    | "sidePanel"
    | "setSidePanel"
    | "projectLoaded"
    | "setProjectLoaded"
    | "agentPanel"
    | "setAgentPanel"
    | "assistantMounted"
    | "setAssistantMounted"
    | "setHistoryState"
    | "setReferencePickerNodeId"
    | "previewSourcesRef"
    | "consumedAgentRequestProjectRef"
    | "connectionsRef"
    | "selectedNodeIdsRef"
    | "viewportRef"
    | "selectionBoxRef"
    | "nodeTaskRunsRef"
    | "projectId"
>;

/** 未物化空白草稿在服务端无画布记录，默认本地权限避免 Agent 权限胶囊 404 红框禁用。 */
const DRAFT_DEFAULT_AGENT_PERMISSION = {
    version: 0,
    mode: "request_approval" as const,
    maxCreditsMicrocredits: DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS,
    maxGenerationTasks: 0,
    maxVideoSeconds: 0,
};

const DRAFT_AGENT_PERMISSION_QUERY_DEFAULTS = {
    initialData: () => ({ ...DRAFT_DEFAULT_AGENT_PERMISSION }),
    initialDataUpdatedAt: () => Date.now(),
    staleTime: Infinity,
    refetchOnMount: false as const,
    refetchOnWindowFocus: false as const,
    refetchOnReconnect: false as const,
    retry: false as const,
};

const CLEAR_AGENT_PERMISSION_QUERY_DEFAULTS = {
    initialData: undefined,
    initialDataUpdatedAt: undefined,
    staleTime: undefined,
    refetchOnMount: undefined,
    refetchOnWindowFocus: undefined,
    refetchOnReconnect: undefined,
    retry: undefined,
};

/** 从 React Router 的 history.state 读取未物化草稿恢复凭证（强制匹配同 projectId 与同账号 scope）。 */
function readHistoryCanvasDraft(projectId: string, scope: string): { id: string; title?: string; scope: string } | null {
    if (typeof window === "undefined") return null;
    const rawState = window.history.state as { usr?: { canvasDraft?: unknown }; canvasDraft?: unknown } | null;
    const candidate = rawState?.usr?.canvasDraft ?? rawState?.canvasDraft;
    if (!candidate || typeof candidate !== "object") return null;
    const record = candidate as { id?: unknown; title?: unknown; scope?: unknown };
    if (record.id !== projectId || record.scope !== scope) return null;
    return {
        id: projectId,
        title: typeof record.title === "string" ? record.title : undefined,
        scope,
    };
}

/** 画布项目恢复、持久化、自动素材保存、同步轮询、预览与浏览器标题。 */
export function useCanvasProjectRestore(page: CanvasProjectRestoreDeps) {
    const {
        message,
        authReady,
        authUser,
        navigate,
        historyRef,
        lastHistoryRef,
        historyCommitTimerRef,
        viewportSaveTimerRef,
        sidePanelSaveTimerRef,
        autoSavedTaskIdsRef,
        hydrated,
        openProject,
        updateProject,
        currentProject,
        nodesRef,
        projectReloadToken,
        nodes,
        setNodes,
        connections,
        setConnections,
        chatSessions,
        setChatSessions,
        activeChatId,
        setActiveChatId,
        setAgentConfig,
        setInitialAgentRequest,
        viewport,
        setViewport,
        selectedNodeIds,
        selectionBox,
        setBackgroundMode,
        setShowImageInfo,
        sidePanel,
        setSidePanel,
        projectLoaded,
        setProjectLoaded,
        agentPanel,
        setAgentPanel,
        assistantMounted,
        setAssistantMounted,
        setHistoryState,
        setReferencePickerNodeId,
        previewSourcesRef,
        consumedAgentRequestProjectRef,
        connectionsRef,
        selectedNodeIdsRef,
        viewportRef,
        selectionBoxRef,
        nodeTaskRunsRef,
        projectId,
    } = page;

    const authUserId = authUser?.id ?? "";
    const restoreContextRef = useRef("");
    const liveChatSessionsRef = useRef(chatSessions);
    const liveActiveChatIdRef = useRef(activeChatId);
    const liveAssistantMountedRef = useRef(false);
    const liveAgentPanelRef = useRef(agentPanel);

    useLayoutEffect(() => {
        liveChatSessionsRef.current = chatSessions;
    }, [chatSessions]);
    useLayoutEffect(() => {
        liveActiveChatIdRef.current = activeChatId;
    }, [activeChatId]);
    useLayoutEffect(() => {
        liveAssistantMountedRef.current = assistantMounted;
    }, [assistantMounted]);
    useLayoutEffect(() => {
        liveAgentPanelRef.current = agentPanel;
    }, [agentPanel]);

    useEffect(() => {
        if (!authReady) return;
        if (!authUserId) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            navigate("/canvas", { replace: true });
            return;
        }
    }, [authReady, authUserId, message, navigate]);

    useEffect(() => {
        if (!hydrated || !authReady || !authUserId) return;
        const contextKey = canvasProjectRestoreContextKey(projectId, authUserId, projectReloadToken);
        const hardBootstrap = restoreContextRef.current !== contextKey;
        restoreContextRef.current = contextKey;
        if (hardBootstrap) {
            setProjectLoaded(false);
            setInitialAgentRequest(null);
            setReferencePickerNodeId(null);
            consumedAgentRequestProjectRef.current = null;
        }
        let cachedProject = openProject(projectId);
        if (!cachedProject) {
            const historyDraft = readHistoryCanvasDraft(projectId, getActiveUserScope());
            if (historyDraft) cachedProject = ensureCanvasDraftProject(historyDraft);
        }
        if (!cachedProject && !hasRemoteUserDataSyncSession()) {
            navigate("/canvas", { replace: true });
            return;
        }
        // 画布恢复可能被缓存加载、远端 onLoad 与资源修复同时触发；用版本号保证仅最新一次恢复生效。
        let cancelled = false;
        let restoreVersion = 0;
        const restore = async (project: CanvasProject, options: { hardBootstrap: boolean } = { hardBootstrap }) => {
            const version = ++restoreVersion;
            const currentProject = () => selectCanvasProject(useCanvasStore.getState(), projectId);
            const initial = currentProject();
            const scope = getActiveUserScope();
            const stale = () => cancelled || version !== restoreVersion || scope !== getActiveUserScope() || currentProject() !== initial;
            const resetNodes = resetInterruptedGeneration(project.nodes);
            const previewKeys = new Set(resetNodes.filter((node) => isCanvasImageNodeType(node.type)).map((node) => `canvas-node:${projectId}:${node.id}`));
            void deleteUnusedImagePreviews(`canvas-node:${projectId}:`, previewKeys).catch(() => undefined);
            await Promise.all(
                resetNodes.map((node) => {
                    if (!isCanvasImageNodeType(node.type)) return undefined;
                    const content = node.metadata?.content || "";
                    const storageKey = node.metadata?.storageKey;
                    const source = `${node.metadata?.primaryImageId || ""}:${node.metadata?.taskId || ""}:${storageKey || content}`;
                    return ensureImagePreview(`canvas-node:${projectId}:${node.id}`, content, storageKey, source, true);
                }),
            );
            if (stale()) return;
            const restoredNodes = await hydrateCanvasImages(resetNodes, projectId);
            if (stale()) return;
            for (const node of restoredNodes) {
                const id = node.metadata?.clientTaskId;
                if (!id) continue;
                const run: CanvasNodeTaskRun = { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
                nodeTaskRunsRef.current.set(node.id, run);
                nodeTaskRunsRef.current.set(`${node.id}:${id}`, run);
            }
            const liveSessions = liveChatSessionsRef.current;
            const pickedSessions = pickRestoredChatSessions(liveSessions, normalizeAssistantSessions(project.chatSessions || []));
            const restoredSessions = syncAssistantReferences(pickedSessions, restoredNodes, options.hardBootstrap && !hasActiveAssistantRun(liveSessions) && hasActiveAssistantRun(pickedSessions));
            runWithCanvasChangeOrigin(options.hardBootstrap ? { kind: "restore" } : { kind: "remote" }, () => {
                setNodes(restoredNodes);
                setConnections(project.connections);
            });
            setChatSessions(restoredSessions);
            if (options.hardBootstrap || !liveSessions.length) {
                setActiveChatId(project.activeChatId || null);
                setAgentConfig(project.agentConfig || null);
            }
            if (options.hardBootstrap) {
                runWithCanvasChangeOrigin({ kind: "restore" }, () => {
                    setBackgroundMode(project.backgroundMode);
                    setShowImageInfo(project.showImageInfo || false);
                });
                setViewport(project.viewport?.k ? project.viewport : { x: 0, y: 0, k: 1 });
                setSidePanel(project.sidePanel || DEFAULT_CANVAS_SIDE_PANEL);
            }
            const restoredAgentPanel = project.agentPanel || DEFAULT_CANVAS_AGENT_PANEL;
            if (options.hardBootstrap) {
                setAgentPanel(restoredAgentPanel);
                setAssistantMounted(restoredAgentPanel.open);
            } else {
                setAgentPanel((current) => (current.open || liveAgentPanelRef.current.open ? { ...current, ...restoredAgentPanel, open: current.open || restoredAgentPanel.open } : restoredAgentPanel));
                if (restoredAgentPanel.open && !liveAssistantMountedRef.current) setAssistantMounted(true);
            }
            if (options.hardBootstrap) {
                historyRef.current = { past: [], future: [] };
                if (historyCommitTimerRef.current) {
                    clearTimeout(historyCommitTimerRef.current);
                    historyCommitTimerRef.current = null;
                }
                lastHistoryRef.current = null;
                setHistoryState({ canUndo: false, canRedo: false });
            }
            setProjectLoaded(true);
        };
        const load = async () => {
            if (cachedProject) await restore(cachedProject);
            if (cancelled) return;
            // 未物化的内存空白草稿尚未入云，跳过远端加载避免无意义的 404 请求与闪退重定向。
            if (isCanvasDraftProject(useCanvasStore.getState(), projectId)) return;
            if (!hasRemoteUserDataSyncSession()) {
                if (!cachedProject) navigate("/canvas", { replace: true });
                return;
            }
            try {
                const loaded = await waitForCanvasSync(loadCanvasProjectForEditing(projectId, { onLoad: (project) => void restore(project, { hardBootstrap: false }) }));
                if (cancelled) return;
                if (loaded) {
                    const resourceIds = canvasResourceIds(loaded);
                    if (resourceIds.size) {
                        const missing = await findMissingCanvasResources(resourceIds);
                        if (cancelled) return;
                        if (missing.size) {
                            const current = selectCanvasProject(useCanvasStore.getState(), projectId);
                            if (!current || current !== loaded) return;
                            const repaired = clearMissingCanvasResources(current, missing);
                            if (repaired !== current) await restore(repaired, { hardBootstrap: false });
                        }
                    }
                }
                if (!loaded && !cachedProject) navigate("/canvas", { replace: true });
            } catch {
                if (!cancelled && !cachedProject) navigate("/canvas", { replace: true });
            }
        };
        void load();
        return () => {
            cancelled = true;
            restoreVersion += 1;
        };
        // 仅随项目/账号/显式 reloadToken 变化；openProject 来自 zustand，禁止放入 deps。
    }, [authReady, authUserId, hydrated, projectId, navigate, projectReloadToken]);

    const canvasStorageScope = getActiveUserScope();
    useEffect(() => {
        if (!projectLoaded) return;
        return registerCanvasGenerationLiveProject({
            scope: canvasStorageScope,
            projectId,
            adapter: createCanvasGenerationLiveProjectAdapter({
                nodesRef,
                connectionsRef,
                chatSessionsRef: liveChatSessionsRef,
                activeChatIdRef: liveActiveChatIdRef,
                setNodes: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setNodes(update)),
                setConnections: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setConnections(update)),
                setChatSessions: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setChatSessions(update)),
                setActiveChatId: (update) => runWithCanvasChangeOrigin({ kind: "task" }, () => setActiveChatId(update)),
            }),
        });
    }, [canvasStorageScope, projectId, projectLoaded, setNodes, setConnections, setChatSessions, setActiveChatId]);

    const saveGeneratedAsset = useCallback(
        async (node: CanvasNodeData, taskId: string, signal?: AbortSignal) => {
            const result = await retryCanvasAssetSyncAfterRateLimit(() => ensureCanvasNodeAsset({ canvasId: projectId, node, source: "canvas-generation", taskId, signal }), { signal });
            if (signal?.aborted) return;
            runWithCanvasChangeOrigin({ kind: "task" }, () => {
                setNodes((current) =>
                    current.map((item) =>
                        item.id === node.id && item.metadata?.taskId === taskId && (!node.metadata?.imageLayerGroup || item.metadata.storageKey === node.metadata.storageKey) ? { ...item, metadata: { ...item.metadata, assetId: result.assetId } } : item,
                    ),
                );
            });
            if (result.syncPending) message.info("已保存到本地，云端同步稍后完成");
        },
        [message, projectId, setNodes],
    );

    useEffect(() => {
        if (!projectLoaded) return;
        nodes.forEach((node) => {
            const taskId = node.metadata?.taskId;
            if (!taskId || !node.metadata?.content || node.metadata.status !== NODE_STATUS_SUCCESS || (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio && !isCanvasImageNodeType(node.type)))
                return;
            // 服务端/先前流程已权威落库并绑定 assetId 的生成节点，打开画布时不再逐个重跑补登记写流程；
            // 其只读预热由下方 subscribeRemoteUserDataReady 的单次批量 loadAssetsForUse 统一完成。
            if (node.metadata.assetId?.trim() && !node.metadata.imageLayerGroup) return;
            const saveKey = `${taskId}:${node.id}${node.metadata.imageLayerGroup ? `:${node.metadata.storageKey}` : ""}`;
            if (autoSavedTaskIdsRef.current.has(saveKey)) return;
            autoSavedTaskIdsRef.current.add(saveKey);
            void retryCanvasAssetSyncAfterRateLimit(async () => {
                await saveGeneratedAsset(node, taskId);
            }).catch((error) => {
                if (error instanceof Error && error.name === "AbortError") {
                    autoSavedTaskIdsRef.current.delete(saveKey);
                    return;
                }
                const detail = error instanceof Error ? error.message : "未知错误";
                // 确定性阻断（如显式删除墓碑）不再移除去重键，避免画布重渲染时反复弹窗风暴。
                if (!detail.includes("不会自动复活")) {
                    autoSavedTaskIdsRef.current.delete(saveKey);
                }
                message.warning(hasRemoteUserDataSyncSession() ? `成片已保留，素材同步失败：${detail}` : `成片已保留在本地，登录后可同步素材：${detail}`);
            });
        });
    }, [message, nodes, projectId, projectLoaded, saveGeneratedAsset]);

    useEffect(() => {
        if (!projectLoaded) return;
        return subscribeRemoteUserDataReady(() => {
            const project = selectCanvasProject(useCanvasStore.getState(), projectId);
            const assetIds = (project?.nodes || []).flatMap((node) => {
                const id = node.metadata?.assetId;
                return typeof id === "string" && id.trim() ? [id.trim()] : [];
            });
            if (assetIds.length) void loadAssetsForUse(assetIds).catch(() => undefined);
        });
    }, [projectId, projectLoaded]);

    useEffect(() => {
        if (!projectLoaded) return;
        const openFromLink = () => {
            const params = new URLSearchParams(window.location.hash.slice(1));
            if (!params.has("agentUrl") && !params.has("agentToken")) return;
            setAssistantMounted(true);
            setAgentPanel((current) => ({ ...current, open: true }));
        };
        openFromLink();
        window.addEventListener("hashchange", openFromLink);
        return () => window.removeEventListener("hashchange", openFromLink);
    }, [projectLoaded, projectId]);

    const isDraftProject = useCanvasStore((state) => isCanvasDraftProject(state, projectId));
    const draftPermissionScopeRef = useRef<{ userId: string; projectId: string } | null>(null);

    // 草稿态（及刚物化但尚未落库拿到 revision 的短暂窗口）跳过对远端不存在画布的权限拉取，改走默认本地权限；
    // 待首次入云获得服务端 revision 后立即清除占位默认项并刷新远端真实权限。
    useLayoutEffect(() => {
        if (!authUserId || !projectId) return;
        const prefixKey = ["canvas-permission", authUserId, projectId] as const;
        const tracked = draftPermissionScopeRef.current;
        const trackedSameProject = Boolean(tracked && tracked.userId === authUserId && tracked.projectId === projectId);
        const hasPersistedRevision = Boolean(currentProject?.revision && currentProject.revision > 0);
        const holdDraftDefaults = isDraftProject || (trackedSameProject && !hasPersistedRevision);

        if (holdDraftDefaults) {
            if (!trackedSameProject) {
                if (tracked) {
                    appQueryClient.setQueryDefaults(["canvas-permission", tracked.userId, tracked.projectId], CLEAR_AGENT_PERMISSION_QUERY_DEFAULTS);
                }
                appQueryClient.setQueryDefaults(prefixKey, DRAFT_AGENT_PERMISSION_QUERY_DEFAULTS);
                appQueryClient.removeQueries({
                    queryKey: prefixKey,
                    predicate: (query) => query.state.status === "error",
                });
                draftPermissionScopeRef.current = { userId: authUserId, projectId };
            }
            return;
        }

        if (trackedSameProject) {
            appQueryClient.setQueryDefaults(prefixKey, CLEAR_AGENT_PERMISSION_QUERY_DEFAULTS);
            draftPermissionScopeRef.current = null;
            appQueryClient.removeQueries({
                queryKey: prefixKey,
                predicate: (query) => (query.state.data as { version?: number } | undefined)?.version === 0,
            });
            void appQueryClient.invalidateQueries({ queryKey: prefixKey });
        }
    }, [authUserId, currentProject?.revision, isDraftProject, projectId]);

    useEffect(() => {
        return () => {
            const active = draftPermissionScopeRef.current;
            if (!active) return;
            appQueryClient.setQueryDefaults(["canvas-permission", active.userId, active.projectId], CLEAR_AGENT_PERMISSION_QUERY_DEFAULTS);
            draftPermissionScopeRef.current = null;
        };
    }, []);

    // 编辑租约心跳与 sync-status 轮询统一收口到 hook；未物化的内存空白草稿不轮询远端避免 404，首次物化后自动启动。
    useCanvasSyncPolling({ projectId, enabled: Boolean(projectLoaded && authUser && !isDraftProject) });

    useEffect(() => {
        if (!projectLoaded) return;
        if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        viewportSaveTimerRef.current = setTimeout(() => {
            updateProject(projectId, { viewport: viewportRef.current });
            viewportSaveTimerRef.current = null;
        }, 500);
        return () => {
            if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        };
    }, [projectId, projectLoaded, updateProject, viewport]);

    useEffect(() => {
        if (!projectLoaded) return;
        if (sidePanelSaveTimerRef.current) clearTimeout(sidePanelSaveTimerRef.current);
        sidePanelSaveTimerRef.current = setTimeout(() => {
            updateProject(projectId, { sidePanel, agentPanel });
            sidePanelSaveTimerRef.current = null;
        }, 500);
        return () => {
            if (sidePanelSaveTimerRef.current) clearTimeout(sidePanelSaveTimerRef.current);
        };
    }, [projectId, projectLoaded, sidePanel, agentPanel, updateProject]);

    useLayoutEffect(() => {
        nodesRef.current = nodes;
        connectionsRef.current = connections;
        selectedNodeIdsRef.current = selectedNodeIds;

    }, [nodes, connections, selectedNodeIds]);

    useLayoutEffect(() => { viewportRef.current = viewport; }, [viewport, viewportRef]);

    useEffect(() => {
        const previous = previewSourcesRef.current;
        const next = new Map<string, string>();

        nodes.forEach((node) => {
            if (!isCanvasImageNodeType(node.type)) return;
            const content = node.metadata?.content || "";
            const storageKey = node.metadata?.storageKey;
            if (!content && !storageKey) return;
            const source = `${node.metadata?.primaryImageId || ""}:${node.metadata?.taskId || ""}:${storageKey || content}`;
            next.set(node.id, source);
            if (previous.get(node.id) !== source) void ensureImagePreview(`canvas-node:${projectId}:${node.id}`, content, storageKey, source).catch(() => undefined);
        });

        const removed = [...previous.keys()].filter((id) => !next.has(id));
        previewSourcesRef.current = next;
        if (removed.length) void deleteImagePreviews(removed.map((id) => `canvas-node:${projectId}:${id}`)).catch(() => undefined);
    }, [nodes, projectId]);

    useLayoutEffect(() => {
        selectionBoxRef.current = selectionBox;
    }, [selectionBox]);

    useEffect(() => {
        const title = currentProject?.title?.trim();
        document.title = title ? formatCanvasBrowserTitle(title, BRAND_NAME) : BRAND_NAME;
        return () => {
            document.title = BRAND_NAME;
        };
    }, [currentProject?.title]);

    return { canvasStorageScope, saveGeneratedAsset };
}

export type CanvasProjectRestoreModel = ReturnType<typeof useCanvasProjectRestore>;
