import { useMemo } from "react";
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
import { CanvasNodeOutpaintDialog } from "../../components/canvas-node-outpaint-dialog";
import { CanvasNodeLayerDecompositionDialog } from "../../components/canvas-node-layer-decomposition-dialog";
import { CanvasNodeRegionEditDialog } from "../../components/canvas-node-region-edit-dialog";
import { CanvasNodeAnnotationDialog } from "../../components/canvas-node-annotation-dialog";
import { CanvasNodeSplitDialog } from "../../components/canvas-node-split-dialog";
import { CanvasNodeUpscaleDialog } from "../../components/canvas-node-upscale-dialog";
import { CanvasPanoramaConfigModal } from "../../components/canvas-panorama-config-modal";
import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { FullscreenPreview } from "../../components/canvas-fullscreen-preview";
import { CanvasHistoryDrawer } from "../../components/canvas-history-drawer";
import { CanvasNodeSearchModal } from "../../components/canvas-node-search-modal";
import { CanvasImageCompareModal } from "../../components/canvas-image-compare-modal";
import { CanvasPoseLibraryModal } from "../../components/canvas-pose-library-modal";
import { CanvasDrawingEditorModal } from "../../components/canvas-drawing-editor-modal";
import { CanvasCollageDialog } from "../../components/canvas-collage-dialog";
import { CanvasVideoMergeDialog } from "../../components/canvas-video-merge-dialog";
import { CanvasAnchorCardLibraryModal } from "../../components/canvas-anchor-card-library-modal";
import { resolvePanoramaSourceNode } from "../../utils/canvas-panorama";
import {
    normalizeCharacterCardData,
    normalizeProductCardData,
} from "@/features/canvas/lib/canvas-anchor-cards";
import { AssetPickerModal, CharacterCardEditorModal, ProductCardEditorModal, type AnchorCardCanvasMediaOption } from "@/features/assets";
import { useMediaDialogNode } from "../hooks/use-media-dialog-node";
import type { CanvasPageModel } from "../canvas-page-model";

/** CanvasPageDialogs：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageDialogs({ view }: { view: CanvasPageModel }) {
    const { state, renderData, nodeActions, nodeLayout, imports, audioTrim, audioStem, mediaActions, video, imageEdit, imageTextEdit, imageLayerDecomposition, imageRegionEdit, imageAnnotation, extraTools, videoMerge, anchorCards } = view;
    const { message, assetInsertPositionRef, assetLinkTargetNodeIdRef, openConfigDialog, effectiveConfig, currentProject, nodes, nodesRef, selectedNodeIds, setNodes, setSelectedNodeIds, clearConfirmOpen, setClearConfirmOpen, assetPickerOpen, setAssetPickerOpen, assetPickerTab, setInfoNodeId, setCropNodeId, setOutpaintNodeId, setAudioTrimNodeId, audioTrimStart, setAudioTrimStart, audioTrimEnd, setAudioTrimEnd, trimmingAudio, audioStemNodeId, setSplitNodeId, setUpscaleNodeId, setPanoramaConfigNodeId, regionEditNodeId, annotationDialog, setAnnotationDialog, setPreviewNodeId, setMediaVersionNodeId, setTextEditorNodeId, setAnchorCardEditorNodeId, anchorCardLibraryOpen, setAnchorCardLibraryOpen, anchorCardLibraryTab, setVideoFrameNodeId, videoSegmentDialog, setVideoSegmentDialog, setVideoEnhanceNodeId, setVideoDepthNodeId } = state;
    const { getBatchGroupNodes } = mediaActions;
    const { infoNode, audioTrimNode, audioTrimTooShort, previewNode, mediaVersionNode, textEditorNode, anchorCardEditorNode } = renderData;
    const cropNode = useMediaDialogNode(renderData.cropNode, message, view.media);
    const outpaintNode = useMediaDialogNode(renderData.outpaintNode, message, view.media);
    const splitNode = useMediaDialogNode(renderData.splitNode, message, view.media);
    const upscaleNode = useMediaDialogNode(renderData.upscaleNode, message, view.media);
    const panoramaConfigNode = useMediaDialogNode(renderData.panoramaConfigNode, message, view.media);
    const videoFrameNode = useMediaDialogNode(renderData.videoFrameNode, message, view.media);
    const videoSegmentNode = useMediaDialogNode(renderData.videoSegmentNode, message, view.media);
    const videoEnhanceNode = useMediaDialogNode(renderData.videoEnhanceNode, message, view.media);
    const videoDepthNode = useMediaDialogNode(renderData.videoDepthNode, message, view.media);
    const layerDecomposeNode = useMediaDialogNode(renderData.layerDecomposeNode, message, view.media);
    const textEditNode = useMediaDialogNode(renderData.textEditNode, message, view.media);
    const audioStemNode = useCanvasNode(state.projectId, audioStemNodeId) ?? null;
    const regionEditNode = useCanvasNode(state.projectId, regionEditNodeId) ?? null;
    const annotationNode = useCanvasNode(state.projectId, annotationDialog?.nodeId ?? null) ?? null;
    const { clearCanvas, updateTextNode, updateTextNodeFormat } = nodeActions;
    const { handleAssetInsert, handleBatchAssetInsert } = imports;
    const { extractAudio } = audioTrim;
    const { downloadNodeImage } = mediaActions;
    const { cropImageNode, outpaintImageNode, splitImageNode, upscaleImageNode, createPanoramaFromImageNode } = imageEdit;

    // 为角色卡 Studio 提供当前画布内可直接点选绑定的图片与音频节点（复用节点自定义标题）。
    const isEditingCharacter = anchorCardEditorNode?.type === CanvasNodeType.Character;
    const canvasImageOptions = useMemo<AnchorCardCanvasMediaOption[]>(() => {
        if (!isEditingCharacter) return [];
        return nodes
            .filter(
                (item) =>
                    (item.type === CanvasNodeType.Image || item.type === CanvasNodeType.Panorama) &&
                    Boolean(item.metadata?.storageKey || item.metadata?.content || item.metadata?.previewContent),
            )
            .map((item) => ({
                id: item.id,
                title: item.title || "画布图片",
                storageKey: item.metadata?.storageKey,
                previewUrl: item.metadata?.content || item.metadata?.previewContent,
            }));
    }, [isEditingCharacter, nodes]);

    const canvasAudioOptions = useMemo<AnchorCardCanvasMediaOption[]>(() => {
        if (!isEditingCharacter) return [];
        return nodes
            .filter((item) => item.type === CanvasNodeType.Audio && Boolean(item.metadata?.storageKey || item.metadata?.content))
            .map((item) => ({
                id: item.id,
                title: item.title || "画布音频",
                storageKey: item.metadata?.storageKey,
                previewUrl: item.metadata?.content,
                durationMs: item.metadata?.durationMs,
            }));
    }, [isEditingCharacter, nodes]);

    // 对齐影策：打开角色卡弹窗时自动检测当前画布选区中的图片/音频节点，支持一键打包为角色卡。
    const selectedImageForCharacterPack = useMemo(
        () =>
            anchorCardLibraryOpen
                ? nodes.find(
                      (item) =>
                          selectedNodeIds.has(item.id) &&
                          item.type === CanvasNodeType.Image &&
                          Boolean(item.metadata?.storageKey || item.metadata?.content || item.metadata?.previewContent),
                  )
                : undefined,
        [anchorCardLibraryOpen, nodes, selectedNodeIds],
    );
    const selectedAudioForCharacterPack = useMemo(
        () =>
            anchorCardLibraryOpen
                ? nodes.find(
                      (item) =>
                          selectedNodeIds.has(item.id) &&
                          item.type === CanvasNodeType.Audio &&
                          Boolean(item.metadata?.storageKey || item.metadata?.content),
                  )
                : undefined,
        [anchorCardLibraryOpen, nodes, selectedNodeIds],
    );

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
            {videoSegmentNode && videoSegmentDialog ? (
                <CanvasVideoSegmentDialog
                    node={videoSegmentNode}
                    open
                    mode={videoSegmentDialog.mode}
                    config={effectiveConfig}
                    onClose={() => setVideoSegmentDialog(null)}
                    onConfirm={(request) => {
                        setVideoSegmentDialog(null);
                        void video.createSegment(videoSegmentNode.id, request);
                    }}
                    onConfirmAudio={(request) => {
                        setVideoSegmentDialog(null);
                        void extractAudio(
                            videoSegmentNode,
                            {
                                start: request.startMs / 1000,
                                end: request.endMs / 1000,
                            },
                            request.durationMs > 0 ? request.durationMs / 1000 : undefined,
                        );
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
            {outpaintNode?.metadata?.content ? (
                <CanvasNodeOutpaintDialog
                    open
                    imageUrl={outpaintNode.metadata.content}
                    sourceWidth={outpaintNode.metadata.naturalWidth || outpaintNode.width}
                    sourceHeight={outpaintNode.metadata.naturalHeight || outpaintNode.height}
                    config={effectiveConfig}
                    onClose={() => setOutpaintNodeId(null)}
                    onMissingConfig={() => openConfigDialog(true)}
                    onConfirm={(params) => void outpaintImageNode(outpaintNode, params)}
                />
            ) : null}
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
                open={Boolean(regionEditNode)}
                node={regionEditNode}
                config={effectiveConfig}
                renderers={imageRegionEdit.renderers}
                onClose={imageRegionEdit.close}
                onMissingConfig={() => openConfigDialog(true)}
                onConfirm={(payload) => {
                    if (regionEditNode) return imageRegionEdit.confirm(regionEditNode, payload);
                }}
            />

            <CanvasNodeAnnotationDialog
                open={Boolean(annotationNode && annotationDialog)}
                mode={annotationDialog?.mode ?? "annotation"}
                node={annotationNode}
                config={effectiveConfig}
                loadImageSource={view.loadAnnotationSourceImage}
                onClose={() => setAnnotationDialog(null)}
                onMissingConfig={() => openConfigDialog(true)}
                onSaveAnnotated={async (blob, width, height) => {
                    if (annotationNode) await imageAnnotation.saveAnnotatedNode(annotationNode, blob, width, height);
                }}
                onSubmitAnnotationEdit={(payload) => {
                    if (annotationNode) return imageAnnotation.submitAnnotationEdit(annotationNode, payload);
                }}
            />

            {splitNode?.metadata?.content ? <CanvasNodeSplitDialog dataUrl={splitNode.metadata.content} open={Boolean(splitNode)} onClose={() => setSplitNodeId(null)} onConfirm={(params) => splitImageNode(splitNode!, params)} /> : null}

            {upscaleNode?.metadata?.content ? <CanvasNodeUpscaleDialog dataUrl={upscaleNode.metadata.content} open={Boolean(upscaleNode)} onClose={() => setUpscaleNodeId(null)} onConfirm={(params) => void upscaleImageNode(upscaleNode!, params)} /> : null}

            <CanvasPanoramaConfigModal
                open={Boolean(panoramaConfigNode)}
                sourceNodeId={panoramaConfigNode?.id}
                previewImageUrl={panoramaConfigNode?.metadata?.content || panoramaConfigNode?.metadata?.previewContent}
                nodes={nodes}
                onCancel={() => setPanoramaConfigNodeId(null)}
                onConfirm={(payload) => {
                    if (panoramaConfigNode) createPanoramaFromImageNode(panoramaConfigNode, payload);
                    setPanoramaConfigNodeId(null);
                }}
            />

            {previewNode && previewNode.type !== CanvasNodeType.Audio ? (() => {
                const group = getBatchGroupNodes(previewNode);
                const isRoot = previewNode.metadata?.isBatchRoot;
                const activeItemNode = isRoot
                    ? (group.find((n) => n.id === previewNode.metadata?.primaryImageId) || group[0] || previewNode)
                    : previewNode;
                const resolvedPanorama = activeItemNode.type === CanvasNodeType.Panorama
                    ? resolvePanoramaSourceNode(activeItemNode, nodes, state.connections)
                    : null;
                const mediaSourceNode = resolvedPanorama?.sourceNode ?? activeItemNode;
                // P0-19：统一通过 L1 注册表提取主视觉图，支持锚点卡（角色卡/商品卡）展示首张激活图。
                const primaryVisual = extractNodePrimaryVisual(mediaSourceNode);
                const previewSrc =
                    primaryVisual?.content ||
                    primaryVisual?.previewUrl ||
                    mediaSourceNode.metadata?.content ||
                    mediaSourceNode.metadata?.previewContent ||
                    "";
                const previewStorageKey = primaryVisual?.storageKey ?? mediaSourceNode.metadata?.storageKey;
                if (!previewSrc && !previewStorageKey) {
                    return null;
                }
                const currentIndex = group.findIndex((n) => n.id === activeItemNode.id);
                return (
                    <FullscreenPreview
                        src={previewSrc}
                        storageKey={previewStorageKey}
                        alt={primaryVisual?.label || activeItemNode.title || mediaSourceNode.title || "图片"}
                        isVideo={activeItemNode.type === CanvasNodeType.Video}
                        isPanorama={activeItemNode.type === CanvasNodeType.Panorama}
                        proxyGeneratedPanorama={activeItemNode.type === CanvasNodeType.Panorama && Boolean(mediaSourceNode.metadata?.taskId) && !mediaSourceNode.metadata?.storageKey}
                        panoramaProjection={
                            activeItemNode.type === CanvasNodeType.Panorama
                                ? activeItemNode.metadata?.panoramaProjection === "cylinder"
                                    ? "cylinder"
                                    : "sphere"
                                : undefined
                        }
                        onPanoramaProjectionChange={
                            activeItemNode.type === CanvasNodeType.Panorama
                                ? (nextProjection) => {
                                      const persisted = nextProjection === "cylinder" ? "cylinder" : "equirectangular";
                                      setNodes((prev) =>
                                          prev.map((item) =>
                                              item.id === activeItemNode.id
                                                  ? { ...item, metadata: { ...item.metadata, panoramaProjection: persisted } }
                                                  : item,
                                          ),
                                      );
                                  }
                                : undefined
                        }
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
                        onDownload={() => downloadNodeImage(mediaSourceNode)}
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

            <AssetPickerModal open={assetPickerOpen} defaultTab={assetPickerTab} onInsert={handleAssetInsert} onClose={() => { assetInsertPositionRef.current = null; assetLinkTargetNodeIdRef.current = null; setAssetPickerOpen(false); }} />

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
                projectId={state.projectId}
                nodes={nodes}
                onSelectNode={(nodeId) => {
                    const resolved = view.stackActions.resolveFocusTargetForNode(nodeId);
                    nodeLayout.focusNode(resolved.focusNodeId);
                }}
                onClose={() => extraTools.setSearchOpen(false)}
            />

            <CanvasImageCompareModal
                open={extraTools.compareOpen}
                items={extraTools.compareImageItems}
                onClose={() => extraTools.setCompareOpen(false)}
            />

            <CanvasPoseLibraryModal
                open={extraTools.poseLibraryOpen}
                onClose={() => {
                    assetInsertPositionRef.current = null;
                    extraTools.setPoseLibraryOpen(false);
                }}
                onInsert={handleBatchAssetInsert}
            />

            <CanvasDrawingEditorModal
                open={Boolean(extraTools.drawingModalState)}
                projectId={state.projectId}
                target={extraTools.drawingModalState}
                onClose={extraTools.closeDrawingBoard}
                onSave={extraTools.handleSaveDrawing}
                onSavingChange={extraTools.setDrawingSaving}
            />

            <CanvasCollageDialog
                open={extraTools.collageOpen}
                items={extraTools.collageImageItems}
                renderers={view.collageRenderers}
                onClose={() => extraTools.setCollageOpen(false)}
                onConfirmCollage={extraTools.handleConfirmCollage}
                onSubmittingChange={extraTools.setCollageSubmitting}
            />

            <CanvasVideoMergeDialog
                open={videoMerge.open}
                items={videoMerge.mergeVideoItems}
                merging={videoMerge.merging}
                progress={videoMerge.progress}
                error={videoMerge.error}
                onClose={videoMerge.close}
                onCancelMerge={videoMerge.cancelMerge}
                onConfirm={videoMerge.startMerge}
            />

            {anchorCardEditorNode?.type === CanvasNodeType.Character ? (
                <CharacterCardEditorModal
                    open
                    value={normalizeCharacterCardData({
                        ...anchorCardEditorNode.metadata?.characterCard,
                        name: anchorCardEditorNode.metadata?.characterCard?.name || anchorCardEditorNode.title,
                    })}
                    title={`编辑角色卡 · ${anchorCardEditorNode.title || "角色卡"}`}
                    readOnly={Boolean(anchorCardEditorNode.metadata?.locked)}
                    saving={anchorCards.savingCard}
                    voices={anchorCards.userVoices}
                    canvasImages={canvasImageOptions}
                    canvasAudios={canvasAudioOptions}
                    sourceCardId={anchorCardEditorNode.metadata?.sourceCardId}
                    sourceCardRevision={anchorCardEditorNode.metadata?.sourceCardRevision}
                    remoteRevision={
                        anchorCardEditorNode.metadata?.sourceCardId
                            ? anchorCards.remoteRevisionById[anchorCardEditorNode.metadata.sourceCardId]
                            : undefined
                    }
                    onClose={() => setAnchorCardEditorNodeId(null)}
                    onSubmit={(next) => {
                        anchorCards.saveAnchorCardNodeData(anchorCardEditorNode.id, next);
                        setAnchorCardEditorNodeId(null);
                    }}
                    onUploadImage={anchorCards.uploadAnchorCardImage}
                    onUploadAudio={anchorCards.uploadAnchorCardAudio}
                    onSaveToLibrary={async (current) => {
                        anchorCards.saveAnchorCardNodeData(anchorCardEditorNode.id, current);
                        await anchorCards.saveNodeAnchorCardToLibrary(anchorCardEditorNode, current);
                    }}
                    onSyncFromLibrary={
                        anchorCardEditorNode.metadata?.sourceCardId
                            ? async () => {
                                await anchorCards.syncNodeAnchorCardFromLibrary(anchorCardEditorNode);
                            }
                            : undefined
                    }
                />
            ) : null}

            {anchorCardEditorNode?.type === CanvasNodeType.Product ? (
                <ProductCardEditorModal
                    open
                    value={normalizeProductCardData({
                        ...anchorCardEditorNode.metadata?.productCard,
                        name: anchorCardEditorNode.metadata?.productCard?.name || anchorCardEditorNode.title,
                    })}
                    title={`编辑商品卡 · ${anchorCardEditorNode.title || "商品卡"}`}
                    readOnly={Boolean(anchorCardEditorNode.metadata?.locked)}
                    saving={anchorCards.savingCard}
                    analyzing={anchorCards.analyzingProduct}
                    removingBgImageId={anchorCards.removingBgImageId}
                    sourceCardId={anchorCardEditorNode.metadata?.sourceCardId}
                    sourceCardRevision={anchorCardEditorNode.metadata?.sourceCardRevision}
                    remoteRevision={
                        anchorCardEditorNode.metadata?.sourceCardId
                            ? anchorCards.remoteRevisionById[anchorCardEditorNode.metadata.sourceCardId]
                            : undefined
                    }
                    onClose={() => setAnchorCardEditorNodeId(null)}
                    onSubmit={(next) => {
                        anchorCards.saveAnchorCardNodeData(anchorCardEditorNode.id, next);
                        setAnchorCardEditorNodeId(null);
                    }}
                    onUploadImage={anchorCards.uploadAnchorCardImage}
                    onRemoveBackgroundToCutout={anchorCards.removeProductImageBackgroundToCutout}
                    onAnalyzeImages={anchorCards.analyzeProductCardNodeImages}
                    onSaveToLibrary={async (current) => {
                        anchorCards.saveAnchorCardNodeData(anchorCardEditorNode.id, current);
                        await anchorCards.saveNodeAnchorCardToLibrary(anchorCardEditorNode, current);
                    }}
                    onSyncFromLibrary={
                        anchorCardEditorNode.metadata?.sourceCardId
                            ? async () => {
                                await anchorCards.syncNodeAnchorCardFromLibrary(anchorCardEditorNode);
                            }
                            : undefined
                    }
                />
            ) : null}

            <CanvasAnchorCardLibraryModal
                open={anchorCardLibraryOpen}
                defaultKind={anchorCardLibraryTab}
                characterCards={anchorCards.characterCards}
                productCards={anchorCards.productCards}
                loading={anchorCards.libraryLoading}
                selectedImageNode={selectedImageForCharacterPack}
                selectedAudioNode={selectedAudioForCharacterPack}
                onClose={() => {
                    assetInsertPositionRef.current = null;
                    setAnchorCardLibraryOpen(false);
                }}
                onRefresh={() => void anchorCards.refreshAnchorCardLibrary()}
                onCreateNew={(kind) => {
                    const pos = assetInsertPositionRef.current || undefined;
                    assetInsertPositionRef.current = null;
                    setAnchorCardLibraryOpen(false);
                    anchorCards.createAnchorCardNode(
                        kind === "character" ? CanvasNodeType.Character : CanvasNodeType.Product,
                        pos,
                    );
                }}
                onQuickCreateCharacter={async (options) => {
                    const pos = assetInsertPositionRef.current || undefined;
                    assetInsertPositionRef.current = null;
                    await anchorCards.quickCreateCharacterCard({ ...options, position: pos });
                }}
                onInsertCharacter={(record) => {
                    const pos = assetInsertPositionRef.current || undefined;
                    assetInsertPositionRef.current = null;
                    anchorCards.insertCharacterCardFromLibrary(record, pos);
                }}
                onInsertProduct={(record) => {
                    const pos = assetInsertPositionRef.current || undefined;
                    assetInsertPositionRef.current = null;
                    anchorCards.insertProductCardFromLibrary(record, pos);
                }}
            />
        </>
    );
}
