import { create } from "zustand";
import { persist, type PersistStorage, type StorageValue } from "zustand/middleware";

import { nanoid } from "nanoid";
import { whenAuthReady } from "@/lib/auth-session";
import { sameCanvasContent } from "@/lib/canvas/canvas-content";
import { localForageStorage, localForageStorageForScope } from "@/lib/localforage-storage";
import { getActiveUserScope, scopedStorageKey } from "@/lib/user-scope";
import { projectsForOrdinaryCanvasPersistence } from "@/lib/canvas/canvas-ordinary-generation-snapshot";
import { parseCanvasStorageDocument, rebaseCanvasProjects, serializeCanvasStorageDocument, type CanvasStorageDocument } from "@/lib/canvas/canvas-storage-revision";
import type { CanvasGenerationPersistenceAttempt, CanvasStorageLockOptions } from "@/services/store-bridge";
import { deleteImagePreviews } from "@/services/image-storage";
import { useUserStore } from "@/stores/use-user-store";
import { registerCanvasStoreBridge } from "@/services/store-bridge";
import type { CanvasBackgroundMode } from "@/lib/canvas-theme";
import type { CanvasAgentConfig, CanvasAssistantSession, CanvasConnection, CanvasNodeData, CanvasPendingAgentRequest, ViewportTransform, CanvasProject, CanvasProjectSaveStatus, CanvasSidePanelState } from "@/types/canvas";
export type { CanvasProject, CanvasProjectSaveStatus, CanvasSidePanelState } from "@/types/canvas";

export const DEFAULT_CANVAS_SIDE_PANEL: CanvasSidePanelState = { open: false, width: 280 };
export const DEFAULT_CANVAS_AGENT_PANEL: CanvasSidePanelState = { open: false, width: 390 };

type CanvasStore = {
    hydrated: boolean;
    projects: CanvasProject[];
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
const CANVAS_STORE_JOURNAL_KEY = "mfncanvas:canvas_store_journal";
const CANVAS_STORE_TOMBSTONE_KEY = "mfncanvas:canvas_store_tombstones";
type PersistedCanvasState = Pick<CanvasStore, "projects">;
type CanvasStoreJournal = { token: number; projects: CanvasProject[] };
let saveTimer: ReturnType<typeof setTimeout> | null = null;
let persistToken = 0;
let accountCanvasSyncEnabled = false;
let suppressCanvasStorePersistence = 0;

type ScopePersistState = {
    lastPersistedProjects: CanvasProject[];
    lastStorageRevision: number;
    queuedPersistState: PersistedCanvasState | null;
};

const scopePersist = new Map<string, ScopePersistState>();
const pendingCanvasGenerationAttempts = new Map<string, Map<string, CanvasGenerationPersistenceAttempt>>();

function getScopePersist(scope: string): ScopePersistState {
    let state = scopePersist.get(scope);
    if (!state) {
        state = { lastPersistedProjects: [], lastStorageRevision: 0, queuedPersistState: null };
        scopePersist.set(scope, state);
    }
    return state;
}

function activeScopePersist() {
    return getScopePersist(getActiveUserScope());
}

function canvasStoreJournalKey(scope = getActiveUserScope()) {
    return scopedStorageKey(CANVAS_STORE_JOURNAL_KEY, scope);
}

function canvasStoreTombstoneKey(scope = getActiveUserScope()) {
    return scopedStorageKey(CANVAS_STORE_TOMBSTONE_KEY, scope);
}

function readCanvasStoreTombstones(): Record<string, number> {
    if (typeof localStorage === "undefined") return {};
    try {
        const parsed = JSON.parse(localStorage.getItem(canvasStoreTombstoneKey()) || "{}") as Record<string, number>;
        return parsed && typeof parsed === "object" ? parsed : {};
    } catch {
        return {};
    }
}

function writeCanvasStoreTombstones(ids: string[]) {
    if (typeof localStorage === "undefined" || !ids.length) return;
    const next = readCanvasStoreTombstones();
    const now = Date.now();
    ids.forEach((id) => {
        next[id] = now;
    });
    localStorage.setItem(canvasStoreTombstoneKey(), JSON.stringify(next));
}

function applyCanvasStoreTombstones(projects: CanvasProject[]) {
    const tombstones = readCanvasStoreTombstones();
    return projects.filter((project) => !tombstones[project.id]);
}

function writeCanvasStoreJournal(projects: CanvasProject[]) {
    if (typeof localStorage === "undefined") return;
    persistToken += 1;
    const journal: CanvasStoreJournal = { token: persistToken, projects };
    localStorage.setItem(canvasStoreJournalKey(), JSON.stringify(journal));
}

function readCanvasStoreJournal(): CanvasStoreJournal | null {
    if (typeof localStorage === "undefined") return null;
    try {
        const parsed = JSON.parse(localStorage.getItem(canvasStoreJournalKey()) || "null") as CanvasStoreJournal | null;
        return parsed && Number.isSafeInteger(parsed.token) && Array.isArray(parsed.projects) ? parsed : null;
    } catch {
        return null;
    }
}

function clearCanvasStoreJournal(token: number) {
    if (typeof localStorage === "undefined") return;
    const current = readCanvasStoreJournal();
    if (current && current.token === token) localStorage.removeItem(canvasStoreJournalKey());
}

function pendingGenerationAttempt(scope: string, projectId: string, effectKeys?: string[]) {
    const attempts = pendingCanvasGenerationAttempts.get(`${scope}\0${projectId}`);
    if (!attempts) return undefined;
    for (const effectKey of effectKeys || []) {
        const attempt = attempts.get(effectKey);
        if (attempt) return attempt;
    }
    return undefined;
}

function ordinaryCanvasPersistenceState(state: PersistedCanvasState, durableProjects: CanvasProject[]) {
    return { projects: projectsForOrdinaryCanvasPersistence(state.projects, durableProjects) };
}

export function withCanvasStorePersistenceSuppressed<T>(operation: () => T): T {
    suppressCanvasStorePersistence += 1;
    try {
        return operation();
    } finally {
        suppressCanvasStorePersistence -= 1;
    }
}

export function canvasStoreStorageRevision(scope: string) {
    return getScopePersist(scope).lastStorageRevision;
}

export function recordCanvasStorageDocument(scope: string, document: CanvasStorageDocument) {
    const state = getScopePersist(scope);
    state.lastPersistedProjects = document.state.projects;
    state.lastStorageRevision = document.storageRevision;
    if (getActiveUserScope() === scope && state.queuedPersistState) {
        state.queuedPersistState = { projects: document.state.projects };
    }
}

export async function readCanvasStorageDocument(scope: string): Promise<CanvasStorageDocument> {
    const state = getScopePersist(scope);
    const storage = localForageStorageForScope(scope);
    return parseCanvasStorageDocument(await storage.getItem(CANVAS_STORE_KEY), state.lastPersistedProjects);
}

export async function writeCanvasStorageDocument(scope: string, document: CanvasStorageDocument) {
    const storage = localForageStorageForScope(scope);
    await storage.setItem(CANVAS_STORE_KEY, serializeCanvasStorageDocument(document));
    recordCanvasStorageDocument(scope, document);
}

export function pendingCanvasStorePersistence(scope: string) {
    const queued = getScopePersist(scope).queuedPersistState;
    return Boolean(queued && (saveTimer || queued.projects !== getScopePersist(scope).lastPersistedProjects));
}

export async function commitPendingCanvasStorePersistenceLocked(scope: string): Promise<CanvasStorageDocument | undefined> {
    const state = getScopePersist(scope);
    if (!state.queuedPersistState) {
        if (saveTimer) {
            clearTimeout(saveTimer);
            saveTimer = null;
        }
        return undefined;
    }
    if (saveTimer) {
        clearTimeout(saveTimer);
        saveTimer = null;
    }
    const snapshot = state.queuedPersistState;
    writeCanvasStoreJournal(snapshot.projects);
    const token = persistToken;
    const storage = localForageStorageForScope(scope);
    const durable = parseCanvasStorageDocument(await storage.getItem(CANVAS_STORE_KEY), state.lastPersistedProjects);
    const rebased = rebaseCanvasProjects({
        document: durable,
        baseProjects: state.lastPersistedProjects,
        localProjects: snapshot.projects,
        baseRevision: state.lastStorageRevision,
    });
    const saved = { ...rebased.document, savedAt: new Date().toISOString() };
    await storage.setItem(CANVAS_STORE_KEY, serializeCanvasStorageDocument(saved));
    state.lastPersistedProjects = saved.state.projects;
    state.lastStorageRevision = saved.storageRevision;
    state.queuedPersistState = { projects: saved.state.projects };
    clearCanvasStoreJournal(token);
    recordCanvasStorageDocument(scope, saved);
    return saved;
}

export function rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked(scope: string, committed: CanvasStorageDocument) {
    const state = getScopePersist(scope);
    if (!state.queuedPersistState) return;
    const latestMemory = useCanvasStore.getState().projects;
    state.lastPersistedProjects = committed.state.projects;
    state.lastStorageRevision = committed.storageRevision;
    state.queuedPersistState = ordinaryCanvasPersistenceState({ projects: latestMemory }, committed.state.projects);
}

export function registerCanvasGenerationPersistenceAttempt(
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

export function reconcileCanvasGenerationFailure(scope: string, durableProjects: CanvasProject[]) {
    if (getActiveUserScope() !== scope) return;
    const projects = ordinaryCanvasPersistenceState({ projects: useCanvasStore.getState().projects }, durableProjects).projects;
    withCanvasStorePersistenceSuppressed(() => {
        useCanvasStore.setState({ projects });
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
    setProjectSaveStatus(project.id, accountCanvasSyncEnabled && useUserStore.getState().token ? "pending" : "saved");
    if (!accountCanvasSyncEnabled || !useUserStore.getState().token) return;
    void import("@/services/user-data-sync").then(({ scheduleRemoteUserDataSync }) => scheduleRemoteUserDataSync());
}

function cancelProjectSaves(ids: string[]) {
    ids.forEach((id) => setProjectSaveStatus(id, "idle"));
}

const canvasStorage: PersistStorage<CanvasStore> = {
    getItem: async (name): Promise<StorageValue<CanvasStore> | null> => {
        await whenAuthReady();
        const localValue = await localForageStorage.getItem(name);
        const journal = readCanvasStoreJournal();
        if (!localValue && !journal) return null;
        let document = parseCanvasStorageDocument(localValue, []);
        if (journal) {
            document = rebaseCanvasProjects({
                document,
                baseProjects: document.state.projects,
                localProjects: journal.projects,
                baseRevision: document.storageRevision,
            }).document;
        }
        const projects = applyCanvasStoreTombstones(document.state.projects);
        const scopeState = activeScopePersist();
        scopeState.lastPersistedProjects = projects;
        scopeState.lastStorageRevision = document.storageRevision;
        scopeState.queuedPersistState = { projects };
        return { state: { projects } as CanvasStore, version: document.version };
    },

    setItem: (name, value: StorageValue<CanvasStore>) => {
        if (suppressCanvasStorePersistence > 0) return;
        const nextState = value.state as PersistedCanvasState;
        const scopeState = activeScopePersist();
        if (scopeState.queuedPersistState && scopeState.queuedPersistState.projects === nextState.projects) {
            return;
        }
        scopeState.queuedPersistState = nextState;
        writeCanvasStoreJournal(nextState.projects);
        if (saveTimer) clearTimeout(saveTimer);
        saveTimer = setTimeout(() => {
            saveTimer = null;
            const token = persistToken;
            void flushCanvasStorePersistence().then(() => clearCanvasStoreJournal(token));
        }, 400);
    },
    removeItem: (name) => localForageStorage.removeItem(name),
};

type AsyncCanvasStorageLock = {
    request<T>(name: string, callback: () => Promise<T>): Promise<T>;
};

const canvasStorageTails = new Map<string, Promise<void>>();

function runWithBrowserCanvasStorageLock<T>(scope: string, operation: () => Promise<T>, options: CanvasStorageLockOptions = {}) {
    const locks = typeof navigator !== "undefined" ? (navigator.locks as AsyncCanvasStorageLock | undefined) : undefined;
    if (options.requireCrossRealmLock && typeof window !== "undefined" && typeof document !== "undefined" && !locks?.request) {
        return Promise.reject(new Error("当前环境不支持跨标签画布锁，无法确认生成落盘"));
    }
    if (locks?.request) {
        return locks.request(`mfncanvas:canvas-store:${scope}`, operation);
    }
    return operation();
}

export async function withCanvasStorePersistenceLock<T>(
    scope: string,
    operation: () => Promise<T>,
    options: CanvasStorageLockOptions = {},
): Promise<T> {
    const previous = canvasStorageTails.get(scope) ?? Promise.resolve();
    const pending = previous
        .then(
            () => undefined,
            () => undefined,
        )
        .then(() => runWithBrowserCanvasStorageLock(scope, operation, options));
    const tail = pending.then(
        () => undefined,
        () => undefined,
    );
    canvasStorageTails.set(scope, tail);
    void tail.finally(() => {
        if (canvasStorageTails.get(scope) === tail) canvasStorageTails.delete(scope);
    });
    return pending;
}

/** 切号前刷出防抖队列，避免旧账号数据落到新 scope。对齐影策：有 pending 就继续刷完。 */
export async function flushCanvasStorePersistence() {
    const scope = getActiveUserScope();
    if (saveTimer) {
        clearTimeout(saveTimer);
        saveTimer = null;
    }
    while (pendingCanvasStorePersistence(scope) || canvasStorageTails.has(scope)) {
        await withCanvasStorePersistenceLock(scope, () => commitPendingCanvasStorePersistenceLocked(scope));
        if (!pendingCanvasStorePersistence(scope)) break;
    }
}

export const useCanvasStore = create<CanvasStore>()(
    persist(
        (set, get) => ({
            hydrated: false,
            projects: [],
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
                }));
                queueProjectSave(project);
                return project.id;
            },
            openProject: (id) =>
                get().projects.find((item) => item.id === id) || null,
            renameProject: (id, title) => {
                const project = get().projects.find(
                    (item) => item.id === id,
                );
                if (!project) return;
                const nextProject = {
                    ...project,
                    title: title.trim() || project.title,
                    autoTitlePending: false,
                    updatedAt: new Date().toISOString(),
                };
                set((state) => ({
                    projects: state.projects.map((item) =>
                        item.id === id ? nextProject : item,
                    ),
                }));
                queueProjectSave(nextProject);
            },
            deleteProjects: (ids) => {
                writeCanvasStoreTombstones(ids);
                cancelProjectSaves(ids);
                void deleteImagePreviews(
                    get().projects
                        .filter((project) => ids.includes(project.id))
                        .flatMap((project) => project.nodes.map((node) => `canvas-node:${project.id}:${node.id}`)),
                );
                set((state) => {
                    const saveStatusById = { ...state.saveStatusById };
                    const saveDetailById = { ...state.saveDetailById };
                    ids.forEach((id) => {
                        delete saveStatusById[id];
                        delete saveDetailById[id];
                    });
                    return {
                        projects: state.projects.filter((project) => !ids.includes(project.id)),
                        saveStatusById,
                        saveDetailById,
                    };
                });
                void import("@/services/user-data-sync").then(({ deleteCanvasProjectsWithRemoteSync }) =>
                    deleteCanvasProjectsWithRemoteSync(ids).catch(() => undefined),
                );
            },
            updateProject: (id, patch) => {
                const project = get().projects.find(
                    (item) => item.id === id,
                );
                if (!project) return;
                const nextProject = {
                    ...project,
                    ...patch,
                    updatedAt: new Date().toISOString(),
                };
                set((state) => ({
                    projects: state.projects.map((item) =>
                        item.id === id ? nextProject : item,
                    ),
                }));
                queueProjectSave(nextProject);
            },
            setSyncEnabled: (enabled) => {
                accountCanvasSyncEnabled = enabled;
                void import("@/services/user-data-sync").then(({ setRemoteUserDataSyncEnabled }) => setRemoteUserDataSyncEnabled(enabled));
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


registerCanvasStoreBridge({
    getProjects: () => useCanvasStore.getState().projects,
    setProjects: (projects) => useCanvasStore.setState({ projects }),
    updateProjects: (updater) => useCanvasStore.setState((state) => ({ projects: updater(state.projects) })),
    setSaveStatus: (id, status, detail) => setProjectSaveStatus(id, status, detail),
    subscribe: (listener) =>
        useCanvasStore.subscribe((state, previous) => {
            if (state.projects !== previous.projects) listener(state.projects);
        }),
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
});
