import { Button, Modal } from "antd";

import { useCanvasNode } from "@/features/canvas";
import { CanvasNodeType } from "@/shared/types/canvas";
import { CanvasNodeInfoModal } from "../../components/canvas-node-hover-toolbar";
import { CanvasTextEditorModal } from "../../components/canvas-text-editor-modal";
import { CanvasNodeTextEditDialog } from "../../components/canvas-node-text-edit-dialog";
import { CanvasMediaVersionModal, applyAdoptedMediaVersion, applyAdoptedMediaVersionCandidate, applyRemovedMediaVersion, applyRestoredMediaVersionConfig, extractedMediaVersionCandidateNode, extractedMediaVersionNode } from "../../components/canvas-media-version-modal";
import { applyRegisteredMediaVersions } from "@/features/canvas/lib/canvas-media-versions";
import { CanvasAudioTrimModal } from "../../components/canvas-audio-trim-modal";
import { CanvasAudioStemDialog } from "../../components/canvas-audio-stem-dialog";
import { CanvasVideoFrameDialog } from "../../components/canvas-video-frame-dialog";
import { CanvasVideoSegmentDialog } from "../../components/canvas-video-segment-dialog";
import { CanvasVideoEnhanceDialog } from "../../components/canvas-video-enhance-dialog";
import { CanvasVideoDepthDialog } from "../../components/canvas-video-depth-dialog";
import { CanvasNodeCropDialog } from "../../components/canvas-node-crop-dialog";
import { CanvasNodeLayerDecompositionDialog } from "../../components/canvas-node-layer-decomposition-dialog";
import { CanvasNodeRegionEditDialog } from "../../components/canvas-node-region-edit-dialog";
import { CanvasNodeMaskEditDialog } from "@/shared/components/workbench/canvas-node-mask-edit-dialog";
import { CanvasNodeSplitDialog } from "../../components/canvas-node-split-dialog";
import { CanvasNodeUpscaleDialog } from "../../components/canvas-node-upscale-dialog";
import { CanvasNodeAngleDialog } from "../../components/canvas-node-angle-dialog";
import { FullscreenPreview } from "../../components/canvas-fullscreen-preview";
import { CanvasHistoryDrawer } from "../../components/canvas-history-drawer";
import { CanvasNodeSearchModal } from "../../components/canvas-node-search-modal";
import { CanvasImageCompareModal } from "../../components/canvas-image-compare-modal";
import { CanvasCollageDialog } from "../../components/canvas-collage-dialog";
import { AssetPickerModal } from "@/features/assets";
import { applyNodeConfigPatch } from "../../utils/canvas-node-helpers";
import { useMediaDialogNode } from "../hooks/use-media-dialog-node";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageDialogs：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageDialogs({ view }: { view: CanvasPageModel }) {
    const { state, tasks, renderData, nodeActions, nodeLayout, imports, audioTrim, audioStem, mediaActions, video, imageEdit, imageTextEdit, imageLayerDecomposition, extraTools } = view;
    const { message, assetInsertPositionRef, openConfigDialog, effectiveConfig, currentProject, nodes, nodesRef, setNodes, setSelectedNodeIds, clearConfirmOpen, setClearConfirmOpen, assetPickerOpen, setAssetPickerOpen, assetPickerTab, setInfoNodeId, setCropNodeId, setAudioTrimNodeId, audioTrimStart, setAudioTrimStart, audioTrimEnd, setAudioTrimEnd, trimmingAudio, audioStemNodeId, setMaskEditNodeId, setMaskEditModel, setMaskEditChannelId, setSplitNodeId, setUpscaleNodeId, setAngleNodeId, regionEditNodeId, setRegionEditNodeId, setPreviewNodeId, setMediaVersionNodeId, setTextEditorNodeId, setVideoFrameNodeId, setVideoSegmentNodeId, setVideoEnhanceNodeId, setVideoDepthNodeId } = state;
    const { executeImageMaskEdit, executeImageAngle } = tasks;
    const { getBatchGroupNodes } = mediaActions;
    const { infoNode, audioTrimNode, audioTrimTooShort, maskEditConfig, currentMaskEditModel, currentMaskEditChannelId, previewNode, mediaVersionNode, textEditorNode } = renderData;
    const cropNode = useMediaDialogNode(renderData.cropNode, message, view.media);
    const splitNode = useMediaDialogNode(renderData.splitNode, message, view.media);
    const upscaleNode = useMediaDialogNode(renderData.upscaleNode, message, view.media);
    const maskEditNode = useMediaDialogNode(renderData.maskEditNode, message, view.media);
    const angleNode = useMediaDialogNode(renderData.angleNode, message, view.media);
    const videoFrameNode = useMediaDialogNode(renderData.videoFrameNode, message, view.media);
    const videoSegmentNode = useMediaDialogNode(renderData.videoSegmentNode, message, view.media);
    const videoEnhanceNode = useMediaDialogNode(renderData.videoEnhanceNode, message, view.media);
    const videoDepthNode = useMediaDialogNode(renderData.videoDepthNode, message, view.media);
    const layerDecomposeNode = useMediaDialogNode(renderData.layerDecomposeNode, message, view.media);
    const textEditNode = useMediaDialogNode(renderData.textEditNode, message, view.media);
    const audioStemNode = useCanvasNode(state.projectId, audioStemNodeId) ?? null;
    const { clearCanvas, updateTextNode, updateTextNodeFormat } = nodeActions;
    const { handleAssetInsert } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage } = mediaActions;
    const { cropImageNode, splitImageNode, upscaleImageNode } = imageEdit;

    return (
        <>
            <CanvasNodeInfoModal node={infoNode} open={Boolean(infoNode)} onClose={() => setInfoNodeId(null)} />
            {textEditorNode ? (
                <CanvasTextEditorModal
                    node={textEditorNode}
                    open
                    onClose={() => setTextEditorNodeId(null)}
                    onFormatChange={updateTextNodeFormat}
                    onChange={updateTextNode}
                />
            ) : null}
            <CanvasMediaVersionModal
                node={mediaVersionNode}
                projectId={state.projectId}
                onClose={() => setMediaVersionNodeId(null)}
                onVersionsSynced={(nodeId, records) => {
                    const syncedIds = records.map((record) => record.id);
                    setNodes((prev) => {
                        let changed = false;
                        const next = prev.map((node) => {
                            if (node.id !== nodeId) return node;
                            const updated = applyRegisteredMediaVersions(node, records, syncedIds);
                            if (updated === node) return node;
                            changed = true;
                            return updated;
                        });
                        return changed ? next : prev;
                    });
                }}
                onAdopt={(nodeId, versionId, extraVersions) => {
                    const current = nodesRef.current.find((node) => node.id === nodeId);
                    const next = current ? applyAdoptedMediaVersion([current], nodeId, versionId, extraVersions)[0] : undefined;
                    if (!current || !next || next === current) return false;
                    setNodes((prev) => applyAdoptedMediaVersion(prev, nodeId, versionId, extraVersions));
                    return true;
                }}
                onDelete={(nodeId, versionId) => {
                    const current = nodesRef.current.find((node) => node.id === nodeId);
                    if (!current || applyRemovedMediaVersion([current], nodeId, versionId)[0] === current) return false;
                    setNodes((prev) => applyRemovedMediaVersion(prev, nodeId, versionId));
                    return true;
                }}
                onExtract={(nodeId, versionId, extraVersions) => {
                    const created = extractedMediaVersionNode(nodesRef.current, nodeId, versionId, extraVersions);
                    if (!created) return;
                    setNodes((prev) => [...prev, created]);
                    setSelectedNodeIds(new Set([created.id]));
                    setMediaVersionNodeId(null);
                }}
                onAdoptCandidate={(nodeId, versionId, candidateIndex, extraVersions) => {
                    const current = nodesRef.current.find((node) => node.id === nodeId);
                    const next = current ? applyAdoptedMediaVersionCandidate([current], nodeId, versionId, candidateIndex, extraVersions)[0] : undefined;
                    if (!current || !next || next === current) return false;
                    setNodes((prev) => applyAdoptedMediaVersionCandidate(prev, nodeId, versionId, candidateIndex, extraVersions));
                    return true;
                }}
                onExtractCandidate={(nodeId, versionId, candidateIndex, extraVersions) => {
                    const created = extractedMediaVersionCandidateNode(nodesRef.current, nodeId, versionId, candidateIndex, extraVersions);
                    if (!created) return;
                    setNodes((prev) => [...prev, created]);
                    setSelectedNodeIds(new Set([created.id]));
                    setMediaVersionNodeId(null);
                }}
                onRestore={(nodeId, versionId, extraVersions) => {
                    const restored = applyRestoredMediaVersionConfig(nodesRef.current, nodeId, versionId, extraVersions);
                    if (!restored.changed) {
                        message.warning(restored.blockedReasons[0] || "该版本无法恢复生成参数");
                        return false;
                    }
                    setNodes(restored.nodes);
                    message.success("已恢复该版本的生成参数，当前媒体保持不变");
                    return true;
                }}
            />

            <CanvasAudioTrimModal
                open={Boolean(audioTrimNode)}
                start={audioTrimStart}
                end={audioTrimEnd}
                duration={audioTrim.duration}
                playing={audioTrim.playing}
                tooShort={audioTrimTooShort}
                trimming={trimmingAudio}
                onStartChange={setAudioTrimStart}
                onEndChange={setAudioTrimEnd}
                onPreviewSeek={audioTrim.seekPreview}
                onPreviewToggle={() => void audioTrim.togglePreview()}
                onCancel={() => {
                    audioTrim.pausePreview();
                    setAudioTrimNodeId(null);
                }}
                onConfirm={async () => {
                    if (!audioTrimNode || audioTrimTooShort) return;

                    audioTrim.pausePreview();
                    const id = await extractAudio(audioTrimNode, {
                        start: audioTrimStart,
                        end: audioTrimEnd,
                    });
                    if (id) setAudioTrimNodeId(null);
                }}
            />

            <CanvasAudioStemDialog
                open={Boolean(audioStemNode)}
                title={audioStemNode?.title || "音频"}
                error={audioStem.error}
                onClose={audioStem.close}
                onRun={(selection) => void audioStem.run(selection)}
            />

            {videoFrameNode ? (
                <CanvasVideoFrameDialog
                    node={videoFrameNode}
                    open
                    onClose={() => setVideoFrameNodeId(null)}
                    onConfirm={(params) => {
                        setVideoFrameNodeId(null);
                        void video.extractFrames(videoFrameNode.id, params.timesMs);
                    }}
                />
            ) : null}
            {videoSegmentNode ? (
                <CanvasVideoSegmentDialog
                    node={videoSegmentNode}
                    open
                    config={effectiveConfig}
                    onClose={() => setVideoSegmentNodeId(null)}
                    onConfirm={(request) => {
                        setVideoSegmentNodeId(null);
                        void video.createSegment(videoSegmentNode.id, request);
                    }}
                />
            ) : null}
            {videoEnhanceNode ? (
                <CanvasVideoEnhanceDialog
                    node={videoEnhanceNode}
                    open
                    config={effectiveConfig}
                    onClose={() => setVideoEnhanceNodeId(null)}
                    onConfirm={(params) => {
                        setVideoEnhanceNodeId(null);
                        void video.enhanceVideo(videoEnhanceNode.id, params);
                    }}
                />
            ) : null}
            {videoDepthNode ? (
                <CanvasVideoDepthDialog
                    node={videoDepthNode}
                    open
                    config={effectiveConfig}
                    onClose={() => setVideoDepthNodeId(null)}
                    onConfirm={(params) => {
                        setVideoDepthNodeId(null);
                        void video.depthVideo(videoDepthNode.id, params);
                    }}
                />
            ) : null}

            {cropNode?.metadata?.content ? <CanvasNodeCropDialog dataUrl={cropNode.metadata.content} open={Boolean(cropNode)} onClose={() => setCropNodeId(null)} onConfirm={(crop) => cropImageNode(cropNode!, crop)} /> : null}
            <CanvasNodeLayerDecompositionDialog
                open={Boolean(layerDecomposeNode)}
                node={layerDecomposeNode}
                config={effectiveConfig}
                onClose={imageLayerDecomposition.close}
                onConfirm={(payload) => {
                    if (layerDecomposeNode) imageLayerDecomposition.confirm(layerDecomposeNode, payload);
                }}
                onMissingConfig={() => openConfigDialog(true)}
            />
            {(textEditNode?.metadata?.content || textEditNode?.metadata?.previewContent) ? (
                <CanvasNodeTextEditDialog
                    dataUrl={textEditNode.metadata.content || textEditNode.metadata.previewContent || ""}
                    open
                    config={effectiveConfig}
                    onClose={imageTextEdit.close}
                    onDetect={() => imageTextEdit.detect(textEditNode)}
                    onConfirm={(payload) => imageTextEdit.confirm(textEditNode, payload)}
                />
            ) : null}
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

            {angleNode?.metadata?.content ? <CanvasNodeAngleDialog dataUrl={angleNode.metadata.content} open={Boolean(angleNode)} onClose={() => setAngleNodeId(null)} onConfirm={(params) => void executeImageAngle(angleNode!, params)} /> : null}

            {previewNode && (previewNode.metadata?.content || previewNode.metadata?.storageKey || previewNode.metadata?.previewContent) && previewNode.type !== CanvasNodeType.Audio ? (() => {
                const group = getBatchGroupNodes(previewNode);
                const isRoot = previewNode.metadata?.isBatchRoot;
                const activeItemNode = isRoot
                    ? (group.find((n) => n.id === previewNode.metadata?.primaryImageId) || group[0] || previewNode)
                    : previewNode;
                const currentIndex = group.findIndex((n) => n.id === activeItemNode.id);
                return (
                    <FullscreenPreview
                        src={activeItemNode.metadata?.content || activeItemNode.metadata?.previewContent || ""}
                        storageKey={activeItemNode.metadata?.storageKey}
                        alt={activeItemNode.title || "图片"}
                        isVideo={activeItemNode.type === CanvasNodeType.Video}
                        isPanorama={activeItemNode.type === CanvasNodeType.Panorama}
                        proxyGeneratedPanorama={activeItemNode.type === CanvasNodeType.Panorama && Boolean(activeItemNode.metadata?.taskId) && !activeItemNode.metadata?.storageKey}
                        onCapturePanoramaView={
                            activeItemNode.type === CanvasNodeType.Panorama
                                ? (blob) => extraTools.handlePanoramaCaptureCurrentView(activeItemNode, blob)
                                : undefined
                        }
                        onExportPanoramaFourViews={
                            activeItemNode.type === CanvasNodeType.Panorama
                                ? (views) => extraTools.handlePanoramaExportFourViews(activeItemNode, views)
                                : undefined
                        }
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

            <CanvasHistoryDrawer
                canvasId={state.projectId}
                open={extraTools.historyOpen}
                isDraft={state.isDraftProject}
                currentRevision={currentProject?.revision ?? 0}
                onClose={() => extraTools.setHistoryOpen(false)}
                onRestored={extraTools.handleHistoryRestored}
            />

            <CanvasNodeSearchModal
                open={extraTools.searchOpen}
                nodes={nodes}
                onSelectNode={(nodeId) => {
                    nodeLayout.focusNode(nodeId);
                    setSelectedNodeIds(new Set([nodeId]));
                }}
                onClose={() => extraTools.setSearchOpen(false)}
            />

            <CanvasImageCompareModal
                open={extraTools.compareOpen}
                items={extraTools.compareImageItems}
                onClose={() => extraTools.setCompareOpen(false)}
            />

            <CanvasCollageDialog
                open={extraTools.collageOpen}
                items={extraTools.collageImageItems}
                onClose={() => extraTools.setCollageOpen(false)}
                onConfirmCollage={extraTools.handleConfirmCollage}
                onSubmittingChange={extraTools.setCollageSubmitting}
            />
        </>
    );
}
