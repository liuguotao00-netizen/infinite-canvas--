import type { Dispatch, SetStateAction } from "react";

import { sameCanvasContent } from "@/features/canvas/lib/canvas-content";
import { commitCanvasGenerationResult, completedGenerationObservationBase } from "@/features/canvas/lib/canvas-generation-result";
import type { CanvasStorageDocument } from "@/features/canvas/lib/merge";
import { rebaseCanvasProjects } from "@/features/canvas/lib/merge";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import { generationEffectApplied, stampGenerationEffectKeys } from "@/features/canvas/services/generation-consumer-dedupe";
import type { MaterializeOutput, MaterializeTask } from "./generation-task-materializer";
import type { CanvasGenerationPersistenceAttempt, ClientStatePorts } from "@/shared/types/state-ports";
import type { UserDataSyncService } from "@/features/canvas/services/user-data-sync";
import type { GenerationTaskAssetsService } from "./generation-task-assets";
import type { CanvasMediaAssetService } from "@/features/canvas/services/canvas-media-assets";
import type { CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasProject } from "@/shared/types/canvas";

function throwIfAborted(signal?: AbortSignal) {
    if (signal?.aborted) throw new DOMException("The operation was aborted", "AbortError");
}

class CanvasGenerationDurableAckError extends Error {
    readonly cause: unknown;

    constructor(cause: unknown) {
        super(cause instanceof Error ? cause.message : "画布生成副作用持久化失败");
        this.name = "CanvasGenerationDurableAckError";
        this.cause = cause;
    }
}

export function isCanvasGenerationDurableAckError(error: unknown): error is CanvasGenerationDurableAckError {
    return error instanceof CanvasGenerationDurableAckError;
}

type CanvasGenerationEffectInput = CanvasGenerationPersistenceAttempt & {
    projectId: string;
    effectKey: string;
    completedTaskId?: string;
    signal?: AbortSignal;
};

type CanvasGenerationLiveProjectState = Pick<CanvasProject, "nodes" | "connections" | "chatSessions" | "activeChatId">;
type CanvasGenerationLiveProjectReadState = {
    nodes: CanvasNodeData[];
    connections?: CanvasConnection[];
    chatSessions?: CanvasAssistantSession[];
    activeChatId?: string | null;
};
type CanvasGenerationLiveProjectAdapter = {
    read: () => CanvasGenerationLiveProjectReadState;
    write: (state: CanvasGenerationLiveProjectState) => void;
};

// 合并实时画布状态时，仅覆盖适配器明确提供的字段；未绑定的字段保持基准值，防止回退为 [] / null 抹空数据。
function mergeLiveProjectState(base: CanvasProject, live?: CanvasGenerationLiveProjectReadState): CanvasProject {
    if (!live) return base;
    return {
        ...base,
        nodes: live.nodes,
        connections: live.connections !== undefined ? live.connections : base.connections,
        chatSessions: live.chatSessions !== undefined ? live.chatSessions : base.chatSessions,
        activeChatId: live.activeChatId !== undefined ? live.activeChatId : base.activeChatId,
    };
}

export function createCanvasGenerationLiveProjectAdapter(input: {
    nodesRef: { current: CanvasNodeData[] };
    connectionsRef?: { current: CanvasConnection[] };
    chatSessionsRef?: { current: CanvasAssistantSession[] };
    activeChatIdRef?: { current: string | null };
    setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
    setConnections?: Dispatch<SetStateAction<CanvasConnection[]>>;
    setChatSessions?: Dispatch<SetStateAction<CanvasAssistantSession[]>>;
    setActiveChatId?: Dispatch<SetStateAction<string | null>>;
}): CanvasGenerationLiveProjectAdapter {
    return {
        read: () => ({
            nodes: input.nodesRef.current,
            ...(input.connectionsRef ? { connections: input.connectionsRef.current } : {}),
            ...(input.chatSessionsRef ? { chatSessions: input.chatSessionsRef.current } : {}),
            ...(input.activeChatIdRef ? { activeChatId: input.activeChatIdRef.current } : {}),
        }),
        write: (state) => {
            input.nodesRef.current = state.nodes;
            if (input.connectionsRef) input.connectionsRef.current = state.connections;
            if (input.chatSessionsRef) input.chatSessionsRef.current = state.chatSessions;
            if (input.activeChatIdRef) input.activeChatIdRef.current = state.activeChatId;
            input.setNodes(state.nodes);
            input.setConnections?.(state.connections);
            input.setChatSessions?.(state.chatSessions);
            input.setActiveChatId?.(state.activeChatId);
        },
    };
}

/**
 * 画布生成副作用持久化适配器（端口实现）：
 * - 生成任务状态机、版本登记、轮询/取消与 ACK 锁语义统一由 @/shared/generation-runtime 负责；
 * - 本模块只提供画布 durable 文档持久化/素材物化端口，供运行时 ACK 副作用调用；
 * - 显式注入状态端口、账号同步服务与素材物化服务，不依赖任何全局状态桥接。
 */
export function createCanvasGenerationPersistencePort(
    ports: ClientStatePorts,
    userDataSync: UserDataSyncService,
    generationTaskAssets: GenerationTaskAssetsService,
    mediaAssets: CanvasMediaAssetService,
) {
    const canvasGenerationLiveAdapters = new Map<string, CanvasGenerationLiveProjectAdapter>();
    function canvasGenerationLiveProjectKey(scope: string, projectId: string) {
        return `${scope}\0${projectId}`;
    }

    function canvasGenerationLiveAdapterKey(scope: string, projectId: string) {
        return canvasGenerationLiveProjectKey(scope, projectId);
    }

    function registerCanvasGenerationLiveProject(input: { scope: string; projectId: string; adapter: CanvasGenerationLiveProjectAdapter }) {
        const key = canvasGenerationLiveAdapterKey(input.scope, input.projectId);
        canvasGenerationLiveAdapters.set(key, input.adapter);
        return () => {
            if (canvasGenerationLiveAdapters.get(key) === input.adapter) canvasGenerationLiveAdapters.delete(key);
        };
    }

    function reconcileCanvasGenerationLiveProject(
        scope: string,
        durableDocument: CanvasStorageDocument,
        baseProject: CanvasProject,
        attemptedProject: CanvasProject,
    ) {
        const adapter = canvasGenerationLiveAdapters.get(canvasGenerationLiveAdapterKey(scope, attemptedProject.id));
        if (!adapter) return;
        const durableProject = durableDocument.state.projects.find((project) => project.id === attemptedProject.id);
        if (!durableProject) return;
        const live = adapter.read();
        const liveProject = mergeLiveProjectState(attemptedProject, live);
        const rebased = rebaseCanvasProjects({
            document: { ...durableDocument, state: { projects: [durableProject] } },
            baseProjects: [baseProject],
            localProjects: [liveProject],
            baseRevision: durableDocument.storageRevision,
        });
        const reconciled = rebased.document.state.projects.find((project) => project.id === attemptedProject.id) ?? durableProject;
        adapter.write({
            nodes: reconciled.nodes,
            connections: reconciled.connections,
            chatSessions: reconciled.chatSessions,
            activeChatId: reconciled.activeChatId,
        });
    }

    function generationProjectDelta(input: CanvasGenerationEffectInput, memoryProject: CanvasProject) {
        const stampedNodes = (input.nodes || []).filter((node) => generationEffectApplied(node.metadata || {}, input.effectKey));
        const stampedSessions = (input.chatSessions || []).filter((session) =>
            generationEffectApplied(session as { generationEffectKeys?: string[] }, input.effectKey),
        );
        if (input.connections && !input.previousConnections) throw new Error("生成副作用缺少连接前置快照");
        const baseProject: CanvasProject = {
            ...memoryProject,
            nodes: input.previousNodes ?? [],
            connections: input.previousConnections ?? memoryProject.connections,
            chatSessions: input.previousChatSessions ?? memoryProject.chatSessions,
            activeChatId: input.previousActiveChatId !== undefined ? input.previousActiveChatId : memoryProject.activeChatId,
        };
        const localProject: CanvasProject = {
            ...baseProject,
            nodes: input.nodes ? (input.previousNodes ? input.nodes : stampedNodes) : baseProject.nodes,
            connections: input.connections ?? baseProject.connections,
            chatSessions: input.chatSessions ? (input.previousChatSessions ? input.chatSessions : stampedSessions) : baseProject.chatSessions,
            activeChatId: input.activeChatId !== undefined ? input.activeChatId : baseProject.activeChatId,
            updatedAt: new Date().toISOString(),
        };
        return { baseProject, localProject, stamped: stampedNodes.length > 0 || stampedSessions.length > 0 };
    }

    function rebaseCommittedCanvasGenerationOntoLiveProject(
        scope: string,
        projectId: string,
        committedDocument: CanvasStorageDocument,
        liveBaseProject: CanvasProject,
        baseRevision: number,
    ) {
        const committedProject = committedDocument.state.projects.find((project) => project.id === projectId);
        if (!committedProject) return undefined;
        const bridge = ports.canvas;
        const storeProject = getActiveUserScope() === scope ? bridge.getProjects().find((project) => project.id === projectId) : undefined;
        const liveAdapter = canvasGenerationLiveAdapters.get(canvasGenerationLiveAdapterKey(scope, projectId));
        const liveState = liveAdapter?.read();
        const liveProject = mergeLiveProjectState(storeProject ?? committedProject, liveState);
        const liveDocument = {
            ...committedDocument,
            state: {
                projects: committedDocument.state.projects.map((project) => (project.id === projectId ? liveProject : project)),
            },
        };
        return rebaseCanvasProjects({
            document: liveDocument,
            baseProjects: [liveBaseProject],
            localProjects: [committedProject],
            baseRevision,
        }).document.state.projects.find((project) => project.id === projectId);
    }

    async function persistCanvasGenerationEffect(input: CanvasGenerationEffectInput): Promise<CanvasProject> {
        throwIfAborted(input.signal);
        const bridge = ports.canvas;
        const scope = getActiveUserScope();
        if (!bridge.getProjects().some((project) => project.id === input.projectId)) {
            await userDataSync.loadCanvasProjectForEditing(input.projectId);
            throwIfAborted(input.signal);
            if (scope !== getActiveUserScope()) throw new Error("账号已切换，无法写入生成结果");
        }
        const baseRevision = bridge.canvasStoreStorageRevision(scope);
        const memoryProjects = bridge.getProjects();
        const memoryProject = memoryProjects.find((candidate) => candidate.id === input.projectId);
        if (!memoryProject) throw new Error("画布项目不存在，无法持久化生成副作用");

        const delta = generationProjectDelta(input, memoryProject);
        if (!delta.stamped) throw new Error("生成副作用缺少持久幂等标记");

        const unregisterAttempt = bridge.registerCanvasGenerationPersistenceAttempt(scope, input.projectId, input.effectKey, {
            previousNodes: input.previousNodes,
            nodes: input.nodes,
            previousChatSessions: input.previousChatSessions,
            chatSessions: input.chatSessions,
        });

        try {
            return await bridge.withPersistenceLock(
                scope,
                async () => {
                    let latestDurable: CanvasStorageDocument | undefined;
                    let generationCommittedProject: CanvasProject | undefined;
                    let reconcileLiveOnFailure = false;
                    try {
                        throwIfAborted(input.signal);
                        await bridge.commitPendingCanvasStorePersistenceLocked(scope);
                        throwIfAborted(input.signal);
                        const durable = await bridge.readCanvasStorageDocument(scope);
                        latestDurable = durable;
                        const durableNodes = durable.state.projects.find((project) => project.id === input.projectId)?.nodes ?? [];
                        const baseProject = input.completedTaskId
                            ? {
                                  ...delta.baseProject,
                                  nodes: completedGenerationObservationBase(
                                      delta.baseProject.nodes,
                                      delta.localProject.nodes,
                                      durableNodes,
                                      input.completedTaskId,
                                      input.effectKey,
                                  ),
                              }
                            : delta.baseProject;
                        const rebased = rebaseCanvasProjects({
                            document: durable,
                            baseProjects: [baseProject],
                            localProjects: [delta.localProject],
                            baseRevision,
                        });
                        if (rebased.conflicts.some((conflict) => conflict.reason !== "concurrent-update")) {
                            reconcileLiveOnFailure = true;
                            throw new Error("画布生成副作用与已删除内容冲突");
                        }
                        throwIfAborted(input.signal);
                        const committedDocument = { ...rebased.document, savedAt: new Date().toISOString() };
                        await bridge.writeCanvasStorageDocument(scope, committedDocument);
                        latestDurable = committedDocument;
                        generationCommittedProject = committedDocument.state.projects.find((candidate) => candidate.id === input.projectId);
                        bridge.recordCanvasStorageDocument(scope, committedDocument);
                        bridge.rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked(scope, committedDocument);

                        while (bridge.pendingCanvasStorePersistence(scope)) {
                            const ordinaryDocument = await bridge.commitPendingCanvasStorePersistenceLocked(scope);
                            if (ordinaryDocument) {
                                latestDurable = ordinaryDocument;
                                bridge.recordCanvasStorageDocument(scope, ordinaryDocument);
                            }
                        }

                        const finalDocument = await bridge.readCanvasStorageDocument(scope);
                        latestDurable = finalDocument;
                        bridge.recordCanvasStorageDocument(scope, finalDocument);
                        const persistedProject =
                            rebaseCommittedCanvasGenerationOntoLiveProject(scope, input.projectId, finalDocument, memoryProject, baseRevision) ??
                            generationCommittedProject;
                        if (!persistedProject) throw new Error("画布项目不存在，无法确认生成副作用");
                        if (getActiveUserScope() === scope) {
                            const publish = () => {
                                bridge.updateProjects((projects) =>
                                    projects.map((project) => (project.id === input.projectId ? persistedProject : project)),
                                );
                            };
                            const durableProject = finalDocument.state.projects.find((project) => project.id === input.projectId);
                            if (
                                sameCanvasContent(durableProject, persistedProject) &&
                                JSON.stringify(durableProject?.viewport) === JSON.stringify(persistedProject.viewport)
                            ) {
                                bridge.withCanvasStorePersistenceSuppressed(publish);
                            } else {
                                publish();
                            }
                        }
                        return persistedProject;
                    } catch (error) {
                        if (generationCommittedProject) {
                            if (latestDurable) {
                                bridge.recordCanvasStorageDocument(scope, latestDurable);
                                return (
                                    rebaseCommittedCanvasGenerationOntoLiveProject(
                                        scope,
                                        input.projectId,
                                        latestDurable,
                                        memoryProject,
                                        baseRevision,
                                    ) ?? generationCommittedProject
                                );
                            }
                            return generationCommittedProject;
                        }
                        if (latestDurable) {
                            bridge.recordCanvasStorageDocument(scope, latestDurable);
                            bridge.reconcileCanvasGenerationFailure(scope, latestDurable.state.projects);
                            if (reconcileLiveOnFailure) reconcileCanvasGenerationLiveProject(scope, latestDurable, delta.baseProject, delta.localProject);
                        }
                        throw error;
                    }
                },
                { requireCrossRealmLock: true },
            );
        } catch (error) {
            if (error instanceof Error && error.name === "AbortError") throw error;
            throw new CanvasGenerationDurableAckError(error);
        } finally {
            unregisterAttempt();
        }
    }

    async function applyCanvasGenerationTaskNodeEffect(input: {
        projectId: string;
        nodeId: string;
        task: MaterializeTask;
        output: MaterializeOutput;
        effectKey: string;
        signal?: AbortSignal;
        nodesRef: { current: CanvasNodeData[] };
        setNodes: Dispatch<SetStateAction<CanvasNodeData[]>>;
        previousNodes: CanvasNodeData[];
        appliedNodes: CanvasNodeData[];
        previousConnections?: CanvasConnection[];
        connections?: CanvasConnection[];
        setConnections?: Dispatch<SetStateAction<CanvasConnection[]>>;
    }) {
        throwIfAborted(input.signal);
        const previousNodes = input.previousNodes;
        const before = previousNodes.find((node) => node.id === input.nodeId);
        if (!before) throw new Error("画布中找不到对应任务节点");
        if (generationEffectApplied(before.metadata || {}, input.effectKey) && (before.metadata?.content || before.metadata?.storageKey)) {
            return;
        }
        const applied = input.appliedNodes.find((node) => node.id === input.nodeId);
        if (!applied) throw new Error("画布中找不到对应任务节点");
        const beforeStorageKey = before.metadata?.storageKey || "";
        const beforeContent = before.metadata?.content || "";
        const appliedStorageKey = applied.metadata?.storageKey || input.output.storageKey || input.output.providerArtifactRef || beforeStorageKey;
        const appliedContent = applied.metadata?.content || input.output.url || beforeContent;
        const resourceUnchanged = appliedStorageKey === beforeStorageKey && (!appliedContent || !beforeContent || appliedContent === beforeContent);
        const resultNode: CanvasNodeData = {
            ...applied,
            metadata: {
                ...applied.metadata,
                content: appliedContent,
                storageKey: appliedStorageKey,
                assetId: applied.metadata?.assetId || input.output.materializedAssetId || (resourceUnchanged ? before.metadata?.assetId : undefined),
                status: "success",
                taskId: input.task.id,
                generationEffectKeys: stampGenerationEffectKeys(applied.metadata?.generationEffectKeys ?? before.metadata?.generationEffectKeys, input.effectKey),
            },
        };
        throwIfAborted(input.signal);
        let node: CanvasNodeData = resultNode;
        try {
            const registered = mediaAssets.registerAsset(input.projectId, resultNode, "canvas-generation", { taskId: input.task.id });
            if (registered.assetId !== resultNode.metadata?.assetId) {
                node = { ...resultNode, metadata: { ...resultNode.metadata, assetId: registered.assetId } };
            }
        } catch (error) {
            if (error instanceof Error && error.name === "AbortError") throw error;
            if (error instanceof CanvasGenerationDurableAckError) throw error;
            throw new CanvasGenerationDurableAckError(error);
        }
        const previousById = new Map(previousNodes.map((item) => [item.id, item]));
        const additionalNodes = input.appliedNodes.filter((item) => item.id !== input.nodeId && previousById.get(item.id) !== item);
        const nodes = commitCanvasGenerationResult(previousNodes, before, node, input.task.id, additionalNodes);
        try {
            await persistCanvasGenerationEffect({
                projectId: input.projectId,
                effectKey: input.effectKey,
                previousNodes,
                nodes,
                previousConnections: input.previousConnections,
                connections: input.connections,
                completedTaskId: input.task.status === "succeeded" ? input.task.id : undefined,
                signal: input.signal,
            });
        } catch (error) {
            if (error instanceof Error && error.name === "AbortError") throw error;
            throw new CanvasGenerationDurableAckError(error);
        }
        throwIfAborted(input.signal);
        input.setNodes((current) => commitCanvasGenerationResult(current, before, node, input.task.id, additionalNodes));
        if (input.connections && input.setConnections) input.setConnections(input.connections);
    }

    function canvasGenerationEffectKey(taskId: string, nodeId: string) {
        return `${getActiveUserScope()}:${taskId}:${nodeId}`;
    }

    return {
        canvasGenerationLiveProjectKey,
        registerCanvasGenerationLiveProject,
        persistCanvasGenerationEffect,
        applyCanvasGenerationTaskNodeEffect,
        canvasGenerationEffectKey,
    };
}


