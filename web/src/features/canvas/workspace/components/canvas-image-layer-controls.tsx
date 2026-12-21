"use client";

import { Popover } from "antd";
import { ArrowDown, ArrowUp, Eye, EyeOff, Layers3 } from "lucide-react";

import type { CanvasNodeData } from "@/shared/types/canvas";

export function CanvasImageLayerControls({
    node,
    onChange,
}: {
    node: CanvasNodeData;
    onChange: (patch: Partial<CanvasNodeData["metadata"]>) => void;
}) {
    const group = node.metadata?.imageLayerGroup;
    if (!group?.layers?.length) return null;
    const change = (layerNodeId: string, direction?: number) => {
        const layers = group.layers.map((layer) => ({ ...layer }));
        const index = layers.findIndex((layer) => layer.nodeId === layerNodeId);
        if (index < 0) return;
        if (direction === undefined) layers[index].visible = !layers[index].visible;
        else {
            const target = index + direction;
            if (target < 0 || target >= layers.length) return;
            [layers[index], layers[target]] = [layers[target], layers[index]];
        }
        onChange({ imageLayerGroup: { ...group, layers, compositeStatus: "updating", compositeError: undefined } });
    };
    return (
        <Popover
            trigger="click"
            content={
                <div className="w-64 space-y-2" data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()}>
                    <div className="text-sm font-medium">图层顺序</div>
                    <div className="max-h-64 space-y-1 overflow-y-auto">
                        {[...group.layers].reverse().map((layer, reverseIndex) => {
                            const index = group.layers.length - 1 - reverseIndex;
                            return (
                                <div key={layer.nodeId} className="flex items-center gap-1 rounded px-1 py-1">
                                    <button type="button" className="p-1" onClick={() => change(layer.nodeId)}>
                                        {layer.visible ? <Eye className="size-4" /> : <EyeOff className="size-4" />}
                                    </button>
                                    <span className="flex-1 text-xs">图层 {index + 1}</span>
                                    <button type="button" disabled={index === group.layers.length - 1} className="p-1 disabled:opacity-30" onClick={() => change(layer.nodeId, 1)}>
                                        <ArrowUp className="size-4" />
                                    </button>
                                    <button type="button" disabled={index === 0} className="p-1 disabled:opacity-30" onClick={() => change(layer.nodeId, -1)}>
                                        <ArrowDown className="size-4" />
                                    </button>
                                </div>
                            );
                        })}
                    </div>
                    {group.compositeStatus === "error" ? (
                        <div className="space-y-1">
                            <p className="text-xs text-red-500">{group.compositeError || "合成失败，可重试"}</p>
                            <button type="button" className="text-xs underline" onClick={() => onChange({ imageLayerGroup: { ...group, compositeStatus: "updating", compositeError: undefined } })}>
                                重试合成
                            </button>
                        </div>
                    ) : null}
                </div>
            }
        >
            <button type="button" className="inline-flex items-center gap-1 rounded-full px-2 py-1 text-xs" aria-label="图层">
                <Layers3 className="size-3.5" />
                图层
            </button>
        </Popover>
    );
}
