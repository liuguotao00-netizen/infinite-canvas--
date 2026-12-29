import { create } from "zustand";
import { persist, type PersistStorage, type StorageValue } from "zustand/middleware";

import { nanoid } from "nanoid";
import { whenAuthReady } from "@/shared/auth/auth-session";

import { getActiveUserScope, isUserScopedPersistenceSuppressed } from "@/shared/lib/user-scope";
import { projectCanvasProjectForStorage } from "@/features/canvas/lib/canvas-agent-session-storage";
import { projectsForOrdinaryCanvasPersistence } from "@/features/canvas/lib/canvas-ordinary-generation-snapshot";
import { rebaseCanvasProjects, type CanvasStorageDocument } from "@/features/canvas/lib/merge";
import type { CanvasGenerationPersistenceAttempt, CanvasStatePort, CanvasStorageLockOptions } from "@/shared/types/state-ports";
import { removeCanvasDrawings } from "@/features/canvas/lib/canvas-drawing-storage";
import { deleteImagePreviews } from "@/shared/media/image-storage";
import { createLocalCanvasDocumentStore, hasLocalCanvasDocumentLock } from "@/features/canvas/services/local-document-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { CanvasAgentConfig, CanvasNodeData, CanvasPendingAgentRequest, ViewportTransform, CanvasProject, CanvasProjectSaveStatus, CanvasSidePanelState } from "@/shared/types/canvas";
export type { CanvasProject, CanvasProjectSaveStatus } from "@/shared/types/canvas";

export const DEFAULT_CANVAS_SIDE_PANEL: CanvasSidePanelState = { open: false, width: 280 };
export const DEFAULT_CANVAS_AGENT_PANEL: CanvasSidePanelState = { open: false, width: 390 };

type CanvasDraftEntry = {
    scope: string;
    project: CanvasProject;
    order: number;
};

type CanvasProjectPatch = Partial<
    Pick<
        CanvasProject,
        | "nodes"
        | "connections"
        | "chatSessions"
        | "activeChatId"
        | "agentConfig"
        | "autoTitlePending"
        | "backgroundMode"
        | "connectionStyle"
        | "showImageInfo"
        | "viewport"
        | "sidePanel"
        | "agentPanel"
        | "pendingAgentRequest"
    >
>;

type CanvasStore = {
    hydrated: boolean;
    projects: CanvasProject[];
    /** 纯内存未物化空白草稿表（按 projectId 索引、最多 10 条 LRU、严禁进 partialize 落盘或触发云端同步）。 */
    draftProjects: Record<string, CanvasDraftEntry>;
    /** 按 projectId 维护的单调递增本地内容版本号（仅非纯 viewport 内容变更递增），供同步层 O(1) 判脏。 */
    localVersionById: Record<string, number>;
    saveStatusById: Record<string, CanvasProjectSaveStatus>;
    saveDetailById: Record<string, string>;
    createProject: (title?: string, options?: { agentConfig?: CanvasAgentConfig; pendingAgentRequest?: CanvasPendingAgentRequest }) => string;
    importProject: (project: Partial<CanvasProject>) => string;
    openProject: (id: string) => CanvasProject | null;
    renameProject: (id: string, title: string) => void;
    deleteProjects: (ids: string[]) => void;
    updateProject: (id: string, patch: CanvasProjectPatch) => void;
    setSyncEnabled: (enabled: boolean) => void;
};

const initialViewport: ViewportTransform = { x: 0, y: 0, k: 1 };
const MAX_CANVAS_DRAFT_PROJECTS = 10;
let draftAccessOrder = 0;

function nextDraftOrder(): number {
    draftAccessOrder += 1;
    return draftAccessOrder;
}

/** 清理 window.history.state 中的未物化草稿标记，防止草稿物化后跨端删除再 F5 刷新复活空草稿。 */
function clearHistoryCanvasDraft(projectIds: string | readonly string[]) {
    if (typeof window === "undefined" || !window.history?.replaceState) return;
    const ids = typeof projectIds === "string" ? new Set([projectIds]) : new Set(projectIds);
    if (!ids.size) return;
    const rawState = window.history.state;
    if (!rawState || typeof rawState !== "object") return;
    const stateRecord = rawState as Record<string, unknown>;
    let changed = false;
    const nextState: Record<string, unknown> = { ...stateRecord };

    const topDraft = stateRecord.canvasDraft;
    if (topDraft && typeof topDraft === "object" && typeof (topDraft as { id?: unknown }).id === "string" && ids.has((topDraft as { id: string }).id)) {
        delete nextState.canvasDraft;
        changed = true;
    }
    const usr = stateRecord.usr;
    if (usr && typeof usr === "object" && !Array.isArray(usr)) {
        const usrRecord = usr as Record<string, unknown>;
        const usrDraft = usrRecord.canvasDraft;
        if (usrDraft && typeof usrDraft === "object" && typeof (usrDraft as { id?: unknown }).id === "string" && ids.has((usrDraft as { id: string }).id)) {
            const nextUsr = { ...usrRecord };
            delete nextUsr.canvasDraft;
            nextState.usr = nextUsr;
            changed = true;
        }
    }
    if (changed) {
        try {
            window.history.replaceState(nextState, "");
        } catch {
            // 受限历史环境安全忽略。
        }
    }
}

/** 判定画布是否已有实质内容：命中后空白草稿将原子物化进入 projects[] 并持久化/云端同步。 */
export function hasMaterialCanvasProjectContent(project: CanvasProject): boolean {
    if (project.nodes.length > 0) return true;
    if (project.connections.length > 0) return true;
    if (project.chatSessions.some((session) => session.messages.length > 0)) return true;
    if (project.pendingAgentRequest) return true;
    if (project.agentConfig) return true;
    if (project.backgroundMode && project.backgroundMode !== "lines") return true;
    if (project.connectionStyle && project.connectionStyle !== "bezier") return true;
    if (project.autoTitlePending === false) return true;
    return false;
}

/** 唯一统一项目查询原语：优先读取已物化 projects，其次读取当前账号 scope 下的内存空白草稿。 */
export function selectCanvasProject(
    state: Pick<CanvasStore, "projects" | "draftProjects">,
    id: string | null | undefined,
): CanvasProject | undefined {
    if (!id) return undefined;
    const persisted = state.projects.find((project) => project.id === id);
    if (persisted) return persisted;
    const draft = state.draftProjects[id];
    if (!draft) return undefined;
    return draft.scope === getActiveUserScope() ? draft.project : undefined;
}

/** 判断指定画布当前是否处于未物化的内存空白草稿态。 */
export function isCanvasDraftProject(
    state: Pick<CanvasStore, "projects" | "draftProjects">,
    id: string | null | undefined,
): boolean {
    if (!id) return false;
    if (state.projects.some((project) => project.id === id)) return false;
    const draft = state.draftProjects[id];
    return Boolean(draft && draft.scope === getActiveUserScope());
}

function pruneDraftProjects(
    drafts: Record<string, CanvasDraftEntry>,
    activeScope: string,
): Record<string, CanvasDraftEntry> {
    const entries = Object.entries(drafts).filter(([, entry]) => entry.scope === activeScope);
    if (entries.length <= MAX_CANVAS_DRAFT_PROJECTS) {
        if (entries.length === Object.keys(drafts).length) return drafts;
        return Object.fromEntries(entries);
    }
    entries.sort((left, right) => right[1].order - left[1].order);
    return Object.fromEntries(entries.slice(0, MAX_CANVAS_DRAFT_PROJECTS));
}

function createInitialCanvasProject(
    id: string,
    title: string,
    options?: { agentConfig?: CanvasAgentConfig; pendingAgentRequest?: CanvasPendingAgentRequest },
): CanvasProject {
    const now = new Date().toISOString();
    return {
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
}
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
        localProjects: snapshot.projects.map(projectCanvasProjectForStorage),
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
        // 空账号建空白草稿或仅更新纯内存草稿/状态字段时，projects 内容与顺序均无变化，严禁触发空数组 IndexedDB 落盘。
        const sameOrderAndRefs =
            previousProjects === nextState.projects ||
            (previousProjects.length === nextState.projects.length &&
                previousProjects.every((project, index) => project === nextState.projects[index]));
        if (sameOrderAndRefs) {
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

/** 切号前刷出防抖队列，避免旧账号数据落到新 scope。有 pending 就继续刷完。 */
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
            draftProjects: {},
            localVersionById: {},
            saveStatusById: {},
            saveDetailById: {},
            createProject: (title = "未命名画布", options) => {
                const id = nanoid();
                const project = createInitialCanvasProject(id, title, options);
                const scope = getActiveUserScope();
                if (options?.pendingAgentRequest || options?.agentConfig) {
                    set((state) => ({
                        projects: [project, ...state.projects],
                        draftProjects: pruneDraftProjects(state.draftProjects, scope),
                        localVersionById: { ...state.localVersionById, [id]: (state.localVersionById[id] ?? 0) + 1 },
                    }));
                    queueProjectSave(project);
                    return id;
                }
                // 空白新建仅驻留纯内存 draftProjects（10 条 LRU），零写盘/零云端同步/零 pending。
                set((state) => ({
                    draftProjects: pruneDraftProjects(
                        { ...state.draftProjects, [id]: { scope, project, order: nextDraftOrder() } },
                        scope,
                    ),
                }));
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
                    ...(source.connectionStyle ? { connectionStyle: source.connectionStyle } : {}),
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
            openProject: (id) => {
                const state = get();
                const persisted = state.projects.find((item) => item.id === id);
                if (persisted) return persisted;
                const scope = getActiveUserScope();
                const draft = state.draftProjects[id];
                if (!draft || draft.scope !== scope) return null;
                const nextOrder = nextDraftOrder();
                set((current) => {
                    const currentDraft = current.draftProjects[id];
                    if (!currentDraft || currentDraft.scope !== scope) return current;
                    return {
                        draftProjects: {
                            ...current.draftProjects,
                            [id]: { ...currentDraft, order: nextOrder },
                        },
                    };
                });
                return draft.project;
            },
            renameProject: (id, title) => {
                const state = get();
                const scope = getActiveUserScope();
                const persisted = state.projects.find((item) => item.id === id);
                if (persisted) {
                    const nextProject = {
                        ...persisted,
                        title: title.trim() || persisted.title,
                        autoTitlePending: false,
                        updatedAt: new Date().toISOString(),
                    };
                    set((current) => ({
                        projects: current.projects.map((item) => (item.id === id ? nextProject : item)),
                        localVersionById: { ...current.localVersionById, [id]: (current.localVersionById[id] ?? 0) + 1 },
                    }));
                    queueProjectSave(nextProject);
                    return;
                }
                const draft = state.draftProjects[id];
                if (!draft || draft.scope !== scope) return;
                const nextProject: CanvasProject = {
                    ...draft.project,
                    title: title.trim() || draft.project.title,
                    autoTitlePending: false,
                    updatedAt: new Date().toISOString(),
                };
                set((current) => {
                    const nextDrafts = { ...current.draftProjects };
                    delete nextDrafts[id];
                    return {
                        draftProjects: pruneDraftProjects(nextDrafts, scope),
                        projects: [nextProject, ...current.projects],
                        localVersionById: { ...current.localVersionById, [id]: (current.localVersionById[id] ?? 0) + 1 },
                    };
                });
                clearHistoryCanvasDraft(id);
                queueProjectSave(nextProject);
            },
            deleteProjects: (ids) => {
                cancelProjectSaves(ids);
                clearHistoryCanvasDraft(ids);
                const doomedProjects = get().projects.filter((project) => ids.includes(project.id));
                void deleteImagePreviews(
                    doomedProjects.flatMap((project) => project.nodes.map((node) => `canvas-node:${project.id}:${node.id}`)),
                );
                for (const project of doomedProjects) {
                    const drawingIds = project.nodes
                        .map((node) => node.metadata?.drawingId?.trim())
                        .filter((id): id is string => Boolean(id));
                    if (drawingIds.length) {
                        void removeCanvasDrawings(project.id, drawingIds);
                    }
                }
                set((state) => {
                    const saveStatusById = { ...state.saveStatusById };
                    const saveDetailById = { ...state.saveDetailById };
                    const localVersionById = { ...state.localVersionById };
                    const draftProjects = { ...state.draftProjects };
                    let draftChanged = false;
                    ids.forEach((id) => {
                        delete saveStatusById[id];
                        delete saveDetailById[id];
                        delete localVersionById[id];
                        if (Object.prototype.hasOwnProperty.call(draftProjects, id)) {
                            delete draftProjects[id];
                            draftChanged = true;
                        }
                    });
                    return {
                        projects: state.projects.filter((project) => !ids.includes(project.id)),
                        ...(draftChanged ? { draftProjects } : {}),
                        localVersionById,
                        saveStatusById,
                        saveDetailById,
                    };
                });
            },
            updateProject: (id, patch) => {
                const state = get();
                const persisted = state.projects.find((item) => item.id === id);
                if (persisted) {
                    const nextProject = {
                        ...persisted,
                        ...patch,
                        updatedAt: new Date().toISOString(),
                    };
                    const contentChanged = Object.keys(patch).some((key) => !NON_CONTENT_PROJECT_KEYS.has(key));
                    set((current) => ({
                        projects: current.projects.map((item) => (item.id === id ? nextProject : item)),
                        ...(contentChanged
                            ? { localVersionById: { ...current.localVersionById, [id]: (current.localVersionById[id] ?? 0) + 1 } }
                            : {}),
                    }));
                    if (contentChanged) queueProjectSave(nextProject);
                    return;
                }
                const scope = getActiveUserScope();
                const draft = state.draftProjects[id];
                if (!draft || draft.scope !== scope) return;
                const nextProject: CanvasProject = {
                    ...draft.project,
                    ...patch,
                    updatedAt: new Date().toISOString(),
                };
                if (hasMaterialCanvasProjectContent(nextProject)) {
                    // 首次实质写入原子物化：移出内存草稿、清理 history.state 凭证、前置写入 projects[] 并进入持久化/同步链路。
                    set((current) => {
                        const nextDrafts = { ...current.draftProjects };
                        delete nextDrafts[id];
                        return {
                            draftProjects: pruneDraftProjects(nextDrafts, scope),
                            projects: [nextProject, ...current.projects],
                            localVersionById: { ...current.localVersionById, [id]: (current.localVersionById[id] ?? 0) + 1 },
                        };
                    });
                    clearHistoryCanvasDraft(id);
                    queueProjectSave(nextProject);
                    return;
                }
                set((current) => ({
                    draftProjects: pruneDraftProjects(
                        { ...current.draftProjects, [id]: { scope, project: nextProject, order: nextDraftOrder() } },
                        scope,
                    ),
                }));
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
                    projects: state.projects.map(projectCanvasProjectForStorage),
                }) as StorageValue<CanvasStore>["state"],
            onRehydrateStorage: () => () => {
                useCanvasStore.setState({ hydrated: true });
            },
        },
    ),
);

/** 生成写入 React Router history.state 的空白草稿导航凭证，支撑未物化草稿页 F5 刷新防 404。 */
export function canvasDraftNavigationState(id: string) {
    const project = selectCanvasProject(useCanvasStore.getState(), id);
    return {
        canvasDraft: {
            id,
            title: project?.title || "未命名画布",
            scope: getActiveUserScope(),
        },
    };
}

/** 根据刷新前写入 history.state 的同 scope 凭证，在内存中无感恢复未物化空白草稿。 */
export function ensureCanvasDraftProject(draft: { id: string; title?: string; scope?: string }): CanvasProject | null {
    const id = draft.id.trim();
    if (!id) return null;
    const scope = getActiveUserScope();
    if (draft.scope && draft.scope !== scope) return null;
    const existing = selectCanvasProject(useCanvasStore.getState(), id);
    if (existing) return existing;
    const project = createInitialCanvasProject(id, draft.title?.trim() || "未命名画布");
    useCanvasStore.setState((state) => ({
        draftProjects: pruneDraftProjects(
            { ...state.draftProjects, [id]: { scope, project, order: nextDraftOrder() } },
            scope,
        ),
    }));
    return project;
}

// 账号切换时立即清理非当前 scope 的纯内存空白草稿，避免跨账号串页或内存残留。
useUserStore.subscribe((next, previous) => {
    if ((next.user?.id ?? "") === (previous.user?.id ?? "")) return;
    const scope = getActiveUserScope();
    const currentDrafts = useCanvasStore.getState().draftProjects;
    const pruned = pruneDraftProjects(currentDrafts, scope);
    if (pruned !== currentDrafts) {
        useCanvasStore.setState({ draftProjects: pruned });
    }
});

/**
 * 零派生精准单节点订阅选择器：
 * 直接从 `useCanvasStore` 唯一事实源按 `projectId` + `nodeId` 读取目标节点，
 * 依赖 Zustand 默认 `Object.is` 引用比较，画布内其他节点变化时不触发当前组件重渲染。
 */
export function useCanvasNode(projectId: string, nodeId: string | null | undefined): CanvasNodeData | undefined {
    return useCanvasStore((state) => {
        if (!projectId || !nodeId) return undefined;
        return selectCanvasProject(state, projectId)?.nodes.find((node) => node.id === nodeId);
    });
}

export const canvasStatePort: CanvasStatePort = {
    getProjects: () => useCanvasStore.getState().projects,
    setProjects: (projects) => {
        const materializedIds = projects.map((project) => project.id);
        clearHistoryCanvasDraft(materializedIds);
        useCanvasStore.setState((state) => {
            const scope = getActiveUserScope();
            const materializedSet = new Set(materializedIds);
            const prunedDrafts = pruneDraftProjects(state.draftProjects, scope);
            let nextDrafts = prunedDrafts;
            for (const id of materializedSet) {
                if (Object.prototype.hasOwnProperty.call(nextDrafts, id)) {
                    if (nextDrafts === prunedDrafts) nextDrafts = { ...prunedDrafts };
                    delete nextDrafts[id];
                }
            }
            return {
                projects,
                ...(nextDrafts !== state.draftProjects ? { draftProjects: nextDrafts } : {}),
                localVersionById: advanceLocalVersionsForProjects(state.projects, projects, state.localVersionById),
            };
        });
    },
    updateProjects: (updater) => {
        const clearedIds: string[] = [];
        useCanvasStore.setState((state) => {
            const next = updater(state.projects);
            if (next === state.projects) return state;
            let nextDrafts = state.draftProjects;
            for (const project of next) {
                if (Object.prototype.hasOwnProperty.call(nextDrafts, project.id)) {
                    if (nextDrafts === state.draftProjects) nextDrafts = { ...state.draftProjects };
                    delete nextDrafts[project.id];
                    clearedIds.push(project.id);
                }
            }
            return {
                projects: next,
                ...(nextDrafts !== state.draftProjects ? { draftProjects: nextDrafts } : {}),
                localVersionById: advanceLocalVersionsForProjects(state.projects, next, state.localVersionById),
            };
        });
        if (clearedIds.length) clearHistoryCanvasDraft(clearedIds);
    },
    discardDraftProjects: (ids) => {
        const targetIds = ids.map((id) => id.trim()).filter(Boolean);
        if (!targetIds.length) return;
        let removedAny = false;
        useCanvasStore.setState((state) => {
            let nextDrafts = state.draftProjects;
            for (const id of targetIds) {
                if (Object.prototype.hasOwnProperty.call(nextDrafts, id)) {
                    if (nextDrafts === state.draftProjects) nextDrafts = { ...state.draftProjects };
                    delete nextDrafts[id];
                    removedAny = true;
                }
            }
            return removedAny ? { draftProjects: nextDrafts } : state;
        });
        clearHistoryCanvasDraft(targetIds);
    },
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
