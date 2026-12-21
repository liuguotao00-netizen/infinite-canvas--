"use client";

import { nanoid } from "nanoid";
import { Button, Modal } from "antd";

import { layerGroupFromChildren } from "@/features/canvas/lib/canvas-image-layers";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { CanvasNodeInfoModal } from "../../components/canvas-node-hover-toolbar";
import { CanvasMediaVersionModal, applyAdoptedMediaVersion, applyRemovedMediaVersion, extractedMediaVersionNode } from "../../components/canvas-media-version-modal";
import { CanvasAudioTrimModal } from "../../components/canvas-audio-trim-modal";
import { CanvasNodeCropDialog } from "../../components/canvas-node-crop-dialog";
import { CanvasNodeLayerDecompositionDialog } from "../../components/canvas-node-layer-decomposition-dialog";
import { CanvasNodeRegionEditDialog } from "../../components/canvas-node-region-edit-dialog";
import { CanvasNodeMaskEditDialog } from "@/features/canvas/components/canvas-node-mask-edit-dialog";
import { CanvasNodeSplitDialog } from "../../components/canvas-node-split-dialog";
import { CanvasNodeUpscaleDialog } from "../../components/canvas-node-upscale-dialog";
import { CanvasNodeAngleDialog } from "../../components/canvas-node-angle-dialog";
import { FullscreenPreview } from "../../components/canvas-fullscreen-preview";
import { AssetPickerModal } from "@/features/assets";
import { applyNodeConfigPatch } from "../../utils/canvas-node-helpers";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageDialogs：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageDialogs({ view }: { view: CanvasPageModel }) {
    const { state, tasks, history, renderData, nodeActions, imports, audioTrim, mediaActions, imageEdit } = view;
    const { message, assetInsertPositionRef, openConfigDialog, nodesRef, setNodes, setConnections, setSelectedNodeIds, clearConfirmOpen, setClearConfirmOpen, assetPickerOpen, setAssetPickerOpen, assetPickerTab, setInfoNodeId, setCropNodeId, setAudioTrimNodeId, audioTrimStart, setAudioTrimStart, audioTrimEnd, setAudioTrimEnd, audioTrimDuration, audioTrimPlaying, setAudioTrimPlaying, trimmingAudio, audioTrimRef, setMaskEditNodeId, setMaskEditModel, setMaskEditChannelId, setSplitNodeId, setUpscaleNodeId, setSuperResolveNodeId, setAngleNodeId, layerDecomposeNodeId, setLayerDecomposeNodeId, regionEditNodeId, setRegionEditNodeId, setPreviewNodeId, setMediaVersionNodeId } = state;
    const { executeImageMaskEdit, executeImageAngle } = tasks;
    const { getBatchGroupNodes } = history;
    const { infoNode, cropNode, audioTrimNode, audioTrimTooShort, maskEditNode, maskEditConfig, currentMaskEditModel, currentMaskEditChannelId, splitNode, upscaleNode, superResolveNode, angleNode, previewNode, mediaVersionNode } = renderData;
    const { clearCanvas } = nodeActions;
    const { handleAssetInsert } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage } = mediaActions;
    const { cropImageNode, splitImageNode, upscaleImageNode } = imageEdit;

    return (
        <>
            <CanvasNodeInfoModal node={infoNode} open={Boolean(infoNode)} onClose={() => setInfoNodeId(null)} />
            <CanvasMediaVersionModal
                node={mediaVersionNode}
                onClose={() => setMediaVersionNodeId(null)}
                onAdopt={(nodeId, versionId) => {
                    const current = nodesRef.current.find((node) => node.id === nodeId);
                    const next = current ? applyAdoptedMediaVersion([current], nodeId, versionId)[0] : undefined;
                    if (!current || !next || next === current) return false;
                    setNodes((prev) => applyAdoptedMediaVersion(prev, nodeId, versionId));
                    return true;
                }}
                onDelete={(nodeId, versionId) => {
                    const current = nodesRef.current.find((node) => node.id === nodeId);
                    if (!current || applyRemovedMediaVersion([current], nodeId, versionId)[0] === current) return false;
                    setNodes((prev) => applyRemovedMediaVersion(prev, nodeId, versionId));
                    return true;
                }}
                onExtract={(nodeId, versionId) => {
                    const created = extractedMediaVersionNode(nodesRef.current, nodeId, versionId);
                    if (!created) return;
                    setNodes((prev) => [...prev, created]);
                    setSelectedNodeIds(new Set([created.id]));
                    setMediaVersionNodeId(null);
                }}
            />

            <CanvasAudioTrimModal
                open={Boolean(audioTrimNode)}
                audioRef={audioTrimRef}
                start={audioTrimStart}
                end={audioTrimEnd}
                duration={audioTrimDuration}
                playing={audioTrimPlaying}
                tooShort={audioTrimTooShort}
                trimming={trimmingAudio}
                onStartChange={setAudioTrimStart}
                onEndChange={setAudioTrimEnd}
                onPlayingChange={setAudioTrimPlaying}
                onCancel={() => setAudioTrimNodeId(null)}
                onConfirm={async () => {
                    if (!audioTrimNode || audioTrimTooShort) return;

                    audioTrimRef.current?.pause();
                    const id = await extractAudio(audioTrimNode, {
                        start: audioTrimStart,
                        end: audioTrimEnd,
                    });
                    if (id) setAudioTrimNodeId(null);
                }}
            />

            {cropNode?.metadata?.content ? <CanvasNodeCropDialog dataUrl={cropNode.metadata.content} open={Boolean(cropNode)} onClose={() => setCropNodeId(null)} onConfirm={(crop) => cropImageNode(cropNode!, crop)} /> : null}
            <CanvasNodeLayerDecompositionDialog
                open={Boolean(layerDecomposeNodeId)}
                onClose={() => setLayerDecomposeNodeId(null)}
                onConfirm={(targets) => {
                    const source = nodesRef.current.find((item) => item.id === layerDecomposeNodeId);
                    if (!source) return;
                    const childIds: string[] = [];
                    const children: CanvasNodeData[] = targets.map((target, index) => {
                        const id = nanoid();
                        childIds.push(id);
                        return {
                            id,
                            type: CanvasNodeType.Image,
                            title: target.slice(0, 32) || `图层 ${index + 1}`,
                            position: { x: source.position.x + source.width + 48, y: source.position.y + index * (source.height + 24) },
                            width: source.width,
                            height: source.height,
                            metadata: { prompt: target, generationType: "edit", retryWithCurrentImageInputs: true, status: "idle" },
                        };
                    });
                    setNodes((prev) => prev.map((node) => (node.id === source.id ? { ...node, metadata: { ...node.metadata, imageLayerGroup: layerGroupFromChildren(source.id, childIds) } } : node)).concat(children));
                    setConnections((prev) => [...prev, ...childIds.map((id) => ({ id: nanoid(), fromNodeId: source.id, toNodeId: id }))]);
                    setLayerDecomposeNodeId(null);
                    message.success("已创建图层节点，可逐层生成后排序合成");
                }}
            />
            <CanvasNodeRegionEditDialog
                open={Boolean(regionEditNodeId)}
                onClose={() => setRegionEditNodeId(null)}
                onConfirm={(bbox) => {
                    if (regionEditNodeId) setNodes((prev) => prev.map((node) => (node.id === regionEditNodeId ? applyNodeConfigPatch(node, { regionBBox: bbox, generationType: "edit" }) : node)));
                    setRegionEditNodeId(null);
                    message.success("已写入区域蒙版坐标，下次生成将带 mask");
                }}
            />

            {maskEditNode?.metadata?.content && maskEditConfig ? (
                <CanvasNodeMaskEditDialog
                    dataUrl={maskEditNode.metadata.content}
                    open={Boolean(maskEditNode)}
                    config={{ ...maskEditConfig, model: currentMaskEditModel, imageChannelId: currentMaskEditChannelId }}
                    model={currentMaskEditModel}
                    channelId={currentMaskEditChannelId}
                    onModelChange={(model, channelId) => {
                        setMaskEditModel(model);
                        setMaskEditChannelId(channelId || "");
                    }}
                    onMissingConfig={() => openConfigDialog(true)}
                    onClose={() => {
                        setMaskEditNodeId(null);
                        setMaskEditModel("");
                        setMaskEditChannelId("");
                    }}
                    onConfirm={(payload) => void executeImageMaskEdit(maskEditNode!, payload)}
                />
            ) : null}

            {splitNode?.metadata?.content ? <CanvasNodeSplitDialog dataUrl={splitNode.metadata.content} open={Boolean(splitNode)} onClose={() => setSplitNodeId(null)} onConfirm={(params) => splitImageNode(splitNode!, params)} /> : null}

            {upscaleNode?.metadata?.content ? <CanvasNodeUpscaleDialog dataUrl={upscaleNode.metadata.content} open={Boolean(upscaleNode)} onClose={() => setUpscaleNodeId(null)} onConfirm={(params) => void upscaleImageNode(upscaleNode!, params)} /> : null}

            <Modal title="AI 超分" open={Boolean(superResolveNode?.metadata?.content)} centered footer={null} onCancel={() => setSuperResolveNodeId(null)}>
                <div className="py-8 text-center text-base font-medium">暂未实现</div>
            </Modal>

            {angleNode?.metadata?.content ? <CanvasNodeAngleDialog dataUrl={angleNode.metadata.content} open={Boolean(angleNode)} onClose={() => setAngleNodeId(null)} onConfirm={(params) => void executeImageAngle(angleNode!, params)} /> : null}

            {previewNode?.metadata?.content ? (() => {
                const group = getBatchGroupNodes(previewNode);
                const isRoot = previewNode.metadata?.isBatchRoot;
                const activeItemNode = isRoot
                    ? (group.find((n) => n.id === previewNode.metadata?.primaryImageId) || group[0] || previewNode)
                    : previewNode;
                const currentIndex = group.findIndex((n) => n.id === activeItemNode.id);
                return (
                    <FullscreenPreview
                        src={activeItemNode.metadata?.content || ""}
                        storageKey={activeItemNode.metadata?.storageKey}
                        alt={activeItemNode.title || "图片"}
                        isVideo={activeItemNode.type === CanvasNodeType.Video}
                        isPanorama={activeItemNode.type === CanvasNodeType.Panorama}
                        proxyGeneratedPanorama={activeItemNode.type === CanvasNodeType.Panorama && Boolean(activeItemNode.metadata?.taskId) && !activeItemNode.metadata?.storageKey}
                        onDownload={() => downloadNodeImage(activeItemNode)}
                        onClose={() => setPreviewNodeId(null)}
                        hasPrev={currentIndex > 0}
                        hasNext={currentIndex < group.length - 1}
                        onPrev={() => setPreviewNodeId(group[currentIndex - 1].id)}
                        onNext={() => setPreviewNodeId(group[currentIndex + 1].id)}
                    />
                );
            })() : null}

            <Modal
                title="清空画布？"
                open={clearConfirmOpen}
                centered
                onCancel={() => setClearConfirmOpen(false)}
                footer={
                    <>
                        <Button onClick={() => setClearConfirmOpen(false)}>取消</Button>
                        <Button danger type="primary" onClick={clearCanvas}>
                            清空
                        </Button>
                    </>
                }
            >
                <p className="text-sm opacity-60">这会删除当前画布上的所有节点和连线。</p>
            </Modal>

            <AssetPickerModal open={assetPickerOpen} defaultTab={assetPickerTab} onInsert={handleAssetInsert} onClose={() => { assetInsertPositionRef.current = null; setAssetPickerOpen(false); }} />
        </>
    );
}
