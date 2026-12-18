import { canvasNodeToAsset } from "@/lib/canvas/canvas-node-asset";
import { getAssetStoreBridge, getCanvasStoreBridge } from "@/services/store-bridge";

export function repairMissingCanvasAssets(projectId: string) {
    const canvas = getCanvasStoreBridge();
    const assetsBridge = getAssetStoreBridge();
    const project = canvas.getProjects().find((item) => item.id === projectId);
    if (!project) return 0;
    const assets = assetsBridge.getAssets();
    const known = new Set(assets.map((asset) => asset.id));
    const nextNodes = project.nodes.map((node) => {
        if (node.metadata?.assetId && known.has(node.metadata.assetId)) return node;
        const draft = canvasNodeToAsset(node, { canvasId: projectId, source: "canvas-manual" });
        if (!draft) return node;
        const existing = assets.find((asset) => "storageKey" in asset.data && asset.data.storageKey && asset.data.storageKey === node.metadata?.storageKey);
        if (existing) return { ...node, metadata: { ...node.metadata, assetId: existing.id } };
        return node;
    });
    if (nextNodes.some((node, index) => node !== project.nodes[index])) {
        canvas.updateProjects((projects) => projects.map((item) => (item.id === projectId ? { ...item, nodes: nextNodes } : item)));
        return nextNodes.filter((node, index) => node !== project.nodes[index]).length;
    }
    return 0;
}
