import assert from "node:assert/strict";
import { test } from "vitest";

import { createCanvasGenerationPersistencePort } from "./canvas-generation-persistence-adapter";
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
    return createCanvasGenerationPersistencePort(ports, {} as never, {} as never);
}

test("live project adapter keys include scope and project id", () => {
    const consumer = createTestConsumer(createTestCanvasPort({ projects: [], setProjects: () => undefined }));
    assert.equal(consumer.canvasGenerationLiveProjectKey("user-a", "canvas-1"), "user-a\0canvas-1");
    assert.notEqual(consumer.canvasGenerationLiveProjectKey("user-a:team:team-1", "canvas-1"), consumer.canvasGenerationLiveProjectKey("user-a", "canvas-1"));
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
    const consumer = createTestConsumer(createTestCanvasPort({
        projects,
        setProjects: (next) => {
            projects = next;
        },
        onWrite: (document) => {
            committedContent = document.state.projects[0]?.nodes[0]?.metadata?.content;
        },
    }));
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
    assert.equal(generationEffectApplied(nodes[0]?.metadata || {}, "task-1:node-1"), true);
});
