import { useCallback, useEffect, useLayoutEffect, useRef, useState, type DragEvent as ReactDragEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";
import { CanvasTopBar } from "../../components/canvas-top-bar";
import { CanvasShareModal } from "../../components/canvas-share-modal";
import { CanvasFloatingNav } from "../../components/canvas-floating-nav";
import { CanvasSidePanel, CANVAS_ASSET_DRAG_TYPE } from "../../components/canvas-side-panel";
import { InfiniteCanvas } from "../../components/mfncanvas";
import { CanvasFileDropOverlay } from "../../components/canvas-file-drop-overlay";
import { CanvasGestureRenderWindow } from "../../components/canvas-gesture-render-window";
import { CanvasAlignmentQueryProvider } from "../../components/canvas-alignment-query-context";
import { CanvasWorldLayers } from "../../components/canvas-world-layers";
import { CanvasLeaferGraphicsLayer } from "../../components/canvas-leafer-graphics-layer";
import { CanvasConnectionDrafts } from "../../components/canvas-connection-drafts";
import { CanvasConfigComposer } from "../../components/canvas-config-composer";
import { CanvasNodeReferenceBar, CANVAS_NODE_DRAG_MIME } from "../../components/canvas-node-reference-bar";
import { CanvasNodePromptPanel, type CanvasVideoFrameOption } from "../../components/canvas-node-prompt-panel";
import type { CanvasVideoResourceOption } from "../../components/canvas-video-settings-popover";
import type { NodeGenerationInput } from "../../canvas-generation-context";
import type { CanvasResourceReference } from "../../utils/canvas-resource-references";
import { CanvasDirectorNodePanel } from "../../components/canvas-director-node-panel";
import { CanvasConfigNodePanel } from "../../components/canvas-config-node-panel";
import { ConnectionCreateMenu, NodeCreateMenu } from "../../components/canvas-node-create-menus";
import { nodeSupportsBottomPanel } from "@/features/canvas/editor/node-registry";
import { saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { filterCanvasDisplayConnections } from "../../utils/canvas-connection-visibility";
import { getInputSummary } from "../../utils/canvas-node-helpers";
import type { CanvasPageModel } from "../canvas-page-model";

const EMPTY_CONFIG_INPUTS: NodeGenerationInput[] = [];
const EMPTY_CONNECTED_NODES: CanvasNodeData[] = [];
const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const EMPTY_VIDEO_FRAME_OPTIONS: CanvasVideoFrameOption[] = [];
const EMPTY_VIDEO_RESOURCE_OPTIONS: CanvasVideoResourceOption[] = [];

/** CanvasPageStage：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageStage({ view }: { view: CanvasPageModel }) {
    const { state, tasks, history, renderData, viewport: viewportDomain, nodeActions, stackActions, nodeLayout, directorReference, imports, interactions, extraTools, anchorCards } = view;
    const { navigate, message, containerRef, assetInsertPositionRef, draggedAssetPayloadRef, currentProject, isDraftProject, theme, nodesRef, shareOpen, setShareOpen, nodes, connections, viewport, canvasTool, size, selectedNodeIds, setSelectedNodeIds, selectedConnectionId, setSelectedConnectionId, reconnectingConnectionId, hoveredNodeId, setHoveredNodeId, connectingParams, connectionTargetNodeId, connectionApproach, pendingConnectionCreate, selectionBox, setContextMenu, nodeCreatePosition, setNodeCreatePosition, backgroundMode, connectionStyle, showImageInfo, hideNodeConnections, sidePanel, setSidePanel, sidePanelTab, shortcutsOpen, setShortcutsOpen, setAssetPickerOpen, setAssetPickerTab, setToolbarNodeId, setNodeImageSettingsOpen, dialogNodeId, setDialogNodeId, setOpenDirectorNodeId, previewNodeId, setPreviewNodeId, setMediaVersionNodeId, agentPanel, setAgentPanel, setAssistantMounted, titleEditing, setTitleEditing, titleDraft, setTitleDraft, historyState, collapsingBatchIds, openingBatchIds, dropTargetGroupId, nodeStackOrder, referencePickerNodeId, isNodeDragging, projectId, registerPendingConnectionMenuLeaveHandler } = state;

    // 当 xstate 从 pendingConnectionMenu 被任意转换抢占或取消时，同步释放 InteractionCoordinator 的 connection-menu 租约，杜绝画布交互死锁。
    useLayoutEffect(() => {
        return registerPendingConnectionMenuLeaveHandler(() => {
            if (view.editor.interaction.current?.kind === "connection-menu") {
                view.editor.interaction.cancel();
            }
        });
    }, [registerPendingConnectionMenuLeaveHandler, view.editor.interaction]);
    const { handleStopNode, executeGeneration, upgradeVideoDraftInPlace, executeRetry } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { hiddenGroupChildIds, hiddenRenderNodeIds, visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview, spatialIndex, nodeById, activeNodeId, batchChildCountById, groupChildCountById, groupCoverNodesById, batchMotionById, relatedHighlight, visibleConnections, configInputsById, mentionReferencesByNodeId, mediaReferencePanel, connectedNodesByNodeId, referenceConnectedNodeIds, videoFrameOptionsByNodeId, videoResourceOptionsByNodeId } = renderData;
    const { toggleSidePanelTab, getCanvasCenter } = viewportDomain;
    const { createNode, deleteNodes, deselectCanvas, toggleGroupCollapsed, changeGroupAccentColor, changeGroupFolderStyle, convertNoteToText, toggleBatchExpanded, setBatchPrimary, handleNodeContentChange, handleNodeTitleChange, handleNodePromptChange, handleConfigNodeChange, openTextEditor } = nodeActions;
    const { handleNodeResize, focusNode } = nodeLayout;
    const { disconnectNodeReference, moveNodeReference, replaceNodeReferenceWithNode, replaceNodeReferenceWithFile, addNodeReferenceWithFiles, openReferenceAssetPicker, startNodeReferenceSelection, selectNodeReference } = directorReference;
    const { handleUploadRequest, handleDrop, handleAssetInsert } = imports;
    const { createConnectedNode, createAndOpenProject, deleteCurrentProject, handleCanvasMouseDown, handleNodeMouseDown, handleSelectConnection, hitTestConnection, handleConnectStart, handleReconnectStart, startTitleEditing, finishTitleEditing, handleCanvasContextMenu, handleCanvasDoubleClick } = interactions;
    const filterConnections = useCallback((items: Parameters<typeof filterCanvasDisplayConnections>[0]) => {
        const visibleByGroup = hiddenGroupChildIds.size
            ? items.filter((conn) => !hiddenGroupChildIds.has(conn.fromNodeId) && !hiddenGroupChildIds.has(conn.toNodeId))
            : items;
        return filterCanvasDisplayConnections(visibleByGroup, {
            enabled: hideNodeConnections,
            hoveredNodeId,
            selectedNodeIds,
            activeNodeId,
            selectedConnectionId: selectedConnectionId || reconnectingConnectionId,
        });
    }, [activeNodeId, hiddenGroupChildIds, hideNodeConnections, hoveredNodeId, reconnectingConnectionId, selectedConnectionId, selectedNodeIds]);

    const [compactPanelWidth, setCompactPanelWidth] = useState<number | undefined>(undefined);
    const [fileDropActive, setFileDropActive] = useState(false);
    const fileDragDepthRef = useRef(0);
    useEffect(() => {
        setCompactPanelWidth(undefined);
    }, [dialogNodeId]);

    // 兜底清零外部文件拖放态，避免拖离浏览器窗口或异常结束时蒙层滞留。
    useEffect(() => {
        const resetFileDrop = () => {
            fileDragDepthRef.current = 0;
            setFileDropActive(false);
        };
        window.addEventListener("dragend", resetFileDrop);
        window.addEventListener("drop", resetFileDrop);
        window.addEventListener("blur", resetFileDrop);
        return () => {
            window.removeEventListener("dragend", resetFileDrop);
            window.removeEventListener("drop", resetFileDrop);
            window.removeEventListener("blur", resetFileDrop);
        };
    }, []);

    const isExternalFileDrag = useCallback((event: ReactDragEvent<HTMLDivElement>) => {
        const types = Array.from(event.dataTransfer?.types || []);
        if (!types.includes("Files")) return false;
        return !types.some(
            (type) =>
                type === CANVAS_ASSET_DRAG_TYPE ||
                type === CANVAS_NODE_DRAG_MIME ||
                type.startsWith("application/x-canvas-reference-"),
        );
    }, []);

    const handleFileDragEnter = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            if (!isExternalFileDrag(event)) return;
            fileDragDepthRef.current += 1;
            setFileDropActive(true);
        },
        [isExternalFileDrag],
    );

    const handleFileDragLeave = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            if (!isExternalFileDrag(event)) return;
            fileDragDepthRef.current = Math.max(0, fileDragDepthRef.current - 1);
            if (fileDragDepthRef.current === 0) setFileDropActive(false);
        },
        [isExternalFileDrag],
    );

    const handleFileDragOver = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            if (!isExternalFileDrag(event)) return;
            event.dataTransfer.dropEffect = "copy";
            if (!fileDropActive) setFileDropActive(true);
        },
        [fileDropActive, isExternalFileDrag],
    );

    const handleStageDrop = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            fileDragDepthRef.current = 0;
            setFileDropActive(false);
            handleDrop(event);
        },
        [handleDrop],
    );

    const handleConnectionContextMenu = useCallback((event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => {
        if (extraTools.batchConnectActive) {
            event.preventDefault();
            event.stopPropagation();
            return;
        }
        setSelectedConnectionId(connection.id);
        setSelectedNodeIds(new Set());
        setToolbarNodeId(null);
        setContextMenu({ type: "connection", x: event.clientX, y: event.clientY, connectionId: connection.id });
    }, [extraTools.batchConnectActive, setContextMenu, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId]);

    const handleNodeHoverEnd = useCallback((nodeId: string) => {
        setHoveredNodeId((current) => (current === nodeId ? null : current));
    }, [setHoveredNodeId]);

    const handleRetryNode = useCallback((node: CanvasNodeData) => {
        void executeRetry(node);
    }, [executeRetry]);

    const handleUploadNode = useCallback((node: CanvasNodeData) => {
        handleUploadRequest(node.id);
    }, [handleUploadRequest]);

    const handleViewImage = useCallback((node: CanvasNodeData) => {
        setPreviewNodeId(node.id);
    }, [setPreviewNodeId]);

    const handleOpenMediaVersions = useCallback((node: CanvasNodeData) => {
        setMediaVersionNodeId(node.id);
    }, [setMediaVersionNodeId]);

    const handleNodeContextMenu = useCallback((event: ReactMouseEvent, id: string) => {
        event.preventDefault();
        event.stopPropagation();
        if (extraTools.batchConnectActive) return;
        setContextMenu({ type: "node", x: event.clientX, y: event.clientY, nodeId: id });
    }, [extraTools.batchConnectActive, setContextMenu]);

    const handleRemoveBrokenNode = useCallback(
        (nodeId: string) => {
            deleteNodes(new Set([nodeId]));
        },
        [deleteNodes],
    );

    const renderPanel = useCallback((panelNode: CanvasNodeData) => {
        if (!nodeSupportsBottomPanel(panelNode.type)) return null;
        return panelNode.type === CanvasNodeType.Config ? (
            <CanvasConfigComposer
                value={panelNode.metadata?.composerContent ?? ""}
                references={mediaReferencePanel?.mentions ?? mentionReferencesByNodeId.get(panelNode.id) ?? EMPTY_MENTION_REFERENCES}
                onChange={(composerContent) => handleConfigNodeChange(panelNode.id, { composerContent })}
                onClose={() => setDialogNodeId(null)}
            >
                <CanvasNodeReferenceBar
                    nodeId={panelNode.id}
                    connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? EMPTY_CONNECTED_NODES}
                    allNodes={nodes}
                    connections={connections}
                    onDisconnect={disconnectNodeReference}
                    onStartSelection={startNodeReferenceSelection}
                    onUploadFiles={(targetId, files) => void addNodeReferenceWithFiles(targetId, files)}
                    onOpenAssetPicker={openReferenceAssetPicker}
                    movableIds={mediaReferencePanel?.movableIds}
                    onMove={moveNodeReference}
                    onReplaceReferenceWithNode={(oldId, newId) => replaceNodeReferenceWithNode(panelNode.id, oldId, newId)}
                    onReplaceReferenceWithFile={(oldId, file) => void replaceNodeReferenceWithFile(panelNode.id, oldId, file)}
                />
            </CanvasConfigComposer>
        ) : (
            <CanvasNodePromptPanel
                node={panelNode}
                projectId={projectId}
                mentionReferences={mediaReferencePanel?.mentions ?? mentionReferencesByNodeId.get(panelNode.id) ?? EMPTY_MENTION_REFERENCES}
                connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? EMPTY_CONNECTED_NODES}
                allNodes={nodes}
                connections={connections}
                movableReferenceIds={mediaReferencePanel?.movableIds}
                onMoveReference={moveNodeReference}
                onReplaceReferenceWithNode={replaceNodeReferenceWithNode}
                onReplaceReferenceWithFile={(targetId, oldId, file) => void replaceNodeReferenceWithFile(targetId, oldId, file)}
                videoFrameOptions={videoFrameOptionsByNodeId.get(panelNode.id) ?? EMPTY_VIDEO_FRAME_OPTIONS}
                videoResourceOptions={videoResourceOptionsByNodeId.get(panelNode.id) ?? EMPTY_VIDEO_RESOURCE_OPTIONS}
                onPromptChange={handleNodePromptChange}
                onConfigChange={handleConfigNodeChange}
                onGenerate={(nodeId, mode, prompt) => {
                    if (panelNode.metadata?.status === "stopped" && !prompt.trim()) void executeRetry(panelNode);
                    else void executeGeneration(nodeId, mode, prompt);
                }}
                onStop={handleStopNode}
                onDisconnectReference={disconnectNodeReference}
                onStartReferenceSelection={startNodeReferenceSelection}
                onUploadReferenceFiles={(targetId, files) => void addNodeReferenceWithFiles(targetId, files)}
                onOpenReferenceAssetPicker={openReferenceAssetPicker}
                onImageSettingsOpenChange={(open) => {
                    setNodeImageSettingsOpen(open);
                    if (open) setToolbarNodeId(null);
                }}
                onUpgradeVideoDraft={upgradeVideoDraftInPlace}
                onCompactPanelWidthChange={setCompactPanelWidth}
                onClose={() => setDialogNodeId(null)}
            />
        );
    }, [
        addNodeReferenceWithFiles,
        connectedNodesByNodeId,
        connections,
        disconnectNodeReference,
        executeGeneration,
        executeRetry,
        handleConfigNodeChange,
        handleNodePromptChange,
        handleStopNode,
        mediaReferencePanel,
        mentionReferencesByNodeId,
        moveNodeReference,
        nodes,
        openReferenceAssetPicker,
        projectId,
        replaceNodeReferenceWithFile,
        replaceNodeReferenceWithNode,
        setDialogNodeId,
        setNodeImageSettingsOpen,
        setToolbarNodeId,
        startNodeReferenceSelection,
        upgradeVideoDraftInPlace,
        videoFrameOptionsByNodeId,
        videoResourceOptionsByNodeId,
    ]);

    const renderNodeContent = useCallback((contentNode: CanvasNodeData) => (
        contentNode.type === CanvasNodeType.Director ? (
            <CanvasDirectorNodePanel onOpen={() => setOpenDirectorNodeId(contentNode.id)} />
        ) : (
            <CanvasConfigNodePanel
                node={contentNode}
                projectId={projectId}
                inputs={(configInputsById.get(contentNode.id) ?? EMPTY_CONFIG_INPUTS).flatMap(({ nodeId }) => nodeById.get(nodeId) ?? [])}
                inputSummary={getInputSummary(configInputsById.get(contentNode.id) ?? EMPTY_CONFIG_INPUTS)}
                videoFrameOptions={videoFrameOptionsByNodeId.get(contentNode.id) ?? EMPTY_VIDEO_FRAME_OPTIONS}
                videoResourceOptions={videoResourceOptionsByNodeId.get(contentNode.id) ?? EMPTY_VIDEO_RESOURCE_OPTIONS}
                onConfigChange={handleConfigNodeChange}
                onComposerToggle={() => setDialogNodeId((current) => (current === contentNode.id ? null : contentNode.id))}
                onGenerate={(nodeId) => {
                    const target = nodesRef.current.find((item) => item.id === nodeId);
                    void executeGeneration(nodeId, target?.metadata?.generationMode || "image", target?.metadata?.composerContent ?? "");
                }}
            />
        )
    ), [
        configInputsById,
        executeGeneration,
        handleConfigNodeChange,
        nodeById,
        nodesRef,
        projectId,
        setDialogNodeId,
        setOpenDirectorNodeId,
        videoFrameOptionsByNodeId,
        videoResourceOptionsByNodeId,
    ]);

    const handleStageNodeMouseDown = useCallback(
        (event: ReactPointerEvent, nodeId: string) => {
            if (extraTools.batchConnectActive) {
                if (event.button !== 0) return;
                event.preventDefault();
                event.stopPropagation();
                extraTools.completeBatchConnect(nodeId);
                return;
            }
            handleNodeMouseDown(event, nodeId);
        },
        [extraTools, handleNodeMouseDown],
    );

    // 批量连线态下点击任意空白处（左键/修饰键/抓手单击/右键单击/双击）统一退出 batchConnecting 回到 idle。
    const handleStageCanvasMouseDown = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            if (referencePickerNodeId) return;
            if (extraTools.batchConnectActive) {
                extraTools.cancelBatchConnect();
                return;
            }
            handleCanvasMouseDown(event);
        },
        [extraTools, handleCanvasMouseDown, referencePickerNodeId],
    );

    const handleStageCanvasDeselect = useCallback(() => {
        if (extraTools.batchConnectActive) {
            extraTools.cancelBatchConnect();
            return;
        }
        deselectCanvas();
    }, [deselectCanvas, extraTools]);

    const handleStageCanvasContextMenu = useCallback(
        (event: ReactMouseEvent) => {
            if (extraTools.batchConnectActive) {
                event.preventDefault();
                extraTools.cancelBatchConnect();
                return;
            }
            handleCanvasContextMenu(event);
        },
        [extraTools, handleCanvasContextMenu],
    );

    const handleStageCanvasDoubleClick = useCallback(
        (event: ReactMouseEvent<HTMLDivElement>) => {
            if (extraTools.batchConnectActive) {
                extraTools.cancelBatchConnect();
                return;
            }
            handleCanvasDoubleClick(event);
        },
        [extraTools, handleCanvasDoubleClick],
    );

    return (
        <>
            {!extraTools.focusMode ? (
                <CanvasTopBar
                    projectId={projectId}
                    title={currentProject?.title || "未命名画布"}
                    titleDraft={titleDraft}
                    isTitleEditing={titleEditing}
                    onTitleDraftChange={setTitleDraft}
                    onStartTitleEditing={startTitleEditing}
                    onFinishTitleEditing={finishTitleEditing}
                    onCancelTitleEditing={() => setTitleEditing(false)}
                    canUndo={historyState.canUndo}
                    canRedo={historyState.canRedo}
                    onHome={() => navigate("/")}
                    onProjects={() => navigate("/canvas")}
                    onCreateProject={createAndOpenProject}
                    onDeleteProject={deleteCurrentProject}
                    onImportImage={() => handleUploadRequest()}
                    onUndo={undoCanvas}
                    onRedo={redoCanvas}
                    shortcutsOpen={shortcutsOpen}
                    onShortcutsOpenChange={setShortcutsOpen}
                    assistantCollapsed={!agentPanel.open}
                    onExpandAssistant={() => {
                        setAssistantMounted(true);
                        setAgentPanel((current) => ({ ...current, open: true }));
                    }}
                    onShare={() => {
                        if (isDraftProject) {
                            message.info("空白画布尚未保存，请先添加内容后再分享");
                            return;
                        }
                        setShareOpen(true);
                    }}
                    onOpenHistory={() => extraTools.setHistoryOpen(true)}
                />
            ) : null}
            <CanvasShareModal
                projectId={projectId}
                open={shareOpen && !isDraftProject}
                isDraft={isDraftProject}
                onClose={() => setShareOpen(false)}
                beforeCreate={async () => {
                    if (isDraftProject) return false;
                    await saveRemoteUserDataNow([projectId]);
                }}
            />
            {!extraTools.focusMode ? (
                <>
                    <CanvasFloatingNav
                        activeTab={sidePanelTab}
                        panelOpen={sidePanel.open}
                        onSelectTab={toggleSidePanelTab}
                        onCreateNode={(type) => {
                            if (type === CanvasNodeType.Character) {
                                assetInsertPositionRef.current = getCanvasCenter();
                                anchorCards.openAnchorCardLibrary("character");
                                return;
                            }
                            createNode(type, getCanvasCenter());
                        }}
                        onUpload={() => handleUploadRequest(undefined, getCanvasCenter())}
                        onOpenAssetLibrary={() => {
                            assetInsertPositionRef.current = getCanvasCenter();
                            setAssetPickerTab("library");
                            setAssetPickerOpen(true);
                        }}
                        onOpenAnchorCardLibrary={() => {
                            assetInsertPositionRef.current = getCanvasCenter();
                            anchorCards.openAnchorCardLibrary("character");
                        }}
                        onOpenPoseLibrary={() => {
                            assetInsertPositionRef.current = getCanvasCenter();
                            extraTools.setPoseLibraryOpen(true);
                        }}
                        onOpenDrawingBoard={() => {
                            extraTools.openNewDrawingBoard(getCanvasCenter());
                        }}
                    />

                    <CanvasSidePanel
                        nodes={nodes}
                        selectedNodeIds={selectedNodeIds}
                        open={sidePanel.open}
                        tab={sidePanelTab}
                        width={sidePanel.width}
                        onWidthChange={(width) => setSidePanel((current) => ({ ...current, width }))}
                        onFocusNode={focusNode}
                        onAssetDragStart={(payload) => {
                            draggedAssetPayloadRef.current = payload;
                        }}
                        onAssetDragEnd={() => {
                            window.setTimeout(() => {
                                draggedAssetPayloadRef.current = null;
                            }, 0);
                        }}
                        onInsertAsset={handleAssetInsert}
                    />
                </>
            ) : null}

            <InfiniteCanvas
                containerRef={containerRef}
                viewport={viewport}
                tool={canvasTool}
                backgroundMode={backgroundMode}
                controller={view.editor.viewport}
                hitTestConnection={referencePickerNodeId || extraTools.batchConnectActive ? undefined : hitTestConnection}
                onConnectionSelect={referencePickerNodeId || extraTools.batchConnectActive ? undefined : handleSelectConnection}
                onCanvasMouseDown={handleStageCanvasMouseDown}
                onCanvasDeselect={referencePickerNodeId ? undefined : handleStageCanvasDeselect}
                onCanvasDoubleClick={handleStageCanvasDoubleClick}
                onContextMenu={handleStageCanvasContextMenu}
                onFileDragEnter={handleFileDragEnter}
                onFileDragLeave={handleFileDragLeave}
                onFileDragOver={handleFileDragOver}
                onDrop={handleStageDrop}
            >
                <CanvasGestureRenderWindow
                    containerRef={containerRef}
                    viewport={viewport}
                    size={size}
                    query={queryGesturePreview}
                    connections={visibleConnections}
                    filterConnections={filterConnections}
                >
                    {(gestureNodes, gestureConnections) => (
                <>
                <CanvasLeaferGraphicsLayer
                    containerRef={containerRef}
                    viewport={viewport}
                    theme={theme}
                    connections={gestureConnections}
                    connectionStyle={connectionStyle}
                    reconnectingConnectionId={reconnectingConnectionId}
                    nodeById={nodeById}
                    selectionBox={selectionBox}
                    selectedNodeIds={selectedNodeIds}
                />
                <CanvasAlignmentQueryProvider
                    snapshot={{
                        nodes,
                        nodeById,
                        spatialIndex,
                        hiddenIds: hiddenRenderNodeIds,
                        viewport,
                        size,
                        container: containerRef.current,
                    }}
                >
                <CanvasWorldLayers
                    projectId={projectId}
                    containerRef={containerRef}
                    nodes={nodes}
                    visibleNodes={visibleNodes}
                    visibleNodeIds={visibleNodeIds}
                    visibleConnections={gestureConnections}
                    gestureNodes={gestureNodes}
                    nodeById={nodeById}
                    nodeRenderLODById={nodeRenderLODById}
                    viewportScale={viewport.k}
                    selectedNodeIds={selectedNodeIds}
                    relatedNodeIds={relatedHighlight.nodeIds}
                    relatedConnectionIds={relatedHighlight.connectionIds}
                    activeNodeId={activeNodeId}
                    selectedConnectionId={selectedConnectionId}
                    hitTestConnection={referencePickerNodeId ? undefined : hitTestConnection}
                    connectionStyle={connectionStyle}
                    reconnectingConnectionId={reconnectingConnectionId}
                    connectionTargetNodeId={connectionTargetNodeId}
                    connectionApproach={connectionApproach}
                    nodeStackOrder={nodeStackOrder}
                    connectingParams={connectingParams}
                    referencePickerNodeId={referencePickerNodeId}
                    referenceConnectedNodeIds={referenceConnectedNodeIds}
                    dialogNodeId={dialogNodeId}
                    panelWidth={compactPanelWidth}
                    fullscreenPreviewOpen={Boolean(previewNodeId)}
                    selectionBoxActive={Boolean(selectionBox)}
                    batchChildCountById={batchChildCountById}
                    groupChildCountById={groupChildCountById}
                    groupCoverNodesById={groupCoverNodesById}
                    dropTargetGroupId={dropTargetGroupId}
                    collapsingBatchIds={collapsingBatchIds}
                    openingBatchIds={openingBatchIds}
                    batchMotionById={batchMotionById}
                    showImageInfo={showImageInfo}
                    connectedNodesByNodeId={connectedNodesByNodeId}
                    mentionReferencesByNodeId={mentionReferencesByNodeId}
                    nodeDragging={isNodeDragging}
                    renderPanel={renderPanel}
                    renderNodeContent={renderNodeContent}
                    onSelectConnection={handleSelectConnection}
                    onConnectionContextMenu={handleConnectionContextMenu}
                    onReconnectStart={handleReconnectStart}
                    onNodeMouseDown={handleStageNodeMouseDown}
                    onNodeHoverStart={setHoveredNodeId}
                    onNodeHoverEnd={handleNodeHoverEnd}
                    onConnectStart={handleConnectStart}
                    onNodeResize={handleNodeResize}
                    onNodeContentChange={handleNodeContentChange}
                    onUpdateNodeMetadata={handleConfigNodeChange}
                    onNodeTitleChange={handleNodeTitleChange}
                    onToggleGroupCollapsed={toggleGroupCollapsed}
                    onOpenStackFocus={stackActions.openStackFocus}
                    onConvertNoteToText={convertNoteToText}
                    onChangeGroupAccentColor={changeGroupAccentColor}
                    onChangeGroupFolderStyle={changeGroupFolderStyle}
                    onToggleBatch={toggleBatchExpanded}
                    onSetBatchPrimary={setBatchPrimary}
                    onRetryNode={handleRetryNode}
                    onUploadNode={handleUploadNode}
                    onViewImage={handleViewImage}
                    onCapturePanoramaView={extraTools.handlePanoramaCaptureCurrentView}
                    onExportPanoramaFourViews={extraTools.handlePanoramaExportFourViews}
                    onOpenMediaVersions={handleOpenMediaVersions}
                    onOpenTextEditor={openTextEditor}
                    onEditAnchorCard={anchorCards.openAnchorCardEditor}
                    anchorCardRemoteRevisions={anchorCards.remoteRevisionById}
                    onSelectReference={selectNodeReference}
                    onNodeContextMenu={handleNodeContextMenu}
                    onRemoveNode={handleRemoveBrokenNode}
                />
                </CanvasAlignmentQueryProvider>
                </>
                    )}
                </CanvasGestureRenderWindow>
            </InfiniteCanvas>
            <CanvasFileDropOverlay active={fileDropActive} />
            <CanvasConnectionDrafts
                containerRef={containerRef}
                viewport={viewport}
                theme={theme}
                connectingParams={connectingParams}
                connectionStyle={connectionStyle}
                nodeById={nodeById}
            />
            {pendingConnectionCreate ? <ConnectionCreateMenu containerRef={containerRef} pending={pendingConnectionCreate} onCreate={(type) => createConnectedNode(type, pendingConnectionCreate)} disabledReason={(type) => interactions.connectionDisabledReason(type, pendingConnectionCreate)} onClose={() => view.editor.connection.close(pendingConnectionCreate)} /> : null}
            {nodeCreatePosition ? (
                <NodeCreateMenu
                    position={nodeCreatePosition}
                    containerRef={containerRef}
                    onCreate={(type) => {
                        if (type === CanvasNodeType.Character) {
                            assetInsertPositionRef.current = nodeCreatePosition;
                            setNodeCreatePosition(null);
                            anchorCards.openAnchorCardLibrary("character");
                            return;
                        }
                        createNode(type, nodeCreatePosition);
                        setNodeCreatePosition(null);
                    }}
                    onUpload={() => {
                        handleUploadRequest(undefined, nodeCreatePosition);
                        setNodeCreatePosition(null);
                    }}
                    onOpenAssetLibrary={() => {
                        assetInsertPositionRef.current = nodeCreatePosition;
                        setNodeCreatePosition(null);
                        setAssetPickerTab("library");
                        setAssetPickerOpen(true);
                    }}
                    onOpenAnchorCardLibrary={() => {
                        assetInsertPositionRef.current = nodeCreatePosition;
                        setNodeCreatePosition(null);
                        anchorCards.openAnchorCardLibrary("character");
                    }}
                    onOpenPoseLibrary={() => {
                        assetInsertPositionRef.current = nodeCreatePosition;
                        setNodeCreatePosition(null);
                        extraTools.setPoseLibraryOpen(true);
                    }}
                    onOpenDrawingBoard={() => {
                        const targetPosition = nodeCreatePosition;
                        setNodeCreatePosition(null);
                        extraTools.openNewDrawingBoard(targetPosition);
                    }}
                    onClose={() => setNodeCreatePosition(null)}
                />
            ) : null}
        </>
    );
}
