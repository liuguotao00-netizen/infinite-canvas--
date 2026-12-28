import { canvasTextHistoryGroupKey, isAuthorInputOrigin, isLocalAuthorOrigin, type CanvasDocumentChange } from "../lib/canvas-change-origin";
import { applyCanvasHistoryPatch, createCanvasHistoryPatch, createIncrementalCanvasHistory, type CanvasHistoryPatch } from "../lib/canvas-history";
import type { EditorDocument } from "./document";

export type EditorHistoryPorts = {
    activeTasks(): ReadonlySet<string>;
    input(nodeId: string): void;
    paused(): boolean;
    changed(snapshot: { past: CanvasHistoryPatch[]; future: CanvasHistoryPatch[] }): void;
    conflict(message: string): void;
};

const authorFields = ["title", "metadata.content", "metadata.prompt", "metadata.composerContent", "metadata.generationSpec.prompt", "metadata.richText"];

/** 每项目一个增量栈。记录订阅由宿主按挂载生命周期连接，回放失败不移动指针。 */
export function createEditorHistory(projectId: string, document: EditorDocument, ports: EditorHistoryPorts) {
    const stack = createIncrementalCanvasHistory();
    const notify = () => ports.changed(stack.snapshot());
    let applying = false;

    function record(change: CanvasDocumentChange) {
        if (change.projectId !== projectId || !document.read()) return;
        if (change.origin.kind === "restore") {
            stack.reset();
            notify();
            return;
        }
        const { origin } = change;
        if (origin.kind === "preview" || applying || ports.paused()) return;
        if (!isLocalAuthorOrigin(origin)) {
            if (change.changedPaths.nodeIds.length) stack.sealGroup();
            return;
        }
        const groupKey = canvasTextHistoryGroupKey(origin);
        const patch = createCanvasHistoryPatch(change.before, change.after, {
            groupKey,
            label: isAuthorInputOrigin(origin) ? `input:${origin.field}` : origin.label ?? origin.entry ?? "local",
        });
        if (stack.push(patch, groupKey ? { mergeGroupKey: groupKey } : {})) notify();
    }

    function apply(direction: "undo" | "redo") {
        const pending = direction === "undo" ? stack.peekUndo() : stack.peekRedo();
        const current = document.read();
        if (!pending || !current || applying || ports.paused()) return false;
        stack.sealGroup();
        const result = applyCanvasHistoryPatch(current, pending, direction, { activeTaskNodeIds: ports.activeTasks() });
        if (!result.ok) {
            ports.conflict(`${result.conflict}，已保留历史记录`);
            return false;
        }
        applying = true;
        try {
            // 只有实际回放作者文本字段才续租，结构变更和媒体结果无需作者租约。
            for (const change of pending.nodes) {
                if (change.fields?.some(({ path }) => authorFields.some((field) => path === field || path.startsWith(`${field}.`)))) ports.input(change.id);
            }
            const { nodes, connections, backgroundMode, connectionStyle, showImageInfo } = result.project;
            const committed = document.commit({ nodes, connections, backgroundMode, connectionStyle, showImageInfo }, {
                origin: { kind: "history", direction, nodeIds: pending.nodes.map((change) => change.id) },
            });
            if (!committed) return false;
            if (direction === "undo") stack.commitUndo();
            else stack.commitRedo();
            notify();
            return true;
        } finally {
            applying = false;
        }
    }

    return { record, apply, sealGroup: stack.sealGroup, canUndo: stack.canUndo, canRedo: stack.canRedo };
}
