import assert from "node:assert/strict";
import { test } from "vitest";

import {
    cleanupRemovedSessions,
    collectRemovedSessionTargets,
    createApiCanvasAgentSession,
    executePendingSessionCleanups,
    executeRemovedSessionCleanup,
    isApiCanvasAgentSession,
    isSessionRunning,
    nextSessionsAfterRemoval,
    normalizeAssistantSessions,
    persistSessionRename,
    projectSessionForStorage,
    validateSessionTitle,
} from "./canvas-agent-session";
import { createSessionCleanupLedger } from "./canvas-agent-session-cleanup-ledger";
import type { CanvasAssistantSession, CanvasProject } from "@/shared/types/canvas";

function createMemoryLedgerStore() {
    const data = new Map<string, unknown>();
    return {
        data,
        getItem: async <T>(key: string) => (data.has(key) ? (data.get(key) as T) : null),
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

test("刷新恢复只还原成功助手的有效建议，不把建议写入正文", () => {
    const session = createApiCanvasAgentSession("api");
    const stored = projectSessionForStorage({
        ...session,
        messages: [
            { id: "u", role: "user", text: "问题", status: "success", suggestions: ["无效的建议"] },
            { id: "e", role: "assistant", text: "失败", status: "error", suggestions: ["无效的建议"] },
            { id: "a", role: "assistant", text: "正文", status: "success", suggestions: ["太短", "建议下一步", "建议下一步"] },
        ],
    });
    const [restored] = normalizeAssistantSessions(JSON.parse(JSON.stringify([stored])));
    assert.deepEqual(
        restored?.messages.map(({ text, suggestions }) => [text, suggestions]),
        [
            ["问题", undefined],
            ["失败", undefined],
            ["正文", ["建议下一步"]],
        ],
    );
});

test("拒绝旧协议与旧本地双轨会话并仅保留当前 uiSchema=3 API 会话", () => {
    const normalized = normalizeAssistantSessions([
        createApiCanvasAgentSession("current"),
        {
            id: "legacy-api",
            provider: "api",
            title: "旧对话",
            messages: [{ id: "m1", role: "user", text: "你好" }],
            agentState: { phase: "script" },
            protocolMessages: [{ role: "user", content: "旧协议" }],
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:00:00.000Z",
        },
        {
            id: "legacy-codex",
            provider: "codex",
            title: "旧外部会话",
            messages: [],
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:00:00.000Z",
        },
    ]);
    assert.equal(normalized.length, 1);
    const api = normalized[0]!;
    assert.equal(api.id, "current");
    assert.equal(api.provider, "api");
    assert.equal(isApiCanvasAgentSession(api), true);
    assert.equal(api.lastEventSeq, 0);
});

test("API 会话落盘投影保留 runId/lastEventSeq 与思考深度", () => {
    const session = { ...createApiCanvasAgentSession("s1"), runId: "run-1", lastEventSeq: 12, thinkingLevel: "high" };
    const stored = projectSessionForStorage(session);
    assert.equal(stored.provider, "api");
    assert.equal(stored.runId, "run-1");
    assert.equal(stored.lastEventSeq, 12);
    assert.equal(stored.thinkingLevel, "high");
});

test("删除目标仅包含明确传入的已存在会话，并记录平台清理结果", async () => {
    const api = { ...createApiCanvasAgentSession("api-1"), title: "API 会话" };
    const apiKeep = createApiCanvasAgentSession("api-keep");
    const sessions: CanvasAssistantSession[] = [api, apiKeep];

    const targets = collectRemovedSessionTargets(sessions, ["api-1", "missing"]);
    assert.deepEqual(targets.sessionIds, ["api-1"]);
    assert.deepEqual(targets.targets, [{ sessionId: "api-1", provider: "api", title: "API 会话" }]);

    const deleted: Array<[string, string]> = [];
    const apiResult = await cleanupRemovedSessions({
        targets,
        projectId: "p1",
        deleteApiConversation: async (projectId, conversationId) => {
            deleted.push([projectId, conversationId]);
        },
    });
    assert.deepEqual(deleted, [["p1", "api-1"]]);
    assert.deepEqual(apiResult.removedSessionIds, ["api-1"]);
    assert.deepEqual(apiResult.failures, []);
    assert.equal(apiResult.results[0]?.platform.status, "deleted");
});

test("批量三条中一条失败只移除成功项，失败项保留并可幂等重试", async () => {
    const sessions = ["a", "b", "c"].map((id) => ({
        ...createApiCanvasAgentSession(id),
        title: `会话 ${id}`,
        messages: [{ id: `m-${id}`, role: "user" as const, text: id }],
    }));
    const calls: string[] = [];
    const inFlight = new Set<string>();
    const ledger = createMemoryCleanupLedger();
    const options = {
        sessions,
        ids: ["a", "b", "c"],
        projectId: "p1",
        inFlight,
        ledger,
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
    const afterPartial = nextSessionsAfterRemoval(sessions, "a", first.result.removedSessionIds, () => createApiCanvasAgentSession("blank"));
    assert.deepEqual(afterPartial.sessions.map((session) => session.id), ["b"]);
    assert.equal(afterPartial.activeSessionId, "b");
    assert.equal(inFlight.size, 0);

    const retry = await executeRemovedSessionCleanup({
        ...options,
        sessions: afterPartial.sessions,
        ids: ["b"],
        deleteApiConversation: async (_projectId, conversationId) => {
            calls.push(conversationId);
        },
    });
    assert.deepEqual(retry.result.removedSessionIds, ["b"]);
    assert.deepEqual(retry.result.failures, []);
    assert.deepEqual(calls, ["a", "b", "c", "b"]);
    const afterRetry = nextSessionsAfterRemoval(afterPartial.sessions, afterPartial.activeSessionId, retry.result.removedSessionIds, () =>
        createApiCanvasAgentSession("blank"),
    );
    assert.deepEqual(afterRetry.sessions.map((session) => session.id), ["blank"]);
    assert.equal(afterRetry.activeSessionId, "blank");
});

test("重复点击与在途清理去重；台账持久化未完成清理供刷新恢复", async () => {
    const store = createMemoryLedgerStore();
    const windowA = createSessionCleanupLedger(store);
    const windowB = createSessionCleanupLedger(store);
    const sessions = ["a", "b"].map((id) => createApiCanvasAgentSession(id));
    const inFlight = new Set<string>(["a"]);
    let deleteCalls = 0;

    const skipped = await executeRemovedSessionCleanup({
        sessions,
        ids: ["a"],
        projectId: "p1",
        inFlight,
        ledger: windowA,
        deleteApiConversation: async () => {
            deleteCalls += 1;
        },
    });
    assert.equal(skipped.attempted, false);
    assert.equal(deleteCalls, 0);
    inFlight.clear();

    const failed = await executeRemovedSessionCleanup({
        sessions,
        ids: ["b"],
        projectId: "p1",
        inFlight,
        ledger: windowA,
        deleteApiConversation: async () => {
            throw new Error("网络断开");
        },
    });
    assert.equal(failed.result.failures[0]?.stage, "platform_delete");
    assert.equal((await windowB.list("p1")).length, 1);

    const recovered = await executePendingSessionCleanups({
        projectId: "p1",
        inFlight: new Set(),
        ledger: windowB,
        deleteApiConversation: async () => {
            deleteCalls += 1;
        },
    });
    assert.equal(recovered.attempted, true);
    assert.deepEqual(recovered.result.removedSessionIds, ["b"]);
    assert.equal(deleteCalls, 1);
    assert.deepEqual(await windowA.list("p1"), []);
});

test("会话重命名校验空白、保存失败回滚并支持双窗口三路合并保留同一会话 ID", async () => {
    assert.deepEqual(validateSessionTitle("  新标题  "), { ok: true, title: "新标题" });
    assert.equal(validateSessionTitle("   ").ok, false);
    await assert.rejects(
        () => persistSessionRename({ title: "  ", currentTitle: "旧", applyTitle: () => undefined, persist: async () => undefined }),
        /不能为空/,
    );

    const rolledBack: string[] = [];
    await assert.rejects(
        () =>
            persistSessionRename({
                title: "新标题",
                currentTitle: "旧标题",
                applyTitle: (title) => rolledBack.push(title),
                persist: async () => {
                    throw new Error("本地存储失败");
                },
            }),
        /会话标题保存失败：本地存储失败/,
    );
    assert.deepEqual(rolledBack, ["新标题", "旧标题"]);

    const { buildCanvasOperations } = await import("@/features/canvas/lib/canvas-operations");
    const { loadCanvasTextMerger, rebaseCanvasLocalEdits, rebaseCanvasProjects } = await import("@/features/canvas/lib/merge");
    const textMerger = await loadCanvasTextMerger();
    const baseSession: CanvasAssistantSession = { ...createApiCanvasAgentSession("s1"), title: "旧标题" };
    const renamed: CanvasAssistantSession = { ...baseSession, title: "窗口 A 标题", updatedAt: "2026-12-24T01:00:00.000Z" };
    const makeProject = (chatSessions: CanvasAssistantSession[], revision = 1): CanvasProject => ({
        id: "canvas-1",
        title: "画布",
        createdAt: "2026-12-01T00:00:00Z",
        updatedAt: "2026-12-01T00:00:00Z",
        nodes: [],
        connections: [],
        chatSessions,
        activeChatId: "s1",
        agentConfig: null,
        autoTitlePending: false,
        backgroundMode: "lines",
        showImageInfo: true,
        viewport: { x: 0, y: 0, k: 1 },
        sidePanel: { open: false, width: 280 },
        agentPanel: { open: false, width: 390 },
        revision,
    });
    const base = makeProject([baseSession]);
    const local = makeProject([renamed]);
    const remote = makeProject([{ ...baseSession, title: "窗口 B 标题", updatedAt: "2026-12-24T02:00:00.000Z" }], 2);

    const operations = buildCanvasOperations(base, local);
    assert.ok(operations.some((op) => op.type === "set_field" && op.field === "chatSessions"));
    const localMerged = rebaseCanvasLocalEdits(base, remote, local, textMerger);
    assert.equal(localMerged.chatSessions[0]?.id, "s1");
    assert.equal(localMerged.chatSessions[0]?.title, "窗口 A 标题");
    const durable = {
        state: { projects: [remote] },
        version: 0,
        storageRevision: 2,
        tombstones: { projects: {}, nodes: {}, connections: {}, sessions: {}, messages: {} },
    };
    const { document, conflicts } = rebaseCanvasProjects({
        document: durable as never,
        baseProjects: [base],
        localProjects: [local],
        baseRevision: 1,
    });
    assert.equal(document.state.projects[0]?.chatSessions[0]?.id, "s1");
    assert.equal(document.state.projects[0]?.chatSessions[0]?.title, "窗口 B 标题");
    assert.ok(conflicts.some((conflict) => conflict.kind === "session" && conflict.id === "s1"));
});

test("删除并重置会话始终生成全新唯一 UUID，运行状态覆盖消息状态与 runId", () => {
    const api1 = createApiCanvasAgentSession();
    const api2 = createApiCanvasAgentSession();
    const next = nextSessionsAfterRemoval([api1], api1.id, [api1.id], () => createApiCanvasAgentSession());
    assert.notEqual(api1.id, api2.id);
    assert.notEqual(next.activeSessionId, api1.id);
    assert.match(next.activeSessionId, /^[0-9a-f-]{36}$/i);

    assert.equal(isSessionRunning(api1, null, false), false);
    assert.equal(isSessionRunning({ ...api1, runId: "run-1" }, null, false), true);
    assert.equal(isSessionRunning(api1, api1.id, true), true);
});

test("API 会话只读取新版双范围用量，并按助手消息 ID 保留最小脱敏重试快照", () => {
    const old = normalizeAssistantSessions([
        {
            id: "legacy-usage",
            provider: "api",
            uiSchema: 3,
            title: "旧用量",
            messages: [{ id: "m1", role: "user", text: "保留消息" }],
            contextUsage: { tokens: 1200, contextWindow: 128000 },
            lastEventSeq: 4,
            createdAt: "2026-01-01T00:00:00.000Z",
            updatedAt: "2026-01-01T00:00:00.000Z",
        },
    ]);
    assert.equal(old.length, 1);
    assert.equal(old[0]?.messages[0]?.text, "保留消息");
    assert.equal("contextUsage" in old[0]!, false);

    const retry = {
        prompt: "生成海报",
        references: [{ id: "n1", type: "image", title: "主图", label: "主图", dataUrl: "data:image/png;base64,secret" }],
        selectedNodeIds: ["n1"],
        pinnedSkillIds: ["s1"],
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
    const saved = stored.retryContexts?.a1;
    assert.ok(saved);
    assert.equal(saved.prompt, "生成海报");
    assert.equal("leakedToken" in saved, false);
    assert.equal("dataUrl" in (saved.references[0] || {}), false);

    const restored = normalizeAssistantSessions([stored]);
    assert.deepEqual(Object.keys(restored[0]?.retryContexts || {}), ["a1"]);
});
