import type { CanvasProject, CanvasSelectionStrategy } from "@/shared/types/canvas";
import { applyCanvasSelectionStrategy, getCanvasHiddenNodeIds } from "../lib/canvas-selection";
import type { CanvasDocumentCommitOptions, CanvasDocumentCommitResult, CanvasDocumentPatch } from "../services/canvas-document-commands";

/** 只接收当前项目的同步读写端口；文档绑定、变更发布和持久化仍由既有提交器负责。 */
export type EditorDocument = {
    read(): CanvasProject | undefined;
    commit(patch: CanvasDocumentPatch, options: CanvasDocumentCommitOptions): CanvasDocumentCommitResult | null;
};

/** 选区属于瞬时 UI，写入后必须可立即读取，不能等待下一次渲染。 */
export type EditorSelection = {
    read(): ReadonlySet<string>;
    write(ids: Set<string>): void;
};

/** 按框选相同权威单源排除所有隐藏节点（折叠批次与折叠分组子节点），同时清除远端删除留下的悬空 ID。 */
export function selectNodes(project: CanvasProject, selection: EditorSelection, ids: Iterable<string> | "all", strategy: CanvasSelectionStrategy) {
    const validIds = new Set(project.nodes.map((node) => node.id));
    const hiddenIds = getCanvasHiddenNodeIds(project.nodes);
    const hits = new Set(ids === "all" ? validIds : ids);
    const next = applyCanvasSelectionStrategy(selection.read(), hits, strategy);
    for (const id of next) {
        if (!validIds.has(id) || hiddenIds.has(id)) next.delete(id);
    }
    selection.write(next);
}
