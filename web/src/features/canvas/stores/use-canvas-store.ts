import { create } from "zustand";
import { persist, type PersistStorage, type StorageValue } from "zustand/middleware";

import { nanoid } from "nanoid";
import { whenAuthReady } from "@/shared/auth/auth-session";

import { getActiveUserScope, isUserScopedPersistenceSuppressed } from "@/shared/lib/user-scope";
import { projectsForOrdinaryCanvasPersistence } from "@/features/canvas/lib/canvas-ordinary-generation-snapshot";
import { rebaseCanvasProjects, type CanvasStorageDocument } from "@/features/canvas/lib/merge";
import type { CanvasGenerationPersistenceAttempt, CanvasStatePort, CanvasStorageLockOptions } from "@/shared/types/state-ports";
import { deleteImagePreviews } from "@/shared/media/image-storage";
import { createLocalCanvasDocumentStore, hasLocalCanvasDocumentLock } from "@/features/canvas/services/local-document-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAgentConfig, CanvasPendingAgentRequest, ViewportTransform, CanvasProject, CanvasProjectSaveStatus, CanvasSidePanelState } from "@/shared/types/canvas";
export type { CanvasProject, CanvasProjectSaveStatus } from "@/shared/types/canvas";

export const DEFAULT_CANVAS_SIDE_PANEL: CanvasSidePanelState = { open: false, width: 280 };
export const DEFAULT_CANVAS_AGENT_PANEL: CanvasSidePanelState = { open: false, width: 390 };

type CanvasStore = {
    hydrated: boolean;
    projects: CanvasProject[];
    /** 按 projectId 维护的单调递增本地内容版本号（仅非纯 viewport 内容变更递增），供同步层 O(1) 判脏。 */
    localVersionById: Record<string, number>;
    saveStatusById: Record<string, CanvasProjectSaveStatus>;
    saveDetailById: Record<string, string>;
    createProject: (title?: string, options?: { agentConfig?: CanvasAgentConfig; pendingAgentRequest?: CanvasPendingAgentRequest }) => string;
    importProject: (project: Partial<CanvasProject>) => string;
    openProject: (id: string) => CanvasProject | null;
    renameProject: (id: string, title: string) => void;
    deleteProjects: (ids: string[]) => void;
    updateProject: (id: string, patch: Partial<Pick<CanvasProject, "nodes" | "connections" | "chatSessions" | "activeChatId" | "agentConfig" | "autoTitlePending" | "backgroundMode" | "showImageInfo" | "viewport" | "sidePanel" | "agentPanel" | "pendingAgentRequest">>) => void;
    setSyncEnabled: (enabled: boolean) => void;
};

const initialViewport: ViewportTransform = { x: 0, y: 0, k: 1 };
export const CANVAS_STORE_KEY = "mfncanvas:canvas_store";
type PersistedCanvasState = Pick<CanvasStore, "projects">;
// 防抖计时器按账号 scope 隔离，避免切换账号后旧 scope 的延迟写入落到新账号。
const scopeSaveTimers = new Map<string, ReturnType<typeof setTimeout>>();
let accountCanvasSyncEnabled = false;
let suppressCanvasStorePersistence = 0;

type ScopePersistState = {
    lastPersistedProjects: CanvasProject[];
    lastStorageRevision: number;
    queuedPersistState: PersistedCanvasState | null;
    dirtyProjectIds: Set<string>;
    removedProjectIds: Set<string>;
};

const scopePersist = new Map<string, ScopePersistState>();
const pendingCanvasGenerationAttempts = new Map<string, Map<string, CanvasGenerationPersistenceAttempt>>();

const NON_CONTENT_PROJECT_KEYS = new Set(["viewport", "updatedAt", "revision", "remoteContentHash"]);

function hasProjectContentFieldChange(previous: CanvasProject | undefined, next: CanvasProject): boolean {
    if (!previous) return true;
    if (previous === next) return false;
    const prevRecord = previous as unknown as Record<string, unknown>;
    const nextRecord = next as unknown as Record<string, unknown>;
    const keys = new Set([...Object.keys(prevRecord), ...Object.keys(nextRecord)]);
    for (const key of keys) {
        if (NON_CONTENT_PROJECT_KEYS.has(key)) continue;
        if (prevRecord[key] !== nextRecord[key]) return true;
    }
    return false;
}

function advanceLocalVersionsForProjects(
    previousProjects: CanvasProject[],
    nextProjects: CanvasProject[],
    currentVersions: Record<string, number>,
): Record<string, number> {
    const prevById = new Map(previousProjects.map((project) => [project.id, project]));
    let nextVersions: Record<string, number> | null = null;
    const ensureCopy = () => {
        if (!nextVersions) nextVersions = { ...currentVersions };
        return nextVersions;
    };
    const nextIds = new Set<string>();
    for (const project of nextProjects) {
        nextIds.add(project.id);
        const previous = prevById.get(project.id);
        if (hasProjectContentFieldChange(previous, project)) {
            const target = ensureCopy();
            target[project.id] = (target[project.id] ?? 0) + 1;
        }
    }
    for (const id of Object.keys(currentVersions)) {
        if (!nextIds.has(id)) {
            delete ensureCopy()[id];
        }
    }
    return nextVersions ?? currentVersions;
}

function getScopePersist(scope: string): ScopePersistState {
    let state = scopePersist.get(scope);
    if (!state) {
        state = {
            lastPersistedProjects: [],
            lastStorageRevision: 0,
            queuedPersistState: null,
            dirtyProjectIds: new Set(),
            removedProjectIds: new Set(),
        };
        scopePersist.set(scope, state);
    }
    return state;
}

function activeScopePersist() {
    return getScopePersist(getActiveUserScope());
}

function clearScopeSaveTimer(scope: string) {
    const timer = scopeSaveTimers.get(scope);
    if (timer !== undefined) {
        clearTimeout(timer);
        scopeSaveTimers.delete(scope);
    }
}

function collectProjectDiffIds(previous: readonly CanvasProject[], next: readonly CanvasProject[]) {
    const prevById = new Map(previous.map((project) => [project.id, project]));
    const nextById = new Map(next.map((project) => [project.id, project]));
    const dirtyIds = new Set<string>();
    const removedIds = new Set<string>();
    for (const [id, project] of nextById) {
        if (prevById.get(id) !== project) dirtyIds.add(id);
    }
    for (const id of prevById.keys()) {
        if (!nextById.has(id)) removedIds.add(id);
    }
    return { dirtyIds, removedIds };
}

function ordinaryCanvasPersistenceState(state: PersistedCanvasState, durableProjects: CanvasProject[]) {
    return { projects: projectsForOrdinaryCanvasPersistence(state.projects, durableProjects) };
}

function withCanvasStorePersistenceSuppressed<T>(operation: () => T): T {
    suppressCanvasStorePersistence += 1;
    try {
        return operation();
    } finally {
        suppressCanvasStorePersistence -= 1;
    }
}

function canvasStoreStorageRevision(scope: string) {
    return getScopePersist(scope).lastStorageRevision;
}

function recordCanvasStorageDocument(scope: string, document: CanvasStorageDocument) {
    const state = getScopePersist(scope);
    state.lastPersistedProjects = document.state.projects;
    state.lastStorageRevision = document.storageRevision;
    state.dirtyProjectIds.clear();
    state.removedProjectIds.clear();
    if (getActiveUserScope() === scope && state.queuedPersistState) {
        state.queuedPersistState = { projects: document.state.projects };
    }
}

async function readCanvasStorageDocument(scope: string): Promise<CanvasStorageDocument> {
    const state = getScopePersist(scope);
    return createLocalCanvasDocumentStore(scope, CANVAS_STORE_KEY).read(state.lastPersistedProjects);
}

async function writeCanvasStorageDocument(scope: string, document: CanvasStorageDocument) {
    const state = getScopePersist(scope);
    const { dirtyIds, removedIds } = collectProjectDiffIds(state.lastPersistedProjects, document.state.projects);
    const mergedDirty = new Set([...state.dirtyProjectIds, ...dirtyIds]);
    const mergedRemoved = new Set([...state.removedProjectIds, ...removedIds]);
    await createLocalCanvasDocumentStore(scope, CANVAS_STORE_KEY).write(document, {
        dirtyProjectIds: mergedDirty,
        removedProjectIds: mergedRemoved,
    });
    recordCanvasStorageDocument(scope, document);
}

function pendingCanvasStorePersistence(scope: string) {
    const state = getScopePersist(scope);
    const queued = state.queuedPersistState;
    return Boolean(
        queued &&
            (scopeSaveTimers.has(scope) ||
                state.dirtyProjectIds.size > 0 ||
                state.removedProjectIds.size > 0 ||
                queued.projects !== state.lastPersistedProjects),
    );
}

async function commitPendingCanvasStorePersistenceLocked(scope: string): Promise<CanvasStorageDocument | undefined> {
    const state = getScopePersist(scope);
    clearScopeSaveTimer(scope);
    if (!state.queuedPersistState) return undefined;
    const snapshot = state.queuedPersistState;
    const documentStore = createLocalCanvasDocumentStore(scope, CANVAS_STORE_KEY);
    const durable = await documentStore.read(state.lastPersistedProjects);
    const rebased = rebaseCanvasProjects({
        document: durable,
        baseProjects: state.lastPersistedProjects,
        localProjects: snapshot.projects,
        baseRevision: state.lastStorageRevision,
    });
    const saved = { ...rebased.document, savedAt: new Date().toISOString() };
    const { dirtyIds, removedIds } = collectProjectDiffIds(durable.state.projects, saved.state.projects);
    for (const id of state.dirtyProjectIds) {
        if (saved.state.projects.some((item) => item.id === id)) dirtyIds.add(id);
    }
    for (const id of state.removedProjectIds) removedIds.add(id);
    await documentStore.write(saved, { dirtyProjectIds: dirtyIds, removedProjectIds: removedIds });
    state.lastPersistedProjects = saved.state.projects;
    state.lastStorageRevision = saved.storageRevision;
    state.queuedPersistState = { projects: saved.state.projects };
    recordCanvasStorageDocument(scope, saved);
    return saved;
}

function rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked(scope: string, committed: CanvasStorageDocument) {
    const state = getScopePersist(scope);
    if (!state.queuedPersistState) return;
    const latestMemory = useCanvasStore.getState().projects;
    state.lastPersistedProjects = committed.state.projects;
    state.lastStorageRevision = committed.storageRevision;
    state.queuedPersistState = ordinaryCanvasPersistenceState({ projects: latestMemory }, committed.state.projects);
    const { dirtyIds, removedIds } = collectProjectDiffIds(committed.state.projects, state.queuedPersistState.projects);
    state.dirtyProjectIds = dirtyIds;
    state.removedProjectIds = removedIds;
}

function registerCanvasGenerationPersistenceAttempt(
    scope: string,
    projectId: string,
    effectKey: string,
    attempt: CanvasGenerationPersistenceAttempt,
) {
    const projectKey = `${scope}\0${projectId}`;
    const attempts = pendingCanvasGenerationAttempts.get(projectKey) ?? new Map<string, CanvasGenerationPersistenceAttempt>();
    attempts.set(effectKey, attempt);
    pendingCanvasGenerationAttempts.set(projectKey, attempts);
    const state = getScopePersist(scope);
    if (state.queuedPersistState) {
        const durableProjects = state.lastPersistedProjects;
        state.queuedPersistState = ordinaryCanvasPersistenceState(state.queuedPersistState, durableProjects);
    }
    return () => {
        if (attempts.get(effectKey) !== attempt) return;
        attempts.delete(effectKey);
        if (!attempts.size) pendingCanvasGenerationAttempts.delete(projectKey);
    };
}

function reconcileCanvasGenerationFailure(scope: string, durableProjects: CanvasProject[]) {
    if (getActiveUserScope() !== scope) return;
    const projects = ordinaryCanvasPersistenceState({ projects: useCanvasStore.getState().projects }, durableProjects).projects;
    withCanvasStorePersistenceSuppressed(() => {
        useCanvasStore.setState((state) => ({
            projects,
            localVersionById: advanceLocalVersionsForProjects(state.projects, projects, state.localVersionById),
        }));
    });
}

function setProjectSaveStatus(id: string, status: CanvasProjectSaveStatus, detail?: string) {
    useCanvasStore.setState((state) => {
        const saveDetailById = { ...state.saveDetailById };
        if (detail !== undefined) {
            if (detail) saveDetailById[id] = detail;
            else delete saveDetailById[id];
        } else if (status === "saved" || status === "idle") {
            delete saveDetailById[id];
        }
        const prevDetail = state.saveDetailById[id];
        const nextDetail = saveDetailById[id];
        if (state.saveStatusById[id] === status && prevDetail === nextDetail) return state;
        return { saveStatusById: { ...state.saveStatusById, [id]: status }, saveDetailById };
    });
}

/** 本地已改；云端由 user-data-sync autoSync / journal 提交，不再整包 POST。 */
function queueProjectSave(project: CanvasProject) {
    setProjectSaveStatus(project.id, accountCanvasSyncEnabled && (useUserStore.getState().user?.id ?? "") ? "pending" : "saved");
}

function markPendingLocalSaveError(scope: string, error: unknown) {
    const state = getScopePersist(scope);
    const detail = error instanceof Error ? `本地保存失败：${error.message}` : "本地保存失败，请重试";
    for (const project of state.queuedPersistState?.projects || []) {
        setProjectSaveStatus(project.id, "error", detail);
    }
}

function cancelProjectSaves(ids: string[]) {
    ids.forEach((id) => setProjectSaveStatus(id, "idle"));
}

const canvasStorage: PersistStorage<CanvasStore> = {
    getItem: async (name): Promise<StorageValue<CanvasStore> | null> => {
        await whenAuthReady();
        const scope = getActiveUserScope();
        const document = await createLocalCanvasDocumentStore(scope, name).read([]);
        if (!document.state.projects.length && document.storageRevision === 0) return null;
        const projects = document.state.projects;
        const scopeState = activeScopePersist();
        scopeState.lastPersistedProjects = projects;
        scopeState.lastStorageRevision = document.storageRevision;
        scopeState.queuedPersistState = { projects };
        scopeState.dirtyProjectIds.clear();
        scopeState.removedProjectIds.clear();
        return { state: { projects } as CanvasStore, version: document.version };
    },

    setItem: (_name, value: StorageValue<CanvasStore>) => {
        if (suppressCanvasStorePersistence > 0 || isUserScopedPersistenceSuppressed()) return;
        const nextState = value.state as PersistedCanvasState;
        const scope = getActiveUserScope();
        const scopeState = getScopePersist(scope);
        const previousProjects = scopeState.queuedPersistState?.projects ?? scopeState.lastPersistedProjects;
        if (scopeState.queuedPersistState && scopeState.queuedPersistState.projects === nextState.projects) {
            return;
        }
        const { dirtyIds, removedIds } = collectProjectDiffIds(previousProjects, nextState.projects);
        for (const id of dirtyIds) {
            scopeState.dirtyProjectIds.add(id);
            scopeState.removedProjectIds.delete(id);
        }
        for (const id of removedIds) {
            scopeState.removedProjectIds.add(id);
            scopeState.dirtyProjectIds.delete(id);
        }
        scopeState.queuedPersistState = nextState;
        clearScopeSaveTimer(scope);
        const timer = setTimeout(() => {
            scopeSaveTimers.delete(scope);
            void flushCanvasStoreScope(scope).catch((error) => {
                if (getActiveUserScope() === scope) markPendingLocalSaveError(scope, error);
            });
        }, 400);
        scopeSaveTimers.set(scope, timer);
    },
    removeItem: (name) => createLocalCanvasDocumentStore(getActiveUserScope(), name).remove(),
};

async function withCanvasStorePersistenceLock<T>(
    scope: string,
    operation: () => Promise<T>,
    options: CanvasStorageLockOptions = {},
): Promise<T> {
    return createLocalCanvasDocumentStore(scope, CANVAS_STORE_KEY).withLock(operation, options);
}

async function flushCanvasStoreScope(scope: string) {
    clearScopeSaveTimer(scope);
    while (pendingCanvasStorePersistence(scope) || hasLocalCanvasDocumentLock(scope, CANVAS_STORE_KEY)) {
        await withCanvasStorePersistenceLock(scope, () => commitPendingCanvasStorePersistenceLocked(scope));
        if (!pendingCanvasStorePersistence(scope)) break;
    }
}

/** 切号前刷出防抖队列，避免旧账号数据落到新 scope。对齐影策：有 pending 就继续刷完。 */
export async function flushCanvasStorePersistence() {
    await flushCanvasStoreScope(getActiveUserScope());
}

/** 本地保存失败后显式重试：保留 dirty 队列直到成功写入并更新 persisted 基线。 */
export async function retryCanvasStorePersistence() {
    const scope = getActiveUserScope();
    try {
        await flushCanvasStoreScope(scope);
        const state = getScopePersist(scope);
        const syncEnabled = accountCanvasSyncEnabled && Boolean(useUserStore.getState().user?.id);
        for (const project of state.queuedPersistState?.projects || []) {
            setProjectSaveStatus(project.id, syncEnabled ? "pending" : "saved");
        }
    } catch (error) {
        markPendingLocalSaveError(scope, error);
        throw error;
    }
}

export const useCanvasStore = create<CanvasStore>()(
    persist(
        (set, get) => ({
            hydrated: false,
            projects: [],
            localVersionById: {},
            saveStatusById: {},
            saveDetailById: {},
            createProject: (title = "未命名画布", options) => {
                const now = new Date().toISOString();
                const id = nanoid();
                const project: CanvasProject = {
                    id,
                    title,
                    createdAt: now,
                    updatedAt: now,
                    nodes: [],
                    connections: [],
                    chatSessions: [],
                    activeChatId: null,
                    agentConfig: options?.agentConfig || null,
                    autoTitlePending: true,
                    pendingAgentRequest: options?.pendingAgentRequest,
                    backgroundMode: "lines",
                    showImageInfo: true,
                    viewport: initialViewport,
                    sidePanel: DEFAULT_CANVAS_SIDE_PANEL,
                    agentPanel: options?.pendingAgentRequest ? { ...DEFAULT_CANVAS_AGENT_PANEL, open: true } : DEFAULT_CANVAS_AGENT_PANEL,
                };
                set((state) => ({
                    projects: [project, ...state.projects],
                    localVersionById: { ...state.localVersionById, [id]: (state.localVersionById[id] ?? 0) + 1 },
                }));
                queueProjectSave(project);
                return id;
            },
            importProject: (source) => {
                const now = new Date().toISOString();
                const project: CanvasProject = {
                    id: nanoid(),
                    title: source.title || "导入画布",
                    createdAt: source.createdAt || now,
                    updatedAt: now,
                    nodes: source.nodes || [],
                    connections: source.connections || [],
                    chatSessions: (source.chatSessions || []).map((session) => ({ ...session, codexThreadId: undefined, codexServiceId: undefined })),
                    activeChatId: source.activeChatId || null,
                    agentConfig: source.agentConfig || null,
                    autoTitlePending: false,
                    backgroundMode: source.backgroundMode || "lines",
                    showImageInfo: source.showImageInfo || false,
                    viewport: source.viewport || initialViewport,
                    sidePanel: source.sidePanel || DEFAULT_CANVAS_SIDE_PANEL,
                    agentPanel: source.agentPanel || DEFAULT_CANVAS_AGENT_PANEL,
                };
                set((state) => ({
                    projects: [project, ...state.projects],
                    localVersionById: { ...state.localVersionById, [project.id]: (state.localVersionById[project.id] ?? 0) + 1 },
                }));
                queueProjectSave(project);
                return project.id;
            },
            openProject: (id) => get().projects.find((item) => item.id === id) || null,
            renameProject: (id, title) => {
                const project = get().projects.find((item) => item.id === id);
                if (!project) return;
                const nextProject = {
                    ...project,
                    title: title.trim() || project.title,
                    autoTitlePending: false,
                    updatedAt: new Date().toISOString(),
                };
                set((state) => ({
                    projects: state.projects.map((item) => (item.id === id ? nextProject : item)),
                    localVersionById: { ...state.localVersionById, [id]: (state.localVersionById[id] ?? 0) + 1 },
                }));
                queueProjectSave(nextProject);
            },
            deleteProjects: (ids) => {
                cancelProjectSaves(ids);
                void deleteImagePreviews(
                    get()
                        .projects.filter((project) => ids.includes(project.id))
                        .flatMap((project) => project.nodes.map((node) => `canvas-node:${project.id}:${node.id}`)),
                );
                set((state) => {
                    const saveStatusById = { ...state.saveStatusById };
                    const saveDetailById = { ...state.saveDetailById };
                    const localVersionById = { ...state.localVersionById };
                    ids.forEach((id) => {
                        delete saveStatusById[id];
                        delete saveDetailById[id];
                        delete localVersionById[id];
                    });
                    return {
                        projects: state.projects.filter((project) => !ids.includes(project.id)),
                        localVersionById,
                        saveStatusById,
                        saveDetailById,
                    };
                });
            },
            updateProject: (id, patch) => {
                const project = get().projects.find((item) => item.id === id);
                if (!project) return;
                const nextProject = {
                    ...project,
                    ...patch,
                    updatedAt: new Date().toISOString(),
                };
                const contentChanged = Object.keys(patch).some((key) => !NON_CONTENT_PROJECT_KEYS.has(key));
                set((state) => ({
                    projects: state.projects.map((item) => (item.id === id ? nextProject : item)),
                    ...(contentChanged
                        ? { localVersionById: { ...state.localVersionById, [id]: (state.localVersionById[id] ?? 0) + 1 } }
                        : {}),
                }));
                if (contentChanged) queueProjectSave(nextProject);
            },
            setSyncEnabled: (enabled) => {
                // 这里只更新本地保存状态开关；远端同步开关由会话编排显式调用同步服务。
                accountCanvasSyncEnabled = enabled;
            },
        }),
        {
            name: CANVAS_STORE_KEY,
            storage: canvasStorage,
            partialize: (state) =>
                ({
                    projects: state.projects,
                }) as StorageValue<CanvasStore>["state"],
            onRehydrateStorage: () => () => {
                useCanvasStore.setState({ hydrated: true });
            },
        },
    ),
);

export const canvasStatePort: CanvasStatePort = {
    getProjects: () => useCanvasStore.getState().projects,
    setProjects: (projects) =>
        useCanvasStore.setState((state) => ({
            projects,
            localVersionById: advanceLocalVersionsForProjects(state.projects, projects, state.localVersionById),
        })),
    updateProjects: (updater) =>
        useCanvasStore.setState((state) => {
            const next = updater(state.projects);
            if (next === state.projects) return state;
            return {
                projects: next,
                localVersionById: advanceLocalVersionsForProjects(state.projects, next, state.localVersionById),
            };
        }),
    setSaveStatus: (id, status, detail) => setProjectSaveStatus(id, status as CanvasProjectSaveStatus, detail),
    subscribe: (listener) =>
        useCanvasStore.subscribe((state, previous) => {
            if (state.projects !== previous.projects) listener(state.projects);
        }),
    getProjectLocalVersion: (projectId) => useCanvasStore.getState().localVersionById[projectId] ?? 0,
    flushPersistence: async () => {
        await flushCanvasStorePersistence();
    },
    withPersistenceLock: withCanvasStorePersistenceLock,
    getActiveScope: getActiveUserScope,
    canvasStoreStorageRevision: canvasStoreStorageRevision,
    readCanvasStorageDocument,
    writeCanvasStorageDocument,
    commitPendingCanvasStorePersistenceLocked,
    pendingCanvasStorePersistence,
    rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked,
    withCanvasStorePersistenceSuppressed,
    registerCanvasGenerationPersistenceAttempt,
    reconcileCanvasGenerationFailure,
    recordCanvasStorageDocument,
};
