import assert from "node:assert/strict";
import test from "node:test";

import { canvasGenerationLiveProjectKey, persistCanvasGenerationEffect } from "./canvas-generation-consumer";
import { generationEffectApplied, stampGenerationEffectKeys } from "./generation-consumer-dedupe";
import { registerCanvasStoreBridge } from "./store-bridge";
import { CanvasNodeType, type CanvasProject } from "../types/canvas";

import { getActiveUserScope } from "@/lib/user-scope";

const scope = getActiveUserScope();

function registerTestBridge(input: {
    projects: CanvasProject[];
    setProjects: (projects: CanvasProject[]) => void;
    storage?: { raw: string | null };
    onWrite?: (document: import("@/lib/canvas/canvas-storage-revision").CanvasStorageDocument) => void;
}) {
    let revision = 0;
    const storage = input.storage ?? { raw: null as string | null };
    registerCanvasStoreBridge({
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
            const { parseCanvasStorageDocument } = await import("@/lib/canvas/canvas-storage-revision");
            return parseCanvasStorageDocument(storage.raw, input.projects);
        },
        writeCanvasStorageDocument: async (_scope, document) => {
            const { serializeCanvasStorageDocument } = await import("@/lib/canvas/canvas-storage-revision");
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
    });
}

test("live project adapter keys include scope and project id", () => {
    assert.equal(canvasGenerationLiveProjectKey("user-a", "canvas-1"), "user-a\0canvas-1");
    assert.notEqual(canvasGenerationLiveProjectKey("user-a:team:team-1", "canvas-1"), canvasGenerationLiveProjectKey("user-a", "canvas-1"));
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
    registerTestBridge({
        projects,
        setProjects: (next) => {
            projects = next;
        },
        onWrite: (document) => {
            committedContent = document.state.projects[0]?.nodes[0]?.metadata?.content;
        },
    });
    const nodesRef = { current: projects[0]!.nodes };
    const before = nodesRef.current[0]!;
    const resultNode = {
        ...before,
        metadata: {
            ...before.metadata,
            content: "https://cdn.example/a.png",
            storageKey: "resource:a",
            status: "success" as const,
            taskId: "task-1",
            generationEffectKeys: ["task-1:node-1"],
        },
    };
    const previousNodes = nodesRef.current;
    const { commitCanvasGenerationResult } = await import("@/lib/canvas/canvas-generation-result");
    const nodes = commitCanvasGenerationResult(previousNodes, before, resultNode, "task-1");
    nodesRef.current = nodes;
    await persistCanvasGenerationEffect({
        projectId: "canvas-1",
        effectKey: "task-1:node-1",
        previousNodes,
        nodes,
        completedTaskId: "task-1",
    });
    assert.equal(committedContent, "https://cdn.example/a.png");
    assert.equal(generationEffectApplied(nodes[0]?.metadata || {}, "task-1:node-1"), true);
});
