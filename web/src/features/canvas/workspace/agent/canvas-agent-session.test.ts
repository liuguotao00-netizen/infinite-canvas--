import assert from "node:assert/strict";
import { test } from "vitest";

import {
    cleanupRemovedSessions, collectRemovedSessionTargets, createApiCanvasAgentSession, createCodexCanvasAgentSession,
    executePendingSessionCleanups, executeRemovedSessionCleanup, isApiCanvasAgentSession, isCodexCanvasAgentSession, isSessionRunning,
    nextSessionsAfterRemoval, normalizeAssistantSessions, persistSessionRename, projectSessionForStorage, validateSessionTitle,
} from "./canvas-agent-session";
import { createSessionCleanupLedger } from "./canvas-agent-session-cleanup-ledger";
import type { CanvasAssistantSession, CanvasProject } from "@/shared/types/canvas";

function createMemoryLedgerStore() {
    const data = new Map<string, unknown>();
    return {
        data,
        getItem: async <T>(key: string) => (data.has(key) ? data.get(key) as T : null),
        setItem: async <T>(key: string, value: T) => {
            data.set(key, value);
            return value;
        },
        removeItem: async (key: string) => {
            data.delete(key);
        },
        iterate: async <T, U>(callback: (value: T, key: string, iterationNumber: number) => U) => {
            let index = 0;
            let result: U | undefined;
            for (const [key, value] of data.entries()) {
                index += 1;
                result = callback(value as T, key, index);
            }
            return result as U;
        },
    };
}

function createMemoryCleanupLedger() {
    return createSessionCleanupLedger(createMemoryLedgerStore());
}

test("API 与 Codex 刷新只还原成功助手的有效建议，不把建议写入正文", () => {
    for (const session of [createApiCanvasAgentSession("api"), createCodexCanvasAgentSession("codex")]) {
        const stored = projectSessionForStorage({ ...session, messages: [
            { id: "u", role: "user", text: "问题", status: "success", suggestions: ["无效的建议"] },
            { id: "e", role: "assistant", text: "失败", status: "error", suggestions: ["无效的建议"] },
            { id: "a", role: "assistant", text: "正文", status: "success", suggestions: ["太短", "建议下一步", "建议下一步"] },
        ] });
        const [restored] = normalizeAssistantSessions(JSON.parse(JSON.stringify([stored])));
        assert.deepEqual(restored?.messages.map(({ text, suggestions }) => [text, suggestions]), [["问题", undefined], ["失败", undefined], ["正文", ["建议下一步"]]]);
    }
});

test("API 与 Codex 会话类型严格隔离", () => {
    const api = createApiCanvasAgentSession("api-1");
    const codex = createCodexCanvasAgentSession("codex-1");
    assert.equal(isApiCanvasAgentSession(api), true);
    assert.equal(isCodexCanvasAgentSession(api), false);
    assert.equal(api.uiSchema, 2);
    assert.equal(isCodexCanvasAgentSession(codex), true);
    assert.equal(isApiCanvasAgentSession(codex), false);
    assert.deepEqual(api.messages, []);
    assert.ok(codex.agentState?.phase);
});

test("拒绝旧 API 会话并保留当前投影", () => {
    const normalized = normalizeAssistantSessions([
        createApiCanvasAgentSession("current"),
        {
            id: "legacy-api",
            provider: "api",
            title: "旧对话",
            messages: [{ id: "m1", role: "user", text: "你好" }],
            agentState: { phase: "script" },
            protocolMessages: [{ role: "user", content: "旧协议" }],
            contextCheckpoint: "checkpoint",
            jsonToolFallbackKey: "k",
            jsonToolFallbackMode: "prompt-json",
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:00:00.000Z",
        },
        {
            id: "legacy-codex",
            provider: "codex",
            title: "Codex",
            messages: [],
            codexThreadId: "t1",
            codexServiceId: "s1",
            codexModel: "gpt-5",
            codexEffort: "high",
            agentState: { phase: "video", approvedNodeIds: ["n1"], referenceNodeIds: [], pendingTaskIds: [], completedTaskIds: [] },
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:00:00.000Z",
        },
    ]);
    assert.equal(normalized.length, 2);
    const api = normalized[0];
    assert.equal(api.id, "current");
    assert.equal(api.provider, "api");
    assert.equal("protocolMessages" in api, false);
    assert.equal("contextCheckpoint" in api, false);
    assert.equal("agentState" in api, false);
    assert.equal("jsonToolFallbackMode" in api, false);
    if (isApiCanvasAgentSession(api)) {
        assert.equal(api.lastEventSeq, 0);
    }
    const codex = normalized[1];
    assert.equal(codex.provider, "codex");
    if (isCodexCanvasAgentSession(codex)) {
        assert.equal(codex.codexThreadId, "t1");
        assert.equal(codex.codexEffort, "high");
        assert.equal(codex.agentState?.phase, "video");
        assert.equal("protocolMessages" in codex, false);
    }
});

test("API 会话落盘投影保留 runId/lastEventSeq 与思考深度", () => {
    const session = { ...createApiCanvasAgentSession("s1"), runId: "run-1", lastEventSeq: 12, thinkingLevel: "high" };
    const stored = projectSessionForStorage(session);
    assert.equal(stored.provider, "api");
    if (isApiCanvasAgentSession(stored)) {
        assert.equal(stored.runId, "run-1");
        assert.equal(stored.lastEventSeq, 12);
        assert.equal(stored.thinkingLevel, "high");
    }
});

test("删除目标仅包含当前模式明确传入的可见会话，并保留线程归属信息", () => {
    const api = createApiCanvasAgentSession("api-1");
    const apiKeep = createApiCanvasAgentSession("api-keep");
    const codex: CanvasAssistantSession = { ...createCodexCanvasAgentSession("codex-1"), title: "Codex 会话", codexThreadId: "thread-1", codexServiceId: "svc-1" };
    const sessions: CanvasAssistantSession[] = [api, apiKeep, codex];

    const apiTargets = collectRemovedSessionTargets(sessions, ["api-1", "codex-1", "missing"], "api");
    assert.deepEqual(apiTargets.sessionIds, ["api-1"]);
    assert.deepEqual(apiTargets.targets, [{ sessionId: "api-1", provider: "api", title: "新对话" }]);

    const codexTargets = collectRemovedSessionTargets(sessions, ["api-1", "codex-1"], "codex");
    assert.deepEqual(codexTargets.sessionIds, ["codex-1"]);
    assert.deepEqual(codexTargets.targets, [{
        sessionId: "codex-1", provider: "codex", title: "Codex 会话",
        codexThread: { threadId: "thread-1", serviceId: "svc-1" },
    }]);
});

test("API 与 Codex 分别记录平台会话清理和 Codex 线程归档的真实结果", async () => {
    const api = { ...createApiCanvasAgentSession("api-1"), title: "API 会话" };
    const codex: CanvasAssistantSession = { ...createCodexCanvasAgentSession("codex-1"), title: "Codex 会话", codexThreadId: "thread-1", codexServiceId: "svc-1" };
    const sessions = [api, codex];
    const deleted: Array<[string, string]> = [];
    const archived: Array<[string, string | undefined]> = [];
    const apiResult = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets(sessions, ["api-1"], "api"),
        projectId: "p1",
        deleteApiConversation: async (projectId, conversationId) => { deleted.push([projectId, conversationId]); },
        archiveCodex: async (threadId, serviceId) => { archived.push([threadId, serviceId ?? ""]); },
    });
    assert.deepEqual(deleted, [["p1", "api-1"]]);
    assert.equal(archived.length, 0);
    assert.deepEqual(apiResult.removedSessionIds, ["api-1"]);
    assert.deepEqual(apiResult.failures, []);
    assert.equal(apiResult.results[0]?.platform.status, "deleted");
    assert.deepEqual(apiResult.results[0]?.codex, { status: "skipped" });

    deleted.length = 0;
    const codexResult = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets(sessions, ["codex-1"], "codex"),
        projectId: "p1",
        deleteApiConversation: async (projectId, conversationId) => { deleted.push([projectId, conversationId]); },
        archiveCodex: async (threadId, serviceId) => { archived.push([threadId, serviceId ?? ""]); },
    });
    assert.deepEqual(deleted, [["p1", "codex-1"]]);
    assert.deepEqual(archived, [["thread-1", "svc-1"]]);
    assert.deepEqual(codexResult.removedSessionIds, ["codex-1"]);
    assert.equal(codexResult.results[0]?.platform.status, "deleted");
    assert.deepEqual(codexResult.results[0]?.codex, { status: "archived", threadId: "thread-1" });

    // Codex 线程归档失败：平台清理成功另行记录，会话保留并返回归档失败阶段；重试可幂等成功。
    deleted.length = 0;
    archived.length = 0;
    let archiveAttempts = 0;
    const archiveFailure = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets(sessions, ["codex-1"], "codex"),
        projectId: "p1",
        deleteApiConversation: async (projectId, conversationId) => { deleted.push([projectId, conversationId]); },
        archiveCodex: async () => { archiveAttempts += 1; throw new Error("本地 Codex 未连接"); },
    });
    assert.deepEqual(deleted, [["p1", "codex-1"]]);
    assert.deepEqual(archiveFailure.removedSessionIds, []);
    assert.equal(archiveFailure.results[0]?.platform.status, "deleted");
    assert.equal(archiveFailure.results[0]?.codex.status, "failed");
    assert.equal(archiveFailure.failures[0]?.stage, "codex_archive");
    assert.match(archiveFailure.failures[0]?.message || "", /本地 Codex 未连接/);
    const archiveRetry = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets(sessions, ["codex-1"], "codex"),
        projectId: "p1",
        deleteApiConversation: async () => undefined,
        archiveCodex: async () => undefined,
    });
    assert.equal(archiveAttempts, 1);
    assert.deepEqual(archiveRetry.removedSessionIds, ["codex-1"]);
    assert.deepEqual(archiveRetry.failures, []);

    // 平台清理失败时不误报归档成功，失败阶段为 platform_delete，重试才执行归档。
    let archiveCalls = 0;
    const platformFailure = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets(sessions, ["codex-1"], "codex"),
        projectId: "p1",
        deleteApiConversation: async () => { throw new Error("网络已断开"); },
        archiveCodex: async () => { archiveCalls += 1; },
    });
    assert.equal(archiveCalls, 0);
    assert.deepEqual(platformFailure.results[0]?.codex, { status: "skipped" });
    assert.equal(platformFailure.failures[0]?.stage, "platform_delete");
    assert.equal(platformFailure.removedSessionIds.length, 0);
});

test("批量三条中一条失败只移除成功项，失败项保留并可幂等重试", async () => {
    const sessions = ["a", "b", "c"].map((id) => ({ ...createApiCanvasAgentSession(id), title: `会话 ${id}`, messages: [{ id: `m-${id}`, role: "user" as const, text: id }] }));
    const calls: string[] = [];
    const inFlight = new Set<string>();
    const ledger = createMemoryCleanupLedger();
    const options = {
        sessions, ids: ["a", "b", "c"], mode: "api" as const, projectId: "p1", inFlight, ledger,
        archiveCodex: async () => undefined,
        deleteApiConversation: async (_projectId: string, conversationId: string) => {
            calls.push(conversationId);
            if (conversationId === "b") throw new Error("网络已断开");
        },
    };
    const first = await executeRemovedSessionCleanup(options);
    assert.deepEqual(first.result.removedSessionIds, ["a", "c"]);
    assert.deepEqual(first.result.failures.map((failure) => failure.sessionId), ["b"]);
    assert.equal(first.result.failures[0]?.stage, "platform_delete");
    assert.deepEqual(calls, ["a", "b", "c"]);
    const afterPartial = nextSessionsAfterRemoval(sessions, "a", "api", first.result.removedSessionIds, () => createApiCanvasAgentSession("blank"));
    assert.deepEqual(afterPartial.sessions.map((session) => session.id), ["b"]);
    assert.equal(afterPartial.activeSessionId, "b");
    assert.equal(inFlight.size, 0);

    // 失败项保留后重试：只再次清理 b，成功后切到新的空白会话。
    const retry = await executeRemovedSessionCleanup({ ...options, sessions: afterPartial.sessions, ids: ["b"], deleteApiConversation: async (_projectId, conversationId) => { calls.push(conversationId); } });
    assert.deepEqual(retry.result.removedSessionIds, ["b"]);
    assert.deepEqual(retry.result.failures, []);
    assert.deepEqual(calls, ["a", "b", "c", "b"]);
    const afterRetry = nextSessionsAfterRemoval(afterPartial.sessions, afterPartial.activeSessionId, "api", retry.result.removedSessionIds, () => createApiCanvasAgentSession("blank"));
    assert.deepEqual(afterRetry.sessions.map((session) => session.id), ["blank"]);
    assert.equal(afterRetry.activeSessionId, "blank");
});

test("重复点击与在途清理去重；断线失败项保留，迟到事件不重建会话", async () => {
    const sessions = ["a", "b"].map((id) => createApiCanvasAgentSession(id));
    const ledger = createMemoryCleanupLedger();
    const inFlight = new Set<string>(["a"]);
    let deleteCalls = 0;
    const skipped = await executeRemovedSessionCleanup({
        sessions, ids: ["a"], mode: "api", projectId: "p1", inFlight, ledger,
        archiveCodex: async () => undefined,
        deleteApiConversation: async () => { deleteCalls += 1; },
    });
    assert.equal(skipped.attempted, false);
    assert.equal(deleteCalls, 0);
    inFlight.clear();

    let release!: () => void;
    const pending = new Promise<void>((resolve) => { release = resolve; });
    const first = executeRemovedSessionCleanup({
        sessions, ids: ["a"], mode: "api", projectId: "p1", inFlight, ledger,
        archiveCodex: async () => undefined,
        deleteApiConversation: async () => { deleteCalls += 1; await pending; },
    });
    // 等待首轮进入台账与远端清理阶段，再验证重复点击被在途集合拦截。
    while (deleteCalls === 0) await new Promise((resolve) => setTimeout(resolve, 0));
    const repeated = await executeRemovedSessionCleanup({
        sessions, ids: ["a"], mode: "api", projectId: "p1", inFlight, ledger,
        archiveCodex: async () => undefined,
        deleteApiConversation: async () => { deleteCalls += 1; },
    });
    assert.equal(repeated.attempted, false);
    assert.equal(deleteCalls, 1);
    release();
    assert.deepEqual((await first).result.removedSessionIds, ["a"]);

    const disconnected = await executeRemovedSessionCleanup({
        sessions, ids: ["b"], mode: "api", projectId: "p1", inFlight, ledger,
        archiveCodex: async () => undefined,
        deleteApiConversation: async () => { throw new Error("连接已断开"); },
    });
    assert.deepEqual(disconnected.result.removedSessionIds, []);
    assert.equal(disconnected.result.failures[0]?.stage, "platform_delete");
    assert.equal(inFlight.size, 0);
});

test("删除当前会话切换到有效会话或空白状态，非当前会话不影响活动会话", () => {
    const api1 = { ...createApiCanvasAgentSession("api-1"), messages: [{ id: "m1", role: "user" as const, text: "1", status: "success" as const }] };
    const api2 = createApiCanvasAgentSession("api-2");
    const codex = createCodexCanvasAgentSession("codex-1");
    const blankFactory = () => createApiCanvasAgentSession("blank-api");

    const keepActive = nextSessionsAfterRemoval([api1, api2], "api-1", "api", ["api-2"], blankFactory);
    assert.deepEqual(keepActive.sessions.map((session) => session.id), ["api-1"]);
    assert.equal(keepActive.activeSessionId, "api-1");

    const switchNext = nextSessionsAfterRemoval([api1, api2], "api-1", "api", ["api-1"], blankFactory);
    assert.deepEqual(switchNext.sessions.map((session) => session.id), ["api-2"]);
    assert.equal(switchNext.activeSessionId, "api-2");

    const switchBlankKeepingOtherMode = nextSessionsAfterRemoval([api1, codex], "api-1", "api", ["api-1"], blankFactory);
    assert.deepEqual(switchBlankKeepingOtherMode.sessions.map((session) => session.id), ["blank-api", "codex-1"]);
    assert.equal(switchBlankKeepingOtherMode.activeSessionId, "blank-api");
});

test("会话重命名校验空白、持久化成功保留 ID/线程并对保存失败回滚提示", async () => {
    assert.deepEqual(validateSessionTitle("  新标题  "), { ok: true, title: "新标题" });
    assert.equal(validateSessionTitle("   ").ok, false);
    await assert.rejects(() => persistSessionRename({ title: "  ", currentTitle: "旧", applyTitle: () => undefined, persist: async () => undefined }), /不能为空/);

    const unchanged = await persistSessionRename({ title: " 旧 ", currentTitle: "旧", applyTitle: () => { throw new Error("不应写入"); }, persist: async () => undefined });
    assert.deepEqual(unchanged, { changed: false, title: "旧" });

    const applied: string[] = [];
    const saved = await persistSessionRename({
        title: "新标题", currentTitle: "旧标题",
        applyTitle: (title) => applied.push(title),
        persist: async () => undefined,
    });
    assert.deepEqual(saved, { changed: true, title: "新标题" });
    assert.deepEqual(applied, ["新标题"]);

    const rolledBack: string[] = [];
    await assert.rejects(() => persistSessionRename({
        title: "新标题", currentTitle: "旧标题",
        applyTitle: (title) => rolledBack.push(title),
        persist: async () => { throw new Error("本地存储失败"); },
    }), /会话标题保存失败：本地存储失败/);
    assert.deepEqual(rolledBack, ["新标题", "旧标题"]);

    for (const session of [createApiCanvasAgentSession("api-rename"), { ...createCodexCanvasAgentSession("codex-rename"), codexThreadId: "thread-keep", codexServiceId: "svc-keep" }]) {
        const renamed = { ...session, title: "重命名后的会话", updatedAt: "2026-12-24T00:00:00.000Z" };
        const stored = projectSessionForStorage(renamed);
        const [restored] = normalizeAssistantSessions(JSON.parse(JSON.stringify([stored])));
        assert.equal(restored?.id, session.id);
        assert.equal(restored?.title, "重命名后的会话");
        assert.equal(restored?.createdAt, session.createdAt);
        if (isCodexCanvasAgentSession(session) && isCodexCanvasAgentSession(restored)) {
            assert.equal(restored.codexThreadId, "thread-keep");
            assert.equal(restored.codexServiceId, "svc-keep");
        }
    }
});

test("重命名随画布操作持久化，双窗口并发修改按三路合并保留同一会话 ID 与线程", async () => {
    const { buildCanvasOperations } = await import("@/features/canvas/lib/canvas-operations");
    const { loadCanvasTextMerger, rebaseCanvasLocalEdits, rebaseCanvasProjects } = await import("@/features/canvas/lib/merge");
    const textMerger = await loadCanvasTextMerger();
    const baseSession: CanvasAssistantSession = { ...createCodexCanvasAgentSession("s1"), title: "旧标题", codexThreadId: "thread-1", codexServiceId: "svc-1" };
    const renamed: CanvasAssistantSession = { ...baseSession, title: "窗口 A 标题", updatedAt: "2026-12-24T01:00:00.000Z" };
    const makeProject = (sessions: CanvasAssistantSession[], revision = 1): CanvasProject => ({
        id: "canvas-1", title: "画布", createdAt: "2026-12-01T00:00:00Z", updatedAt: "2026-12-01T00:00:00Z",
        nodes: [], connections: [], chatSessions: sessions, activeChatId: "s1", agentConfig: null, autoTitlePending: false,
        backgroundMode: "lines", showImageInfo: true, viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 }, agentPanel: { open: false, width: 390 }, revision,
    });
    const base = makeProject([baseSession]);
    const local = makeProject([renamed]);
    const remote = makeProject([{ ...baseSession, title: "窗口 B 标题", updatedAt: "2026-12-24T02:00:00.000Z" }], 2);

    const operations = buildCanvasOperations(base, local);
    const chatOperation = operations.find((operation) => operation.type === "set_field" && operation.field === "chatSessions");
    assert.ok(chatOperation, "重命名必须产生 chatSessions 持久化操作");
    if (chatOperation.type !== "set_field") throw new Error("expected set_field operation");
    const persistedSessions = chatOperation.value as CanvasAssistantSession[];
    assert.equal(persistedSessions[0]?.id, "s1");
    assert.equal(persistedSessions[0]?.title, "窗口 A 标题");
    if (isCodexCanvasAgentSession(persistedSessions[0])) {
        assert.equal(persistedSessions[0].codexThreadId, "thread-1");
        assert.equal(persistedSessions[0].codexServiceId, "svc-1");
    }

    // 双窗口同时改名：本地重放保留本地标题，文档合并保留持久化侧并记录冲突，会话 ID/线程保持不变。
    const localMerged = rebaseCanvasLocalEdits(base, remote, local, textMerger);
    assert.equal(localMerged.chatSessions[0]?.id, "s1");
    assert.equal(localMerged.chatSessions[0]?.title, "窗口 A 标题");
    if (isCodexCanvasAgentSession(localMerged.chatSessions[0])) assert.equal(localMerged.chatSessions[0].codexThreadId, "thread-1");
    const durable = { state: { projects: [remote] }, version: 0, storageRevision: 2, tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} } };
    const { document, conflicts } = rebaseCanvasProjects({ document: durable as never, baseProjects: [base], localProjects: [local], baseRevision: 1 });
    assert.equal(document.state.projects[0]?.chatSessions[0]?.id, "s1");
    assert.equal(document.state.projects[0]?.chatSessions[0]?.title, "窗口 B 标题");
    if (isCodexCanvasAgentSession(document.state.projects[0]?.chatSessions[0])) assert.equal(document.state.projects[0]?.chatSessions[0].codexThreadId, "thread-1");
    assert.ok(conflicts.some((conflict) => conflict.kind === "session" && conflict.id === "s1"));

    // Codex 会话无线程时删除只需平台清理，不调用归档。
    const noThread = createCodexCanvasAgentSession("codex-no-thread");
    let archiveCalls = 0;
    const noThreadResult = await cleanupRemovedSessions({
        targets: collectRemovedSessionTargets([noThread], ["codex-no-thread"], "codex"),
        projectId: "p1",
        deleteApiConversation: async () => undefined,
        archiveCodex: async () => { archiveCalls += 1; },
    });
    assert.equal(archiveCalls, 0);
    assert.deepEqual(noThreadResult.removedSessionIds, ["codex-no-thread"]);
    assert.deepEqual(noThreadResult.results[0]?.codex, { status: "skipped" });
});

test("清理台账持久化分步结果：刷新/新窗口只重试未完成步骤，成功后清除", async () => {
    const store = createMemoryLedgerStore();
    const windowA = createSessionCleanupLedger(store);
    const windowB = createSessionCleanupLedger(store);
    const codex: CanvasAssistantSession = {
        ...createCodexCanvasAgentSession("codex-ledger"), title: "Codex 台账",
        codexThreadId: "thread-ledger", codexServiceId: "svc-ledger",
    };
    const platformCalls: Array<[string, string]> = [];
    let archiveCalls = 0;
    let archiveFails = true;
    const options = {
        sessions: [codex], ids: ["codex-ledger"], mode: "codex" as const, projectId: "p-ledger",
        inFlight: new Set<string>(),
        deleteApiConversation: async (projectId: string, conversationId: string) => {
            platformCalls.push([projectId, conversationId]);
        },
        archiveCodex: async () => {
            archiveCalls += 1;
            if (archiveFails) throw new Error("本地 Codex 未连接");
        },
    };

    const first = await executeRemovedSessionCleanup({ ...options, ledger: windowA });
    assert.deepEqual(first.result.removedSessionIds, []);
    assert.equal(first.result.failures[0]?.stage, "codex_archive");
    assert.deepEqual(platformCalls, [["p-ledger", "codex-ledger"]]);
    const recorded = await windowB.list("p-ledger");
    assert.equal(recorded.length, 1);
    assert.equal(recorded[0]?.platformDeleted, true);
    assert.equal(recorded[0]?.codexArchive, "failed");
    assert.equal(recorded[0]?.failureStage, "codex_archive");
    assert.equal(recorded[0]?.codexThread?.threadId, "thread-ledger");

    // 模拟刷新/另一窗口：平台删除已完成，只重试未完成的 Codex 归档；成功后清理台账。
    archiveFails = false;
    const second = await executeRemovedSessionCleanup({ ...options, inFlight: new Set<string>(), ledger: windowB });
    assert.deepEqual(second.result.removedSessionIds, ["codex-ledger"]);
    assert.deepEqual(second.result.failures, []);
    assert.equal(platformCalls.length, 1, "平台删除成功后重试不得再次调用平台删除");
    assert.equal(archiveCalls, 2);
    assert.deepEqual(await windowA.list("p-ledger"), []);

    // 平台删除失败：记录失败阶段，重试先补平台删除再归档，两步各只成功执行一次。
    const platformFailureSession: CanvasAssistantSession = {
        ...createCodexCanvasAgentSession("codex-platform-fail"), title: "平台失败",
        codexThreadId: "thread-platform", codexServiceId: "svc-platform",
    };
    let platformAttempts = 0;
    let archiveAttempts = 0;
    const platformOptions = {
        sessions: [platformFailureSession], ids: ["codex-platform-fail"], mode: "codex" as const, projectId: "p-ledger",
        inFlight: new Set<string>(),
        deleteApiConversation: async () => {
            platformAttempts += 1;
            if (platformAttempts === 1) throw new Error("网络已断开");
        },
        archiveCodex: async () => { archiveAttempts += 1; },
    };
    const platformFailure = await executeRemovedSessionCleanup({ ...platformOptions, ledger: windowA });
    assert.equal(platformFailure.result.failures[0]?.stage, "platform_delete");
    assert.equal(archiveAttempts, 0);
    const pending = await windowB.list("p-ledger");
    assert.equal(pending.length, 1);
    assert.equal(pending[0]?.platformDeleted, false);
    assert.equal(pending[0]?.failureStage, "platform_delete");
    const recovered = await executePendingSessionCleanups({
        projectId: "p-ledger", provider: "codex", inFlight: new Set<string>(), ledger: windowB,
        deleteApiConversation: platformOptions.deleteApiConversation,
        archiveCodex: platformOptions.archiveCodex,
    });
    assert.equal(recovered.attempted, true);
    assert.deepEqual(recovered.result.removedSessionIds, ["codex-platform-fail"]);
    assert.equal(platformAttempts, 2);
    assert.equal(archiveAttempts, 1);
    assert.deepEqual(await windowA.list("p-ledger"), []);
});

test("未完成台账按模式恢复：只处理当前模式条目，完成后清除且不重复已成功步骤", async () => {
    const store = createMemoryLedgerStore();
    const ledger = createSessionCleanupLedger(store);
    const apiSession = { ...createApiCanvasAgentSession("api-pending"), title: "API 待清理" };
    const codexSession = { ...createCodexCanvasAgentSession("codex-pending"), title: "Codex 待清理", codexThreadId: "thread-pending" };
    const inFlight = new Set<string>();
    let failApi = true;
    await executeRemovedSessionCleanup({
        sessions: [apiSession], ids: ["api-pending"], mode: "api", projectId: "p-pending", inFlight, ledger,
        deleteApiConversation: async () => { if (failApi) throw new Error("断线"); },
        archiveCodex: async () => undefined,
    });
    await executeRemovedSessionCleanup({
        sessions: [codexSession], ids: ["codex-pending"], mode: "codex", projectId: "p-pending", inFlight, ledger,
        deleteApiConversation: async () => { throw new Error("断线"); },
        archiveCodex: async () => undefined,
    });
    assert.equal((await ledger.list("p-pending")).length, 2);

    const apiPlatformCalls: string[] = [];
    failApi = false;
    const apiResume = await executePendingSessionCleanups({
        projectId: "p-pending", provider: "api", inFlight, ledger,
        deleteApiConversation: async (_projectId, conversationId) => { apiPlatformCalls.push(conversationId); },
        archiveCodex: async () => undefined,
    });
    assert.deepEqual(apiPlatformCalls, ["api-pending"]);
    assert.deepEqual(apiResume.result.removedSessionIds, ["api-pending"]);
    const remaining = await ledger.list("p-pending");
    assert.deepEqual(remaining.map((entry) => entry.sessionId), ["codex-pending"]);
    assert.equal(remaining[0]?.failureStage, "platform_delete");

    // 再次恢复同一条目时按台账补齐，成功后台账为空；重复恢复不再调用远端。
    let codexPlatformCalls = 0;
    const codexArchiveCalls: string[] = [];
    const codexResume = await executePendingSessionCleanups({
        projectId: "p-pending", provider: "codex", inFlight, ledger,
        deleteApiConversation: async () => { codexPlatformCalls += 1; },
        archiveCodex: async (threadId) => { codexArchiveCalls.push(threadId); },
    });
    assert.deepEqual(codexResume.result.removedSessionIds, ["codex-pending"]);
    assert.equal(codexPlatformCalls, 1);
    assert.deepEqual(codexArchiveCalls, ["thread-pending"]);
    assert.deepEqual(await ledger.list("p-pending"), []);
    const again = await executePendingSessionCleanups({
        projectId: "p-pending", provider: "codex", inFlight, ledger,
        deleteApiConversation: async () => { codexPlatformCalls += 1; },
        archiveCodex: async () => undefined,
    });
    assert.equal(again.attempted, false);
    assert.equal(codexPlatformCalls, 1);
});

test("删除并重置会话始终生成全新唯一 UUID，不复用旧 conversationId", () => {
    const api1 = createApiCanvasAgentSession();
    const api2 = createApiCanvasAgentSession();
    const codex1 = createCodexCanvasAgentSession();
    const next = nextSessionsAfterRemoval([api1], api1.id, "api", [api1.id], () => createApiCanvasAgentSession());
    assert.notEqual(api1.id, api2.id);
    assert.notEqual(api1.id, codex1.id);
    assert.notEqual(next.activeSessionId, api1.id);
    assert.match(next.activeSessionId, /^[0-9a-f-]{36}$/i);
});

test("会话运行状态覆盖消息状态、API runId 与当前执行标记", () => {
    const api = createApiCanvasAgentSession("api-run");
    assert.equal(isSessionRunning(api, null, false), false);
    assert.equal(isSessionRunning({ ...api, runId: "run-1" }, null, false), true);
    assert.equal(isSessionRunning(api, "api-run", true), true);
    const codex = { ...createCodexCanvasAgentSession("codex-run"), messages: [{ id: "m", role: "assistant" as const, text: "", status: "thinking" as const }] };
    assert.equal(isSessionRunning(codex, null, false), true);
});

test("API 会话只读取新版双范围用量，丢弃旧本地 contextUsage 且保留消息", () => {
    const old = normalizeAssistantSessions([{
        id: "legacy-usage", provider: "api", uiSchema: 2, title: "旧用量",
        messages: [{ id: "m1", role: "user", text: "保留消息" }],
        contextUsage: { tokens: 1200, contextWindow: 128000 },
        lastEventSeq: 4,
        createdAt: "2026-01-01T00:00:00.000Z", updatedAt: "2026-01-01T00:00:00.000Z",
    }]);
    assert.equal(old.length, 1);
    if (isApiCanvasAgentSession(old[0])) {
        assert.equal(old[0].messages[0]?.text, "保留消息");
        assert.equal("contextUsage" in old[0], false);
    }
    const current = normalizeAssistantSessions([{
        id: "current-usage", provider: "api", uiSchema: 2, title: "新用量", messages: [],
        contextUsage: {
            modelInput: { sequence: 12, payload: { schemaVersion: 1, scope: "model_input", state: "available", source: "provider_input", step: 1, attempt: 1, tokens: 500, breakdown: [{ key: "tools", tokens: 500 }] } },
            session: { sequence: 13, payload: { schemaVersion: 1, scope: "session", state: "invalidated", reason: "compacted" } },
        },
        createdAt: "2026-01-01T00:00:00.000Z", updatedAt: "2026-01-01T00:00:00.000Z",
    }]);
    if (isApiCanvasAgentSession(current[0])) {
        assert.equal(current[0].contextUsage?.modelInput?.sequence, 12);
        assert.equal(current[0].contextUsage?.session?.payload.state, "invalidated");
    }
    const stored = projectSessionForStorage({ ...createApiCanvasAgentSession("s2"), contextUsage: current[0] && isApiCanvasAgentSession(current[0]) ? current[0].contextUsage : undefined });
    if (isApiCanvasAgentSession(stored)) assert.equal(stored.contextUsage?.modelInput?.sequence, 12);
});

test("API 会话落盘与恢复按助手消息 ID 保留最小重试快照并剔除未知字段", () => {
    const retry = {
        prompt: "生成海报",
        references: [{ id: "n1", type: "image", title: "主图", label: "主图", dataUrl: "data:image/png;base64,secret" }],
        selectedNodeIds: ["n1"],
        skills: [{ id: "s1", source: "system" as const, name: "海报" }],
        skillsSelected: true,
        textModel: "text-1",
        textChannelId: "ch-1",
        media: { image: { modelKey: "image-1", size: "1024x1024" }, video: { modelKey: "video-1", seconds: 5 }, audio: {} },
        maxCredits: 20,
        leakedToken: "should-not-persist",
    };
    const session: CanvasAssistantSession = {
        ...createApiCanvasAgentSession("s1"),
        messages: [{ id: "a1", role: "assistant", text: "失败", runId: "run-1" }],
        retryContexts: {
            a1: retry as never,
            missing: retry as never,
            broken: { prompt: 123 } as never,
        },
    };
    const stored = projectSessionForStorage(session);
    assert.equal(stored.provider, "api");
    if (!isApiCanvasAgentSession(stored)) throw new Error("expected api session");
    const saved = stored.retryContexts?.a1;
    assert.ok(saved);
    assert.equal(saved.prompt, "生成海报");
    assert.equal("leakedToken" in saved, false);
    assert.equal("dataUrl" in (saved.references[0] || {}), false);
    assert.deepEqual(saved.media.video, { modelKey: "video-1", seconds: 5 });

    const restored = normalizeAssistantSessions([stored]);
    assert.equal(restored.length, 1);
    if (isApiCanvasAgentSession(restored[0])) {
        assert.deepEqual(Object.keys(restored[0].retryContexts || {}), ["a1"]);
        assert.equal(restored[0].retryContexts?.a1?.prompt, "生成海报");
        assert.equal(restored[0].retryContexts?.a1?.references[0]?.id, "n1");
    }
});
