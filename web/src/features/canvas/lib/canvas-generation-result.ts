import type { CanvasNodeData, CanvasNodeMetadata } from "@/shared/types/canvas";

const completedTaskObservationKeys = [
    "status",
    "errorDetails",
    "progress",
    "startedAt",
    "durationMs",
    "generationFailure",
] as const satisfies readonly (keyof CanvasNodeMetadata)[];

export function completedGenerationObservationBase(baseNodes: CanvasNodeData[], resultNodes: CanvasNodeData[], durableNodes: CanvasNodeData[], taskId: string, effectKey: string): CanvasNodeData[] {
    const results = new Map(resultNodes.map((node) => [node.id, node]));
    const durable = new Map(durableNodes.map((node) => [node.id, node]));
    return baseNodes.map((base) => {
        const result = results.get(base.id);
        const saved = durable.get(base.id);
        if (!saved || base.metadata?.taskId !== taskId || result?.metadata?.taskId !== taskId || result.metadata.status !== "success" || !result.metadata.generationEffectKeys?.includes(effectKey)) return base;
        if (saved.metadata?.taskId && saved.metadata.taskId !== taskId) throw new Error("节点已绑定其他生成任务，旧任务结果不能覆盖当前节点");
        const metadata = { ...base.metadata };
        for (const key of completedTaskObservationKeys) {
            if (Object.prototype.hasOwnProperty.call(saved.metadata || {}, key)) Object.assign(metadata, { [key]: saved.metadata?.[key] });
            else delete metadata[key];
        }
        return { ...base, metadata };
    });
}

/** 异步阶段只准备结果；提交时按节点身份合并，绝不能用旧文档覆盖当前文档。 */
export function commitCanvasGenerationResult(current: CanvasNodeData[], before: CanvasNodeData, result: CanvasNodeData, taskId: string, additionalNodes: CanvasNodeData[] = []): CanvasNodeData[] {
    const live = current.find((node) => node.id === before.id);
    if (!live) throw new Error("生成结果对应节点已删除，结果仍保留在任务中心");
    if (live.metadata?.locked) throw new Error("生成结果对应节点已锁定，结果仍保留在任务中心");
    if (result.id !== before.id || (live.metadata?.taskId && live.metadata.taskId !== taskId) || (before.metadata?.taskId && !live.metadata?.taskId)) {
        throw new Error("节点已绑定其他生成任务，旧任务结果不能覆盖当前节点");
    }
    const metadata: CanvasNodeMetadata = { ...live.metadata };
    for (const key of new Set([...Object.keys(before.metadata || {}), ...Object.keys(result.metadata || {})]) as Set<keyof CanvasNodeMetadata>) {
        if (key === "manualTitle" || JSON.stringify(before.metadata?.[key]) === JSON.stringify(result.metadata?.[key])) continue;
        Object.assign(metadata, { [key]: result.metadata?.[key] });
    }
    const geometryChanged = live.width !== before.width || live.height !== before.height || live.metadata?.freeResize;
    const moved = live.position.x !== before.position.x || live.position.y !== before.position.y;
    const merged: CanvasNodeData = {
        ...live,
        type: result.type === before.type ? live.type : result.type,
        title: live.metadata?.manualTitle || live.title !== before.title ? live.title : result.title,
        width: geometryChanged ? live.width : result.width,
        height: geometryChanged ? live.height : result.height,
        position: moved || geometryChanged ? live.position : result.position,
        metadata,
    };
    const additionalById = new Map(additionalNodes.map((node) => [node.id, node]));
    const committed = current.map((node) => {
        if (node.id === merged.id) return merged;
        const refreshed = additionalById.get(node.id);
        if (!refreshed) return node;
        return {
            ...refreshed,
            title: node.title,
            metadata: { ...refreshed.metadata, manualTitle: node.metadata?.manualTitle },
            position: node.position,
            width: node.metadata?.freeResize ? node.width : refreshed.width,
            height: node.metadata?.freeResize ? node.height : refreshed.height,
        };
    });
    const existingIds = new Set(current.map((node) => node.id));
    return [
        ...committed,
        ...additionalNodes.filter((node) => !existingIds.has(node.id)).map((node) => ({ ...node, position: { x: node.position.x + merged.position.x - result.position.x, y: node.position.y + merged.position.y - result.position.y } })),
    ];
}
