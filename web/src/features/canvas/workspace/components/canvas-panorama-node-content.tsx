import { lazy, Suspense, useCallback } from "react";
import { useParams } from "react-router";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { selectCanvasProject, useCanvasStore } from "../../stores/use-canvas-store";
import { resolvePanoramaSourceNode, type PanoramaProjection } from "../utils/canvas-panorama";
import { ImageContent, ImageNodeContent } from "./canvas-node-media-content";
import type { NodeContentRendererProps } from "./canvas-node-types";

const CanvasPanoramaViewer = lazy(() => import("./canvas-panorama-viewer"));

/**
 * 独立全景节点内容渲染器（从 canvas-node-media-content.tsx 拆出以隔离连线图依赖）：
 * - 自身无图时自动读取首个连入的有效上游图片节点进行零复制预览；
 * - 持久化 720° 球面 / 360° 柱面投影模式到节点 metadata.panoramaProjection。
 */
export function PanoramaNodeContent(props: NodeContentRendererProps) {
    const projectId = useParams<{ id: string }>().id ?? "";
    const hasOwnMedia = Boolean(props.node.metadata?.content || props.node.metadata?.storageKey || props.node.metadata?.previewContent);

    const upstreamNode = useCanvasStore((state) => {
        if (hasOwnMedia || !projectId) return null;
        const project = selectCanvasProject(state, projectId);
        if (!project) return null;
        const resolved = resolvePanoramaSourceNode(props.node, project.nodes, project.connections);
        return resolved?.fromUpstream ? resolved.sourceNode : null;
    });

    const sourceNode = hasOwnMedia ? props.node : upstreamNode;
    const content = sourceNode?.metadata?.content || sourceNode?.metadata?.previewContent;
    const storageKey = sourceNode?.metadata?.storageKey;
    const resourceId = resourceIdFromStorageKey(storageKey);
    // WebGL 全景纹理必须通过 fetch/XHR 读取字节；平台资源统一走同源流式代理（?proxy=1），彻底免疫 OSS 未配 CORS 失败与画布污染。
    const resolvedSrc = resourceId ? resourceFileUrl(resourceId, undefined, { proxy: true }) : content;

    const projection: PanoramaProjection = props.node.metadata?.panoramaProjection === "cylinder" ? "cylinder" : "sphere";
    const handleProjectionChange = useCallback(
        (nextProjection: PanoramaProjection) => {
            if (!projectId) return;
            const store = useCanvasStore.getState();
            const project = selectCanvasProject(store, projectId);
            if (!project) return;
            const persisted = nextProjection === "cylinder" ? "cylinder" : "equirectangular";
            const nextNodes = project.nodes.map((item) =>
                item.id === props.node.id
                    ? { ...item, metadata: { ...item.metadata, panoramaProjection: persisted as "equirectangular" | "cylinder" } }
                    : item,
            );
            store.updateProject(projectId, { nodes: nextNodes });
        },
        [projectId, props.node.id],
    );

    if (!resolvedSrc || !sourceNode) return <ImageNodeContent {...props} />;
    const proxyGeneratedPanorama = Boolean(sourceNode.metadata?.taskId) && !storageKey;
    const fromUpstream = !hasOwnMedia && Boolean(upstreamNode);

    return (
        <ImageContent
            node={props.node}
            scale={props.scale}
            renderLOD={props.renderLOD}
            isBatchRoot={props.isBatchRoot}
            batchCount={props.batchCount}
            batchExpanded={props.batchExpanded}
            batchOpening={props.batchOpening}
            batchRecovering={props.batchRecovering}
            onToggleBatch={props.onToggleBatch}
            onSetBatchPrimary={props.onSetBatchPrimary}
            media={
                <div className="relative h-full w-full">
                    <Suspense fallback={null}>
                        <CanvasPanoramaViewer
                            src={resolvedSrc}
                            alt={props.node.title || sourceNode.title}
                            proxyGeneratedPanorama={proxyGeneratedPanorama}
                            projection={projection}
                            onProjectionChange={handleProjectionChange}
                            expandOnDoubleClick={!props.isBatchRoot}
                            sourceBadge={fromUpstream ? "预览自上游图片" : undefined}
                            onMoveStart={props.onMoveStart}
                            onOpen={props.onViewImage ? () => props.onViewImage?.(props.node) : undefined}
                            onCaptureCurrentView={props.onCapturePanoramaView ? (blob) => props.onCapturePanoramaView?.(props.node, blob) : undefined}
                            onExportFourViews={props.onExportPanoramaFourViews ? (views) => props.onExportPanoramaFourViews?.(props.node, views) : undefined}
                        />
                    </Suspense>
                </div>
            }
        />
    );
}
