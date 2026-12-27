import { useCallback, useMemo, type MouseEvent as ReactMouseEvent } from "react";
import { CanvasTopBar } from "../../components/canvas-top-bar";
import { CanvasShareModal } from "../../components/canvas-share-modal";
import { CanvasFloatingNav } from "../../components/canvas-floating-nav";
import { CanvasSidePanel } from "../../components/canvas-side-panel";
import { InfiniteCanvas } from "../../components/mfncanvas";
import { CanvasGestureRenderWindow } from "../../components/canvas-gesture-render-window";
import { CanvasWorldLayers } from "../../components/canvas-world-layers";
import { CanvasLeaferGraphicsLayer } from "../../components/canvas-leafer-graphics-layer";
import { CanvasConnectionDrafts } from "../../components/canvas-connection-drafts";
import { CanvasConfigComposer } from "../../components/canvas-config-composer";
import { CanvasNodeReferenceBar } from "../../components/canvas-node-reference-bar";
import { CanvasNodePromptPanel, type CanvasVideoFrameOption } from "../../components/canvas-node-prompt-panel";
import type { CanvasVideoResourceOption } from "../../components/canvas-video-settings-popover";
import type { NodeGenerationInput } from "../../components/canvas-node-generation";
import type { CanvasResourceReference } from "../../utils/canvas-resource-references";
import { CanvasDirectorNodePanel } from "../../components/canvas-director-node-panel";
import { CanvasConfigNodePanel } from "../../components/canvas-config-node-panel";
import { ConnectionCreateMenu, NodeCreateMenu } from "../../components/canvas-node-create-menus";
import { saveRemoteUserDataNow } from "@/shared/runtime-bridge";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData } from "@/shared/types/canvas";
import { filterCanvasDisplayConnections } from "../../utils/canvas-connection-visibility";
import { getInputSummary } from "../../utils/canvas-node-helpers";
import { catalogVideoCapability, videoSupportsDraftFinalize } from "@/shared/lib/catalog-capability";
import { NODE_STATUS_LOADING, NODE_STATUS_SUCCESS } from "../canvas-page-shared";
import type { CanvasPageModel } from "../canvas-page-model";

const EMPTY_CONFIG_INPUTS: NodeGenerationInput[] = [];
const EMPTY_CONNECTED_NODES: CanvasNodeData[] = [];
const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const EMPTY_VIDEO_FRAME_OPTIONS: CanvasVideoFrameOption[] = [];
const EMPTY_VIDEO_RESOURCE_OPTIONS: CanvasVideoResourceOption[] = [];
const EMPTY_STRING_SET: ReadonlySet<string> = new Set();

/** CanvasPageStage：页面视图拆分组件，依赖通过 CanvasPageModel 显式注入。 */
export function CanvasPageStage({ view }: { view: CanvasPageModel }) {
    const { state, tasks, history, renderData, viewport: viewportDomain, nodeActions, nodeLayout, directorReference, imports, interactions } = view;
    const { navigate, containerRef, assetInsertPositionRef, draggedAssetPayloadRef, effectiveConfig, currentProject, theme, nodesRef, shareOpen, setShareOpen, nodes, viewport, canvasTool, size, selectedNodeIds, setSelectedNodeIds, selectedConnectionId, setSelectedConnectionId, hoveredNodeId, setHoveredNodeId, connectingParams, connectionTargetNodeId, connectionApproach, pendingConnectionCreate, selectionBox, setContextMenu, nodeCreatePosition, setNodeCreatePosition, backgroundMode, showImageInfo, hideNodeConnections, sidePanel, setSidePanel, sidePanelTab, shortcutsOpen, setShortcutsOpen, setAssetPickerOpen, setAssetPickerTab, setToolbarNodeId, setNodeImageSettingsOpen, dialogNodeId, setDialogNodeId, setOpenDirectorNodeId, setPreviewNodeId, setMediaVersionNodeId, agentPanel, setAgentPanel, setAssistantMounted, titleEditing, setTitleEditing, titleDraft, setTitleDraft, historyState, collapsingBatchIds, openingBatchIds, dropTargetGroupId, nodeStackOrder, referencePickerNodeId, isNodeDragging, projectId } = state;
    const { handleStopNode, executeGeneration, executeRetry } = tasks;
    const { undoCanvas, redoCanvas } = history;
    const { visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview, nodeById, activeNodeId, batchChildCountById, groupChildCountById, batchMotionById, relatedHighlight, visibleConnections, configInputsById, mentionReferencesByNodeId, mediaReferencePanel, connectedNodesByNodeId, referenceConnectedNodeIds, videoFrameOptionsByNodeId, videoResourceOptionsByNodeId } = renderData;
    const { toggleSidePanelTab } = viewportDomain;
    const { createNode, deselectCanvas, toggleBatchExpanded, setBatchPrimary, handleNodeContentChange, handleNodeTitleChange, handleNodePromptChange, handleConfigNodeChange, openTextEditor } = nodeActions;
    const { handleNodeResize, focusNode } = nodeLayout;
    const { disconnectNodeReference, moveNodeReference, startNodeReferenceSelection, selectNodeReference } = directorReference;
    const { handleUploadRequest, handleDrop, handleAssetInsert } = imports;
    const { createConnectedNode, createAndOpenProject, deleteCurrentProject, handleCanvasMouseDown, handleNodeMouseDown, handleConnectStart, startTitleEditing, finishTitleEditing, handleCanvasContextMenu, handleCanvasDoubleClick } = interactions;
    const filterConnections = useCallback((items: Parameters<typeof filterCanvasDisplayConnections>[0]) =>
        filterCanvasDisplayConnections(items, {
            enabled: hideNodeConnections,
            hoveredNodeId,
            selectedNodeIds,
            activeNodeId,
            selectedConnectionId,
        }), [activeNodeId, hideNodeConnections, hoveredNodeId, selectedConnectionId, selectedNodeIds]);

    const convertingDraftTaskIds = useMemo<ReadonlySet<string>>(() => {
        let taskIds: Set<string> | null = null;
        for (const item of nodes) {
            if (
                item.type === CanvasNodeType.Video &&
                !item.metadata?.videoDraft &&
                item.metadata?.videoDraftSourceTaskId &&
                (item.metadata.status === NODE_STATUS_LOADING || item.metadata.status === "stopping")
            ) {
                if (!taskIds) taskIds = new Set<string>();
                taskIds.add(item.metadata.videoDraftSourceTaskId);
            }
        }
        return taskIds ?? EMPTY_STRING_SET;
    }, [nodes]);

    const handleSelectConnection = useCallback((connectionId: string) => {
        setSelectedConnectionId(connectionId);
        setSelectedNodeIds(new Set());
        setToolbarNodeId(null);
        setContextMenu(null);
    }, [setContextMenu, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId]);

    const handleConnectionContextMenu = useCallback((event: ReactMouseEvent<SVGPathElement>, connection: CanvasConnection) => {
        setSelectedConnectionId(connection.id);
        setSelectedNodeIds(new Set());
        setToolbarNodeId(null);
        setContextMenu({ type: "connection", x: event.clientX, y: event.clientY, connectionId: connection.id });
    }, [setContextMenu, setSelectedConnectionId, setSelectedNodeIds, setToolbarNodeId]);

    const handleNodeHoverEnd = useCallback((nodeId: string) => {
        setHoveredNodeId((current) => (current === nodeId ? null : current));
    }, [setHoveredNodeId]);

    const handleRetryNode = useCallback((node: CanvasNodeData) => {
        void executeRetry(node);
    }, [executeRetry]);

    const handleUploadNode = useCallback((node: CanvasNodeData) => {
        handleUploadRequest(node.id);
    }, [handleUploadRequest]);

    const canConvertDraft = useCallback((node: CanvasNodeData) => Boolean(
        node.type === CanvasNodeType.Video &&
        node.metadata?.videoDraft &&
        node.metadata?.status === NODE_STATUS_SUCCESS &&
        node.metadata?.videoDraftSourceTaskId &&
        videoSupportsDraftFinalize(
            catalogVideoCapability(
                effectiveConfig,
                node.metadata.model || effectiveConfig.videoModel || effectiveConfig.model,
                node.metadata.channelId || effectiveConfig.videoChannelId,
            ),
        ),
    ), [effectiveConfig]);

    const handleConvertDraft = useCallback((draftNode: CanvasNodeData) => (
        executeGeneration(draftNode.id, "video", draftNode.metadata?.composerContent || "", draftNode.metadata?.videoDraftSourceTaskId)
    ), [executeGeneration]);

    const handleViewImage = useCallback((node: CanvasNodeData) => {
        setPreviewNodeId(node.id);
    }, [setPreviewNodeId]);

    const handleOpenMediaVersions = useCallback((node: CanvasNodeData) => {
        setMediaVersionNodeId(node.id);
    }, [setMediaVersionNodeId]);

    const handleNodeContextMenu = useCallback((event: ReactMouseEvent, id: string) => {
        event.preventDefault();
        event.stopPropagation();
        setContextMenu({ type: "node", x: event.clientX, y: event.clientY, nodeId: id });
    }, [setContextMenu]);

    const renderPanel = useCallback((panelNode: CanvasNodeData) => (
        panelNode.type === CanvasNodeType.Config ? (
            <CanvasConfigComposer
                value={panelNode.metadata?.composerContent ?? ""}
                inputs={configInputsById.get(panelNode.id) ?? EMPTY_CONFIG_INPUTS}
                onChange={(composerContent) => handleConfigNodeChange(panelNode.id, { composerContent })}
                onClose={() => setDialogNodeId(null)}
            >
                <CanvasNodeReferenceBar
                    nodeId={panelNode.id}
                    connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? EMPTY_CONNECTED_NODES}
                    onDisconnect={disconnectNodeReference}
                    onStartSelection={startNodeReferenceSelection}
                    movableIds={mediaReferencePanel?.movableIds}
                    onMove={moveNodeReference}
                />
            </CanvasConfigComposer>
        ) : panelNode.type === CanvasNodeType.Director ? null : (
            <CanvasNodePromptPanel
                node={panelNode}
                projectId={projectId}
                mentionReferences={mediaReferencePanel?.mentions ?? mentionReferencesByNodeId.get(panelNode.id) ?? EMPTY_MENTION_REFERENCES}
                connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? EMPTY_CONNECTED_NODES}
                movableReferenceIds={mediaReferencePanel?.movableIds}
                onMoveReference={moveNodeReference}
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
                onImageSettingsOpenChange={(open) => {
                    setNodeImageSettingsOpen(open);
                    if (open) setToolbarNodeId(null);
                }}
                onClose={() => setDialogNodeId(null)}
            />
        )
    ), [
        configInputsById,
        connectedNodesByNodeId,
        disconnectNodeReference,
        executeGeneration,
        executeRetry,
        handleConfigNodeChange,
        handleNodePromptChange,
        handleStopNode,
        mediaReferencePanel,
        mentionReferencesByNodeId,
        moveNodeReference,
        projectId,
        setDialogNodeId,
        setNodeImageSettingsOpen,
        setToolbarNodeId,
        startNodeReferenceSelection,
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

    return (
        <>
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
                onShare={() => setShareOpen(true)}
            />
            <CanvasShareModal
                projectId={projectId}
                open={shareOpen}
                onClose={() => setShareOpen(false)}
                beforeCreate={async () => {
                    await saveRemoteUserDataNow([projectId]);
                }}
            />
            <CanvasFloatingNav activeTab={sidePanelTab} panelOpen={sidePanel.open} onSelectTab={toggleSidePanelTab} />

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

            <InfiniteCanvas
                containerRef={containerRef}
                viewport={viewport}
                tool={canvasTool}
                backgroundMode={backgroundMode}
                controller={view.editor.viewport}
                onCanvasMouseDown={(event) => {
                    if (!referencePickerNodeId) handleCanvasMouseDown(event);
                }}
                onCanvasDeselect={referencePickerNodeId ? undefined : deselectCanvas}
                onCanvasDoubleClick={handleCanvasDoubleClick}
                onContextMenu={handleCanvasContextMenu}
                onDrop={handleDrop}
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
                    nodeById={nodeById}
                    selectionBox={selectionBox}
                    selectedNodeIds={selectedNodeIds}
                />
                <CanvasWorldLayers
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
                    connectionTargetNodeId={connectionTargetNodeId}
                    connectionApproach={connectionApproach}
                    nodeStackOrder={nodeStackOrder}
                    connectingParams={connectingParams}
                    referencePickerNodeId={referencePickerNodeId}
                    referenceConnectedNodeIds={referenceConnectedNodeIds}
                    dialogNodeId={dialogNodeId}
                    selectionBoxActive={Boolean(selectionBox)}
                    batchChildCountById={batchChildCountById}
                    groupChildCountById={groupChildCountById}
                    dropTargetGroupId={dropTargetGroupId}
                    collapsingBatchIds={collapsingBatchIds}
                    openingBatchIds={openingBatchIds}
                    batchMotionById={batchMotionById}
                    showImageInfo={showImageInfo}
                    mentionReferencesByNodeId={mentionReferencesByNodeId}
                    nodeDragging={isNodeDragging}
                    convertingDraftTaskIds={convertingDraftTaskIds}
                    renderPanel={renderPanel}
                    renderNodeContent={renderNodeContent}
                    onSelectConnection={handleSelectConnection}
                    onConnectionContextMenu={handleConnectionContextMenu}
                    onNodeMouseDown={handleNodeMouseDown}
                    onNodeHoverStart={setHoveredNodeId}
                    onNodeHoverEnd={handleNodeHoverEnd}
                    onConnectStart={handleConnectStart}
                    onNodeResize={handleNodeResize}
                    onNodeContentChange={handleNodeContentChange}
                    onNodeTitleChange={handleNodeTitleChange}
                    onToggleBatch={toggleBatchExpanded}
                    onSetBatchPrimary={setBatchPrimary}
                    onRetryNode={handleRetryNode}
                    onUploadNode={handleUploadNode}
                    canConvertDraft={canConvertDraft}
                    onConvertDraft={handleConvertDraft}
                    onViewImage={handleViewImage}
                    onOpenMediaVersions={handleOpenMediaVersions}
                    onOpenTextEditor={openTextEditor}
                    onSelectReference={selectNodeReference}
                    onNodeContextMenu={handleNodeContextMenu}
                />
                </>
                    )}
                </CanvasGestureRenderWindow>
            </InfiniteCanvas>
            <CanvasConnectionDrafts
                containerRef={containerRef}
                viewport={viewport}
                theme={theme}
                connectingParams={connectingParams}
                nodeById={nodeById}
            />
            {pendingConnectionCreate ? <ConnectionCreateMenu containerRef={containerRef} pending={pendingConnectionCreate} onCreate={(type) => createConnectedNode(type, pendingConnectionCreate)} disabledReason={(type) => interactions.connectionDisabledReason(type, pendingConnectionCreate)} onClose={() => view.editor.connection.close(pendingConnectionCreate)} /> : null}
            {nodeCreatePosition ? (
                <NodeCreateMenu
                    position={nodeCreatePosition}
                    containerRef={containerRef}
                    onCreate={(type) => {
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
                    onClose={() => setNodeCreatePosition(null)}
                />
            ) : null}
        </>
    );
}
