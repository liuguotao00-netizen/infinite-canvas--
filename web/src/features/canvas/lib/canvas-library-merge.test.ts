import assert from "node:assert/strict";
import { test } from "vitest";

import type { CanvasProject } from "@/shared/types/canvas";
import type { CanvasLibrarySummary } from "@/shared/api/user-data";
import { filterAndSortPendingCanvas, mergeCanvasLibraryProjects, summarizeCanvasProject } from "./canvas-library-merge";

function project(partial: Partial<CanvasProject> & Pick<CanvasProject, "id" | "title" | "updatedAt">): CanvasProject {
    return {
        createdAt: "2026-12-18T00:00:00Z",
        nodes: [],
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
        ...partial,
    };
}

function remote(id: string, title: string, updatedAt: string): CanvasLibrarySummary {
    return { id, title, createdAt: updatedAt, updatedAt, nodeCount: 1, previewNodes: [] };
}

test("待同步画布经同一关键词/排序过滤后合并，服务端已有 ID 不重复", () => {
    const remoteProjects = [remote("server-1", "服务器画布", "2026-12-20T00:00:00Z")];
    const pending = [
        project({ id: "local-a", title: "Alpha 本地", updatedAt: "2026-12-19T00:00:00Z", nodes: [{ id: "n1", type: "text" as never, title: "t", position: { x: 0, y: 0 }, width: 10, height: 10 }] }),
        project({ id: "local-b", title: "Beta 本地", updatedAt: "2026-12-21T00:00:00Z" }),
        project({ id: "server-1", title: "重复", updatedAt: "2026-12-21T00:00:00Z" }),
    ];

    const all = mergeCanvasLibraryProjects(remoteProjects, pending, { sort: "updated" });
    assert.deepEqual(all.projects.map((item) => item.id), ["local-b", "local-a", "server-1"]);
    assert.equal(all.pendingIds.has("local-b"), true);
    assert.equal(all.pendingIds.has("server-1"), false);

    // 搜索只影响待同步项，服务端分页保持原样，且不同关键词不追加无关本地项。
    const filtered = mergeCanvasLibraryProjects(remoteProjects, pending, { query: "alpha", sort: "name" });
    assert.deepEqual(filtered.projects.map((item) => item.id), ["local-a", "server-1"]);
    const none = mergeCanvasLibraryProjects(remoteProjects, pending, { query: "不匹配", sort: "updated" });
    assert.deepEqual(none.projects.map((item) => item.id), ["server-1"]);

    const excluded = mergeCanvasLibraryProjects(remoteProjects, pending, { excludedIds: ["local-a"] });
    assert.equal(excluded.projects.some((item) => item.id === "local-a"), false);

    const byNodes = filterAndSortPendingCanvas([summarizeCanvasProject(pending[0]), summarizeCanvasProject(pending[1])], { sort: "nodes" });
    assert.deepEqual(byNodes.map((item) => item.id), ["local-a", "local-b"]);
});
