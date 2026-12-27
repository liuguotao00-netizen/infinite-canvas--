import assert from "node:assert/strict";
import { test } from "vitest";

import { createCanvasGenerationLiveProjectAdapter, createCanvasGenerationPersistencePort } from "./canvas-generation-persistence-adapter";
import { generationEffectApplied, stampGenerationEffectKeys } from "../generation-consumer-dedupe";
import type { CanvasStatePort, ClientStatePorts } from "@/shared/types/state-ports";
import { CanvasNodeType, type CanvasProject } from "@/shared/types/canvas";

import { getActiveUserScope } from "@/shared/lib/user-scope";

const scope = getActiveUserScope();

function createTestCanvasPort(input: {
    projects: CanvasProject[];
    setProjects: (projects: CanvasProject[]) => void;
    storage?: { raw: string | null };
    onWrite?: (document: import("@/features/canvas/lib/merge").CanvasStorageDocument) => void;
}): CanvasStatePort {
    let revision = 0;
    const storage = input.storage ?? { raw: null as string | null };
    return {
        getProjects: () => input.projects,
        setProjects: input.setProjects,
        updateProjects: (updater) => {
            input.projects = updater(input.projects);
        },
        setSaveStatus: () => undefined,
        subscribe: () => () => undefined,
        flushPersistence: async () => undefined,
        withPersistenceLock: async (_scope, operation) => operation(),
        getActiveScope: () => scope,
        canvasStoreStorageRevision: () => revision,
        readCanvasStorageDocument: async () => {
            const { parseCanvasStorageDocument } = await import("@/features/canvas/lib/merge");
            return parseCanvasStorageDocument(storage.raw, input.projects);
        },
        writeCanvasStorageDocument: async (_scope, document) => {
            const { serializeCanvasStorageDocument } = await import("@/features/canvas/lib/merge");
            storage.raw = serializeCanvasStorageDocument(document);
            revision = document.storageRevision;
            input.projects = document.state.projects;
            input.onWrite?.(document);
        },
        commitPendingCanvasStorePersistenceLocked: async () => undefined,
        pendingCanvasStorePersistence: () => false,
        rebasePendingCanvasStorePersistenceAfterGenerationCommitLocked: () => undefined,
        withCanvasStorePersistenceSuppressed: (operation) => operation(),
        registerCanvasGenerationPersistenceAttempt: () => () => undefined,
        reconcileCanvasGenerationFailure: () => undefined,
        recordCanvasStorageDocument: (_scope, document) => {
            revision = document.storageRevision;
            input.projects = document.state.projects;
        },
    };
}

function createTestConsumer(canvas: CanvasStatePort) {
    const ports = { canvas, asset: {}, plugin: {} } as unknown as ClientStatePorts;
    return createCanvasGenerationPersistencePort(ports, {} as never, {} as never, { registerAsset: () => ({ assetId: "asset-1", created: false }) } as never);
}

test("live project adapter keys include scope and project id", () => {
    const consumer = createTestConsumer(createTestCanvasPort({ projects: [], setProjects: () => undefined }));
    assert.equal(consumer.canvasGenerationLiveProjectKey("user-a", "canvas-1"), "user-a\0canvas-1");
    assert.notEqual(consumer.canvasGenerationLiveProjectKey("user-a:team:team-1", "canvas-1"), consumer.canvasGenerationLiveProjectKey("user-a", "canvas-1"));
});

test("live project adapter read omits unbound fields instead of returning empty defaults", () => {
    const adapter = createCanvasGenerationLiveProjectAdapter({
        nodesRef: { current: [] },
        setNodes: () => undefined,
    });
    assert.deepEqual(Object.keys(adapter.read()).sort(), ["nodes"]);
});

test("generation effect keys are stamped once", () => {
    const keys = stampGenerationEffectKeys(["task-1:node-1"], "task-1:node-1");
    assert.deepEqual(keys, ["task-1:node-1"]);
    assert.equal(generationEffectApplied({ generationEffectKeys: keys }, "task-1:node-1"), true);
});

test("persistCanvasGenerationEffect writes generation fields", async () => {
    let projects: CanvasProject[] = [{
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
        nodes: [{ id: "node-1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "loading" } }],
        connections: [],
        chatSessions: [],
        activeChatId: null,
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
    }];
    let committedContent: string | undefined;
    let committedMetadata: CanvasProject["nodes"][number]["metadata"];
    const consumer = createTestConsumer(createTestCanvasPort({
        projects,
        setProjects: (next) => {
            projects = next;
        },
        onWrite: (document) => {
            committedContent = document.state.projects[0]?.nodes[0]?.metadata?.content;
            committedMetadata = document.state.projects[0]?.nodes[0]?.metadata;
        },
    }));
    const nodesRef = { current: projects[0]!.nodes };
    const before = nodesRef.current[0]!;
    const resultNode = {
        ...before,
        metadata: {
            ...before.metadata,
            content: "https://cdn.example/a.png",
            previewContent: "https://cdn.example/preview.png",
            waveformVersion: 2,
            subtitleEntries: [{ index: 1, startMs: 0, endMs: 1000, text: "字幕" }],
            subtitleStyle: { fontSize: 18, color: "#fff", position: "bottom" as const, highlightEnabled: true, highlightBackgroundColor: "#000", highlightTextColor: "#ff0", highlightPaddingX: 6, highlightPaddingY: 2, highlightRadius: 4, highlightAnimation: "pop" as const, maxCharsPerEntry: 35, autoResegment: true },
            videoEnhance: { sourceNodeId: "node-1", model: "enhance", resolution: "1080p" },
            videoDepth: { sourceNodeId: "node-1", model: "depth" },
            layerDecomposition: { sourceNodeId: "node-1", canvas: { width: 1024, height: 1024 } },
            imageLayerWorkflow: { sourceNodeId: "node-1", startedAt: "2026-01-01T00:00:00Z", stage: "extract" as const, plannerModel: "planner" },
            experimentalLayerPlan: { sourceNodeId: "node-1", requests: [{ nodeId: "layer-1", target: "主体" }] },
            generationFailure: { code: "content_filtered", retryable: false, promptFingerprint: "4:abc" },
            imageSizeSource: "reference" as const,
            storageKey: "resource:a",
            status: "success" as const,
            taskId: "task-1",
            generationEffectKeys: ["task-1:node-1"],
        },
    };
    const previousNodes = nodesRef.current;
    const { commitCanvasGenerationResult } = await import("@/features/canvas/lib/canvas-generation-result");
    const nodes = commitCanvasGenerationResult(previousNodes, before, resultNode, "task-1");
    nodesRef.current = nodes;
    await consumer.persistCanvasGenerationEffect({
        projectId: "canvas-1",
        effectKey: "task-1:node-1",
        previousNodes,
        nodes,
        completedTaskId: "task-1",
    });
    assert.equal(committedContent, "https://cdn.example/a.png");
    assert.equal(committedMetadata?.previewContent, "https://cdn.example/preview.png");
    assert.equal(committedMetadata?.waveformVersion, 2);
    assert.deepEqual(committedMetadata?.subtitleEntries, [{ index: 1, startMs: 0, endMs: 1000, text: "字幕" }]);
    assert.deepEqual(committedMetadata?.videoEnhance, { sourceNodeId: "node-1", model: "enhance", resolution: "1080p" });
    assert.deepEqual(committedMetadata?.videoDepth, { sourceNodeId: "node-1", model: "depth" });
    assert.deepEqual(committedMetadata?.layerDecomposition, { sourceNodeId: "node-1", canvas: { width: 1024, height: 1024 } });
    assert.equal(committedMetadata?.imageLayerWorkflow?.stage, "extract");
    assert.equal(committedMetadata?.experimentalLayerPlan?.requests.length, 1);
    assert.deepEqual(committedMetadata?.generationFailure, { code: "content_filtered", retryable: false, promptFingerprint: "4:abc" });
    assert.equal(committedMetadata?.imageSizeSource, "reference");
    assert.equal(generationEffectApplied(nodes[0]?.metadata || {}, "task-1:node-1"), true);
});

test("live adapter without chatSessionsRef preserves existing chatSessions and activeChatId on generation commit", async () => {
    const existingSessions: CanvasProject["chatSessions"] = [
        {
            id: "chat-1",
            title: "感应灯策划",
            provider: "api",
            uiSchema: 2,
            createdAt: "2026-12-18T00:00:00Z",
            updatedAt: "2026-12-18T00:05:00Z",
            messages: [
                { id: "m-1", role: "user", text: "帮我策划感应灯分镜" },
                { id: "m-2", role: "assistant", text: "已为你拆解 4 个镜头" },
            ],
        },
    ];
    let projects: CanvasProject[] = [{
        id: "canvas-chat-preserve",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
        nodes: [{ id: "node-1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "loading" } }],
        connections: [],
        chatSessions: existingSessions,
        activeChatId: "chat-1",
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: true, width: 390 },
    }];
    const canvasPort = createTestCanvasPort({
        projects,
        setProjects: (next) => {
            projects = next;
        },
    });
    const consumer = createTestConsumer(canvasPort);
    const nodesRef = { current: projects[0]!.nodes };
    const unregister = consumer.registerCanvasGenerationLiveProject({
        scope,
        projectId: "canvas-chat-preserve",
        adapter: createCanvasGenerationLiveProjectAdapter({
            nodesRef,
            setNodes: () => undefined,
        }),
    });
    try {
        const before = nodesRef.current[0]!;
        const resultNode = {
            ...before,
            metadata: {
                ...before.metadata,
                content: "https://cdn.example/done.png",
                storageKey: "resource:done",
                status: "success" as const,
                taskId: "task-chat-1",
                generationEffectKeys: ["task-chat-1:node-1"],
            },
        };
        const previousNodes = nodesRef.current;
        const { commitCanvasGenerationResult } = await import("@/features/canvas/lib/canvas-generation-result");
        const nodes = commitCanvasGenerationResult(previousNodes, before, resultNode, "task-chat-1");
        nodesRef.current = nodes;
        const persisted = await consumer.persistCanvasGenerationEffect({
            projectId: "canvas-chat-preserve",
            effectKey: "task-chat-1:node-1",
            previousNodes,
            nodes,
            completedTaskId: "task-chat-1",
        });
        assert.equal(persisted.chatSessions.length, 1);
        assert.equal(persisted.chatSessions[0]?.id, "chat-1");
        assert.equal(persisted.activeChatId, "chat-1");
        assert.equal(canvasPort.getProjects()[0]?.chatSessions.length, 1);
        assert.equal(canvasPort.getProjects()[0]?.activeChatId, "chat-1");
    } finally {
        unregister();
    }
});

test("live adapter with chatSessionsRef merges concurrent live chat updates during generation commit", async () => {
    const initialSessions: CanvasProject["chatSessions"] = [
        {
            id: "chat-1",
            title: "会话一",
            provider: "api",
            uiSchema: 2,
            createdAt: "2026-12-18T00:00:00Z",
            updatedAt: "2026-12-18T00:01:00Z",
            messages: [{ id: "m-1", role: "user", text: "第一条" }],
        },
    ];
    const updatedSessions: CanvasProject["chatSessions"] = [
        {
            ...initialSessions[0]!,
            updatedAt: "2026-12-18T00:05:00Z",
            messages: [
                ...initialSessions[0]!.messages,
                { id: "m-2", role: "assistant", text: "任务进行中" },
            ],
        },
    ];
    let projects: CanvasProject[] = [{
        id: "canvas-chat-merge",
        title: "画布",
        createdAt: "2026-12-18T00:00:00Z",
        updatedAt: "2026-12-18T00:00:00Z",
        nodes: [{ id: "node-1", type: CanvasNodeType.Image, title: "图", position: { x: 0, y: 0 }, width: 100, height: 100, metadata: { status: "loading" } }],
        connections: [],
        chatSessions: initialSessions,
        activeChatId: "chat-1",
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: true, width: 390 },
    }];
    const canvasPort = createTestCanvasPort({
        projects,
        setProjects: (next) => {
            projects = next;
        },
    });
    const consumer = createTestConsumer(canvasPort);
    const nodesRef = { current: projects[0]!.nodes };
    const chatSessionsRef = { current: updatedSessions };
    const activeChatIdRef: { current: string | null } = { current: "chat-1" };
    const unregister = consumer.registerCanvasGenerationLiveProject({
        scope,
        projectId: "canvas-chat-merge",
        adapter: createCanvasGenerationLiveProjectAdapter({
            nodesRef,
            chatSessionsRef,
            activeChatIdRef,
            setNodes: () => undefined,
            setChatSessions: () => undefined,
            setActiveChatId: () => undefined,
        }),
    });
    try {
        const before = nodesRef.current[0]!;
        const resultNode = {
            ...before,
            metadata: {
                ...before.metadata,
                content: "https://cdn.example/done2.png",
                storageKey: "resource:done2",
                status: "success" as const,
                taskId: "task-chat-2",
                generationEffectKeys: ["task-chat-2:node-1"],
            },
        };
        const previousNodes = nodesRef.current;
        const { commitCanvasGenerationResult } = await import("@/features/canvas/lib/canvas-generation-result");
        const nodes = commitCanvasGenerationResult(previousNodes, before, resultNode, "task-chat-2");
        nodesRef.current = nodes;
        const persisted = await consumer.persistCanvasGenerationEffect({
            projectId: "canvas-chat-merge",
            effectKey: "task-chat-2:node-1",
            previousNodes,
            nodes,
            completedTaskId: "task-chat-2",
        });
        assert.equal(persisted.chatSessions.length, 1);
        assert.equal(persisted.chatSessions[0]?.messages.length, 2);
        assert.equal(persisted.activeChatId, "chat-1");
    } finally {
        unregister();
    }
});
