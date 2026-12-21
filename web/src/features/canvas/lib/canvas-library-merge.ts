import type { CanvasLibrarySummary } from "@/shared/api/user-data";
import type { CanvasProject } from "@/shared/types/canvas";

type CanvasLibrarySort = "updated" | "name" | "nodes";

/** 将本地画布投影为列表摘要（仅用于待同步项）。 */
export function summarizeCanvasProject(project: CanvasProject): CanvasLibrarySummary {
    return {
        id: project.id,
        title: project.title,
        revision: project.revision,
        createdAt: project.createdAt,
        updatedAt: project.updatedAt,
        nodeCount: project.nodes.length,
        previewNodes: project.nodes.slice(0, 4),
    };
}

/** 本地待同步画布按与服务端一致的关键词/排序规则过滤，不被无条件追加到列表。 */
export function filterAndSortPendingCanvas(
    summaries: CanvasLibrarySummary[],
    options: { query?: string; sort?: CanvasLibrarySort },
): CanvasLibrarySummary[] {
    const query = (options.query || "").trim().toLowerCase();
    const filtered = query ? summaries.filter((item) => item.title.toLowerCase().includes(query)) : [...summaries];
    const sort = options.sort || "updated";
    filtered.sort((left, right) => {
        if (sort === "name") return left.title.localeCompare(right.title, "zh-CN");
        if (sort === "nodes") return right.nodeCount - left.nodeCount || Date.parse(right.updatedAt || "") - Date.parse(left.updatedAt || "");
        return Date.parse(right.updatedAt || "") - Date.parse(left.updatedAt || "");
    });
    return filtered;
}

/** 合并服务端当前分页与本地待同步画布：服务端已有 ID 不重复追加，pending 项经过同一筛选/排序。 */
export function mergeCanvasLibraryProjects(
    remoteProjects: CanvasLibrarySummary[],
    pendingProjects: CanvasProject[],
    options: { query?: string; sort?: CanvasLibrarySort; excludedIds?: Iterable<string> },
): { projects: CanvasLibrarySummary[]; pendingIds: Set<string> } {
    const excluded = new Set(options.excludedIds || []);
    const remoteIds = new Set(remoteProjects.map((project) => project.id));
    const pendingSummaries = pendingProjects
        .filter((project) => !excluded.has(project.id) && !remoteIds.has(project.id))
        .map(summarizeCanvasProject);
    const pending = filterAndSortPendingCanvas(pendingSummaries, options);
    const pendingIds = new Set(pending.map((project) => project.id));
    return {
        projects: [...pending, ...remoteProjects.filter((project) => !excluded.has(project.id))],
        pendingIds,
    };
}
