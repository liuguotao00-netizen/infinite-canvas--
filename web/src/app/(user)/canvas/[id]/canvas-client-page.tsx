"use client";

import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { ChangeEvent as ReactChangeEvent, Dispatch, DragEvent as ReactDragEvent, MouseEvent as ReactMouseEvent, PointerEvent as ReactPointerEvent, SetStateAction } from "react";
import { useNavigate, useParams } from "react-router";
import { ChevronLeft, ChevronRight, Download, Globe2, Home, ImageIcon, Images, Layers3, Maximize, Menu, Bot, Music2, Pause, Play, Plus, Redo2, Settings2, Sparkles, Trash2, Type, Undo2, Upload, Video, Volume2, VolumeX, X } from "lucide-react";
import { saveAs } from "file-saver";

import { stopCanvasTask } from "@/services/api/canvas-tasks";
import { getCanvasSyncStatus } from "@/services/api/user-data";
import { canvasEditLeases } from "@/services/canvas-edit-leases";
import { startCanvasSyncPolling } from "@/services/canvas-sync-polling";
import { subscribeCanvasRealtime } from "@/services/canvas-realtime";
import { hasRemoteUserDataSyncSession, loadAssetsForUse, loadCanvasProjectForEditing, refreshRemoteCanvasProject, saveRemoteUserDataNow, subscribeRemoteUserDataReady } from "@/services/user-data-sync";
import { waitForCanvasSync } from "@/lib/canvas/sync-recovery";
import { CanvasCollaborationLayer } from "../components/canvas-collaboration-layer";
import { CanvasActiveTaskPanel } from "../components/canvas-active-task-panel";
import { useCanvasActiveTasks } from "./use-canvas-active-tasks";
import { useCanvasImageRotation } from "./use-canvas-image-rotation";
import { createFileUploadPlaceholder } from "@/lib/canvas/canvas-file-upload";
import { registerUploadPreview, releaseUploadPreview } from "@/services/canvas-upload-preview";
import { useCanvasRenderWindow } from "./use-canvas-render-window";
import { repairMissingCanvasAssets } from "@/services/canvas-asset-repair";
import { canvasResourceIds, clearMissingCanvasResources, findMissingCanvasResources } from "@/services/canvas-missing-resources";
import { createCanvasGenerationLiveProjectAdapter, registerCanvasGenerationLiveProject } from "@/services/canvas-generation-consumer";
import { layoutCanvasAuto } from "@/lib/canvas/canvas-layout";
import { applyCanvasLiveViewport } from "@/lib/canvas/canvas-live-viewport";
import { CANVAS_MAX_SCALE, CANVAS_MIN_SCALE } from "@/lib/canvas/canvas-view-controls";
import { imageWheelSize } from "@/lib/canvas/canvas-image-wheel-resize";
import { canvasWheelBelongsToViewport } from "@/lib/canvas/canvas-wheel-intent";
import { getActiveUserScope } from "@/lib/user-scope";
import { useCanvasGenerationExecutor } from "../use-canvas-generation-executor";
import {
    applyCanvasAudioTaskUpdate,
    applyCanvasImageTaskConnections,
    applyCanvasImageTaskUpdate,
    applyCanvasVideoTaskUpdate,
    applyGenerationTaskResultToNodes,
    shouldReportGenerationTaskPersistError,
    buildGenerationConfig,
    canvasNodeHasDurableGenerationResult,
    canvasStoredTaskCompleted,
    canvasTaskFailed,
    canvasTaskMediaURL,
    canvasVideoTaskId,
    getGenerationCount,
    type CanvasNodeTaskRun,
    type CanvasTaskMediaSize,
} from "../canvas-generation-task-sync";
import { type CanvasImageTask } from "@/services/api/image";
import { type CanvasAudioTask } from "@/services/api/audio";
import { VIDEO_POLL_INTERVAL_MS, type VideoResponse } from "@/services/api/video";
import { defaultConfig, type AiConfig, useConfigStore, useEffectiveConfig } from "@/stores/use-config-store";
import { collectImageStorageKeys, deleteImagePreviews, deleteStoredImages, deleteUnusedImagePreviews, ensureImagePreview, downloadGeneratedImage, resolveImageUrl, uploadImage, uploadRemoteImageToServer, type UploadedImage } from "@/services/image-storage";
import { downloadRemoteMedia, readVideoMeta, resolveMediaUrl, uploadMediaFile, uploadRemoteMediaToServer, type UploadedFile } from "@/services/file-storage";
import { nanoid } from "nanoid";
import { LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import { consumeGenerationTaskAgent, ensureCanvasNodeAsset, retryCanvasAssetSyncAfterRateLimit } from "@/services/generation-task-assets";
import { getDataUrlByteSize, readImageMeta } from "@/lib/image-utils";
import { useResourceAccessUrl } from "@/hooks/use-resource-access-url";
import { BRAND_NAME } from "@/constant/brand";
import { formatCanvasBrowserTitle } from "@/lib/canvas/canvas-mention-display";
import { isolateCopiedNodeMetadata, nextCopiedNodeTitle } from "@/lib/canvas/canvas-node-copy";
import { canvasGlassPanelSurface, canvasGlassSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes, type CanvasBackgroundMode } from "@/lib/canvas-theme";
import { DailyCheckinButton } from "@/components/layout/daily-checkin-button";
import { UserStatusActions } from "@/components/layout/user-status-actions";
import { useAssetStore } from "@/stores/use-asset-store";
import { useUserStore } from "@/stores/use-user-store";
import { useThemeStore } from "@/stores/use-theme-store";
import { cropDataUrl, splitDataUrl, upscaleDataUrl } from "../utils/canvas-image-data";
import { fitNodeSize, nodeSizeFromRatio } from "../utils/canvas-node-size";
import { captureVideoFrame, type VideoFramePosition } from "../utils/canvas-video-frame";
import { PANORAMA_IMAGE_SIZE, PANORAMA_NODE_SIZE, isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import { filterCanvasDisplayConnections, persistCanvasHideNodeConnections, readCanvasHideNodeConnections } from "../utils/canvas-connection-visibility";
import { GROUP_PADDING, findContainingGroupId, findGroupDropTarget, getNodeBounds, snapNodesIntoGroup } from "../utils/canvas-group";
import {
    calculateCanvasAlignment,
    createCanvasAlignmentContext,
    type CanvasAlignmentContext,
    type CanvasAlignmentGuides,
} from "../utils/canvas-alignment";
import { App, Button, Dropdown, Modal, Slider } from "antd";
import { catalogVideoCapability, videoDurationHint, videoSecondsAllowed, videoSupportsDraftFinalize } from "@/lib/catalog-capability";
import { metadataFromConfig, nodeCanvasGenerationMode, readNodeGenerationSpec, synchronizeGenerationSpec } from "@/lib/canvas/generation-contract";
import { useCanvasImageLayerGroups } from "../use-canvas-image-layer-groups";
import { NODE_DEFAULT_SIZE, getNodeSpec } from "../constants";
import { CanvasConfigComposer, CONFIG_REFERENCE_PATTERN } from "../components/canvas-config-composer";
import { CanvasConfigNodePanel } from "../components/canvas-config-node-panel";
import { CanvasDirector } from "../components/canvas-director";
import { CanvasDirectorNodePanel } from "../components/canvas-director-node-panel";
import { CanvasAssistantPanel } from "../components/canvas-assistant-panel";
import { CanvasNodeContextMenu } from "../components/canvas-context-menu";
import { CanvasNodeAngleDialog } from "../components/canvas-node-angle-dialog";
import { CanvasNodeCropDialog, type CanvasImageCropRect } from "../components/canvas-node-crop-dialog";
import { CanvasNodeLayerDecompositionDialog } from "../components/canvas-node-layer-decomposition-dialog";
import { CanvasNodeRegionEditDialog } from "../components/canvas-node-region-edit-dialog";
import { layerGroupFromChildren } from "@/lib/canvas/canvas-image-layers";
import { CanvasNodeMaskEditDialog } from "../components/canvas-node-mask-edit-dialog";
import { CanvasNodeSplitDialog, type CanvasImageSplitParams } from "../components/canvas-node-split-dialog";
import { CanvasNodeUpscaleDialog, type CanvasImageUpscaleParams } from "../components/canvas-node-upscale-dialog";
import { buildNodeGenerationContext, buildNodeGenerationInputs, type NodeGenerationInput } from "../components/canvas-node-generation";
import { CanvasNodeHoverToolbar, CanvasNodeInfoModal } from "../components/canvas-node-hover-toolbar";
import { InfiniteCanvas } from "../components/mfncanvas";
import { CanvasWorldLayers } from "../components/canvas-world-layers";
import { applyAdoptedMediaVersion, applyRemovedMediaVersion, CanvasMediaVersionModal, extractedMediaVersionNode } from "../components/canvas-media-version-modal";
import { recordReplacedMediaVersion } from "@/lib/canvas/canvas-media-versions";
import { CanvasGestureRenderWindow } from "../components/canvas-gesture-render-window";
import { CanvasNodePromptPanel, type CanvasNodeGenerationMode, type CanvasVideoFrameOption } from "../components/canvas-node-prompt-panel";
import { CanvasNodeReferenceBar } from "../components/canvas-node-reference-bar";
import type { CanvasVideoResourceOption } from "../components/canvas-video-settings-popover";
import { CanvasToolbar } from "../components/canvas-toolbar";
import { AssetPickerModal, type AssetPickerTab } from "@/components/assets/asset-picker-modal";
import { CanvasFloatingNav, type CanvasFloatingNavTab } from "../components/canvas-floating-nav";
import { CanvasFreeformEmptyState } from "../components/canvas-freeform-empty-state";
import { CanvasSyncStatus } from "../components/canvas-sync-status";
import { CanvasMinimap } from "../components/canvas-minimap";
import { CanvasZoomControls } from "../components/canvas-zoom-controls";
import { CANVAS_ASSET_DRAG_TYPE, CanvasSidePanel } from "../components/canvas-side-panel";
import { DEFAULT_CANVAS_AGENT_PANEL, DEFAULT_CANVAS_SIDE_PANEL, useCanvasStore } from "@/stores/use-canvas-store";
import { useCanvasUiStore } from "../stores/use-canvas-ui-store";
import { assistantReferenceContentFromNode, buildAllCanvasResourceReferences, buildNodeMentionReferences, canvasNodePrompt, getConnectedConfigResourceNodes, getContextResourceNodes, isCanvasReferenceNode, setNodeReferenceOrder } from "../utils/canvas-resource-references";
import { buildCanvasAgentContext } from "../agent/canvas-agent-context";
import type { CanvasAgentAction, CanvasAgentToolResult } from "../agent/canvas-agent-tools";
import {
    CanvasNodeType,
    type CanvasAgentConfig,
    type CanvasAgentState,
    type CanvasAssistantImage,
    type CanvasAssistantReference,
    type CanvasAssistantSession,
    type CanvasConnection,
    type CanvasDirectorCapture,
    type CanvasDirectorPanorama,
    type CanvasDirectorVideo,
    type CanvasNodeData,
    type CanvasNodeMetadata,
    type CanvasPendingAgentRequest,
    type ConnectionHandle,
    type ContextMenuState,
    type InsertAssetPayload,
    type Position,
    type SelectionBox,
    type ViewportTransform,
} from "@/types/canvas";
import { audioExtension, audioMetadata, getConnectionTargetAnchor, getInputSummary, getNextDirectorOutputY, imageMetadata, isAudioFile, isHiddenBatchChild, normalizeConnection, videoMetadata } from "../utils/canvas-node-helpers";
import { ConnectionCreateMenu, NodeCreateMenu } from "../components/canvas-node-create-menus";
import { applyBatchPrimary, applyNodeConfigPatch, buildImportedVideoNode, createCanvasNode, fitCanvasMediaNode, formatPreviewTime, syncAssistantReferences } from "../utils/canvas-node-helpers";
import { canvasAgentNodeSummary, canvasAgentTaskSummary, canvasAgentVideoDurationHint, canvasRecoverableTaskId, resetInterruptedGeneration, validateCanvasAgentVideoSeconds } from "../utils/canvas-agent-summaries";
import { FullscreenPreview } from "../components/canvas-fullscreen-preview";
import { CanvasTopBar } from "../components/canvas-top-bar";
import { CanvasShareModal } from "../components/canvas-share-modal";
import { CANVAS_CLIPBOARD_TYPE, EMPTY_BATCH_METADATA, type CanvasClipboard } from "../utils/canvas-clipboard";
import { useCanvasClipboard } from "./use-canvas-clipboard";
import { useCanvasShortcuts } from "./use-canvas-shortcuts";
import { useCanvasDrag } from "./use-canvas-drag";

const CanvasPanoramaViewer = lazy(() => import("../components/canvas-panorama-viewer"));

type PendingConnectionCreate = {
    connection: ConnectionHandle;
    position: Position;
};

type ConnectionDropTarget = {
    nodeId: string | null;
    isNearNode: boolean;
};

type PendingPanoramaImport = {
    image: UploadedImage;
    title: string;
    position: Position;
};

type CanvasHistoryEntry = Pick<CanvasClipboard, "nodes" | "connections"> & {
    backgroundMode: CanvasBackgroundMode;
    showImageInfo: boolean;
};

const VIDEO_NODE_MAX_WIDTH = 420;
const VIDEO_NODE_MAX_HEIGHT = 420;
const CONNECTION_HANDLE_HIT_RADIUS = 40;
const CONNECTION_NODE_HIT_PADDING = 32;
const NODE_STATUS_LOADING = "loading" as const;
const NODE_STATUS_SUCCESS = "success" as const;
const NODE_STATUS_ERROR = "error" as const;
const AGENT_PRIMARY_SCRIPT_NODE_SIZE = { width: 550, height: 600 };
const VIDEO_PREVIEW_CONTROL_CLASS = "flex size-9 items-center justify-center rounded-lg text-white transition-colors hover:bg-white/10";
const IMAGE_PROMPT_REVERSE_PRESET = `请根据参考图片反推一段适合用于 AI 生图的提示词。

要求：
1. 只输出提示词正文，不要解释。
2. 覆盖主体、构图、风格、光线、色彩、材质、镜头和氛围。
3. 尽量写成可直接用于生图模型的完整提示词。`;

export default function CanvasPage() {
    const params = useParams<{ id: string }>();
    const [mounted, setMounted] = useState(false);

    useEffect(() => {
        setMounted(true);
    }, []);

    if (!mounted) return <CanvasRefreshShell />;

    return <InfiniteCanvasPage key={params.id} projectId={params.id ?? ""} />;
}

function CanvasRefreshShell() {
    return (
        <main className="relative h-full min-h-0 overflow-hidden bg-background text-foreground">
            <div
                className="absolute inset-0 opacity-60"
                style={{
                    backgroundImage: "radial-gradient(circle, var(--border) 1px, transparent 1px)",
                    backgroundSize: "28px 28px",
                }}
            />

            <div className="absolute bottom-5 left-1/2 z-50 flex -translate-x-1/2 items-center gap-1 rounded-full border px-1.5 py-2 shadow-lg backdrop-blur" style={{ background: "var(--background)", borderColor: "var(--border)" }} aria-hidden="true">
                {Array.from({ length: 7 }).map((_, index) => (
                    <div key={index} className="size-8 rounded-md bg-current opacity-10" />
                ))}
            </div>

            <div className="absolute bottom-[68px] left-20 z-50 h-40 w-[240px] rounded-lg border shadow-2xl backdrop-blur-sm" style={{ background: "var(--background)", borderColor: "var(--border)" }} aria-hidden="true">
                <div className="absolute left-7 top-7 h-5 w-12 rounded-sm bg-current opacity-10" />
                <div className="absolute left-28 top-16 h-6 w-16 rounded-sm bg-current opacity-10" />
                <div className="absolute bottom-7 left-16 h-8 w-20 rounded-sm bg-current opacity-10" />
                <div className="absolute inset-5 rounded border border-current opacity-15" />
            </div>

            <div className="absolute bottom-5 left-20 z-50 flex w-[260px] items-center gap-2 rounded-full border px-3 py-2 shadow-lg backdrop-blur" style={{ background: "var(--background)", borderColor: "var(--border)" }} aria-hidden="true">
                <div className="size-8 rounded-md bg-current opacity-10" />
                <div className="size-8 rounded-md bg-current opacity-10" />
                <div className="h-1 flex-1 rounded-full bg-current opacity-10" />
                <div className="h-4 w-10 rounded bg-current opacity-10" />
                <div className="size-8 rounded-md bg-current opacity-10" />
            </div>
        </main>
    );
}

function InfiniteCanvasPage({ projectId }: { projectId: string }) {
    const { message } = App.useApp();
    const authReady = useUserStore((state) => state.isReady);
    const authUser = useUserStore((state) => state.user);
    const navigate = useNavigate();
    const containerRef = useRef<HTMLDivElement>(null);
    const imageInputRef = useRef<HTMLInputElement>(null);
    const assetInsertPositionRef = useRef<Position | null>(null);
    const draggedAssetPayloadRef = useRef<InsertAssetPayload | null>(null);
    const uploadTargetRef = useRef<{ nodeId?: string; position?: Position } | null>(null);
    const historyRef = useRef<{ past: CanvasHistoryEntry[]; future: CanvasHistoryEntry[] }>({ past: [], future: [] });
    const lastHistoryRef = useRef<CanvasHistoryEntry | null>(null);
    const historyCommitTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const historyCleanupTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const historyCleanupKeysRef = useRef(new Map<string, string>());
    const viewportSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const sidePanelSaveTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
    const focusAnimationRef = useRef<number | null>(null);
    const applyingHistoryRef = useRef(false);
    const historyPausedRef = useRef(false);
    const didInitialCenterRef = useRef(false);
    const rafRef = useRef<number | null>(null);
    const uploadingMediaNodeIdsRef = useRef(new Set<string>());
    const uploadingImageNodeIdsRef = useRef(new Set<string>());
    const autoSavedTaskIdsRef = useRef(new Set<string>());
    const nodeDraggingRef = useRef(false);
    const alignmentContextRef = useRef<CanvasAlignmentContext | null>(null);
    const dragRef = useRef<{
        isDraggingNode: boolean;
        hasMoved: boolean;
        startX: number;
        startY: number;
        initialSelectedNodes: { id: string; x: number; y: number }[];
        clickedGroupId: string | null;
    }>({
        isDraggingNode: false,
        hasMoved: false,
        clickedGroupId: null,
        startX: 0,
        startY: 0,
        initialSelectedNodes: [],
    });

    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const cleanupAssetImages = useAssetStore((state) => state.cleanupImages);
    const hydrated = useCanvasStore((state) => state.hydrated);
    const createProject = useCanvasStore((state) => state.createProject);
    const openProject = useCanvasStore((state) => state.openProject);
    const updateProject = useCanvasStore((state) => state.updateProject);
    const renameProject = useCanvasStore((state) => state.renameProject);
    const deleteProjects = useCanvasStore((state) => state.deleteProjects);
    const currentProject = useCanvasStore((state) => state.projects.find((project) => project.id === projectId));
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const nodesRef = useRef<CanvasNodeData[]>([]);
    const [shareOpen, setShareOpen] = useState(false);
    const [projectReloadToken, setProjectReloadToken] = useState(0);
    const [nodes, setNodesState] = useState<CanvasNodeData[]>([]);
    const setNodes = useCallback<Dispatch<SetStateAction<CanvasNodeData[]>>>((update) => {
        setNodesState((prev) => {
            const next = typeof update === "function" ? update(prev) : update;
            nodesRef.current = next;
            return next;
        });
    }, []);
    const [connections, setConnections] = useState<CanvasConnection[]>([]);
    const [chatSessions, setChatSessions] = useState<CanvasAssistantSession[]>([]);
    const [activeChatId, setActiveChatId] = useState<string | null>(null);
    const [agentConfig, setAgentConfig] = useState<CanvasAgentConfig | null>(null);
    const [initialAgentRequest, setInitialAgentRequest] = useState<{ prompt: CanvasPendingAgentRequest["prompt"]; references: CanvasAssistantReference[]; skills: CanvasPendingAgentRequest["skills"] } | null>(null);
    const [viewport, setViewport] = useState<ViewportTransform>({ x: 0, y: 0, k: 1 });
    const [canvasTool, setCanvasTool] = useState<"select" | "pan">("select");
    const [size, setSize] = useState({ width: 1200, height: 720 });
    const [miniMapOpen, setMiniMapOpen] = useState(true);
    const [selectedNodeIds, setSelectedNodeIds] = useState<Set<string>>(new Set());
    const [agentReferenceNodeClick, setAgentReferenceNodeClick] = useState<{ nodeId: string | null; version: number }>({ nodeId: null, version: 0 });
    const [selectedConnectionId, setSelectedConnectionId] = useState<string | null>(null);
    const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
    const [connectingParams, setConnectingParams] = useState<ConnectionHandle | null>(null);
    const [connectionTargetNodeId, setConnectionTargetNodeId] = useState<string | null>(null);
    const [pendingConnectionCreate, setPendingConnectionCreate] = useState<PendingConnectionCreate | null>(null);
    const [mouseWorld, setMouseWorld] = useState<Position>({ x: 0, y: 0 });
    const [selectionBox, setSelectionBox] = useState<SelectionBox | null>(null);
    const [contextMenu, setContextMenu] = useState<ContextMenuState | null>(null);
    const [nodeCreatePosition, setNodeCreatePosition] = useState<Position | null>(null);
    const [runningNodeId, setRunningNodeId] = useState<string | null>(null);
    const [backgroundMode, setBackgroundMode] = useState<CanvasBackgroundMode>("lines");
    const [showImageInfo, setShowImageInfo] = useState(false);
    const [hideNodeConnections, setHideNodeConnections] = useState(readCanvasHideNodeConnections);
    const [sidePanel, setSidePanel] = useState(() => DEFAULT_CANVAS_SIDE_PANEL);
    const [sidePanelTab, setSidePanelTab] = useState<CanvasFloatingNavTab>("canvas");
    const [shortcutsOpen, setShortcutsOpen] = useState(false);
    const [clearConfirmOpen, setClearConfirmOpen] = useState(false);
    const [assetPickerOpen, setAssetPickerOpen] = useState(false);
    const [assetPickerTab, setAssetPickerTab] = useState<AssetPickerTab>("my-assets");
    const [pendingPanoramaImport, setPendingPanoramaImport] = useState<PendingPanoramaImport | null>(null);
    const [projectLoaded, setProjectLoaded] = useState(false);
    const [toolbarNodeId, setToolbarNodeId] = useState<string | null>(null);
    const [nodeImageSettingsOpen, setNodeImageSettingsOpen] = useState(false);
    const [dialogNodeId, setDialogNodeId] = useState<string | null>(null);
    const [openDirectorNodeId, setOpenDirectorNodeId] = useState<string | null>(null);
    const [infoNodeId, setInfoNodeId] = useState<string | null>(null);
    const [cropNodeId, setCropNodeId] = useState<string | null>(null);
    const [audioTrimNodeId, setAudioTrimNodeId] = useState<string | null>(null);
    const [audioTrimStart, setAudioTrimStart] = useState(0);
    const [audioTrimEnd, setAudioTrimEnd] = useState(0);
    const [audioTrimDuration, setAudioTrimDuration] = useState(0);
    const [audioTrimPlaying, setAudioTrimPlaying] = useState(false);
    const [trimmingAudio, setTrimmingAudio] = useState(false);
    const audioTrimRef = useRef<HTMLAudioElement | null>(null);
    const [maskEditNodeId, setMaskEditNodeId] = useState<string | null>(null);
    const [maskEditModel, setMaskEditModel] = useState("");
    const [maskEditChannelId, setMaskEditChannelId] = useState("");
    const [splitNodeId, setSplitNodeId] = useState<string | null>(null);
    const [upscaleNodeId, setUpscaleNodeId] = useState<string | null>(null);
    const [superResolveNodeId, setSuperResolveNodeId] = useState<string | null>(null);
    const [angleNodeId, setAngleNodeId] = useState<string | null>(null);
    const [layerDecomposeNodeId, setLayerDecomposeNodeId] = useState<string | null>(null);
    const [regionEditNodeId, setRegionEditNodeId] = useState<string | null>(null);
    const [previewNodeId, setPreviewNodeId] = useState<string | null>(null);
    const [mediaVersionNodeId, setMediaVersionNodeId] = useState<string | null>(null);
    const [agentPanel, setAgentPanel] = useState(DEFAULT_CANVAS_AGENT_PANEL);
    const [assistantMounted, setAssistantMounted] = useState(false);
    const [titleEditing, setTitleEditing] = useState(false);
    const [titleDraft, setTitleDraft] = useState("");
    const [historyState, setHistoryState] = useState({ canUndo: false, canRedo: false });
    const [collapsingBatchIds, setCollapsingBatchIds] = useState<Set<string>>(new Set());
    const [openingBatchIds, setOpeningBatchIds] = useState<Set<string>>(new Set());
    const [isNodeDragging, setIsNodeDragging] = useState(false);
    const [dropTargetGroupId, setDropTargetGroupId] = useState<string | null>(null);
    const [alignmentGuides, setAlignmentGuides] = useState<CanvasAlignmentGuides>({});
    const [referencePickerNodeId, setReferencePickerNodeId] = useState<string | null>(null);
    const [canvasNow, setCanvasNow] = useState(Date.now());
    const resolvedAgentConfig = useMemo<CanvasAgentConfig>(
        () => {
            const defaults = { textApiMode: "chat" as const, autoGenerateMedia: false };
            return agentConfig ? { ...defaults, ...agentConfig } : {
                textApiMode: "chat",
                autoGenerateMedia: false,
                imageQuality: effectiveConfig.quality,
                imageSize: effectiveConfig.size,
                vquality: effectiveConfig.vquality,
                videoSize: effectiveConfig.videoSize,
            };
        },
        [agentConfig, effectiveConfig.quality, effectiveConfig.size, effectiveConfig.videoSize, effectiveConfig.vquality],
    );
    const agentEffectiveConfig = useMemo(
        () => ({ ...effectiveConfig, quality: resolvedAgentConfig.imageQuality, size: resolvedAgentConfig.imageSize, vquality: resolvedAgentConfig.vquality, videoSize: resolvedAgentConfig.videoSize, count: "1", canvasImageCount: "1" }),
        [effectiveConfig, resolvedAgentConfig],
    );

    useCanvasImageLayerGroups({ enabled: projectLoaded, nodes, nodesRef, setNodes });
    const { rotateImageNode } = useCanvasImageRotation({ projectId, nodesRef, setNodes });
    const previewSourcesRef = useRef(new Map<string, string>());
    const consumedAgentRequestProjectRef = useRef<string | null>(null);
    const connectionsRef = useRef(connections);
    const selectedNodeIdsRef = useRef(selectedNodeIds);
    const viewportRef = useRef(viewport);
    const connectingParamsRef = useRef(connectingParams);
    const connectionTargetNodeIdRef = useRef(connectionTargetNodeId);
    const selectionBoxRef = useRef(selectionBox);
    const pendingConnectionCreateRef = useRef(pendingConnectionCreate);
    const runningRequestRef = useRef<symbol | null>(null);
    const nodeTaskRunsRef = useRef(new Map<string, CanvasNodeTaskRun>());
    const pollingVideoNodeIdsRef = useRef(new Map<string, AbortController>());
    const pollingImageNodeIdsRef = useRef(new Map<string, AbortController>());
    const pollingAudioNodeIdsRef = useRef(new Map<string, AbortController>());
    const hasLoadingTimedNodes = nodes.some((node) => node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content && (node.type === CanvasNodeType.Video || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Audio));

    const rememberNodeTask = useCallback(<T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string | undefined, task: T) => {
        const run = nodeTaskRunsRef.current.get(`${nodeId}:${id}`);
        if (!run || run.controller.signal.aborted || (run.task && canvasStoredTaskCompleted(run.task) && !canvasStoredTaskCompleted(task) && !canvasTaskFailed(task.status))) return task;
        const next = run.mediaSize && run.mediaSize.content === canvasTaskMediaURL(task) ? { ...task, mediaSize: run.mediaSize } : task;
        run.task = next;
        return next;
    }, []);

    const submitNodeTask = useCallback(<T extends (CanvasImageTask | CanvasAudioTask | VideoResponse) & { text?: string },>(nodeId: string, id: string, request: (signal: AbortSignal, onServerTask: (backend?: "account" | "workflow") => void) => Promise<T>, generation?: symbol) => {
        const controller = new AbortController();
        const run: CanvasNodeTaskRun = { id, controller, generation };
        nodeTaskRunsRef.current.set(nodeId, run);
        nodeTaskRunsRef.current.set(`${nodeId}:${id}`, run);
        const submission = request(controller.signal, (backend = "account") => {
            run.backend = backend;
            setNodes((prev) => prev.map((node) => node.id === nodeId && node.metadata?.clientTaskId === id ? { ...node, metadata: { ...node.metadata, taskBackend: backend } } : node));
        }).then((task) => rememberNodeTask(nodeId, id, task), (error) => {
            if (!nodeTaskRunsRef.current.get(`${nodeId}:${id}`)?.task) rememberNodeTask(nodeId, id, { id, source: run.backend === "workflow" ? "workflow" : undefined, status: "failed", error: { message: error instanceof Error ? error.message : "生成失败" } });
            throw error;
        });
        run.submission = submission;
        void submission.finally(() => { delete run.submission; }).catch(() => undefined);
        return submission;
    }, [rememberNodeTask]);

    const isNodeTaskActive = useCallback((nodeId: string, id?: string) => {
        const run = nodeTaskRunsRef.current.get(nodeId);
        return !run || (run.id === id && !run.controller.signal.aborted);
    }, []);

    const handleStopNode = useCallback(async (nodeId: string) => {
        const node = nodesRef.current.find((item) => item.id === nodeId);
        const id = nodeTaskRunsRef.current.get(nodeId)?.id || node?.metadata?.clientTaskId;
        if (!node || !id || node.metadata?.isBatchRoot || (node.metadata?.status !== "loading" && node.metadata?.status !== "stopping" && !nodeTaskRunsRef.current.get(nodeId)?.submission)) return;
        const kind = isCanvasImageNodeType(node.type) ? "image" : node.type === CanvasNodeType.Video ? "video" : node.type === CanvasNodeType.Audio ? "audio" : node.type === CanvasNodeType.Text ? "text" : null;
        if (!kind) return;
        const run: CanvasNodeTaskRun = nodeTaskRunsRef.current.get(nodeId) || { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
        if (run.id !== id || run.stopping) return;
        nodeTaskRunsRef.current.set(nodeId, run);
        nodeTaskRunsRef.current.set(`${nodeId}:${id}`, run);
        run.stopping = true;
        const updateTaskNodes = (update: (items: CanvasNodeData[]) => CanvasNodeData[]) => {
            const apply = (items: CanvasNodeData[]) => items.some((item) => item.id === nodeId && item.metadata?.clientTaskId === id) ? update(items) : items;
            setNodes(apply);
            for (const entry of [...historyRef.current.past, ...historyRef.current.future, ...(lastHistoryRef.current ? [lastHistoryRef.current] : [])]) entry.nodes = apply(entry.nodes);
        };
        const root = nodesRef.current.find((item) => item.id === node.metadata?.batchRootId && item.metadata?.isBatchRoot && item.metadata.primaryImageId === nodeId && !(item.metadata.clientTaskId && item.metadata.imageTaskId === item.metadata.clientTaskId && [NODE_STATUS_LOADING, "stopping"].includes(item.metadata.status || "")));
        updateTaskNodes((prev) => prev.map((item) => (item.id === nodeId && item.metadata?.clientTaskId === id) || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.imageTaskId === root?.metadata?.imageTaskId) ? { ...item, metadata: { ...item.metadata, status: "stopping", errorDetails: undefined } } : item));
        try {
            if (run.backend && kind !== "text") {
                if (kind !== "video" || run.backend === "workflow") await run.submission?.catch(() => undefined);
                const result = await stopCanvasTask(kind, id, run.backend === "workflow");
                if (!result.stopped) {
                    updateTaskNodes((prev) => prev.map((item) =>
                        ((item.id === nodeId && item.metadata?.clientTaskId === id)
                            || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.imageTaskId === root?.metadata?.imageTaskId))
                            && item.metadata?.status === "stopping"
                            ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_LOADING, ...(item.id === nodeId && run.backend === "workflow" && run.task?.id ? { [`${kind}TaskId`]: run.task.id } : {}) } }
                            : item,
                    ));
                    return;
                }
            }
            run.controller.abort();
            pollingImageNodeIdsRef.current.get(nodeId)?.abort();
            if (root && nodesRef.current.some((item) => item.id === root.id && item.metadata?.imageTaskId === root.metadata?.imageTaskId)) pollingImageNodeIdsRef.current.get(root.id)?.abort();
            pollingVideoNodeIdsRef.current.get(nodeId)?.abort();
            pollingAudioNodeIdsRef.current.get(nodeId)?.abort();
            updateTaskNodes((prev) => prev.map((item) => ((item.id === nodeId && item.metadata?.clientTaskId === id && item.metadata?.status === "stopping") || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata.imageTaskId === root?.metadata?.imageTaskId && item.metadata.status === "stopping")) ? { ...item, metadata: { ...item.metadata, ...(item.metadata?.batchRootId ? { count: 1 } : {}), status: "stopped", durationMs: Date.now() - (item.metadata?.startedAt || Date.now()), errorDetails: undefined } } : item));
        } catch (error) {
            const errorDetails = error instanceof Error ? error.message : "停止失败，请重试停止";
            message.error(errorDetails);
            updateTaskNodes((prev) => prev.map((item) => (item.id === nodeId && item.metadata?.clientTaskId === id) || (item.id === root?.id && item.metadata?.primaryImageId === nodeId && item.metadata?.imageTaskId === root?.metadata?.imageTaskId && item.metadata.status === "stopping") ? { ...item, metadata: { ...item.metadata, errorDetails } } : item));
        } finally {
            run.stopping = false;
        }
    }, [message]);

    const { executeGeneration, executeRetry, executeImageMaskEdit, executeImageAngle, syncRunningCanvasTasks } = useCanvasGenerationExecutor({
        projectId,
        nodesRef,
        connectionsRef,
        runningRequestRef,
        nodeTaskRunsRef,
        historyCommitTimerRef,
        pollingVideoNodeIdsRef,
        pollingImageNodeIdsRef,
        pollingAudioNodeIdsRef,
        setNodes,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setDialogNodeId,
        setRunningNodeId,
        setMaskEditNodeId,
        setAngleNodeId,
        submitNodeTask,
        isNodeTaskActive,
        handleStopNode,
        rememberNodeTask,
    });

    const createHistoryEntry = useCallback(
        (): CanvasHistoryEntry => ({
            nodes: nodesRef.current,
            connections: connectionsRef.current,
            backgroundMode,
            showImageInfo,
        }),
        [backgroundMode, showImageInfo],
    );

    const cleanupCanvasFiles = useCallback(
        (extra?: unknown, storageKeys?: ReadonlyMap<string, string>) => {
            cleanupAssetImages({ extra, history: historyRef.current, lastHistory: lastHistoryRef.current, tasks: Array.from(nodeTaskRunsRef.current.values()) }, storageKeys);
        },
        [cleanupAssetImages],
    );

    const getBatchGroupNodes = useCallback((activeNode: CanvasNodeData | null) => {
        if (!activeNode) return [];
        const rootId = activeNode.metadata?.batchRootId || (activeNode.metadata?.isBatchRoot ? activeNode.id : null);
        if (!rootId) return [activeNode];
        return nodes.filter(
            (n) =>
                n.metadata?.batchRootId === rootId &&
                isCanvasImageNodeType(n.type) &&
                n.metadata?.content
        );
    }, [nodes]);

    useEffect(() => {
        if (!previewNodeId) return;
        const handlePreviewKeyDown = (event: KeyboardEvent) => {
            const pn = previewNodeId ? nodesRef.current.find((n) => n.id === previewNodeId) : null;
            if (!pn) return;
            const group = getBatchGroupNodes(pn);
            if (group.length <= 1) {
                if (event.key === "Escape") { event.preventDefault(); setPreviewNodeId(null); }
                return;
            }
            const idx = group.findIndex((n) => n.id === previewNodeId);
            if (event.key === "ArrowLeft") { event.preventDefault(); if (idx > 0) setPreviewNodeId(group[idx - 1].id); }
            else if (event.key === "ArrowRight") { event.preventDefault(); if (idx < group.length - 1) setPreviewNodeId(group[idx + 1].id); }
            else if (event.key === "Escape") { event.preventDefault(); setPreviewNodeId(null); }
        };
        window.addEventListener("keydown", handlePreviewKeyDown);
        return () => window.removeEventListener("keydown", handlePreviewKeyDown);
    }, [previewNodeId, getBatchGroupNodes]);

    useEffect(() => () => {
        const storageKeys = historyCleanupKeysRef.current;
        collectImageStorageKeys([historyRef.current, lastHistoryRef.current, Array.from(nodeTaskRunsRef.current.values())], new Set(), undefined, storageKeys).forEach((key) => storageKeys.set(key, key));
        historyCleanupKeysRef.current = new Map<string, string>();
        if (historyCleanupTimerRef.current) {
            clearTimeout(historyCleanupTimerRef.current);
            historyCleanupTimerRef.current = null;
        }
        const usedKeys = collectImageStorageKeys(nodesRef.current, new Set(), storageKeys);
        if (Array.from(storageKeys.values()).some((key) => !usedKeys.has(key))) cleanupAssetImages({ nodes: nodesRef.current }, storageKeys, useUserStore.getState().token);
    }, [cleanupAssetImages]);

    useEffect(() => {
        if (!authReady) return;
        if (!authUser) {
            message.warning(LOGIN_REQUIRED_MESSAGE);
            navigate("/canvas", { replace: true });
            return;
        }
    }, [authReady, authUser, message, navigate]);

    useEffect(() => {
        if (!hydrated || !authReady || !authUser) return;
        setProjectLoaded(false);
        setInitialAgentRequest(null);
        setReferencePickerNodeId(null);
        consumedAgentRequestProjectRef.current = null;
        const cachedProject = openProject(projectId);
        if (!cachedProject && !hasRemoteUserDataSyncSession()) {
            navigate("/canvas", { replace: true });
            return;
        }

        const restore = async (project: NonNullable<ReturnType<typeof openProject>>) => {
            const resetNodes = resetInterruptedGeneration(project.nodes);
            const previewKeys = new Set(
                resetNodes
                    .filter((node) => isCanvasImageNodeType(node.type))
                    .map((node) => `canvas-node:${projectId}:${node.id}`),
            );
            void deleteUnusedImagePreviews(`canvas-node:${projectId}:`, previewKeys);
            await Promise.all(
                resetNodes.map((node) => {
                    if (!isCanvasImageNodeType(node.type)) return undefined;
                    const content = node.metadata?.content || "";
                    const storageKey = node.metadata?.storageKey;
                    const source = `${node.metadata?.primaryImageId || ""}:${node.metadata?.imageTaskResultId || ""}:${storageKey || content}`;
                    return ensureImagePreview(`canvas-node:${projectId}:${node.id}`, content, storageKey, source, true);
                }),
            );
            const restoredNodes = await hydrateCanvasImages(resetNodes);
            for (const node of restoredNodes) {
                const id = node.metadata?.clientTaskId;
                if (!id) continue;
                const run: CanvasNodeTaskRun = { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
                nodeTaskRunsRef.current.set(node.id, run);
                nodeTaskRunsRef.current.set(`${node.id}:${id}`, run);
            }
            const restoredSessions = syncAssistantReferences(project.chatSessions || [], restoredNodes, true);
            setNodes(restoredNodes);
            setConnections(project.connections);
            setChatSessions(restoredSessions);
            setActiveChatId(project.activeChatId || null);
            setAgentConfig(project.agentConfig || null);
            setBackgroundMode(project.backgroundMode);
            setShowImageInfo(project.showImageInfo || false);
            setViewport(project.viewport?.k ? project.viewport : { x: 0, y: 0, k: 1 });
            setSidePanel(project.sidePanel || DEFAULT_CANVAS_SIDE_PANEL);
            const restoredAgentPanel = project.agentPanel || DEFAULT_CANVAS_AGENT_PANEL;
            setAgentPanel(restoredAgentPanel);
            setAssistantMounted(restoredAgentPanel.open);
            historyRef.current = { past: [], future: [] };
            if (historyCommitTimerRef.current) {
                clearTimeout(historyCommitTimerRef.current);
                historyCommitTimerRef.current = null;
            }
            lastHistoryRef.current = {
                nodes: restoredNodes,
                connections: project.connections,
                backgroundMode: project.backgroundMode,
                showImageInfo: project.showImageInfo || false,
            };
            setHistoryState({ canUndo: false, canRedo: false });
            setProjectLoaded(true);
        };
        const load = async () => {
            if (cachedProject) await restore(cachedProject);
            if (!hasRemoteUserDataSyncSession()) {
                if (!cachedProject) navigate("/canvas", { replace: true });
                return;
            }
            try {
                const loaded = await waitForCanvasSync(loadCanvasProjectForEditing(projectId, { onLoad: (project) => void restore(project) }));
                if (loaded) {
                    repairMissingCanvasAssets(projectId);
                    const resourceIds = canvasResourceIds(loaded);
                    if (resourceIds.size) {
                        const missing = await findMissingCanvasResources(resourceIds);
                        if (missing.size) {
                            const repaired = clearMissingCanvasResources(loaded, missing);
                            if (repaired !== loaded) await restore(repaired);
                        }
                    }
                }
                if (!loaded && !cachedProject) navigate("/canvas", { replace: true });
            } catch {
                if (!cachedProject) navigate("/canvas", { replace: true });
            }
        };
        void load();
    }, [authReady, authUser, hydrated, openProject, projectId, navigate, projectReloadToken]);

    const canvasStorageScope = getActiveUserScope();
    useEffect(() => {
        if (!projectLoaded) return;
        return registerCanvasGenerationLiveProject({
            scope: canvasStorageScope,
            projectId,
            adapter: createCanvasGenerationLiveProjectAdapter({ nodesRef, connectionsRef, setNodes, setConnections }),
        });
    }, [canvasStorageScope, projectId, projectLoaded, setNodes, setConnections]);

    const saveGeneratedAsset = useCallback(
        async (node: CanvasNodeData, taskId: string, signal?: AbortSignal) => {
            const result = await retryCanvasAssetSyncAfterRateLimit(
                () => ensureCanvasNodeAsset({ canvasId: projectId, node, source: "canvas-generation", taskId, signal }),
                { signal },
            );
            if (signal?.aborted) return;
            setNodes((current) =>
                current.map((item) =>
                    item.id === node.id && item.metadata?.taskId === taskId && (!node.metadata?.imageLayerGroup || item.metadata.storageKey === node.metadata.storageKey)
                        ? { ...item, metadata: { ...item.metadata, assetId: result.assetId } }
                        : item,
                ),
            );
            if (result.syncPending) message.info("已保存到本地，云端同步稍后完成");
        },
        [message, projectId, setNodes],
    );

    useEffect(() => {
        if (!projectLoaded) return;
        nodes.forEach((node) => {
            const taskId = node.metadata?.taskId;
            if (!taskId || !node.metadata?.content || node.metadata.status !== NODE_STATUS_SUCCESS || (node.type !== CanvasNodeType.Image && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio && !isCanvasImageNodeType(node.type))) return;
            const saveKey = `${taskId}:${node.id}${node.metadata.imageLayerGroup ? `:${node.metadata.storageKey}` : ""}`;
            if (autoSavedTaskIdsRef.current.has(saveKey)) return;
            autoSavedTaskIdsRef.current.add(saveKey);
            void retryCanvasAssetSyncAfterRateLimit(async () => {
                await saveGeneratedAsset(node, taskId);
            }).catch((error) => {
                autoSavedTaskIdsRef.current.delete(saveKey);
                if (error instanceof Error && error.name === "AbortError") return;
                const detail = error instanceof Error ? error.message : "未知错误";
                message.warning(hasRemoteUserDataSyncSession() ? `成片已保留，素材同步失败：${detail}` : `成片已保留在本地，登录后可同步素材：${detail}`);
            });
        });
    }, [message, nodes, projectId, projectLoaded, saveGeneratedAsset]);

    useEffect(() => {
        if (!projectLoaded) return;
        return subscribeRemoteUserDataReady(() => {
            const project = useCanvasStore.getState().projects.find((item) => item.id === projectId);
            const assetIds = (project?.nodes || []).flatMap((node) => {
                const id = node.metadata?.assetId;
                return typeof id === "string" && id.trim() ? [id.trim()] : [];
            });
            if (assetIds.length) void loadAssetsForUse(assetIds).catch(() => undefined);
        });
    }, [projectId, projectLoaded]);

    useEffect(() => {
        if (!projectLoaded) return;
        const openFromLink = () => {
            const params = new URLSearchParams(window.location.hash.slice(1));
            if (!params.has("agentUrl") && !params.has("agentToken")) return;
            setAssistantMounted(true);
            setAgentPanel((current) => ({ ...current, open: true }));
        };
        openFromLink();
        window.addEventListener("hashchange", openFromLink);
        return () => window.removeEventListener("hashchange", openFromLink);
    }, [projectLoaded, projectId]);

    useEffect(() => {
        if (!projectLoaded || applyingHistoryRef.current || historyPausedRef.current) return;
        const next = createHistoryEntry();
        const previous = lastHistoryRef.current;
        if (previous?.nodes === next.nodes && previous.connections === next.connections && previous.backgroundMode === next.backgroundMode && previous.showImageInfo === next.showImageInfo) return;

        if (historyCommitTimerRef.current) clearTimeout(historyCommitTimerRef.current);
        historyCommitTimerRef.current = setTimeout(() => {
            const current = createHistoryEntry();
            const last = lastHistoryRef.current;
            if (!last) return;
            const historyDropped = historyRef.current.past.length >= 10 || historyRef.current.future.length > 0;
            if (historyDropped) {
                const dropped = [...historyRef.current.past.slice(0, -9), ...historyRef.current.future];
                collectImageStorageKeys([dropped, Array.from(nodeTaskRunsRef.current.values())], new Set(), undefined, historyCleanupKeysRef.current).forEach((key) => historyCleanupKeysRef.current.set(key, key));
                const retainedNodes = [...current.nodes, ...last.nodes, ...historyRef.current.past.slice(-9).flatMap((entry) => entry.nodes)];
                const retainedRuns = new Set(retainedNodes.map((node) => `${node.id}:${node.metadata?.clientTaskId || ""}`));
                nodeTaskRunsRef.current.forEach((run, key) => {
                    if (key.includes(":") && !retainedRuns.has(key)) { delete run.task; delete run.mediaSize; nodeTaskRunsRef.current.delete(key); }
                });
            }
            historyRef.current.past = [...historyRef.current.past.slice(-9), last];
            historyRef.current.future = [];
            setHistoryState({ canUndo: true, canRedo: false });
            lastHistoryRef.current = current;
            historyCommitTimerRef.current = null;
            if (historyDropped) {
                if (historyCleanupTimerRef.current) clearTimeout(historyCleanupTimerRef.current);
                historyCleanupTimerRef.current = setTimeout(() => {
                    historyCleanupTimerRef.current = null;
                    const storageKeys = historyCleanupKeysRef.current;
                    historyCleanupKeysRef.current = new Map<string, string>();
                    cleanupCanvasFiles(undefined, storageKeys);
                }, 2000);
            }
        }, 180);

        return () => {
            if (historyCommitTimerRef.current) {
                clearTimeout(historyCommitTimerRef.current);
                historyCommitTimerRef.current = null;
            }
        };
    }, [backgroundMode, cleanupCanvasFiles, connections, createHistoryEntry, nodes, projectLoaded, showImageInfo]);

    const leaseNodesRef = useRef<CanvasNodeData[]>([]);
    useEffect(() => {
        leaseNodesRef.current = [];
    }, [projectId]);

    useEffect(() => {
        if (!projectLoaded || historyPausedRef.current) return;
        if (leaseNodesRef.current.length) {
            const previous = new Map(leaseNodesRef.current.map((node) => [node.id, node]));
            for (const node of nodes) {
                const before = previous.get(node.id);
                if (!before || before !== node) canvasEditLeases.input(projectId, node.id);
            }
        }
        leaseNodesRef.current = nodes;
        const stored = useCanvasStore.getState().projects.find((project) => project.id === projectId);
        if (
            stored &&
            stored.nodes === nodes &&
            stored.connections === connections &&
            stored.chatSessions === chatSessions &&
            stored.activeChatId === activeChatId &&
            stored.agentConfig === agentConfig &&
            stored.backgroundMode === backgroundMode &&
            stored.showImageInfo === showImageInfo
        ) {
            return;
        }
        updateProject(projectId, { nodes, connections, chatSessions, activeChatId, agentConfig, backgroundMode, showImageInfo });
    }, [activeChatId, agentConfig, backgroundMode, chatSessions, connections, nodes, projectId, projectLoaded, showImageInfo, updateProject]);

    useEffect(() => {
        if (!projectLoaded || !authUser) return;
        const scope = getActiveUserScope();
        let ticking = false;
        const tick = async () => {
            if (ticking || scope !== getActiveUserScope() || navigator.onLine === false) return;
            ticking = true;
            try {
                await canvasEditLeases.tick(projectId);
            } finally {
                ticking = false;
            }
        };
        const leaseTimer = window.setInterval(() => void tick(), 2000);
        void tick();
        let connected = false;
        let agentActive = false;
        const stop = startCanvasSyncPolling(
            async (signal) => {
                if (scope !== getActiveUserScope()) return;
                const token = canvasEditLeases.statusToken(projectId);
                const status = await getCanvasSyncStatus(projectId, signal);
                if (signal.aborted || scope !== getActiveUserScope()) return;
                agentActive = Boolean(status.agent);
                canvasEditLeases.status(projectId, status, token);
                const current = useCanvasStore.getState().openProject(projectId);
                if (current && (!Number.isSafeInteger(current.revision) || status.revision > (current.revision || 0))) {
                    await refreshRemoteCanvasProject(projectId);
                    const merged = useCanvasStore.getState().openProject(projectId);
                    if (merged) {
                        setNodes(merged.nodes);
                        setConnections(merged.connections);
                    }
                }
            },
            undefined,
            {
                interval: () => (connected && !agentActive ? 30000 : 2000),
                listen: (wake) =>
                    subscribeCanvasRealtime(projectId, (state, event) => {
                        const disconnected = connected && !state.connected;
                        connected = state.connected;
                        if (event === "invalidate" || disconnected) wake();
                    }),
            },
        );
        return () => {
            stop();
            window.clearInterval(leaseTimer);
        };
    }, [authUser, projectId, projectLoaded]);

    useEffect(() => {
        if (!projectLoaded) return;
        syncRunningCanvasTasks();
        const timer = window.setInterval(syncRunningCanvasTasks, VIDEO_POLL_INTERVAL_MS);
        return () => window.clearInterval(timer);
    }, [projectLoaded, syncRunningCanvasTasks]);

    useEffect(() => {
        if (!hasLoadingTimedNodes) return;
        setCanvasNow(Date.now());
        const timer = window.setInterval(() => setCanvasNow(Date.now()), 1000);
        return () => window.clearInterval(timer);
    }, [hasLoadingTimedNodes]);

    useEffect(() => {
        if (!dialogNodeId) setNodeImageSettingsOpen(false);
    }, [dialogNodeId]);

    useEffect(() => {
        if (!projectLoaded) return;
        if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        viewportSaveTimerRef.current = setTimeout(() => {
            updateProject(projectId, { viewport: viewportRef.current });
            viewportSaveTimerRef.current = null;
        }, 500);
        return () => {
            if (viewportSaveTimerRef.current) clearTimeout(viewportSaveTimerRef.current);
        };
    }, [projectId, projectLoaded, updateProject, viewport]);

    useEffect(() => {
        if (!projectLoaded) return;
        if (sidePanelSaveTimerRef.current) clearTimeout(sidePanelSaveTimerRef.current);
        sidePanelSaveTimerRef.current = setTimeout(() => {
            updateProject(projectId, { sidePanel, agentPanel });
            sidePanelSaveTimerRef.current = null;
        }, 500);
        return () => {
            if (sidePanelSaveTimerRef.current) clearTimeout(sidePanelSaveTimerRef.current);
        };
    }, [projectId, projectLoaded, sidePanel, agentPanel, updateProject]);

    useLayoutEffect(() => {
        nodesRef.current = nodes;
        connectionsRef.current = connections;
        selectedNodeIdsRef.current = selectedNodeIds;
        viewportRef.current = viewport;
        connectingParamsRef.current = connectingParams;
        connectionTargetNodeIdRef.current = connectionTargetNodeId;
        pendingConnectionCreateRef.current = pendingConnectionCreate;
    }, [nodes, connections, selectedNodeIds, viewport, connectingParams, connectionTargetNodeId, pendingConnectionCreate]);

    useEffect(() => {
        const previous = previewSourcesRef.current;
        const next = new Map<string, string>();

        nodes.forEach((node) => {
            if (!isCanvasImageNodeType(node.type)) return;
            const content = node.metadata?.content || "";
            const storageKey = node.metadata?.storageKey;
            if (!content && !storageKey) return;
            const source = `${node.metadata?.primaryImageId || ""}:${node.metadata?.imageTaskResultId || ""}:${storageKey || content}`;
            next.set(node.id, source);
            if (previous.get(node.id) !== source) void ensureImagePreview(`canvas-node:${projectId}:${node.id}`, content, storageKey, source);
        });

        const removed = [...previous.keys()].filter((id) => !next.has(id));
        previewSourcesRef.current = next;
        if (removed.length) void deleteImagePreviews(removed.map((id) => `canvas-node:${projectId}:${id}`));
    }, [nodes, projectId]);

    useLayoutEffect(() => {
        selectionBoxRef.current = selectionBox;
    }, [selectionBox]);

    useEffect(() => {
        const el = containerRef.current;
        if (!el) return;

        const updateSize = () => {
            const rect = el.getBoundingClientRect();
            setSize({ width: rect.width, height: rect.height });
            if (!didInitialCenterRef.current) {
                didInitialCenterRef.current = true;
                setViewport({ x: rect.width / 2, y: rect.height / 2, k: 1 });
            }
        };

        updateSize();
        const resizeObserver = new ResizeObserver(updateSize);
        resizeObserver.observe(el);
        return () => resizeObserver.disconnect();
    }, []);

    const screenToCanvas = useCallback((clientX: number, clientY: number) => {
        const rect = containerRef.current?.getBoundingClientRect();
        const currentViewport = viewportRef.current;
        const localX = clientX - (rect?.left || 0);
        const localY = clientY - (rect?.top || 0);

        return {
            x: (localX - currentViewport.x) / currentViewport.k,
            y: (localY - currentViewport.y) / currentViewport.k,
        };
    }, []);

    const getCanvasCenter = useCallback(() => {
        const rect = containerRef.current?.getBoundingClientRect();
        return screenToCanvas((rect?.left || 0) + (rect?.width || size.width) / 2 + Math.random() * 360 - 180, (rect?.top || 0) + (rect?.height || size.height) / 2 + Math.random() * 240 - 120);
    }, [screenToCanvas, size.height, size.width]);

    const { clipboardRef, copySelectedNodes, pasteCopiedNodes } = useCanvasClipboard({
        selectedNodeIdsRef,
        nodesRef,
        connectionsRef,
        getCanvasCenter,
        setNodes,
        setConnections,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setDialogNodeId,
    });

    const setConnecting = useCallback((next: ConnectionHandle | null) => {
        connectingParamsRef.current = next;
        setConnectingParams(next);
        if (!next) {
            connectionTargetNodeIdRef.current = null;
            setConnectionTargetNodeId(null);
        }
    }, []);

    const keepNodeToolbar = useCallback(
        (nodeId: string) => {
            if (nodeDraggingRef.current || nodeImageSettingsOpen || !selectedNodeIdsRef.current.has(nodeId)) return;
            setToolbarNodeId(nodeId);
        },
        [nodeImageSettingsOpen],
    );

    const hideNodeToolbar = useCallback(() => { }, []);

    const connectNodes = useCallback(
        (current: ConnectionHandle, targetNodeId: string) => {
            if (current.nodeId === targetNodeId) return;

            const connection = normalizeConnection(current.nodeId, targetNodeId, nodesRef.current, current.handleType);
            if (!connection) {
                message.warning("配置节点之间不能连接");
                return;
            }
            const { fromNodeId, toNodeId } = connection;
            const exists = connectionsRef.current.some((conn) => conn.fromNodeId === fromNodeId && conn.toNodeId === toNodeId);
            if (!exists) {
                setConnections((prev) => [...prev, { id: `conn-${Date.now()}`, fromNodeId, toNodeId }]);
            }
            setContextMenu(null);
        },
        [message],
    );

    const createConnectedNode = useCallback(
        (type: CanvasNodeType, pending: PendingConnectionCreate) => {
            const metadata = type === CanvasNodeType.Config
                ? { model: effectiveConfig.imageModel || effectiveConfig.model, size: effectiveConfig.size, count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count) }
                : undefined;
            const newNode = createCanvasNode(type, pending.position, metadata);
            const connection = normalizeConnection(pending.connection.nodeId, newNode.id, [...nodesRef.current, newNode], pending.connection.handleType);
            if (!connection) {
                message.warning("配置节点之间不能连接");
                return;
            }
            setNodes((prev) => [...prev, newNode]);
            setConnections((prev) => [...prev, { id: nanoid(), ...connection }]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio && type !== CanvasNodeType.Director) setDialogNodeId(newNode.id);
            setPendingConnectionCreate(null);
            setConnecting(null);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, message, setConnecting],
    );

    const cancelPendingConnectionCreate = useCallback(() => {
        setPendingConnectionCreate(null);
        setConnecting(null);
    }, [setConnecting]);

    const getConnectionDropTarget = useCallback(
        (clientX: number, clientY: number, current: ConnectionHandle): ConnectionDropTarget => {
            const world = screenToCanvas(clientX, clientY);
            const scale = Math.max(viewportRef.current.k, 0.05);
            const padding = CONNECTION_NODE_HIT_PADDING / scale;
            const handleRadius = CONNECTION_HANDLE_HIT_RADIUS / scale;
            let isNearNode = false;
            let bestNodeId: string | null = null;
            let bestPriority = Number.POSITIVE_INFINITY;

            [...nodesRef.current]
                .filter((node) => !isHiddenBatchChild(node, nodesRef.current))
                .reverse()
                .forEach((node) => {
                    const anchor = getConnectionTargetAnchor(node, current);
                    const dx = world.x - anchor.x;
                    const dy = world.y - anchor.y;
                    const hitsHandle = dx * dx + dy * dy <= handleRadius * handleRadius;
                    const hitsInside = world.x >= node.position.x && world.x <= node.position.x + node.width && world.y >= node.position.y && world.y <= node.position.y + node.height;
                    const hitsExpanded = world.x >= node.position.x - padding && world.x <= node.position.x + node.width + padding && world.y >= node.position.y - padding && world.y <= node.position.y + node.height + padding;

                    if (!hitsHandle && !hitsInside && !hitsExpanded) return;
                    isNearNode = true;
                    if (node.id === current.nodeId || !normalizeConnection(current.nodeId, node.id, nodesRef.current, current.handleType)) return;

                    const priority = hitsInside ? 0 : hitsHandle ? 1 : 2;
                    if (priority < bestPriority) {
                        bestNodeId = node.id;
                        bestPriority = priority;
                    }
                });

            return { nodeId: bestNodeId, isNearNode };
        },
        [screenToCanvas],
    );

    const hiddenRenderNodeIds = useMemo(() => new Set(nodes.filter((node) => isHiddenBatchChild(node, nodes, collapsingBatchIds)).map((node) => node.id)), [collapsingBatchIds, nodes]);
    const { visibleNodes, visibleNodeIds, nodeRenderLODById, queryGesturePreview } = useCanvasRenderWindow({
        nodes,
        connections,
        viewport,
        size,
        hiddenIds: hiddenRenderNodeIds,
        selectedNodeIds,
        dialogNodeId,
        containerRef,
    });
    const activeTasksQuery = useCanvasActiveTasks(projectId, projectLoaded);
    const previousActiveTaskCountRef = useRef(0);
    useEffect(() => {
        const count = activeTasksQuery.data?.length || 0;
        if (previousActiveTaskCountRef.current > 0 && count === 0) {
            if (document.hidden) document.title = "生成完成";
            if (typeof Notification !== "undefined" && Notification.permission === "granted") {
                try {
                    new Notification("生成完成");
                } catch {
                    /* 部分环境禁用通知 */
                }
            }
        }
        previousActiveTaskCountRef.current = count;
    }, [activeTasksQuery.data]);
    const minimapNodes = useMemo(() => nodes.filter((node) => !isHiddenBatchChild(node, nodes, collapsingBatchIds)), [collapsingBatchIds, nodes]);

    const nodeById = useMemo(() => new Map(nodes.map((node) => [node.id, node])), [nodes]);
    const toolbarNode = toolbarNodeId ? nodeById.get(toolbarNodeId) || null : null;
    const infoNode = infoNodeId ? nodeById.get(infoNodeId) || null : null;
    const cropNode = cropNodeId ? nodeById.get(cropNodeId) || null : null;
    const audioTrimNode = audioTrimNodeId ? nodeById.get(audioTrimNodeId) || null : null;
    const audioTrimTooShort = Math.round((audioTrimEnd - audioTrimStart) * 100) < 50;

    useEffect(() => {
        setAudioTrimPlaying(false);
        const src = audioTrimNode?.metadata?.content;
        if (!src) return;

        const audio = new Audio(src);
        audioTrimRef.current = audio;
        audio.preload = "metadata";
        setAudioTrimStart(0);
        setAudioTrimEnd(0);
        setAudioTrimDuration(0);

        audio.onloadedmetadata = () => {
            const duration = Number.isFinite(audio.duration)
                ? Math.floor(audio.duration * 100) / 100
                : 0;
            setAudioTrimDuration(duration);
            setAudioTrimEnd(duration);
        };
        audio.onplay = () => setAudioTrimPlaying(true);
        audio.onpause = () => setAudioTrimPlaying(false);
        audio.onended = () => setAudioTrimPlaying(false);
        audio.onerror = () => message.error("音频加载失败");

        return () => {
            audio.pause();
            audio.removeAttribute("src");
            audio.load();
            audioTrimRef.current = null;
        };
    }, [audioTrimNode?.id, audioTrimNode?.metadata?.content, message]);

    useEffect(() => {
        if (!audioTrimPlaying) return;

        let frame = 0;
        const checkEnd = () => {
            const audio = audioTrimRef.current;
            if (!audio || audio.paused) return;

            if (audio.currentTime >= audioTrimEnd) {
                audio.pause();
            } else {
                frame = requestAnimationFrame(checkEnd);
            }
        };

        frame = requestAnimationFrame(checkEnd);
        return () => cancelAnimationFrame(frame);
    }, [audioTrimPlaying, audioTrimEnd]);

    const maskEditNode = maskEditNodeId ? nodeById.get(maskEditNodeId) || null : null;
    const maskEditConfig = maskEditNode ? buildGenerationConfig(effectiveConfig, maskEditNode, "image") : null;
    const currentMaskEditModel = maskEditModel || maskEditConfig?.model || "";
    const currentMaskEditChannelId = maskEditChannelId || maskEditConfig?.imageChannelId || "";
    const splitNode = splitNodeId ? nodeById.get(splitNodeId) || null : null;
    const upscaleNode = upscaleNodeId ? nodeById.get(upscaleNodeId) || null : null;
    const superResolveNode = superResolveNodeId ? nodeById.get(superResolveNodeId) || null : null;
    const angleNode = angleNodeId ? nodeById.get(angleNodeId) || null : null;
    const contextMenuNode = contextMenu?.type === "node" ? nodeById.get(contextMenu.nodeId) || null : null;
    const previewNode = previewNodeId ? nodeById.get(previewNodeId) || null : null;
    const mediaVersionNode = mediaVersionNodeId ? nodeById.get(mediaVersionNodeId) || null : null;
    const openDirectorNode = openDirectorNodeId ? nodeById.get(openDirectorNodeId) || null : null;
    const hasMultipleSelectedNodes = selectedNodeIds.size > 1;
    const activeNodeId = hasMultipleSelectedNodes ? null : hoveredNodeId || (selectedNodeIds.size === 1 ? Array.from(selectedNodeIds)[0] : null);
    const batchChildCountById = useMemo(() => {
        const map = new Map<string, number>();
        nodes.forEach((node) => {
            if (node.metadata?.isBatchRoot) map.set(node.id, node.metadata.batchChildIds?.length || 0);
        });
        return map;
    }, [nodes]);
    const groupChildCountById = useMemo(() => {
        const map = new Map<string, number>();
        nodes.forEach((node) => {
            const groupId = node.metadata?.groupId;
            if (groupId) map.set(groupId, (map.get(groupId) || 0) + 1);
        });
        return map;
    }, [nodes]);
    const batchMotionById = useMemo(() => {
        const map = new Map<string, { x: number; y: number; index: number }>();
        nodes.forEach((node) => {
            const rootId = node.metadata?.batchRootId;
            if (!rootId) return;
            const root = nodeById.get(rootId);
            const index = root?.metadata?.batchChildIds?.indexOf(node.id) ?? 0;
            const stackX = root ? root.position.x + 34 + index * 14 : node.position.x;
            const stackY = root ? root.position.y + 14 + index * 8 : node.position.y;
            map.set(node.id, { x: stackX - node.position.x, y: stackY - node.position.y, index: Math.max(index, 0) });
        });
        return map;
    }, [nodeById, nodes]);
    const relatedHighlight = useMemo(() => {
        const nodeIds = new Set<string>();
        const connectionIds = new Set<string>();

        if (!activeNodeId) return { nodeIds, connectionIds };

        nodeIds.add(activeNodeId);
        connections.forEach((connection) => {
            if (connection.fromNodeId !== activeNodeId && connection.toNodeId !== activeNodeId) return;
            connectionIds.add(connection.id);
            nodeIds.add(connection.fromNodeId);
            nodeIds.add(connection.toNodeId);
        });

        return { nodeIds, connectionIds };
    }, [activeNodeId, connections]);

    const visibleConnections = useMemo(
        () =>
            filterCanvasDisplayConnections(connections, {
                enabled: hideNodeConnections,
                hoveredNodeId,
                selectedNodeIds,
                activeNodeId,
                selectedConnectionId,
            }),
        [activeNodeId, connections, hideNodeConnections, hoveredNodeId, selectedConnectionId, selectedNodeIds],
    );

    useEffect(() => {
        persistCanvasHideNodeConnections(hideNodeConnections);
    }, [hideNodeConnections]);

    const configInputsById = useMemo(() => {
        const map = new Map<string, NodeGenerationInput[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Config) return;
            map.set(node.id, buildNodeGenerationInputs(node.id, nodes, connections));
        });
        return map;
    }, [connections, nodes]);
    const directorPanoramasByNodeId = useMemo(() => {
        const map = new Map<string, CanvasDirectorPanorama[]>();
        nodes.forEach((node) => {
            if (node.type === CanvasNodeType.Director) map.set(node.id, []);
        });
        connections.forEach((connection) => {
            const target = nodeById.get(connection.toNodeId);
            const source = nodeById.get(connection.fromNodeId);
            if (target?.type !== CanvasNodeType.Director || !isCanvasImageNodeType(source?.type) || !source?.metadata?.content) return;
            map.get(target.id)?.push({
                edgeId: connection.id,
                sourceNodeId: source.id,
                imageUrl: source.metadata.content,
                fileName: source.title || "画布图片.png",
                projectionMode: source.metadata.panoramaProjection === "equirectangular" ? "equirectangular" : "backdrop",
            });
        });
        return map;
    }, [connections, nodeById, nodes]);
    const mentionReferencesByNodeId = useMemo(() => {
        const map = new Map<string, ReturnType<typeof buildNodeMentionReferences>>();
        nodes.forEach((node) => map.set(node.id, buildNodeMentionReferences(node, nodes, connections)));
        return map;
    }, [connections, nodes]);
    const mediaReferencePanel = useMemo(() => {
        const node = dialogNodeId ? nodeById.get(dialogNodeId) : undefined;
        if (node?.type !== CanvasNodeType.Image && node?.type !== CanvasNodeType.Video && node?.type !== CanvasNodeType.Config) return;

        const connected = getContextResourceNodes(node.id, nodes, connections);
        if (getConnectedConfigResourceNodes(node.id, nodes, connections).length) return { connected };

        const positions = new Map(connected.map((item, index) => [item.id, index]));
        if (positions.size !== connected.length) return { connected };

        const frameIds = new Set(node.type === CanvasNodeType.Config && node.metadata?.generationMode !== "video"
            ? []
            : [node.metadata?.firstFrameNodeId, node.metadata?.lastFrameNodeId, ...(node.metadata?.klingImageNodeIds ?? [])].filter(Boolean));
        const movableIds = new Set(connected.filter((item) => !frameIds.has(item.id)).map((item) => item.id));
        if (node.type === CanvasNodeType.Config) return { connected, movableIds };
        if ((!frameIds.size && !node.metadata?.klingElementList?.length) || !connections.some((connection) => connection.toNodeId === node.id && connection.referenceOrder !== undefined)) {
            return { connected, movableIds };
        }

        const { referenceImages, referenceVideos, referenceAudios } = buildNodeGenerationContext(node.id, nodes, connections, "");
        const inputs = node.type === CanvasNodeType.Video ? [...referenceImages, ...referenceVideos, ...referenceAudios] : referenceImages;
        const used = new Set(inputs.map((item) => item.id));
        const numbered = [...inputs.map((item) => connected[positions.get(item.id)!]), ...connected.filter((item) => !used.has(item.id))];
        const mentions = buildAllCanvasResourceReferences(numbered)
            .map((item) => ({ ...item, id: item.label }))
            .sort((left, right) => positions.get(left.nodeId)! - positions.get(right.nodeId)!);
        return { connected, movableIds, mentions };
    }, [connections, dialogNodeId, nodeById, nodes]);

    const connectedNodesByNodeId = useMemo(() => {
        const map = new Map<string, CanvasNodeData[]>();
        connections.forEach((connection) => {
            const source = nodeById.get(connection.fromNodeId);
            if (!source || !isCanvasReferenceNode(source)) return;
            const connected = map.get(connection.toNodeId);
            if (connected) connected.push(source);
            else map.set(connection.toNodeId, [source]);
        });
        return map;
    }, [connections, nodeById]);
    const referenceConnectedNodeIds = useMemo(() => new Set([referencePickerNodeId, ...(referencePickerNodeId ? connectedNodesByNodeId.get(referencePickerNodeId)?.map((node) => node.id) || [] : [])].filter((id): id is string => Boolean(id))), [connectedNodesByNodeId, referencePickerNodeId]);
    const videoFrameOptionsByNodeId = useMemo(() => {
        const map = new Map<string, CanvasVideoFrameOption[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Config) return;
            const options = connections.flatMap((connection) => {
                if (connection.toNodeId !== node.id) return [];
                const imageNode = nodeById.get(connection.fromNodeId);
                return isCanvasImageNodeType(imageNode?.type) && imageNode?.metadata?.content ? [{ nodeId: imageNode.id, label: imageNode.title || "图片节点", previewUrl: imageNode.metadata.content, storageKey: imageNode.metadata.storageKey }] : [];
            });
            map.set(node.id, options);
        });
        return map;
    }, [connections, nodeById, nodes]);
    const videoResourceOptionsByNodeId = useMemo(() => {
        const map = new Map<string, CanvasVideoResourceOption[]>();
        nodes.forEach((node) => {
            if (node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Config && node.type !== CanvasNodeType.Audio) return;
            const options: CanvasVideoResourceOption[] = connections.flatMap<CanvasVideoResourceOption>((connection) => {
                if (connection.toNodeId !== node.id) return [];
                const source = nodeById.get(connection.fromNodeId);
                if (!source) return [];
                const label = source.title || source.id;
                if (source.type === CanvasNodeType.Text) {
                    const text = canvasNodePrompt(source);
                    return text.trim() ? [{ nodeId: source.id, kind: "text" as const, label, text }] : [];
                }
                if (isCanvasImageNodeType(source.type) && source.metadata?.content) return [{ nodeId: source.id, kind: "image" as const, label, previewUrl: source.metadata.content, storageKey: source.metadata.storageKey }];
                if (source.type === CanvasNodeType.Video && source.metadata?.content) return [{ nodeId: source.id, kind: "video" as const, label, previewUrl: source.metadata.content, storageKey: source.metadata.storageKey }];
                if (source.type === CanvasNodeType.Audio && source.metadata?.content) return [{ nodeId: source.id, kind: "audio" as const, label }];
                return [];
            });
            map.set(node.id, options);
        });
        return map;
    }, [connections, nodeById, nodes]);
    const createNode = useCallback(
        (type: CanvasNodeType, position?: Position, textContent?: string, nodeId?: string) => {
            const targetPosition = position || getCanvasCenter();
            const configMetadata =
                type === CanvasNodeType.Config
                    ? {
                        model: effectiveConfig.imageModel || effectiveConfig.model,
                        size: effectiveConfig.size,
                        count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                    }
                    : undefined;
            const newNode = createCanvasNode(
                type,
                targetPosition,
                type === CanvasNodeType.Text && textContent !== undefined
                    ? { content: textContent, status: NODE_STATUS_SUCCESS }
                    : configMetadata,
                nodeId,
            );
            if (type === CanvasNodeType.Text && textContent !== undefined) newNode.title = textContent.slice(0, 32) || "Assistant Text";
            setNodes((prev) => [...prev, newNode]);
            setSelectedNodeIds(new Set([newNode.id]));
            setSelectedConnectionId(null);
            if (type !== CanvasNodeType.Text && type !== CanvasNodeType.Audio && type !== CanvasNodeType.Director) setDialogNodeId(newNode.id);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, getCanvasCenter],
    );

    const deleteNodes = useCallback(
        (ids: Set<string>) => {
            if (!ids.size) return;
            const allIds = new Set(ids);
            nodesRef.current.forEach((node) => {
                if (ids.has(node.id)) node.metadata?.batchChildIds?.forEach((childId) => allIds.add(childId));
            });
            nodesRef.current.forEach((node) => {
                if (node.metadata?.isBatchRoot && node.metadata?.batchChildIds) {
                    const allChildrenDeleted = node.metadata.batchChildIds.every((childId) => allIds.has(childId));
                    if (allChildrenDeleted) allIds.add(node.id);
                }
            });
            const removedNodes = nodesRef.current.filter((node) => allIds.has(node.id));
            const remainingNodes = nodesRef.current.filter((node) => !allIds.has(node.id));
            const removedKeys = collectImageStorageKeys(removedNodes);
            const usedKeys = collectImageStorageKeys({ nodes: remainingNodes, assets: useAssetStore.getState().assets, history: historyRef.current, lastHistory: lastHistoryRef.current });
            const disposableKeys = [...removedKeys].filter((key) => !usedKeys.has(key));
            setChatSessions((sessions) => sessions.map((session) => ({
                ...session,
                messages: session.messages.map((message) => ({
                    ...message,
                    references: message.references?.map((reference) => allIds.has(reference.id) ? {
                        ...reference,
                        dataUrl: undefined,
                        url: undefined,
                        storageKey: undefined,
                    } : reference),
                })),
            })));
            if (disposableKeys.length) void deleteStoredImages(disposableKeys).catch((error) => message.error(error instanceof Error ? error.message : "图片文件删除失败"));
            const nextNodes = remainingNodes.map((node) => {
                const nextNode = node.metadata?.groupId && allIds.has(node.metadata.groupId) ? { ...node, metadata: { ...node.metadata, groupId: undefined } } : node;
                const childIds = nextNode.metadata?.batchChildIds?.filter((childId) => !allIds.has(childId));
                if (!nextNode.metadata?.isBatchRoot || childIds?.length === nextNode.metadata.batchChildIds?.length) return nextNode;
                const primaryImageId = childIds?.includes(nextNode.metadata.primaryImageId || "") ? nextNode.metadata.primaryImageId : childIds?.[0];
                const primaryNode = remainingNodes.find((item) => item.id === primaryImageId);
                const syncPrimary = primaryImageId !== nextNode.metadata.primaryImageId && nextNode.type === CanvasNodeType.Image && !nextNode.metadata.clientTaskId;
                return {
                    ...nextNode,
                    metadata: {
                        ...nextNode.metadata,
                        batchChildIds: childIds,
                        primaryImageId,
                        status: syncPrimary ? primaryNode?.metadata?.status : nextNode.metadata.status,
                        imageTaskId: syncPrimary ? (primaryNode?.metadata?.taskBackend === "workflow" ? undefined : primaryNode?.metadata?.imageTaskId) : nextNode.metadata.imageTaskId,
                        taskBackend: syncPrimary ? primaryNode?.metadata?.taskBackend : nextNode.metadata.taskBackend,
                        content: primaryNode?.metadata?.content || (syncPrimary ? undefined : nextNode.metadata.content),
                        storageKey: primaryNode?.metadata?.content ? primaryNode.metadata.storageKey : syncPrimary ? "" : nextNode.metadata.storageKey,
                        bytes: primaryNode?.metadata?.content ? primaryNode.metadata.bytes : nextNode.metadata.bytes,
                        mimeType: primaryNode?.metadata?.content ? primaryNode.metadata.mimeType : nextNode.metadata.mimeType,
                        naturalWidth: primaryNode?.metadata?.naturalWidth || nextNode.metadata.naturalWidth,
                        naturalHeight: primaryNode?.metadata?.naturalHeight || nextNode.metadata.naturalHeight,
                        panoramaProjection: primaryNode?.metadata?.panoramaProjection || nextNode.metadata.panoramaProjection,
                    },
                };
            });
            const nextConnections = connectionsRef.current.filter((connection) => !allIds.has(connection.fromNodeId) && !allIds.has(connection.toNodeId));
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            selectedNodeIdsRef.current = new Set();
            setNodes(nextNodes);
            setConnections(nextConnections);
            setSelectedNodeIds(new Set());
            setSelectedConnectionId(null);
            setHoveredNodeId((current) => (current && allIds.has(current) ? null : current));
            setToolbarNodeId((current) => (current && allIds.has(current) ? null : current));
            setDialogNodeId((current) => (current && allIds.has(current) ? null : current));
            setInfoNodeId((current) => (current && allIds.has(current) ? null : current));
            setCropNodeId((current) => (current && allIds.has(current) ? null : current));
            setMaskEditNodeId((current) => (current && allIds.has(current) ? null : current));
            setAngleNodeId((current) => (current && allIds.has(current) ? null : current));
            setPreviewNodeId((current) => (current && allIds.has(current) ? null : current));
            setRunningNodeId((current) => (current && allIds.has(current) ? null : current));
            setReferencePickerNodeId((current) => (current && allIds.has(current) ? null : current));
            setContextMenu((current) => (current?.type === "node" && allIds.has(current.nodeId) ? null : current));
            cleanupCanvasFiles({ projectId, nodes: nextNodes, chatSessions });
        },
        [chatSessions, cleanupCanvasFiles, projectId],
    );

    const deleteConnection = useCallback((connectionId: string) => {
        const nextConnections = connectionsRef.current.filter((connection) => connection.id !== connectionId);
        connectionsRef.current = nextConnections;
        setConnections(nextConnections);
        setSelectedConnectionId((current) => (current === connectionId ? null : current));
        setContextMenu((current) => (current?.type === "connection" && current.connectionId === connectionId ? null : current));
    }, []);

    const deselectCanvas = useCallback(() => {
        cancelPendingConnectionCreate();
        setSelectedNodeIds(new Set());
        setSelectedConnectionId(null);
        setContextMenu(null);
        setSelectionBox(null);
        setHoveredNodeId(null);
        setToolbarNodeId(null);
        setDialogNodeId(null);
    }, [cancelPendingConnectionCreate]);

    const clearCanvas = useCallback(() => {
        setNodes([]);
        setConnections([]);
        setInfoNodeId(null);
        setCropNodeId(null);
        setMaskEditNodeId(null);
        setAngleNodeId(null);
        setPreviewNodeId(null);
        setRunningNodeId(null);
        setReferencePickerNodeId(null);
        deselectCanvas();
        setClearConfirmOpen(false);
        cleanupCanvasFiles({ projectId, nodes: [], chatSessions: [] });
    }, [cleanupCanvasFiles, deselectCanvas, projectId]);

    const duplicateNode = useCallback((nodeId: string, configOnly = false) => {
        const source = nodesRef.current.find((node) => node.id === nodeId);
        if (!source) return;

        let configMetadata: CanvasNodeMetadata | undefined;
        if (configOnly && source.metadata) {
            const metadata = source.metadata;
            const keys = [
                "generationMode", "generationSpec", "model", "channelId", "logicalModelId", "size", "quality",
                "imageResolution", "imageParameters", "transparentBackground", "imageOutputFormat", "count",
                "cameraControl", "excludeUpstreamText", "seconds", "vquality", "mode", "negativePrompt",
                "multiShot", "shotType", "generateAudio", "characterOrientation", "watermark",
                "audioVoice", "audioFormat", "audioSpeed", "audioInstructions", "audioMode",
            ] as const satisfies readonly (keyof CanvasNodeMetadata)[];
            const composerContent = metadata.composerContent?.replace(CONFIG_REFERENCE_PATTERN, "");
            const generationSpec = metadata.generationSpec && typeof metadata.generationSpec === "object" && !Array.isArray(metadata.generationSpec)
                ? { ...metadata.generationSpec, prompt: composerContent || "" }
                : undefined;
            configMetadata = {
                ...Object.fromEntries(keys.map((key) => [key, metadata[key]])),
                ...(generationSpec ? { generationSpec } : {}),
                composerContent,
                panoramaSourcePrompt: metadata.panoramaSourcePrompt?.replace(CONFIG_REFERENCE_PATTERN, ""),
                klingMultiPrompt: metadata.klingMultiPrompt?.map(({ duration }) => ({ duration })),
                klingElementList: metadata.klingElementList?.map(({ name, description }) => ({ name, description })),
                status: "idle",
            };
        }

        const gap = 36;
        const id = `${source.type}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        const position = { x: source.position.x + source.width + gap, y: source.position.y };
        const draft: CanvasNodeData = { ...source, id, position };
        const idMap = new Map([[source.id, id]]);
        const next: CanvasNodeData = {
            ...draft,
            title: configOnly ? `${source.title} Copy` : nextCopiedNodeTitle(source.title, nodesRef.current.map((node) => node.title)),
            metadata: configOnly
                ? configMetadata
                : source.metadata
                  ? isolateCopiedNodeMetadata(draft, idMap)
                  : undefined,
        };

        setNodes((prev) => {
            const { x: startX, y } = next.position;
            let x = startX;
            for (;;) {
                const occupied = prev.find((node) =>
                    node.position.y < y + next.height && y < node.position.y + node.height &&
                    node.position.x < x + next.width + gap && x < node.position.x + node.width + gap &&
                    !isHiddenBatchChild(node, prev),
                );
                if (!occupied) return [...prev, { ...next, position: { x, y } }];
                x = occupied.position.x + occupied.width + gap;
            }
        });
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(id);
    }, []);

    const createGroupFromSelection = useCallback((nodeIds?: string[]) => {
        const selectedIds = new Set(nodeIds || Array.from(selectedNodeIdsRef.current));
        const selectedNodes = nodesRef.current.filter((node) => selectedIds.has(node.id));
        if (selectedNodes.length < 2 || selectedNodes.some((node) => node.type === CanvasNodeType.Group || node.metadata?.groupId)) return null;

        const bounds = getNodeBounds(selectedNodes);
        const width = bounds.right - bounds.left + GROUP_PADDING * 2;
        const height = bounds.bottom - bounds.top + GROUP_PADDING * 2;
        const group = createCanvasNode(CanvasNodeType.Group, {
            x: bounds.left - GROUP_PADDING + width / 2,
            y: bounds.top - GROUP_PADDING + height / 2,
        });
        group.width = width;
        group.height = height;
        group.position = { x: bounds.left - GROUP_PADDING, y: bounds.top - GROUP_PADDING };

        const nextNodes = [
            ...nodesRef.current.map((node) => (selectedIds.has(node.id) ? { ...node, metadata: { ...node.metadata, groupId: group.id } } : node)),
            group,
        ];
        nodesRef.current = nextNodes;
        selectedNodeIdsRef.current = new Set([group.id]);
        setNodes(nextNodes);
        setSelectedNodeIds(new Set([group.id]));
        setSelectedConnectionId(null);
        setDialogNodeId(null);
        return group.id;
    }, []);

    const resetViewport = useCallback(() => {
        setViewport({ x: size.width / 2, y: size.height / 2, k: 1 });
        setContextMenu(null);
    }, [size.height, size.width]);

    const fitCanvasContent = useCallback(() => {
        const currentNodes = nodesRef.current.filter((node) => !isHiddenBatchChild(node, nodesRef.current));
        if (!currentNodes.length) {
            resetViewport();
            return;
        }
        let minX = Infinity;
        let minY = Infinity;
        let maxX = -Infinity;
        let maxY = -Infinity;
        for (const node of currentNodes) {
            minX = Math.min(minX, node.position.x);
            minY = Math.min(minY, node.position.y);
            maxX = Math.max(maxX, node.position.x + node.width);
            maxY = Math.max(maxY, node.position.y + node.height);
        }
        const padding = 80;
        const contentWidth = Math.max(maxX - minX + padding * 2, 1);
        const contentHeight = Math.max(maxY - minY + padding * 2, 1);
        const k = Math.min(Math.max(Math.min(size.width / contentWidth, size.height / contentHeight), 0.05), 2);
        const centerX = (minX + maxX) / 2;
        const centerY = (minY + maxY) / 2;
        setViewport({ x: size.width / 2 - centerX * k, y: size.height / 2 - centerY * k, k });
        setContextMenu(null);
    }, [resetViewport, size.height, size.width]);

    const toggleSidePanelTab = useCallback((tab: CanvasFloatingNavTab) => {
        if (sidePanel.open && sidePanelTab === tab) {
            setSidePanel((current) => ({ ...current, open: false }));
            return;
        }
        setSidePanelTab(tab);
        setSidePanel((current) => ({ ...current, open: true }));
    }, [sidePanel.open, sidePanelTab]);

    const setZoomScale = useCallback(
        (scale: number) => {
            const prev = viewportRef.current;
            const nextScale = Math.min(Math.max(scale, CANVAS_MIN_SCALE), CANVAS_MAX_SCALE);
            const next = {
                x: size.width / 2 - ((size.width / 2 - prev.x) / prev.k) * nextScale,
                y: size.height / 2 - ((size.height / 2 - prev.y) / prev.k) * nextScale,
                k: nextScale,
            };
            viewportRef.current = next;
            applyCanvasLiveViewport(containerRef.current, next);
            setViewport(next);
            setContextMenu(null);
        },
        [size.height, size.width],
    );
    const zoomCanvasIn = useCallback(() => setZoomScale(viewportRef.current.k + 0.1), [setZoomScale]);
    const zoomCanvasOut = useCallback(() => setZoomScale(viewportRef.current.k - 0.1), [setZoomScale]);
    const zoomToActualSize = useCallback(() => setZoomScale(1), [setZoomScale]);

    const applyHistory = useCallback(async (entry: CanvasHistoryEntry) => {
        if (historyCommitTimerRef.current) {
            clearTimeout(historyCommitTimerRef.current);
            historyCommitTimerRef.current = null;
        }
        applyingHistoryRef.current = true;
        let restoredConnections = entry.connections;
        const pendingRestores: [CanvasNodeData, CanvasNodeTaskRun][] = [];
        let mediaSizeChanged = false;
        let restoredNodes = entry.nodes.map((node) => {
            const id = node.metadata?.clientTaskId;
            if (!id) {
                if (nodeTaskRunsRef.current.get(node.id)?.id) nodeTaskRunsRef.current.set(node.id, { id: "", controller: new AbortController() });
                return node;
            }
            const run: CanvasNodeTaskRun = nodeTaskRunsRef.current.get(`${node.id}:${id}`) || { id, controller: new AbortController(), backend: node.metadata?.taskBackend };
            nodeTaskRunsRef.current.set(node.id, run);
            nodeTaskRunsRef.current.set(`${node.id}:${id}`, run);
            if (run.backend || (run.task && !run.controller.signal.aborted && node.metadata?.status === NODE_STATUS_LOADING && !node.metadata.content)) pendingRestores.push([node, run]);
            const updated = fitCanvasMediaNode(node, run.mediaSize);
            mediaSizeChanged ||= updated !== node;
            return updated;
        });
        if (!mediaSizeChanged) restoredNodes = entry.nodes;
        for (const [node, run] of pendingRestores) {
            const id = node.metadata!.clientTaskId!;
            if (run.backend) restoredNodes = restoredNodes.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, taskBackend: run.backend } } : item);
            if (!run.task || run.controller.signal.aborted || node.metadata?.status !== NODE_STATUS_LOADING || node.metadata.content) continue;
            const startedAt = node.metadata.startedAt || Date.now();
            const size = { width: node.width, height: node.height };
            const restoreNodesRef = { current: restoredNodes };
            const restoreConnectionsRef = { current: restoredConnections };
            const syncRestoreConnections = (update: React.SetStateAction<typeof restoredConnections>) => {
                restoreConnectionsRef.current = typeof update === "function" ? update(restoreConnectionsRef.current) : update;
                restoredConnections = restoreConnectionsRef.current;
            };
            const fail = (error: unknown) => {
                if (!shouldReportGenerationTaskPersistError(error)) return;
                const errorDetails = error instanceof Error ? error.message : "生成结果保存失败";
                restoreNodesRef.current = restoreNodesRef.current.map((item) => item.id === node.id ? { ...item, metadata: { ...item.metadata, status: NODE_STATUS_ERROR, errorDetails } } : item);
                restoredNodes = restoreNodesRef.current;
            };
            const syncRestoreNodes = (update: React.SetStateAction<typeof restoredNodes>) => {
                restoreNodesRef.current = typeof update === "function" ? update(restoreNodesRef.current) : update;
                restoredNodes = restoreNodesRef.current;
            };
            if (node.type === CanvasNodeType.Video) {
                await applyGenerationTaskResultToNodes({
                    nodeId: node.id,
                    canvasId: projectId,
                    task: run.task as VideoResponse,
                    kind: "video",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => applyCanvasVideoTaskUpdate(nodes, node.id, ready, buildGenerationConfig(effectiveConfig, node, "video"), startedAt, size, id),
                });
            } else if (node.type === CanvasNodeType.Audio) {
                await applyGenerationTaskResultToNodes({
                    nodeId: node.id,
                    canvasId: projectId,
                    task: run.task as CanvasAudioTask,
                    kind: "audio",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => applyCanvasAudioTaskUpdate(nodes, node.id, ready, startedAt, id),
                });
            } else if (isCanvasImageNodeType(node.type)) {
                const task = run.task as CanvasImageTask;
                await applyGenerationTaskResultToNodes({
                    nodeId: node.id,
                    canvasId: projectId,
                    task,
                    kind: "image",
                    nodesRef: restoreNodesRef,
                    setNodes: syncRestoreNodes,
                    connectionsRef: restoreConnectionsRef,
                    setConnections: syncRestoreConnections,
                    onError: fail,
                    commitNodes: (nodes, ready) => {
                        let next = applyCanvasImageTaskUpdate(nodes, node.id, ready, startedAt, size, id);
                        const root = next.find((item) => item.id === node.metadata?.batchRootId);
                        if (ready.source !== "workflow" && root?.metadata?.primaryImageId === node.id) next = applyCanvasImageTaskUpdate(next, root.id, ready, startedAt, size);
                        return next;
                    },
                    commitConnections: (connections, ready) => applyCanvasImageTaskConnections(connections, node.id, ready, node.metadata?.batchRootId),
                });
            }
        }
        const restoredEntry = { ...entry, nodes: restoredNodes, connections: restoredConnections };
        lastHistoryRef.current = restoredEntry;
        nodesRef.current = restoredNodes;
        connectionsRef.current = restoredConnections;
        setNodes(restoredNodes);
        setConnections(restoredConnections);
        setBackgroundMode(entry.backgroundMode);
        setShowImageInfo(entry.showImageInfo);
        setSelectedNodeIds(new Set());
        setSelectedConnectionId(null);
        setContextMenu(null);
        setReferencePickerNodeId(null);
        setTimeout(() => {
            applyingHistoryRef.current = false;
            setHistoryState({ canUndo: historyRef.current.past.length > 0, canRedo: historyRef.current.future.length > 0 });
        });
    }, [effectiveConfig, projectId]);

    const undoCanvas = useCallback(() => {
        const previous = historyRef.current.past.pop();
        const current = lastHistoryRef.current;
        if (!previous || !current) return;
        historyRef.current.future.push(current);
        applyHistory(previous);
    }, [applyHistory]);

    const redoCanvas = useCallback(() => {
        const next = historyRef.current.future.pop();
        const current = lastHistoryRef.current;
        if (!next || !current) return;
        historyRef.current.past.push(current);
        applyHistory(next);
    }, [applyHistory]);

    const createAndOpenProject = useCallback(() => {
        const id = createProject(`没烦恼创作 ${useCanvasStore.getState().projects.length + 1}`);
        navigate(`/canvas/${id}`);
    }, [createProject, navigate]);

    const deleteCurrentProject = useCallback(() => {
        deleteProjects([projectId]);
        cleanupAssetImages();
        navigate("/canvas");
    }, [cleanupAssetImages, deleteProjects, projectId, navigate]);

    const handleCanvasMouseDown = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            setContextMenu(null);
            setNodeCreatePosition(null);
            setHoveredNodeId(null);
            setToolbarNodeId(null);
            setDialogNodeId(null);
            if (pendingConnectionCreateRef.current) cancelPendingConnectionCreate();
            if (event.button !== 0) return;
            setAgentReferenceNodeClick((current) => ({ ...current, nodeId: null }));

            const world = screenToCanvas(event.clientX, event.clientY);
            const nextSelectionBox = {
                startWorldX: world.x,
                startWorldY: world.y,
                currentWorldX: world.x,
                currentWorldY: world.y,
                additive: event.shiftKey,
                initialSelectedNodeIds: event.shiftKey ? Array.from(selectedNodeIdsRef.current) : [],
            };
            selectionBoxRef.current = nextSelectionBox;
            setSelectionBox(nextSelectionBox);
            if (!event.shiftKey) {
                setSelectedNodeIds(new Set());
            }

            setSelectedConnectionId(null);
        },
        [cancelPendingConnectionCreate, screenToCanvas],
    );

    const { handleNodeMouseDown, finishNodeDrag, handleGlobalMouseMove, handleGlobalPointerMove, handleGlobalMouseUp } = useCanvasDrag({
        dragRef,
        alignmentContextRef,
        rafRef,
        nodeDraggingRef,
        historyPausedRef,
        viewportRef,
        nodesRef,
        selectedNodeIdsRef,
        selectionBoxRef,
        connectingParamsRef,
        pendingConnectionCreateRef,
        connectionTargetNodeIdRef,
        setNodes,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setHoveredNodeId,
        setToolbarNodeId,
        setDialogNodeId,
        setAgentReferenceNodeClick,
        setIsNodeDragging,
        setAlignmentGuides,
        setDropTargetGroupId,
        setSelectionBox,
        setConnectionTargetNodeId,
        setMouseWorld,
        setPendingConnectionCreate,
        screenToCanvas,
        getConnectionDropTarget,
        connectNodes,
        setConnecting,
    });

    const appendImportedImageNode = useCallback((image: UploadedImage, title: string, position: Position, type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        const isPanorama = type === CanvasNodeType.Panorama;
        const size = isPanorama ? PANORAMA_NODE_SIZE : fitNodeSize(image.width, image.height);
        const id = type + "-" + Date.now() + "-" + Math.random().toString(36).slice(2, 7);
        const newNode: CanvasNodeData = {
            id,
            type,
            title,
            position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
            width: size.width,
            height: size.height,
            metadata: isPanorama ? { ...imageMetadata(image), size: PANORAMA_IMAGE_SIZE, panoramaProjection: "equirectangular" } : imageMetadata(image),
        };
        setNodes((prev) => [...prev, newNode]);
        setSelectedNodeIds(new Set([id]));
        setSelectedConnectionId(null);
        setDialogNodeId(id);
    }, []);

    const createImageFileNode = useCallback(async (file: File, position: Position, choosePanoramaImport = false, successMessage?: string) => {
        const id = `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const image = await uploadImage(file);
            if (choosePanoramaImport && image.width === image.height * 2) {
                setNodes((prev) => prev.filter((node) => node.id !== id));
                releaseUploadPreview(id);
                setPendingPanoramaImport({ image, title: file.name, position });
                return;
            }
            const size = fitNodeSize(image.width, image.height);
            setNodes((prev) => prev.map((node) => node.id === id ? {
                ...node,
                title: file.name,
                position: { x: position.x - size.width / 2, y: position.y - size.height / 2 },
                width: size.width,
                height: size.height,
                metadata: imageMetadata(image),
            } : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
            if (successMessage) message.success(successMessage);
        } catch (error) {
            console.error("Upload image node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "图片上传失败" } } : node));
            message.error("图片上传失败");
        }
    }, [message, setNodes]);

    const finishPanoramaImport = useCallback((type: CanvasNodeType.Image | CanvasNodeType.Panorama) => {
        if (!pendingPanoramaImport) return;
        setPendingPanoramaImport(null);
        appendImportedImageNode(pendingPanoramaImport.image, pendingPanoramaImport.title, pendingPanoramaImport.position, type);
    }, [appendImportedImageNode, pendingPanoramaImport]);
    const createVideoFileNode = useCallback(async (file: File, position: Position) => {
        const id = `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const video = await uploadMediaFile(file, "video");
            const imported = buildImportedVideoNode(video, file.name, position);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...imported, id } : node));
            releaseUploadPreview(id);
            setDialogNodeId(id);
        } catch (error) {
            console.error("Upload video node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "视频上传失败" } } : node));
            message.error("视频上传失败");
        }
    }, [message, setNodes]);

    const createAudioFileNode = useCallback(async (file: File, position: Position) => {
        const id = `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
        try {
            const placeholder = await createFileUploadPlaceholder(id, file, position);
            registerUploadPreview(id, file);
            setNodes((prev) => [...prev, placeholder]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            const audio = await uploadMediaFile(file, "audio");
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, title: file.name, metadata: audioMetadata(audio) } : node));
            releaseUploadPreview(id);
            return id;
        } catch (error) {
            console.error("Upload audio node failed:", error);
            setNodes((prev) => prev.map((node) => node.id === id ? { ...node, metadata: { ...node.metadata, fileUpload: "error", fileUploadProgress: undefined, errorDetails: error instanceof Error ? error.message : "音频上传失败" } } : node));
            message.error("音频上传失败");
        }
    }, [message, setNodes]);

    const extractingAudioRef = useRef(new Set<string>());

    const extractAudio = useCallback(async (node: CanvasNodeData, trim?: { start: number; end: number }) => {
        if ((node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !node.metadata?.content || extractingAudioRef.current.has(node.id)) return;
        extractingAudioRef.current.add(node.id);
        if (trim) setTrimmingAudio(true);
        const hideLoading = message.loading(trim ? "正在截取音频..." : "正在分离音频...", 0);
        let input: import("mediabunny").Input | undefined;
        let conversion: import("mediabunny").Conversion | undefined;

        try {
            if (trim && (!Number.isFinite(trim.start) || !Number.isFinite(trim.end) || trim.start < 0 || Math.round((trim.end - trim.start) * 100) < 50)) {
                throw new Error("请填写有效的起止时间，至少保留 0.5 秒");
            }
            const [{ Input, ALL_FORMATS, BlobSource, Output, WavOutputFormat, BufferTarget, Conversion }, blob] = await Promise.all([
                import("mediabunny"),
                resolveMediaUrl(node.metadata.storageKey, node.metadata.content, node.type === CanvasNodeType.Video ? node.metadata.mimeType || "video/mp4" : node.metadata.mimeType).then(downloadRemoteMedia),
            ]);
            input = new Input({ source: new BlobSource(blob), formats: ALL_FORMATS });
            const audioTrack = await input.getPrimaryAudioTrack();
            if (!audioTrack) throw new Error("该文件没有音轨");
            if (trim && trim.end > await audioTrack.computeDuration()) throw new Error("结束时间不能超过音频时长");

            const target = new BufferTarget();
            const output = new Output({ format: new WavOutputFormat(), target });
            conversion = await Conversion.init({
                input, output, tracks: "primary", trim,
                audio: { process: (sample) => { if (sample.timestamp < 0 && sample.timestamp > -1e-9) sample.setTimestamp(0); return sample; } },
            });
            if (!conversion.isValid) throw new Error("当前浏览器无法解码该文件的音频");
            await conversion.execute();

            const file = new File([target.buffer!], `${node.title || (trim ? "音频" : "视频")} ${trim ? "截取" : "音频"}.wav`, {
                type: "audio/wav",
            });
            const width = NODE_DEFAULT_SIZE[CanvasNodeType.Audio].width;
            hideLoading();
            const audioNodeId = await createAudioFileNode(file, {
                x: node.position.x + node.width + 96 + width / 2,
                y: node.position.y + node.height / 2,
            });

            if (audioNodeId) {
                setConnections((prev) => [
                    ...prev,
                    { id: nanoid(), fromNodeId: node.id, toNodeId: audioNodeId },
                ]);
            }
            return audioNodeId;
        } catch (error) {
            message.error(error instanceof Error ? error.message : "音频处理失败");
        } finally {
            await conversion?.cancel().catch(console.error);
            input?.dispose();
            extractingAudioRef.current.delete(node.id);
            hideLoading();
            if (trim) setTrimmingAudio(false);
        }
    }, [createAudioFileNode, message]);

    const createTextNodeFromClipboard = useCallback(
        (text: string) => {
            const trimmed = text.trim();
            if (!trimmed) return false;

            const node = {
                ...createCanvasNode(CanvasNodeType.Text, getCanvasCenter(), { content: trimmed, status: NODE_STATUS_SUCCESS }),
                title: trimmed.slice(0, 32) || "剪切板文本",
            };

            setNodes((prev) => [...prev, node]);
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            setDialogNodeId(node.id);
            return true;
        },
        [getCanvasCenter],
    );

    const pasteSystemClipboard = useCallback(async (data: DataTransfer) => {
        let files = Array.from(data.files);
        const text = data.getData("text/plain");
        if (data.types.some((type) => type.startsWith("image/")) && navigator.clipboard?.read) {
            try {
                const items = await navigator.clipboard.read();
                const imageItem = items.find((item) => item.types.some((type) => type.startsWith("image/")));
                const imageType = imageItem?.types.find((type) => type.startsWith("image/"));
                if (imageItem && imageType) {
                    const blob = await imageItem.getType(imageType);
                    files = [new File([blob], "clipboard-image.png", { type: imageType })];
                }
            } catch {
                if (!files.length && !text.trim()) {
                    message.warning("读取剪贴板图片失败");
                    return;
                }
            }
        }

        const mediaFiles = files.filter((file) => file.size > 0 && (file.type.startsWith("image/") || file.type.startsWith("video/")));
        if (mediaFiles.length !== files.length) message.warning("仅支持粘贴非空的图片和视频文件");
        if (mediaFiles.length) {
            const center = getCanvasCenter();
            mediaFiles.forEach((file, index) => {
                const position = { x: center.x + index * 48, y: center.y + index * 48 };
                if (file.type.startsWith("video/")) void createVideoFileNode(file, position);
                else void createImageFileNode(file, position, false, "已从剪切板添加图片");
            });
            return;
        }

        if (createTextNodeFromClipboard(text)) message.success("已从剪切板添加文本");
        else if (!files.length) message.warning("剪贴板中没有可粘贴的文本、图片或视频");
    }, [createImageFileNode, createTextNodeFromClipboard, createVideoFileNode, getCanvasCenter, message]);

    useCanvasShortcuts({
        selectedNodeIdsRef,
        nodesRef,
        clipboardRef,
        selectedConnectionId,
        setSelectedNodeIds,
        setSelectedConnectionId,
        setContextMenu,
        setSelectionBox,
        setNodeCreatePosition,
        setConnecting,
        setHoveredNodeId,
        setToolbarNodeId,
        setDialogNodeId,
        setInfoNodeId,
        setCropNodeId,
        setMaskEditNodeId,
        setPendingConnectionCreate,
        copySelectedNodes,
        pasteCopiedNodes,
        pasteSystemClipboard,
        undoCanvas,
        redoCanvas,
        createGroupFromSelection,
        deleteNodes,
        deleteConnection,
        zoomCanvasIn,
        zoomCanvasOut,
        zoomToActualSize,
        fitCanvasContent,
    });

    const handleConnectStart = useCallback(
        (event: ReactMouseEvent, nodeId: string, handleType: "source" | "target") => {
            event.stopPropagation();
            setMouseWorld(screenToCanvas(event.clientX, event.clientY));
            setConnecting({ nodeId, handleType });
            connectionTargetNodeIdRef.current = null;
            setConnectionTargetNodeId(null);
            setSelectedConnectionId(null);
        },
        [screenToCanvas, setConnecting],
    );

    const handleNodeResize = useCallback((nodeId: string, width: number, height: number, position?: Position, loadedNode?: CanvasNodeData) => {
        if (!loadedNode) {
            setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, width, height, position: position || node.position } : node)));
            return;
        }
        const metadata = loadedNode.metadata;
        if (!width || !height || !metadata?.clientTaskId || !metadata.content || metadata.isBatchRoot || metadata.batchRootId) return;
        if (loadedNode.type !== CanvasNodeType.Image && loadedNode.type !== CanvasNodeType.Video) return;
        const mediaSize = { content: metadata.content, width, height };
        const run = nodeTaskRunsRef.current.get(`${nodeId}:${metadata.clientTaskId}`);
        if (run) {
            run.mediaSize = mediaSize;
            if (run.task && canvasTaskMediaURL(run.task) === mediaSize.content) run.task = { ...run.task, mediaSize };
        }

        if (fitCanvasMediaNode(loadedNode, mediaSize) === loadedNode) return;
        const updates = new Map<CanvasNodeData[], CanvasNodeData[]>();
        setNodes((items) => {
            const cached = updates.get(items);
            if (cached) return cached;
            let changed = false;
            const next = items.map((item) => {
                if (item.id !== nodeId || item.metadata?.clientTaskId !== metadata.clientTaskId) return item;
                const updated = fitCanvasMediaNode(item, mediaSize);
                changed ||= updated !== item;
                return updated;
            });
            const result = changed ? next : items;
            updates.set(items, result);
            if (lastHistoryRef.current?.nodes === items) lastHistoryRef.current.nodes = result;
            return result;
        });
    }, []);

    const autoArrangeCanvasNodes = useCallback(() => {
        const currentNodes = nodesRef.current;
        const selectedIds = selectedNodeIdsRef.current;
        const hasSelection = selectedIds.size > 0;
        const candidates = currentNodes.filter((node) => {
            if (node.type === CanvasNodeType.Group || isHiddenBatchChild(node, currentNodes)) return false;
            if (hasSelection) return selectedIds.has(node.id);
            return !findContainingGroupId(node, currentNodes);
        });
        if (candidates.length < 2) {
            message.info(hasSelection ? "请至少选中两个可整理节点" : "画布上至少需要两个可整理节点");
            return;
        }
        const candidateIds = new Set(candidates.map((node) => node.id));
        const obstacles = currentNodes.filter((node) => !candidateIds.has(node.id) && !isHiddenBatchChild(node, currentNodes));
        const positions = layoutCanvasAuto(candidates, connectionsRef.current, obstacles);
        setNodes(currentNodes.map((node) => (positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node)));
        message.success(hasSelection ? "已整理选中节点" : "已自动整理画布节点");
    }, [message]);

    const toggleNodeFreeResize = useCallback((nodeId: string) => {
        setNodes((prev) =>
            prev.map((node) => {
                if (node.id !== nodeId) return node;
                const freeResize = !node.metadata?.freeResize;
                if (freeResize || !isCanvasImageNodeType(node.type)) return { ...node, metadata: { ...node.metadata, freeResize } };
                const ratio = (node.metadata?.naturalWidth || node.width) / (node.metadata?.naturalHeight || node.height || 1);
                const height = node.width / ratio;
                return { ...node, height, position: { x: node.position.x, y: node.position.y + node.height / 2 - height / 2 }, metadata: { ...node.metadata, freeResize } };
            }),
        );
    }, []);

    const handleNodeContentChange = useCallback((nodeId: string, content: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, metadata: { ...node.metadata, content } } : node)));
    }, [projectId]);

    const handleNodeTitleChange = useCallback((nodeId: string, title: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? { ...node, title, metadata: { ...node.metadata, manualTitle: true } } : node)));
    }, [projectId]);

    useEffect(() => {
        const container = containerRef.current;
        if (!container) return;
        const onWheel = (event: WheelEvent) => {
            if (!(event.ctrlKey || event.metaKey)) return;
            const target = event.target instanceof Element ? event.target : null;
            if (!canvasWheelBelongsToViewport(target, container)) return;
            if (target?.closest("input,textarea,select,[contenteditable='true'],[data-canvas-wheel-intent]")) return;
            const selected = selectedNodeIdsRef.current;
            if (selected.size !== 1) return;
            const nodeId = selected.values().next().value as string;
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (!node || node.type !== CanvasNodeType.Image || node.metadata?.freeResize) return;
            event.preventDefault();
            event.stopPropagation();
            event.stopImmediatePropagation();
            const next = imageWheelSize(node, event.deltaY);
            handleNodeResize(node.id, next.width, next.height, next.position, node);
        };
        document.addEventListener("wheel", onWheel, { capture: true, passive: false });
        return () => document.removeEventListener("wheel", onWheel, true);
    }, [handleNodeResize]);

    const toggleBatchExpanded = useCallback((nodeId: string) => {
        const isExpanded = Boolean(nodesRef.current.find((node) => node.id === nodeId)?.metadata?.imageBatchExpanded);
        if (isExpanded) {
            setCollapsingBatchIds((prev) => new Set(prev).add(nodeId));
            window.setTimeout(() => {
                setCollapsingBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 320);
        } else {
            setOpeningBatchIds((prev) => new Set(prev).add(nodeId));
            window.setTimeout(() => {
                setOpeningBatchIds((prev) => {
                    const next = new Set(prev);
                    next.delete(nodeId);
                    return next;
                });
            }, 260);
        }
        setNodes((prev) =>
            prev.map((node) => {
                if (node.id !== nodeId) return node;
                return { ...node, metadata: { ...node.metadata, imageBatchExpanded: !node.metadata?.imageBatchExpanded } };
            }),
        );
    }, []);

    const setBatchPrimary = useCallback((child: CanvasNodeData) => {
        const rootId = child.metadata?.batchRootId;
        if (!rootId || !child.metadata?.content) return;
        setNodes((prev) => prev.map((node) => node.id === rootId ? applyBatchPrimary(node, child) : node));
    }, []);

    const handleNodePromptChange = useCallback((nodeId: string, prompt: string) => {
        canvasEditLeases.input(projectId, nodeId);
        setNodes((prev) => prev.map((node) => {
            if (node.id !== nodeId) return node;
            const patch = node.type === CanvasNodeType.Panorama ? { composerContent: prompt, panoramaSourcePrompt: prompt } : { composerContent: prompt };
            return applyNodeConfigPatch(node, patch);
        }));
    }, [projectId]);

    const handleConfigNodeChange = useCallback((nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => {
        setNodes((prev) => prev.map((node) => (node.id === nodeId ? applyNodeConfigPatch(node, patch) : node)));
        const node = nodesRef.current.find((item) => item.id === nodeId);
        const type = node?.type;
        if ((node?.type === CanvasNodeType.Video || (node?.type === CanvasNodeType.Config && node.metadata?.generationMode === "video"))
            && patch && ("firstFrameNodeId" in patch || "lastFrameNodeId" in patch || "klingImageNodeIds" in patch)) {
            const metadata = { ...node.metadata, ...patch };
            const frames = "klingImageNodeIds" in patch ? metadata.klingImageNodeIds ?? [] : [metadata.firstFrameNodeId, metadata.lastFrameNodeId];
            setConnections((prev) => {
                const ids = getContextResourceNodes(nodeId, nodesRef.current, prev).map((item) => item.id);
                const pinned = new Set(frames.filter((id): id is string => Boolean(id && ids.includes(id))));
                return pinned.size ? setNodeReferenceOrder(prev, nodeId, [...pinned, ...ids.filter((id) => !pinned.has(id))]) : prev;
            });
        }
        if (type === CanvasNodeType.Image || type === CanvasNodeType.Video) {
            const settings = Object.fromEntries(Object.entries(patch || {}).filter(([key, value]) =>
                value !== undefined && (key === "size" || key === (type === CanvasNodeType.Image ? "quality" : "vquality"))));
            if (Object.keys(settings).length) useCanvasUiStore.setState((state) => ({
                generationDefaults: { ...state.generationDefaults, [type]: { ...state.generationDefaults[type], ...settings } },
            }));
        }
    }, []);

    const handleDirectorProjectChange = useCallback(
        (project: unknown) => {
            if (!openDirectorNodeId) return;
            setNodes((prev) =>
                prev.map((node) =>
                    node.id === openDirectorNodeId && node.type === CanvasNodeType.Director
                        ? { ...node, metadata: { ...node.metadata, directorProject: project } }
                        : node,
                ),
            );
        },
        [openDirectorNodeId],
    );

    const handleDirectorPanoramaRemoved = useCallback(
        ({ edgeId, sourceNodeId }: Pick<CanvasDirectorPanorama, "edgeId" | "sourceNodeId">) => {
            if (!openDirectorNodeId) return;
            const connection = connectionsRef.current.find(
                (item) => item.id === edgeId && item.fromNodeId === sourceNodeId && item.toNodeId === openDirectorNodeId,
            );
            if (!connection) return;
            setConnections((prev) => prev.filter((item) => item.id !== connection.id));
        },
        [openDirectorNodeId],
    );

    const handleDirectorCapturesSent = useCallback(
        async (directorNodeId: string, captures: CanvasDirectorCapture[]) => {
            const director = nodesRef.current.find((node) => node.id === directorNodeId && node.type === CanvasNodeType.Director);
            if (!director || captures.length === 0) return;

            const hideLoading = message.loading(captures.length > 1 ? "正在发送 " + captures.length + " 张截图到画布..." : "正在发送截图到画布...", 0);
            try {
                const images = await Promise.all(
                    captures.map(async (capture) => {
                        const image = await uploadImage(capture.dataUrl, { localOnly: true });
                        return {
                            id: nanoid(),
                            title: capture.fileName,
                            size: fitNodeSize(image.width, image.height),
                            metadata: imageMetadata(image),
                        };
                    }),
                );
                let y = getNextDirectorOutputY(director, nodesRef.current, connectionsRef.current);
                const imageNodes = images.map((image) => {
                    const node = {
                        id: image.id,
                        type: CanvasNodeType.Image,
                        title: image.title,
                        position: { x: director.position.x + director.width + 96, y },
                        width: image.size.width,
                        height: image.size.height,
                        metadata: image.metadata,
                    } satisfies CanvasNodeData;
                    y += node.height + 36;
                    return node;
                });
                setNodes((prev) => [...prev, ...imageNodes]);
                setConnections((prev) => [...prev, ...imageNodes.map((node) => ({ id: nanoid(), fromNodeId: director.id, toNodeId: node.id }))]);
                setSelectedNodeIds(new Set(imageNodes.map((node) => node.id)));
                setSelectedConnectionId(null);
                message.success(captures.length > 1 ? "已发送 " + captures.length + " 张截图到画布" : "截图已发送到画布");
            } catch (error) {
                console.error("Send director captures to canvas failed:", error);
                message.error("截图发送到画布失败");
            } finally {
                hideLoading();
            }
        },
        [message],
    );

    const handleDirectorVideoSent = useCallback(
        async (directorNodeId: string, output: CanvasDirectorVideo) => {
            const director = nodesRef.current.find((node) => node.id === directorNodeId && node.type === CanvasNodeType.Director);
            if (!director) return;

            const hideLoading = message.loading("正在发送视频到画布...", 0);
            try {
                const uploaded = await uploadMediaFile(output.blob, "video");
                const video = {
                    ...uploaded,
                    width: uploaded.width || output.width,
                    height: uploaded.height || output.height,
                    durationMs: uploaded.durationMs || Math.round(output.durationSeconds * 1000),
                };
                const y = getNextDirectorOutputY(director, nodesRef.current, connectionsRef.current);
                const size = fitNodeSize(video.width, video.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                const node = buildImportedVideoNode(video, output.fileName, {
                    x: director.position.x + director.width + 96 + size.width / 2,
                    y: y + size.height / 2,
                });
                setNodes((prev) => [...prev, node]);
                setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: director.id, toNodeId: node.id }]);
                setSelectedNodeIds(new Set([node.id]));
                setSelectedConnectionId(null);
                setDialogNodeId(node.id);
                message.success("视频已发送到画布");
            } catch (error) {
                console.error("Send director video to canvas failed:", error);
                message.error("视频发送到画布失败");
            } finally {
                hideLoading();
            }
        },
        [message],
    );

    const downloadNodeImage = useCallback((node: CanvasNodeData) => {
        if ((!isCanvasImageNodeType(node.type) && node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !node.metadata?.content) return;
        const basename = `canvas-${node.type}-${node.id}`;
        if (isCanvasImageNodeType(node.type)) return downloadGeneratedImage(node.metadata.content, basename, node.metadata.mimeType, { jpeg: true });
        saveAs(node.metadata.content, basename + "." + (node.type === CanvasNodeType.Video ? "mp4" : audioExtension(node.metadata.mimeType)));
    }, []);

    const disconnectNodeReference = useCallback((fromNodeId: string, toNodeId: string) => {
        setConnections((prev) => prev.filter((connection) => connection.fromNodeId !== fromNodeId || connection.toNodeId !== toNodeId));
    }, []);

    const moveNodeReference = useCallback((nodeId: string, movedId: string, targetId: string) => {
        const movableIds = mediaReferencePanel?.movableIds;
        if (nodeId !== dialogNodeId || movedId === targetId || !movableIds?.has(movedId) || !movableIds.has(targetId)) return;
        setConnections((prev) => {
            const ids = getContextResourceNodes(nodeId, nodesRef.current, prev).map((item) => item.id);
            const from = ids.indexOf(movedId);
            const to = ids.indexOf(targetId);
            if (from < 0 || to < 0) return prev;
            const [moved] = ids.splice(from, 1);
            ids.splice(to, 0, moved);
            return setNodeReferenceOrder(prev, nodeId, ids);
        });
    }, [dialogNodeId, mediaReferencePanel]);

    const startNodeReferenceSelection = useCallback((nodeId: string) => {
        setReferencePickerNodeId(nodeId);
        setSelectedNodeIds(new Set([nodeId]));
        setSelectedConnectionId(null);
        setContextMenu(null);
        setToolbarNodeId(null);
        setDialogNodeId(null);
    }, []);

    const exitNodeReferenceSelection = useCallback(() => {
        if (!referencePickerNodeId) return;
        setSelectedNodeIds(new Set([referencePickerNodeId]));
        setDialogNodeId(referencePickerNodeId);
        setReferencePickerNodeId(null);
    }, [referencePickerNodeId]);

    const selectNodeReference = useCallback((fromNodeId: string) => {
        if (!referencePickerNodeId || referenceConnectedNodeIds.has(fromNodeId)) return;
        const source = nodesRef.current.find((node) => node.id === fromNodeId);
        if (!source || !isCanvasReferenceNode(source)) return;
        setConnections((prev) => [...prev, { id: nanoid(), fromNodeId, toNodeId: referencePickerNodeId }]);
    }, [referenceConnectedNodeIds, referencePickerNodeId]);

    useEffect(() => {
        if (!referencePickerNodeId) return;
        const exit = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            event.stopImmediatePropagation();
            exitNodeReferenceSelection();
        };
        window.addEventListener("keydown", exit, true);
        return () => window.removeEventListener("keydown", exit, true);
    }, [exitNodeReferenceSelection, referencePickerNodeId]);

    const captureVideoNodeFrame = useCallback(
        async (nodeId: string, position: VideoFramePosition) => {
            setContextMenu(null);
            const node = nodesRef.current.find((item) => item.id === nodeId);
            const video = containerRef.current?.querySelector<HTMLVideoElement>(`[data-node-id="${CSS.escape(nodeId)}"] video`);
            if (node?.type !== CanvasNodeType.Video || !node.metadata?.content || !video) return message.error("无法截取该画面，请重试");
            try {
                const image = await uploadImage(await captureVideoFrame(node.metadata.content, position, video.currentTime));
                const size = fitNodeSize(image.width, image.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                const id = nanoid();
                const x = node.position.x + node.width + 96;
                let y = node.position.y + node.height / 2 - size.height / 2;
                while (nodesRef.current.some((item) => item.id !== node.id && item.position.x < x + size.width && item.position.x + item.width > x && item.position.y < y + size.height && item.position.y + item.height > y)) y += size.height + 24;
                const frameName = position === "first" ? "首帧" : position === "last" ? "尾帧" : "当前帧";
                const child: CanvasNodeData = {
                    id,
                    type: CanvasNodeType.Image,
                    title: `${node.title || "视频"} ${frameName}`,
                    position: { x, y },
                    ...size,
                    metadata: imageMetadata(image),
                };
                setNodes((prev) => [...prev, child]);
                setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: id }]);
                setSelectedNodeIds(new Set([id]));
                setSelectedConnectionId(null);
                setDialogNodeId(id);
                message.success("已生成图片节点");
            } catch {
                message.error("无法截取该画面，请重试");
            }
        },
        [message],
    );

    const uploadNodeMediaToCloud = useCallback(async (node: CanvasNodeData) => {
        if ((node.type !== CanvasNodeType.Video && node.type !== CanvasNodeType.Audio) || !node.metadata?.content || node.metadata.storageKey?.startsWith("resource:") || uploadingMediaNodeIdsRef.current.has(node.id)) return;
        uploadingMediaNodeIdsRef.current.add(node.id);
        const isAudio = node.type === CanvasNodeType.Audio;
        const mediaName = isAudio ? "音频" : "视频";
        const hideLoading = message.loading(`正在上传${mediaName}至云存储...`, 0);
        try {
            const mediaUrl = await resolveMediaUrl(node.metadata.storageKey, node.metadata.content);
            const filename = `canvas-${node.type}-${node.id}.${isAudio ? audioExtension(node.metadata.mimeType) : "mp4"}`;
            const uploaded = await uploadRemoteMediaToServer(mediaUrl, filename);
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? {
                ...item,
                metadata: {
                    ...item.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || item.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || item.metadata?.naturalHeight,
                },
            } : item)) : nodes);
            message.success(`${mediaName}已上传至云存储`);
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "";
            if (errorMessage.includes("服务端对象存储未启用")) {
                message.error("未添加云存储");
            } else {
                message.error(errorMessage || `${mediaName}上传失败`);
            }
        } finally {
            hideLoading();
            uploadingMediaNodeIdsRef.current.delete(node.id);
        }
    }, [message]);

    const uploadNodeImageToCloud = useCallback(async (node: CanvasNodeData) => {
        if (!isCanvasImageNodeType(node.type) || !node.metadata?.content || node.metadata.storageKey?.startsWith("resource:") || uploadingImageNodeIdsRef.current.has(node.id)) return;
        uploadingImageNodeIdsRef.current.add(node.id);
        const hideLoading = message.loading("正在上传图片至云存储...", 0);
        try {
            const imageUrl = await resolveImageUrl(node.metadata.storageKey, node.metadata.content);
            const uploaded = await uploadRemoteImageToServer(imageUrl, "canvas-image-" + node.id, node.metadata.mimeType);
            setNodes((nodes) => nodes.some((item) => item.id === node.id && item.metadata?.content === node.metadata?.content && item.metadata?.storageKey === node.metadata?.storageKey) ? nodes.map((item) => (item.id === node.id ? {
                ...item,
                metadata: {
                    ...item.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    bytes: uploaded.bytes,
                    mimeType: uploaded.mimeType,
                    naturalWidth: uploaded.width || item.metadata?.naturalWidth,
                    naturalHeight: uploaded.height || item.metadata?.naturalHeight,
                },
            } : item)) : nodes);
            setChatSessions((sessions) => syncAssistantReferences(sessions, [{
                ...node,
                metadata: {
                    ...node.metadata,
                    content: uploaded.url,
                    storageKey: uploaded.storageKey,
                    mimeType: uploaded.mimeType,
                },
            }], false, node));
            message.success("图片已上传至云存储");
        } catch (error) {
            const errorMessage = error instanceof Error ? error.message : "";
            if (errorMessage.includes("服务端对象存储未启用")) {
                message.error("未添加云存储");
            } else {
                message.error(errorMessage || "图片上传失败");
            }
        } finally {
            hideLoading();
            uploadingImageNodeIdsRef.current.delete(node.id);
        }
    }, [message]);

    const saveNodeAsset = useCallback(
        async (node: CanvasNodeData) => {
            try {
                const stored = node.type === CanvasNodeType.Image && !node.metadata?.storageKey && node.metadata?.content?.startsWith("blob:")
                    ? await uploadImage(node.metadata.content, { localOnly: true })
                    : null;
                const working: CanvasNodeData = stored
                    ? {
                        ...node,
                        metadata: {
                            ...node.metadata,
                            content: stored.url,
                            storageKey: stored.storageKey,
                            bytes: stored.bytes,
                            mimeType: stored.mimeType,
                            naturalWidth: stored.width || node.metadata?.naturalWidth,
                            naturalHeight: stored.height || node.metadata?.naturalHeight,
                        },
                    }
                    : node;
                const taskId = working.metadata?.taskId || working.metadata?.imageTaskId || working.metadata?.videoTaskId || working.metadata?.audioTaskId;
                const result = await retryCanvasAssetSyncAfterRateLimit(() =>
                    ensureCanvasNodeAsset({
                        canvasId: projectId,
                        node: working,
                        source: taskId ? "canvas-generation" : "canvas-manual",
                        taskId,
                    }),
                );
                setNodes((current) =>
                    current.map((item) =>
                        item.id === node.id
                            ? { ...item, metadata: { ...item.metadata, ...working.metadata, assetId: result.assetId } }
                            : item,
                    ),
                );
                message.success(result.created ? "已加入我的素材" : "素材已在库中");
                if (result.syncPending) message.info("已保存到本地，云端同步稍后完成");
            } catch (error) {
                message.error(error instanceof Error ? error.message : "加入素材失败");
            }
        },
        [message, projectId],
    );

    const createImageReversePromptNodes = useCallback(
        (node: CanvasNodeData) => {
            if (!isCanvasImageNodeType(node.type) || !node.metadata?.content) {
                message.warning("图片节点为空，无法反推提示词");
                return;
            }

            const gap = 96;
            const textSpec = NODE_DEFAULT_SIZE[CanvasNodeType.Text];
            const configSpec = NODE_DEFAULT_SIZE[CanvasNodeType.Config];
            const centerY = node.position.y + node.height / 2;
            const textNode = {
                ...createCanvasNode(
                    CanvasNodeType.Text,
                    { x: node.position.x + node.width + gap + textSpec.width / 2, y: centerY },
                    { content: IMAGE_PROMPT_REVERSE_PRESET, prompt: IMAGE_PROMPT_REVERSE_PRESET, status: NODE_STATUS_SUCCESS, fontSize: 14 },
                ),
                title: "反推提示词",
            };
            const configNode = {
                ...createCanvasNode(
                    CanvasNodeType.Config,
                    { x: textNode.position.x + textNode.width + gap + configSpec.width / 2, y: centerY },
                    {
                        generationMode: "text",
                        model: effectiveConfig.textModel || effectiveConfig.model || defaultConfig.textModel,
                        count: 1,
                        composerContent: `参考图片：@[node:${node.id}]\n任务说明：@[node:${textNode.id}]`,
                    },
                ),
                title: "反推提示词配置",
            };

            setNodes((prev) => [...prev, textNode, configNode]);
            setConnections((prev) => [
                ...prev,
                { id: nanoid(), fromNodeId: node.id, toNodeId: configNode.id },
                { id: nanoid(), fromNodeId: textNode.id, toNodeId: configNode.id },
            ]);
            setSelectedNodeIds(new Set([configNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(configNode.id);
            setContextMenu(null);
        },
        [effectiveConfig.model, effectiveConfig.textModel, message],
    );

    const cropImageNode = useCallback(async (node: CanvasNodeData, crop: CanvasImageCropRect) => {
        if (!node.metadata?.content) return;
        const cropped = await cropDataUrl(node.metadata.content, crop);
        const image = await uploadImage(cropped);
        const width = Math.min(node.width, Math.max(220, image.width));
        const childId = nanoid();
        const child: CanvasNodeData = {
            id: childId,
            type: CanvasNodeType.Image,
            title: "Cropped Image",
            position: { x: node.position.x + node.width + 96, y: node.position.y },
            width,
            height: width * (image.height / image.width),
            metadata: {
                ...imageMetadata(image),
                composerContent: canvasNodePrompt(node),
            },
        };
        setNodes((prev) => [...prev, child]);
        setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
        setSelectedNodeIds(new Set([childId]));
        setDialogNodeId(childId);
        setCropNodeId(null);
    }, []);

    const splitImageNode = useCallback(
        async (node: CanvasNodeData, params: CanvasImageSplitParams) => {
            if (!node.metadata?.content) return;
            setSplitNodeId(null);
            const hideSplitLoading = message.loading("正在处理切图...", 0);
            let uploadedImages: UploadedImage[] = [];

            try {
                const pieces = await splitDataUrl(node.metadata.content, params);
                const rows = params.horizontalLines.length + 1;
                const columns = params.verticalLines.length + 1;
                const gap = 16;
                const cellWidth = node.width / columns;
                const cellHeight = node.height / rows;
                const startX = node.position.x + node.width + 96;
                const startY = node.position.y;
                const uploadResults = await Promise.allSettled(
                    pieces.map(async (piece) => ({
                        piece,
                        image: await uploadImage(piece.dataUrl),
                    })),
                );
                const uploadedPieces = uploadResults.flatMap((result) => result.status === "fulfilled" ? [result.value] : []);
                uploadedImages = uploadedPieces.map(({ image }) => image);
                const failedUpload = uploadResults.find((result) => result.status === "rejected");

                if (failedUpload?.status === "rejected") throw failedUpload.reason;

                const childNodes = uploadedPieces.map(({ piece, image }) => {
                    const id = nanoid();
                    return {
                        id,
                        type: CanvasNodeType.Image,
                        title: `${node.title || "图片"} ${piece.row + 1}-${piece.column + 1}`,
                        position: { x: startX + piece.column * (cellWidth + gap), y: startY + piece.row * (cellHeight + gap) },
                        width: cellWidth,
                        height: cellHeight,
                        metadata: {
                            ...imageMetadata(image),
                            composerContent: canvasNodePrompt(node),
                        },
                    } satisfies CanvasNodeData;
                });

                setNodes((prev) => [...prev, ...childNodes]);
                setConnections((prev) => [...prev, ...childNodes.map((child) => ({ id: nanoid(), fromNodeId: node.id, toNodeId: child.id }))]);
                setSelectedNodeIds(new Set(childNodes.map((child) => child.id)));
                setSelectedConnectionId(null);
                setDialogNodeId(null);
                uploadedImages = [];
                message.success(`已切分为 ${childNodes.length} 个子节点`);
            } catch (error) {
                let cleanupFailed = false;

                if (uploadedImages.length) {
                    try {
                        await deleteStoredImages(uploadedImages.map((image) => image.storageKey));
                    } catch {
                        cleanupFailed = true;
                    }
                }

                const errorMessage = error instanceof Error ? error.message : "切图失败";
                message.error(cleanupFailed ? `${errorMessage}；部分临时图片清理失败` : errorMessage);
            } finally {
                hideSplitLoading();
            }
        },
        [message],
    );

    const maskEditImageNode = executeImageMaskEdit;

    const upscaleImageNode = useCallback(async (node: CanvasNodeData, params: CanvasImageUpscaleParams) => {
        if (!node.metadata?.content) return;
        setUpscaleNodeId(null);
        const hideLoading = message.loading("正在放大图片...", 0);
        try {
            const upscaled = await upscaleDataUrl(node.metadata.content, params);
            const image = await uploadImage(upscaled);
            const size = fitNodeSize(image.width, image.height);
            const childId = nanoid();
            const child: CanvasNodeData = {
                id: childId,
                type: CanvasNodeType.Image,
                title: "Upscaled Image",
                position: { x: node.position.x + node.width + 96, y: node.position.y },
                width: size.width,
                height: size.height,
                metadata: {
                    ...imageMetadata(image),
                    composerContent: canvasNodePrompt(node),
                },
            };
            setNodes((prev) => [...prev, child]);
            setConnections((prev) => [...prev, { id: nanoid(), fromNodeId: node.id, toNodeId: childId }]);
            setSelectedNodeIds(new Set([childId]));
            setDialogNodeId(childId);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "图片放大失败");
        } finally {
            hideLoading();
        }
    }, [message]);

    const generateAngleNode = executeImageAngle;

    const handleUploadRequest = useCallback((nodeId?: string, position?: Position) => {
        uploadTargetRef.current = { nodeId, position };
        if (imageInputRef.current) imageInputRef.current.multiple = !nodeId;
        imageInputRef.current?.click();
    }, []);

    const handleImageInputChange = useCallback(
        async (event: ReactChangeEvent<HTMLInputElement>) => {
            const files = Array.from(event.target.files || []);
            const file = files[0];
            const target = uploadTargetRef.current;
            if (!file || (!file.type.startsWith("image/") && !file.type.startsWith("video/") && !isAudioFile(file))) return;
            const targetNode = target?.nodeId ? nodesRef.current.find((node) => node.id === target.nodeId) : null;
            const targetRun = target?.nodeId ? nodeTaskRunsRef.current.get(target.nodeId || "") : undefined;
            const targetToken = targetRun?.preparing || targetRun?.generation || targetRun?.controller;
            if (isPanoramaNodeType(targetNode?.type) && !file.type.startsWith("image/")) {
                message.warning("全景图节点仅支持上传图片作为参考");
                uploadTargetRef.current = null;
                event.target.value = "";
                return;
            }

            if (target?.nodeId) {
                const previousNode = targetNode;
                registerUploadPreview(target.nodeId, file);
                setNodes((prev) => prev.map((node) => node.id === target.nodeId ? { ...node, metadata: { ...node.metadata, fileUpload: "uploading", fileUploadProgress: undefined, errorDetails: undefined } } : node));
                try {
                    const audio = isAudioFile(file) ? await uploadMediaFile(file, "audio") : null;
                    const video = !audio && file.type.startsWith("video/") ? await uploadMediaFile(file, "video") : null;
                    const image = !audio && !video ? await uploadImage(file) : null;
                    const canApplyUpload = (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && nodesRef.current.some((node) => node.id === target.nodeId);
                    if (canApplyUpload) {
                        if (targetRun && targetRun.preparing === targetToken) delete targetRun.preparing;
                        if (targetRun) nodeTaskRunsRef.current.set(target.nodeId, { id: "", controller: targetRun.controller, generation: typeof targetToken === "symbol" ? targetToken : undefined });
                        pollingImageNodeIdsRef.current.get(target.nodeId || "")?.abort();
                        pollingVideoNodeIdsRef.current.get(target.nodeId || "")?.abort();
                        pollingAudioNodeIdsRef.current.get(target.nodeId || "")?.abort();
                    }
                    if (audio && canApplyUpload) {
                        const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ? prev.map((node) => (node.id === target.nodeId ? recordReplacedMediaVersion(node, { ...node, type: CanvasNodeType.Audio, title: file.name, position: { x: node.position.x + node.width / 2 - spec.width / 2, y: node.position.y + node.height / 2 - spec.height / 2 }, width: spec.width, height: spec.height, metadata: { ...node.metadata, ...audioMetadata(audio), fileUpload: undefined, fileUploadProgress: undefined, imageRotation: undefined, clientTaskId: undefined, taskBackend: undefined, errorDetails: undefined } }, "upload") : node)) : prev);
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                    } else if (video && canApplyUpload) {
                        const nextSize = fitNodeSize(video.width || 1280, video.height || 720, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ? prev.map((node) => (node.id === target.nodeId ? recordReplacedMediaVersion(node, { ...node, type: CanvasNodeType.Video, title: file.name, position: { x: node.position.x + node.width / 2 - nextSize.width / 2, y: node.position.y + node.height / 2 - nextSize.height / 2 }, width: nextSize.width, height: nextSize.height, metadata: { ...node.metadata, ...videoMetadata(video), fileUpload: undefined, fileUploadProgress: undefined, imageRotation: undefined, clientTaskId: undefined, taskBackend: undefined, errorDetails: undefined } }, "upload") : node)) : prev);
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                        setDialogNodeId(target.nodeId);
                    } else if (image && canApplyUpload) {
                        const size = fitNodeSize(image.width, image.height);
                        setNodes((prev) => (nodeTaskRunsRef.current.get(target.nodeId || "")?.preparing || nodeTaskRunsRef.current.get(target.nodeId || "")?.generation || nodeTaskRunsRef.current.get(target.nodeId || "")?.controller) === targetToken && prev.some((node) => node.id === target.nodeId) ?
                            prev.map((node) => {
                                if (node.id !== target.nodeId) return node;
                                const isPanorama = isPanoramaNodeType(node.type);
                                const nextSize = isPanorama ? PANORAMA_NODE_SIZE : size;
                                return recordReplacedMediaVersion(node, {
                                    ...node,
                                    type: isPanorama ? CanvasNodeType.Panorama : CanvasNodeType.Image,
                                    title: isPanorama ? node.title : file.name,
                                    position: isPanorama ? { x: node.position.x + node.width / 2 - nextSize.width / 2, y: node.position.y + node.height / 2 - nextSize.height / 2 } : node.position,
                                    width: nextSize.width,
                                    height: nextSize.height,
                                    metadata: {
                                        ...node.metadata,
                                        ...imageMetadata(image),
                                        fileUpload: undefined,
                                        fileUploadProgress: undefined,
                                        imageRotation: undefined,
                                        clientTaskId: undefined,
                                        taskBackend: undefined,
                                        errorDetails: undefined,
                                        freeResize: false,
                                        isBatchRoot: undefined,
                                        batchRootId: undefined,
                                        batchChildIds: undefined,
                                        batchUsesReferenceImages: undefined,
                                        generationType: undefined,
                                        model: isPanorama ? node.metadata?.model : undefined,
                                        size: isPanorama ? PANORAMA_IMAGE_SIZE : undefined,
                                        quality: isPanorama ? node.metadata?.quality : undefined,
                                        count: isPanorama ? node.metadata?.count : undefined,
                                        references: undefined,
                                        primaryImageId: undefined,
                                        imageBatchExpanded: undefined,
                                        imageTaskId: undefined,
                                        imageTaskResultId: undefined,
                                        panoramaSourcePrompt: isPanorama ? node.metadata?.panoramaSourcePrompt : undefined,
                                        panoramaFinalPrompt: undefined,
                                        panoramaProjection: undefined,
                                    },
                                }, "upload");
                            }) : prev,
                        );
                        setSelectedNodeIds(new Set([target.nodeId]));
                        setSelectedConnectionId(null);
                        setDialogNodeId(target.nodeId);
                    }
                    releaseUploadPreview(target.nodeId);
                } catch (error) {
                    console.error("Upload node file failed:", error);
                    releaseUploadPreview(target.nodeId);
                    if (previousNode) setNodes((prev) => prev.map((node) => node.id === target.nodeId ? previousNode : node));
                    message.error("上传失败");
                }
            } else {
                const position = target?.position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
                files.forEach((item, index) => {
                    const nextPosition = { x: position.x + index * 48, y: position.y + index * 48 };
                    void (isAudioFile(item)
                        ? createAudioFileNode(item, nextPosition)
                        : item.type.startsWith("video/") ? createVideoFileNode(item, nextPosition) : createImageFileNode(item, nextPosition, files.length === 1));
                });
            }

            uploadTargetRef.current = null;
            event.target.value = "";
        },
        [createAudioFileNode, createImageFileNode, createVideoFileNode, screenToCanvas, size.height, size.width],
    );

    function insertAssetAt(payload: InsertAssetPayload, position?: Position, nodeId?: string) {
        const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
        if (payload.kind === "text") {
            createNode(CanvasNodeType.Text, position, payload.content, nodeId);
            return;
        }
        if (payload.kind === "video") {
            const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Video];
            const id = nodeId || `video-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            const nextSize = fitNodeSize(payload.width || spec.width, payload.height || spec.height, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT);
            setNodes((prev) => [...prev, { id, type: CanvasNodeType.Video, title: payload.title, position: { x: center.x - nextSize.width / 2, y: center.y - nextSize.height / 2 }, width: nextSize.width, height: nextSize.height, metadata: { content: payload.url, storageKey: payload.storageKey, status: NODE_STATUS_SUCCESS, naturalWidth: payload.width, naturalHeight: payload.height } }]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            return;
        }
        if (payload.kind === "audio") {
            const spec = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
            const id = nodeId || `audio-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            setNodes((prev) => [...prev, { id, type: CanvasNodeType.Audio, title: payload.title, position: { x: center.x - spec.width / 2, y: center.y - spec.height / 2 }, width: spec.width, height: spec.height, metadata: { content: payload.url, storageKey: payload.storageKey, status: NODE_STATUS_SUCCESS, bytes: payload.bytes, mimeType: payload.mimeType || "audio/mpeg", durationMs: payload.durationMs } }]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            return;
        }
        return insertAssistantImage({ id: nodeId || `asset-${Date.now()}`, prompt: payload.title, dataUrl: payload.dataUrl, storageKey: payload.storageKey, source: payload.source }, position, nodeId);
    }

    const handleDrop = useCallback(
        (event: ReactDragEvent<HTMLDivElement>) => {
            event.preventDefault();
            const payload = draggedAssetPayloadRef.current;
            if (event.dataTransfer.getData(CANVAS_ASSET_DRAG_TYPE) && payload) {
                void insertAssetAt(payload, screenToCanvas(event.clientX, event.clientY));
                return;
            }
            const files = Array.from(event.dataTransfer.files).filter((item) => item.type.startsWith("image/") || item.type.startsWith("video/") || isAudioFile(item));
            if (!files.length) return;
            const pos = screenToCanvas(event.clientX, event.clientY);
            files.forEach((item, index) => {
                const nextPosition = { x: pos.x + index * 48, y: pos.y + index * 48 };
                void (isAudioFile(item)
                    ? createAudioFileNode(item, nextPosition)
                    : item.type.startsWith("video/") ? createVideoFileNode(item, nextPosition) : createImageFileNode(item, nextPosition, files.length === 1));
            });
        },
        [createAudioFileNode, createImageFileNode, createVideoFileNode, insertAssetAt, screenToCanvas],
    );

    const pasteAssistantImage = useCallback(
        (file: File) => {
            const position = screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
            void createImageFileNode(file, position);
            message.success("已从剪切板添加图片");
        },
        [createImageFileNode, message, screenToCanvas, size.height, size.width],
    );

    const handleAssistantSessionsChange = useCallback((sessions: CanvasAssistantSession[], activeId: string | null) => {
        setChatSessions(sessions);
        setActiveChatId(activeId);
    }, []);

    const handleAgentConfigChange = useCallback((patch: Partial<CanvasAgentConfig>) => {
        setAgentConfig((current) => ({ ...(current || resolvedAgentConfig), ...patch }));
    }, [resolvedAgentConfig]);

    const startTitleEditing = useCallback(() => {
        setTitleDraft(currentProject?.title || "未命名画布");
        setTitleEditing(true);
    }, [currentProject?.title]);

    const finishTitleEditing = useCallback(() => {
        const nextTitle = titleDraft.trim();
        if (nextTitle) renameProject(projectId, nextTitle);
        setTitleEditing(false);
    }, [projectId, renameProject, titleDraft]);

    const handleCanvasContextMenu = useCallback((event: ReactMouseEvent) => {
        const target = event.target as HTMLElement;
        if (target.closest("[data-node-id],[data-connection-id]")) return;
        event.preventDefault();
    }, []);

    const handleCanvasDoubleClick = useCallback(
        (event: ReactMouseEvent) => {
            if (referencePickerNodeId) return;
            setContextMenu(null);
            setNodeCreatePosition(screenToCanvas(event.clientX, event.clientY));
        },
        [referencePickerNodeId, screenToCanvas],
    );

    const handleGenerateNode = executeGeneration;

    const getCanvasAgentContext = useCallback(
        (agentState: CanvasAgentState) =>
            buildCanvasAgentContext({
                projectId,
                projectTitle: currentProject?.title || "未命名画布",
                nodes: nodesRef.current,
                connections: connectionsRef.current,
                selectedNodeIds: selectedNodeIdsRef.current,
                config: agentEffectiveConfig,
                autoGenerateMedia: resolvedAgentConfig.autoGenerateMedia,
                agentState,
            }),
        [agentEffectiveConfig, currentProject?.title, projectId, resolvedAgentConfig.autoGenerateMedia],
    );

    const executeCanvasAgentAction = useCallback(
        async (action: CanvasAgentAction, messageReferenceNodeIds: string[]): Promise<CanvasAgentToolResult> => {
            const args = action.arguments;
            const stringValue = (key: string) => (typeof args[key] === "string" ? (args[key] as string).trim() : "");
            const stringValues = (key: string) =>
                Array.isArray(args[key])
                    ? [...new Set((args[key] as unknown[]).filter((value): value is string => typeof value === "string").map((value) => value.trim()).filter(Boolean))]
                    : [];
            const getNode = (nodeId: string) => nodesRef.current.find((node) => node.id === nodeId);
            const missingNodeResult = (nodeId: string): CanvasAgentToolResult => ({ ok: false, code: "node_not_found", message: "找不到节点 " + nodeId });
            const validateNodeIds = (nodeIds: string[]) => nodeIds.find((nodeId) => !getNode(nodeId)) || "";
            const selectOnly = (nodeId: string) => {
                const nextSelection = new Set([nodeId]);
                selectedNodeIdsRef.current = nextSelection;
                setSelectedNodeIds(nextSelection);
                setSelectedConnectionId(null);
            };
            const commitNodes = (nextNodes: CanvasNodeData[]) => {
                nodesRef.current = nextNodes;
                setNodes(nextNodes);
            };
            const commitConnections = (nextConnections: CanvasConnection[]) => {
                connectionsRef.current = nextConnections;
                setConnections(nextConnections);
            };
            const nextNodeCenter = (type: CanvasNodeType, sourceNodes: CanvasNodeData[], sizeOverride?: { width: number; height: number }) => {
                const spec = sizeOverride ? { ...getNodeSpec(type), ...sizeOverride } : getNodeSpec(type);
                const gapX = 72;
                const gapY = 72;
                const columns = 3;
                const fallbackNodes = nodesRef.current.filter(
                    (node) =>
                        node.type !== CanvasNodeType.Group &&
                        node.type !== CanvasNodeType.Config &&
                        node.type !== CanvasNodeType.Director &&
                        !node.metadata?.groupId &&
                        !node.metadata?.excludeUpstreamText,
                );
                const candidates = sourceNodes.length ? sourceNodes : fallbackNodes;
                const source = candidates.length
                    ? candidates.reduce((rightmost, node) => (node.position.x + node.width > rightmost.position.x + rightmost.width ? node : rightmost))
                    : null;
                const canvasCenter = getCanvasCenter();
                const startX = source ? source.position.x + source.width + 96 + spec.width / 2 : canvasCenter.x;
                const startY = source ? source.position.y + spec.height / 2 : canvasCenter.y;
                const collides = (x: number, y: number) => {
                    const left = x - spec.width / 2;
                    const right = x + spec.width / 2;
                    const top = y - spec.height / 2;
                    const bottom = y + spec.height / 2;
                    return nodesRef.current.some(
                        (node) =>
                            left < node.position.x + node.width + gapX &&
                            right + gapX > node.position.x &&
                            top < node.position.y + node.height + gapY &&
                            bottom + gapY > node.position.y,
                    );
                };
                const maxSlots = Math.max(30, (nodesRef.current.length + 1) * columns * 2);

                for (let slot = 0; slot < maxSlots; slot += 1) {
                    const x = startX + (slot % columns) * (spec.width + gapX);
                    const y = startY + Math.floor(slot / columns) * (spec.height + gapY);
                    if (!collides(x, y)) return { x, y };
                }

                return {
                    x: startX,
                    y: Math.max(canvasCenter.y, ...nodesRef.current.map((node) => node.position.y + node.height + gapY + spec.height / 2)),
                };
            };

            const isAgentWriteAction = action.name === "generate_image" || action.name === "edit_image" || action.name === "generate_video" || action.name === "generate_audio" || action.name === "create_text_node" || action.name === "update_text_node" || action.name === "update_node" || action.name === "delete_node" || action.name === "create_connection" || action.name === "delete_connection" || action.name === "create_group" || action.name === "arrange_nodes";
            const autoTitlePending = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.autoTitlePending === true;
            if (autoTitlePending && action.name !== "create_primary_script_node" && isAgentWriteAction) {
                updateProject(projectId, { autoTitlePending: false });
            }

            try {
                if (action.name === "set_agent_state") {
                    const referencedNodeIds = [...stringValues("approvedNodeIds"), ...stringValues("referenceNodeIds")];
                    const missingNodeId = validateNodeIds(referencedNodeIds);
                    return missingNodeId ? missingNodeResult(missingNodeId) : { ok: true };
                }

                if (action.name === "get_canvas_summary") {
                    return {
                        ok: true,
                        project: { id: projectId, title: currentProject?.title || "未命名画布" },
                        selectedNodeIds: Array.from(selectedNodeIdsRef.current),
                        nodes: nodesRef.current.slice(0, 120).map(canvasAgentNodeSummary),
                        connections: connectionsRef.current.slice(0, 240),
                    };
                }

                if (action.name === "get_selected_nodes") {
                    return { ok: true, nodes: nodesRef.current.filter((node) => selectedNodeIdsRef.current.has(node.id)).map(canvasAgentNodeSummary) };
                }

                if (action.name === "query_canvas_nodes") {
                    const nodeId = stringValue("nodeId");
                    const keyword = stringValue("keyword").toLowerCase();
                    const type = stringValue("type");
                    const page = Math.max(1, Math.floor(Number(args.page) || 1));
                    const pageSize = Math.max(1, Math.min(50, Math.floor(Number(args.pageSize) || 20)));
                    const filtered = nodesRef.current.filter((node) => {
                        if (nodeId && node.id !== nodeId) return false;
                        if (type && node.type !== type) return false;
                        if (!keyword) return true;
                        const content = isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio ? "" : node.metadata?.content || "";
                        return `${node.title} ${content} ${canvasNodePrompt(node)}`.toLowerCase().includes(keyword);
                    });
                    return {
                        ok: true,
                        items: filtered.slice((page - 1) * pageSize, page * pageSize).map((node) => ({
                            id: node.id,
                            type: node.type,
                            title: node.title,
                            status: node.metadata?.status,
                            groupId: node.metadata?.groupId,
                        })),
                        total: filtered.length,
                        page,
                        pageSize,
                    };
                }

                if (action.name === "get_generation_config") {
                    const videoModel = agentEffectiveConfig.videoModel || agentEffectiveConfig.model;
                    return {
                        ok: true,
                        models: {
                            text: agentEffectiveConfig.textModel || agentEffectiveConfig.model,
                            image: agentEffectiveConfig.imageModel || agentEffectiveConfig.model,
                            video: videoModel,
                            audio: agentEffectiveConfig.audioModel,
                        },
                        imageQuality: agentEffectiveConfig.quality,
                        imageSize: agentEffectiveConfig.size,
                        vquality: agentEffectiveConfig.vquality,
                        videoSize: agentEffectiveConfig.videoSize,
                        autoGenerateMedia: resolvedAgentConfig.autoGenerateMedia,
                        imageCount: 1,
                        videoSeconds: agentEffectiveConfig.videoSeconds,
                        videoGenerateAudio: agentEffectiveConfig.videoGenerateAudio,
                        videoDuration: canvasAgentVideoDurationHint(agentEffectiveConfig, videoModel),
                        audioVoice: agentEffectiveConfig.audioVoice,
                        audioLanguage: "",
                        audioFormat: agentEffectiveConfig.audioFormat,
                        audioSpeed: agentEffectiveConfig.audioSpeed,
                    };
                }

                if (action.name === "get_node") {
                    const nodeId = stringValue("nodeId");
                    const node = getNode(nodeId);
                    return node ? { ok: true, node: canvasAgentNodeSummary(node) } : missingNodeResult(nodeId);
                }

                if (action.name === "get_upstream_nodes" || action.name === "get_downstream_nodes" || action.name === "get_connected_nodes") {
                    const nodeId = stringValue("nodeId");
                    if (!getNode(nodeId)) return missingNodeResult(nodeId);
                    const upstreamIds = connectionsRef.current.filter((connection) => connection.toNodeId === nodeId).map((connection) => connection.fromNodeId);
                    const downstreamIds = connectionsRef.current.filter((connection) => connection.fromNodeId === nodeId).map((connection) => connection.toNodeId);
                    const upstream = nodesRef.current.filter((node) => upstreamIds.includes(node.id)).map(canvasAgentNodeSummary);
                    const downstream = nodesRef.current.filter((node) => downstreamIds.includes(node.id)).map(canvasAgentNodeSummary);
                    if (action.name === "get_upstream_nodes") return { ok: true, nodes: upstream };
                    if (action.name === "get_downstream_nodes") return { ok: true, nodes: downstream };
                    return { ok: true, upstream, downstream };
                }

                if (action.name === "get_generation_task" || action.name === "get_media_task_status") {
                    const nodeId = stringValue("nodeId");
                    const node = getNode(nodeId);
                    if (!node) return missingNodeResult(nodeId);
                    if (![CanvasNodeType.Image, CanvasNodeType.Panorama, CanvasNodeType.Video, CanvasNodeType.Audio].includes(node.type)) {
                        return { ok: false, code: "not_media_node", message: "节点 " + nodeId + " 不是媒体节点" };
                    }
                    return { ok: true, ...canvasAgentTaskSummary(node) };
                }

                if (action.name === "create_primary_script_node" || action.name === "create_text_node") {
                    const sourceNodeIds = stringValues("sourceNodeIds");
                    const missingNodeId = validateNodeIds(sourceNodeIds);
                    if (missingNodeId) return missingNodeResult(missingNodeId);
                    const sourceNodes = sourceNodeIds.map((nodeId) => getNode(nodeId)!);
                    const content = stringValue("content");
                    const nodeSize = action.name === "create_primary_script_node" ? AGENT_PRIMARY_SCRIPT_NODE_SIZE : undefined;
                    const nodeCenter = nextNodeCenter(CanvasNodeType.Text, sourceNodes, nodeSize);
                    const node = createCanvasNode(CanvasNodeType.Text, nodeCenter, {
                        content,
                        prompt: content,
                        status: NODE_STATUS_SUCCESS,
                    });
                    if (nodeSize) {
                        node.position = { x: nodeCenter.x - nodeSize.width / 2, y: nodeCenter.y - nodeSize.height / 2 };
                        node.width = nodeSize.width;
                        node.height = nodeSize.height;
                    }
                    node.title = stringValue("title") || content.slice(0, 32) || "文本";
                    const createdConnections = sourceNodeIds.map((sourceNodeId) => ({ id: nanoid(), fromNodeId: sourceNodeId, toNodeId: node.id }));
                    commitNodes([...nodesRef.current, node]);
                    commitConnections([...connectionsRef.current, ...createdConnections]);
                    selectOnly(node.id);
                    const projectTitle = stringValue("projectTitle");
                    if (action.name === "create_primary_script_node" && autoTitlePending) {
                        renameProject(projectId, projectTitle);
                    }
                    return { ok: true, nodeId: node.id, connectionIds: createdConnections.map((connection) => connection.id), node: canvasAgentNodeSummary(node) };
                }

                if (action.name === "update_text_node") {
                    const nodeId = stringValue("nodeId");
                    const node = getNode(nodeId);
                    if (!node) return missingNodeResult(nodeId);
                    if (node.type !== CanvasNodeType.Text) return { ok: false, code: "invalid_node_type", message: "只能用 update_text_node 修改文本节点" };
                    const title = stringValue("title");
                    const content = stringValue("content");
                    const nextNodes = nodesRef.current.map((item) =>
                        item.id === nodeId
                            ? {
                                ...item,
                                title: title || item.title,
                                metadata: content ? { ...item.metadata, content, prompt: content, status: NODE_STATUS_SUCCESS, errorDetails: undefined } : item.metadata,
                            }
                            : item,
                    );
                    commitNodes(nextNodes);
                    return { ok: true, nodeId, node: canvasAgentNodeSummary(nextNodes.find((item) => item.id === nodeId)!) };
                }

                if (action.name === "update_node") {
                    const nodeId = stringValue("nodeId");
                    if (!getNode(nodeId)) return missingNodeResult(nodeId);
                    const nextNodes = nodesRef.current.map((node) => (node.id === nodeId ? { ...node, title: stringValue("title") || node.title } : node));
                    commitNodes(nextNodes);
                    return { ok: true, nodeId, node: canvasAgentNodeSummary(nextNodes.find((node) => node.id === nodeId)!) };
                }

                if (action.name === "delete_node") {
                    const nodeId = stringValue("nodeId");
                    if (!getNode(nodeId)) return missingNodeResult(nodeId);
                    const beforeNodeIds = nodesRef.current.map((node) => node.id);
                    deleteNodes(new Set([nodeId]));
                    const remainingNodeIds = new Set(nodesRef.current.map((node) => node.id));
                    return { ok: true, deletedNodeIds: beforeNodeIds.filter((id) => !remainingNodeIds.has(id)) };
                }

                if (action.name === "create_connection") {
                    const fromNodeId = stringValue("fromNodeId");
                    const toNodeId = stringValue("toNodeId");
                    const fromNode = getNode(fromNodeId);
                    const toNode = getNode(toNodeId);
                    if (!fromNode) return missingNodeResult(fromNodeId);
                    if (!toNode) return missingNodeResult(toNodeId);
                    if (fromNodeId === toNodeId) return { ok: false, code: "self_connection", message: "节点不能连接到自身" };
                    if (fromNode.type === CanvasNodeType.Config && toNode.type === CanvasNodeType.Config) {
                        return { ok: false, code: "invalid_connection", message: "配置节点之间不能连接" };
                    }
                    const existing = connectionsRef.current.find((connection) => connection.fromNodeId === fromNodeId && connection.toNodeId === toNodeId);
                    if (existing) return { ok: true, connectionId: existing.id, alreadyExists: true };
                    const connection = { id: nanoid(), fromNodeId, toNodeId };
                    commitConnections([...connectionsRef.current, connection]);
                    return { ok: true, connectionId: connection.id };
                }

                if (action.name === "delete_connection") {
                    const connectionId = stringValue("connectionId");
                    if (!connectionsRef.current.some((connection) => connection.id === connectionId)) {
                        return { ok: false, code: "connection_not_found", message: "找不到连线 " + connectionId };
                    }
                    deleteConnection(connectionId);
                    return { ok: true, deletedConnectionId: connectionId };
                }

                if (action.name === "create_group") {
                    const nodeIds = stringValues("nodeIds");
                    const missingNodeId = validateNodeIds(nodeIds);
                    if (missingNodeId) return missingNodeResult(missingNodeId);
                    const groupId = createGroupFromSelection(nodeIds);
                    if (!groupId) return { ok: false, code: "invalid_group", message: "分组至少需要两个未分组的普通节点" };
                    const title = stringValue("title");
                    if (title) {
                        const nextNodes = nodesRef.current.map((node) => (node.id === groupId ? { ...node, title } : node));
                        commitNodes(nextNodes);
                    }
                    return { ok: true, groupId, nodeIds };
                }

                if (action.name === "arrange_nodes") {
                    const requestedIds = stringValues("nodeIds");
                    const missingNodeId = validateNodeIds(requestedIds);
                    if (missingNodeId) return missingNodeResult(missingNodeId);
                    const targetNodes = requestedIds.length
                        ? requestedIds.map((nodeId) => getNode(nodeId)!)
                        : nodesRef.current.filter((node) => !node.metadata?.groupId && !node.metadata?.batchRootId);
                    if (!targetNodes.length) return { ok: true, arrangedNodeIds: [] };
                    const startX = Math.min(...targetNodes.map((node) => node.position.x));
                    const startY = Math.min(...targetNodes.map((node) => node.position.y));
                    const positions = new Map<string, Position>();
                    let x = startX;
                    let y = startY;
                    let rowHeight = 0;
                    targetNodes.forEach((node, index) => {
                        if (index > 0 && index % 4 === 0) {
                            x = startX;
                            y += rowHeight + 72;
                            rowHeight = 0;
                        }
                        positions.set(node.id, { x, y });
                        x += node.width + 72;
                        rowHeight = Math.max(rowHeight, node.height);
                    });
                    targetNodes
                        .filter((node) => node.type === CanvasNodeType.Group)
                        .forEach((group) => {
                            const groupPosition = positions.get(group.id);
                            if (!groupPosition) return;
                            const offsetX = groupPosition.x - group.position.x;
                            const offsetY = groupPosition.y - group.position.y;
                            nodesRef.current
                                .filter((node) => node.metadata?.groupId === group.id && !positions.has(node.id))
                                .forEach((node) => positions.set(node.id, { x: node.position.x + offsetX, y: node.position.y + offsetY }));
                        });
                    const nextNodes = nodesRef.current.map((node) => (positions.has(node.id) ? { ...node, position: positions.get(node.id)! } : node));
                    commitNodes(nextNodes);
                    return { ok: true, arrangedNodeIds: targetNodes.map((node) => node.id) };
                }

                if (action.name === "generate_image" || action.name === "edit_image" || action.name === "generate_video" || action.name === "generate_audio") {
                    const mode: CanvasNodeGenerationMode = action.name === "generate_video" ? "video" : action.name === "generate_audio" ? "audio" : "image";
                    const targetType = mode === "video" ? CanvasNodeType.Video : mode === "audio" ? CanvasNodeType.Audio : CanvasNodeType.Image;
                    const sourceNodeIds = Object.prototype.hasOwnProperty.call(args, "sourceNodeIds")
                        ? stringValues("sourceNodeIds")
                        : messageReferenceNodeIds;
                    const missingNodeId = validateNodeIds(sourceNodeIds);
                    if (missingNodeId) return missingNodeResult(missingNodeId);
                    const sourceNodes = sourceNodeIds.map((nodeId) => getNode(nodeId)!);
                    if (action.name === "edit_image" && !sourceNodes.some((node) => isCanvasImageNodeType(node.type) && Boolean(node.metadata?.content))) {
                        return { ok: false, code: "image_reference_required", message: "图片编辑需要至少一个已有内容的图片节点" };
                    }

                    const generationConfig = buildGenerationConfig(agentEffectiveConfig, undefined, mode);
                    if (!generationConfig.model || !isAiConfigReady(generationConfig, generationConfig.model)) {
                        return { ok: false, code: "model_not_configured", message: "请先在全局配置中完成" + (mode === "video" ? "视频" : mode === "audio" ? "音频" : "图片") + "模型配置" };
                    }

                    const prompt = stringValue("prompt");
                    const seconds = mode === "video" ? (typeof args.seconds === "number" ? args.seconds : Number(generationConfig.videoSeconds)) : undefined;
                    if (mode === "video") {
                        const durationError = validateCanvasAgentVideoSeconds(generationConfig, generationConfig.model, seconds as number);
                        if (durationError) return { ok: false, code: "unsupported_duration", message: durationError, supported: canvasAgentVideoDurationHint(generationConfig, generationConfig.model) };
                    }
                    const metadata: CanvasNodeMetadata = {
                        ...metadataFromConfig(mode, prompt, generationConfig),
                        excludeUpstreamText: true,
                        status: "idle",
                    };
                    const layoutSourceNodes = mode === "image" ? [] : mode === "video" ? nodesRef.current.filter((node) => !node.metadata?.groupId && (node.type === CanvasNodeType.Text || isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Group)) : sourceNodes;
                    const videoSize = mode === "video" && typeof generationConfig.size === "string"
                        ? nodeSizeFromRatio(generationConfig.size, VIDEO_NODE_MAX_WIDTH, VIDEO_NODE_MAX_HEIGHT) ?? undefined
                        : undefined;
                    let node = createCanvasNode(targetType, nextNodeCenter(targetType, layoutSourceNodes, videoSize), metadata);
                    const agentPatch: Partial<CanvasNodeMetadata> = {};
                    if (stringValue("size")) agentPatch.size = stringValue("size");
                    if (mode === "image" && typeof args.count === "number") agentPatch.count = Math.max(1, Math.floor(args.count));
                    if (mode === "video") {
                        agentPatch.size = generationConfig.size;
                        agentPatch.seconds = String(seconds);
                        if (typeof args.generateAudio === "boolean") agentPatch.generateAudio = String(args.generateAudio);
                    }
                    if (mode === "audio") {
                        if (stringValue("voice")) agentPatch.audioVoice = stringValue("voice");
                        if (stringValue("instructions")) agentPatch.audioInstructions = stringValue("instructions");
                    }
                    if (Object.keys(agentPatch).length) node = applyNodeConfigPatch(node, agentPatch);
                    const continuationId = nanoid();
                    node = { ...node, metadata: { ...node.metadata, agentGenerationContinuation: continuationId } };
                    const explicitTitle = stringValue("title");
                    node.title = explicitTitle || prompt.slice(0, 32) || (mode === "video" ? "视频" : mode === "audio" ? "音频" : "图片");
                    if (explicitTitle) node = { ...node, metadata: { ...node.metadata, manualTitle: true } };
                    const createdConnections = sourceNodeIds.map((sourceNodeId) => ({ id: nanoid(), fromNodeId: sourceNodeId, toNodeId: node.id }));
                    commitNodes([...nodesRef.current, node]);
                    commitConnections([...connectionsRef.current, ...createdConnections]);
                    selectOnly(node.id);

                    if (!resolvedAgentConfig.autoGenerateMedia) {
                        return {
                            ok: true,
                            message: "媒体节点已创建并完成参数配置，尚未提交生成",
                            submitted: false,
                            nodeId: node.id,
                            createdNodeIds: [node.id],
                            connectionIds: createdConnections.map((connection) => connection.id),
                            type: node.type,
                            status: "idle",
                        };
                    }

                    await handleGenerateNode(node.id, mode, prompt);
                    await new Promise<void>((resolve) => setTimeout(resolve, 0));
                    const generatedNode = getNode(node.id) || node;
                    const createdNodeIds = [
                        node.id,
                        ...connectionsRef.current.filter((connection) => connection.fromNodeId === node.id).map((connection) => connection.toNodeId),
                    ].filter((nodeId, index, values) => values.indexOf(nodeId) === index && Boolean(getNode(nodeId)));
                    const task = canvasAgentTaskSummary(generatedNode);
                    const generationTaskId = canvasRecoverableTaskId(generatedNode);
                    if (generatedNode.metadata?.status === NODE_STATUS_ERROR) {
                        return {
                            ok: false,
                            code: "generation_failed",
                            message: generatedNode.metadata.errorDetails || "生成失败",
                            nodeId: node.id,
                            createdNodeIds,
                            connectionIds: createdConnections.map((connection) => connection.id),
                            ...task,
                        };
                    }
                    if (generationTaskId && generatedNode.metadata?.agentGenerationContinuation) {
                        try {
                            await consumeGenerationTaskAgent(
                                {
                                    id: generationTaskId,
                                    status: "succeeded",
                                    prompt,
                                    outputs: generatedNode.metadata.assetId
                                        ? [{
                                            outputIndex: 0,
                                            mediaType: mode,
                                            storageKey: generatedNode.metadata.storageKey,
                                            materializedAssetId: generatedNode.metadata.assetId,
                                            url: generatedNode.metadata.content,
                                        }]
                                        : undefined,
                                },
                                generatedNode.metadata.agentGenerationContinuation,
                                async () => undefined,
                            );
                        } catch (error) {
                            if (error instanceof DOMException && error.name === "AbortError") throw error;
                            if (!getNode(node.id)?.metadata?.assetId) throw error;
                        }
                    }
                    const finishedNode = getNode(node.id) || generatedNode;
                    if (!finishedNode.metadata?.assetId) {
                        return {
                            ok: false,
                            code: "generation_failed",
                            message: "生成结果没有写入素材库",
                            nodeId: node.id,
                            createdNodeIds,
                            connectionIds: createdConnections.map((connection) => connection.id),
                            ...canvasAgentTaskSummary(finishedNode),
                        };
                    }
                    return {
                        ok: true,
                        submitted: true,
                        nodeId: node.id,
                        createdNodeIds,
                        connectionIds: createdConnections.map((connection) => connection.id),
                        ...canvasAgentTaskSummary(finishedNode),
                    };
                }

                return { ok: false, code: "unsupported_tool", message: "未实现工具 " + action.name };
            } catch (error) {
                return { ok: false, code: "tool_error", message: error instanceof Error ? error.message : "画布工具执行失败" };
            }
        },
        [agentEffectiveConfig, createGroupFromSelection, currentProject?.title, deleteConnection, deleteNodes, getCanvasCenter, handleGenerateNode, isAiConfigReady, projectId, renameProject, resolvedAgentConfig.autoGenerateMedia, updateProject],
    );

    const handleRetryNode = executeRetry;

    const generateImageFromTextNode = useCallback(
        (node: CanvasNodeData) => {
            const prompt = canvasNodePrompt(node);
            if (!prompt) {
                message.warning("文本节点为空，无法生图");
                return;
            }
            const sourceNode = nodesRef.current.find((item) => item.id === node.id);
            if (!sourceNode) return;
            const nodeSize = getNodeSpec(CanvasNodeType.Config);
            const configNode = createCanvasNode(
                CanvasNodeType.Config,
                {
                    x: sourceNode.position.x + sourceNode.width + 96 + nodeSize.width / 2,
                    y: sourceNode.position.y + sourceNode.height / 2,
                },
                {
                    prompt: "",
                    model: effectiveConfig.imageModel || effectiveConfig.model,
                    size: effectiveConfig.size,
                    count: getGenerationCount(effectiveConfig.canvasImageCount || effectiveConfig.count),
                },
            );
            const connection = { id: nanoid(), fromNodeId: sourceNode.id, toNodeId: configNode.id };
            const nextNodes = nodesRef.current.map((item) => (item.id === sourceNode.id ? { ...item, metadata: { ...item.metadata, content: prompt, prompt, status: NODE_STATUS_SUCCESS } } : item)).concat(configNode);
            const nextConnections = [...connectionsRef.current, connection];
            nodesRef.current = nextNodes;
            connectionsRef.current = nextConnections;
            setNodes(nextNodes);
            setConnections(nextConnections);
            setSelectedNodeIds(new Set([configNode.id]));
            setSelectedConnectionId(null);
            setDialogNodeId(configNode.id);
        },
        [effectiveConfig.canvasImageCount, effectiveConfig.count, effectiveConfig.imageModel, effectiveConfig.model, effectiveConfig.size, message],
    );

    const insertAssistantImage = useCallback(
        async (image: CanvasAssistantImage, position?: Position, nodeId?: string) => {
            const storedImage = { url: image.dataUrl || await resolveImageUrl(image.storageKey), storageKey: image.storageKey || "", width: 1, height: 1, bytes: 0, mimeType: "" };
            const meta = storedImage.width === 1 && storedImage.height === 1 ? await readImageMeta(storedImage.url) : storedImage;
            const config = fitNodeSize(meta.width, meta.height);
            const center = position || screenToCanvas((containerRef.current?.getBoundingClientRect().left || 0) + size.width / 2, (containerRef.current?.getBoundingClientRect().top || 0) + size.height / 2);
            const id = nodeId || `image-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
            const node: CanvasNodeData = {
                id,
                type: CanvasNodeType.Image,
                title: image.prompt.slice(0, 32) || "Generated Image",
                position: { x: center.x - config.width / 2, y: center.y - config.height / 2 },
                width: config.width,
                height: config.height,
                metadata: { ...imageMetadata({ ...storedImage, width: meta.width, height: meta.height }), prompt: image.prompt },
            };

            setNodes((prev) => [...prev, node]);
            setSelectedNodeIds(new Set([id]));
            setSelectedConnectionId(null);
            setDialogNodeId(id);
        },
        [screenToCanvas, size.height, size.width],
    );

    const insertAssetAtRef = useRef(insertAssetAt);
    useLayoutEffect(() => {
        insertAssetAtRef.current = insertAssetAt;
    });

    useEffect(() => {
        if (!projectLoaded || consumedAgentRequestProjectRef.current === projectId) return;
        const request = useCanvasStore.getState().projects.find((project) => project.id === projectId)?.pendingAgentRequest;
        if (!request) return;
        consumedAgentRequestProjectRef.current = projectId;

        void (async () => {
            const center = getCanvasCenter();
            const references: CanvasAssistantReference[] = [];
            for (const [index, asset] of request.assets.entries()) {
                let payload = asset.payload;
                if (payload.kind === "image" && payload.storageKey) {
                    const dataUrl = await resolveImageUrl(payload.storageKey, payload.dataUrl);
                    payload = { ...payload, dataUrl };
                } else if ((payload.kind === "video" || payload.kind === "audio") && payload.storageKey) {
                    const url = await resolveMediaUrl(payload.storageKey, payload.url, payload.kind === "video" ? payload.mimeType || "video/mp4" : payload.mimeType);
                    payload = { ...payload, url };
                }
                const position = { x: center.x + (index - (request.assets.length - 1) / 2) * 360, y: center.y };
                await insertAssetAtRef.current(payload, position, asset.nodeId);
                references.push(
                    payload.kind === "image"
                        ? { ...asset.reference, dataUrl: payload.dataUrl }
                        : payload.kind === "video" || payload.kind === "audio"
                            ? { ...asset.reference, url: payload.url }
                            : asset.reference,
                );
            }
            updateProject(projectId, { pendingAgentRequest: undefined });
            setInitialAgentRequest({ prompt: request.prompt, references, skills: request.skills });
        })().catch((error) => {
            consumedAgentRequestProjectRef.current = null;
            message.error(error instanceof Error ? error.message : "首页素材插入失败");
        });
    }, [getCanvasCenter, message, projectId, projectLoaded, updateProject]);
    const handleAssetInsert = useCallback(
        (payload: InsertAssetPayload) => {
            const position = assetInsertPositionRef.current || undefined;
            assetInsertPositionRef.current = null;
            void insertAssetAtRef.current(payload, position);
            setAssetPickerOpen(false);
        },
        [],
    );

    const focusNode = useCallback(
        (nodeId: string) => {
            const node = nodesRef.current.find((item) => item.id === nodeId);
            if (!node) return;
            const rootId = node.metadata?.batchRootId;
            if (rootId && !nodesRef.current.find((item) => item.id === rootId)?.metadata?.imageBatchExpanded) {
                toggleBatchExpanded(rootId);
            }
            const worldX = node.position.x + node.width / 2;
            const worldY = node.position.y + node.height / 2;
            const k = Math.min(Math.max(Math.min((size.width * 0.6) / node.width, (size.height * 0.6) / node.height), 0.05), 1);
            const target = { x: size.width / 2 - worldX * k, y: size.height / 2 - worldY * k, k };
            setSelectedNodeIds(new Set([node.id]));
            setSelectedConnectionId(null);
            setContextMenu(null);
            if (focusAnimationRef.current) cancelAnimationFrame(focusAnimationRef.current);
            const start = { ...viewportRef.current };
            const duration = 450;
            let startTime: number | null = null;
            const step = (now: number) => {
                if (!startTime) startTime = now;
                const progress = Math.min(1, (now - startTime) / duration);
                const eased = 1 - Math.pow(1 - progress, 3);
                const next = { x: start.x + (target.x - start.x) * eased, y: start.y + (target.y - start.y) * eased, k: start.k + (target.k - start.k) * eased };
                viewportRef.current = next;
                setViewport(next);
                focusAnimationRef.current = progress < 1 ? requestAnimationFrame(step) : null;
            };
            focusAnimationRef.current = requestAnimationFrame(step);
        },
        [size.height, size.width, toggleBatchExpanded],
    );

    useEffect(() => () => {
        if (focusAnimationRef.current) cancelAnimationFrame(focusAnimationRef.current);
    }, []);

    const showEmptyCanvasHint = nodes.length === 0 && !referencePickerNodeId && !nodeCreatePosition;

    useEffect(() => {
        const title = currentProject?.title?.trim();
        document.title = title ? formatCanvasBrowserTitle(title, BRAND_NAME) : BRAND_NAME;
        return () => {
            document.title = BRAND_NAME;
        };
    }, [currentProject?.title]);

    if (!projectLoaded) return <CanvasRefreshShell />;
    return (
        <main
            className="flex h-full min-h-0 overflow-hidden"
            style={{ background: theme.canvas.background, color: theme.node.text }}
            onPointerDownCapture={(event) => {
                const panel = document.querySelector("[data-canvas-agent-panel]");
                const selection = window.getSelection();
                if (selection?.toString() && panel?.contains(selection.anchorNode) && !panel.contains(event.target as Node)) selection.removeAllRanges();
            }}
        >
            <section className="relative min-w-0 flex-1 overflow-hidden">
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
                    alignmentGuides={alignmentGuides}
                    onViewportChange={(next) => {
                        setViewport(next);
                        setContextMenu(null);
                    }}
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
                        filterConnections={(items) =>
                            filterCanvasDisplayConnections(items, {
                                enabled: hideNodeConnections,
                                hoveredNodeId,
                                selectedNodeIds,
                                activeNodeId,
                                selectedConnectionId,
                            })
                        }
                    >
                        {(gestureNodes, gestureConnections) => (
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
                        connectingParams={connectingParams}
                        mouseWorld={mouseWorld}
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
                        canvasNow={canvasNow}
                        nodeDragging={nodeDraggingRef.current}
                        renderPanel={(panelNode) =>
                            panelNode.type === CanvasNodeType.Config ? (
                                <CanvasConfigComposer
                                    value={panelNode.metadata?.composerContent ?? ""}
                                    inputs={configInputsById.get(panelNode.id) || []}
                                    onChange={(composerContent) => handleConfigNodeChange(panelNode.id, { composerContent })}
                                    onClose={() => setDialogNodeId(null)}
                                >
                                    <CanvasNodeReferenceBar
                                        nodeId={panelNode.id}
                                        connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? []}
                                        onDisconnect={disconnectNodeReference}
                                        onStartSelection={startNodeReferenceSelection}
                                        movableIds={mediaReferencePanel?.movableIds}
                                        onMove={moveNodeReference}
                                    />
                                </CanvasConfigComposer>
                            ) : panelNode.type === CanvasNodeType.Director ? null : (
                                <CanvasNodePromptPanel
                                    node={panelNode}
                                    isRunning={runningNodeId === panelNode.id}
                                    mentionReferences={mediaReferencePanel?.mentions ?? mentionReferencesByNodeId.get(panelNode.id) ?? []}
                                    connectedNodes={mediaReferencePanel?.connected ?? connectedNodesByNodeId.get(panelNode.id) ?? []}
                                    movableReferenceIds={mediaReferencePanel?.movableIds}
                                    onMoveReference={moveNodeReference}
                                    videoFrameOptions={videoFrameOptionsByNodeId.get(panelNode.id) || []}
                                    videoResourceOptions={videoResourceOptionsByNodeId.get(panelNode.id) || []}
                                    onPromptChange={handleNodePromptChange}
                                    onConfigChange={handleConfigNodeChange}
                                    onGenerate={(nodeId, mode, prompt) => {
                                        if (panelNode.metadata?.status === "stopped" && !prompt.trim()) void handleRetryNode(panelNode);
                                        else void handleGenerateNode(nodeId, mode, prompt);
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
                        }
                        renderNodeContent={(contentNode) =>
                            contentNode.type === CanvasNodeType.Director ? (
                                <CanvasDirectorNodePanel onOpen={() => setOpenDirectorNodeId(contentNode.id)} />
                            ) : (
                                <CanvasConfigNodePanel
                                    node={contentNode}
                                    isRunning={runningNodeId === contentNode.id}
                                    inputSummary={getInputSummary(configInputsById.get(contentNode.id) || [])}
                                    videoFrameOptions={videoFrameOptionsByNodeId.get(contentNode.id) || []}
                                    videoResourceOptions={videoResourceOptionsByNodeId.get(contentNode.id) || []}
                                    onConfigChange={handleConfigNodeChange}
                                    onComposerToggle={() => setDialogNodeId((current) => (current === contentNode.id ? null : contentNode.id))}
                                    onGenerate={(nodeId) => {
                                        const target = nodesRef.current.find((item) => item.id === nodeId);
                                        void handleGenerateNode(nodeId, target?.metadata?.generationMode || "image", target?.metadata?.composerContent ?? "");
                                    }}
                                />
                            )
                        }
                        onSelectConnection={(connectionId) => {
                            setSelectedConnectionId(connectionId);
                            setSelectedNodeIds(new Set());
                            setToolbarNodeId(null);
                            setContextMenu(null);
                        }}
                        onConnectionContextMenu={(event, connection) => {
                            setSelectedConnectionId(connection.id);
                            setSelectedNodeIds(new Set());
                            setToolbarNodeId(null);
                            setContextMenu({ type: "connection", x: event.clientX, y: event.clientY, connectionId: connection.id });
                        }}
                        onNodeMouseDown={handleNodeMouseDown}
                        onNodeHoverStart={setHoveredNodeId}
                        onNodeHoverEnd={(nodeId) => {
                            setHoveredNodeId((current) => (current === nodeId ? null : current));
                        }}
                        onConnectStart={handleConnectStart}
                        onNodeResize={handleNodeResize}
                        onNodeContentChange={handleNodeContentChange}
                        onNodeTitleChange={handleNodeTitleChange}
                        onToggleBatch={toggleBatchExpanded}
                        onSetBatchPrimary={setBatchPrimary}
                        onRetryNode={(node) => void handleRetryNode(node)}
                        onUploadNode={(node) => handleUploadRequest(node.id)}
                        convertDraftForNode={(node) =>
                            node.type === CanvasNodeType.Video && node.metadata?.videoDraft && videoSupportsDraftFinalize(catalogVideoCapability(effectiveConfig, node.metadata.model || effectiveConfig.videoModel || effectiveConfig.model, node.metadata.channelId || effectiveConfig.videoChannelId)) && node.metadata?.status === NODE_STATUS_SUCCESS && (node.metadata?.videoDraftSourceTaskId || node.metadata?.videoDraftTaskId)
                                ? (draftNode) => handleGenerateNode(draftNode.id, "video", draftNode.metadata?.composerContent || "", draftNode.metadata?.videoDraftSourceTaskId || draftNode.metadata?.videoDraftTaskId)
                                : undefined
                        }
                        isConvertingDraft={(node) => Boolean(node.metadata?.videoDraft && node.metadata.videoDraftTaskId && nodes.some((item) => item.type === CanvasNodeType.Video && !item.metadata?.videoDraft && item.metadata?.videoDraftTaskId === node.metadata?.videoDraftTaskId && (item.metadata?.status === NODE_STATUS_LOADING || item.metadata?.status === "stopping")))}
                        onViewImage={(node) => setPreviewNodeId(node.id)}
                        onOpenMediaVersions={(node) => setMediaVersionNodeId(node.id)}
                        onSelectReference={selectNodeReference}
                        onNodeContextMenu={(event, id) => {
                            event.preventDefault();
                            event.stopPropagation();
                            setContextMenu({ type: "node", x: event.clientX, y: event.clientY, nodeId: id });
                        }}
                    />
                        )}
                    </CanvasGestureRenderWindow>

                    {selectionBox ? (
                        <svg
                            className="pointer-events-none absolute z-[100] overflow-visible"
                            style={{
                                left: Math.min(selectionBox.startWorldX, selectionBox.currentWorldX),
                                top: Math.min(selectionBox.startWorldY, selectionBox.currentWorldY),
                                width: Math.abs(selectionBox.currentWorldX - selectionBox.startWorldX),
                                height: Math.abs(selectionBox.currentWorldY - selectionBox.startWorldY),
                            }}
                        >
                            <rect width="100%" height="100%" fill={theme.canvas.selectionFill} stroke={theme.canvas.selectionStroke} strokeWidth={1.5 / viewport.k} strokeDasharray={`${10 / viewport.k} ${6 / viewport.k}`} />
                        </svg>
                    ) : null}
                    {pendingConnectionCreate ? <ConnectionCreateMenu pending={pendingConnectionCreate} onCreate={(type) => createConnectedNode(type, pendingConnectionCreate)} onClose={cancelPendingConnectionCreate} /> : null}
                    {nodeCreatePosition ? (
                        <NodeCreateMenu
                            position={nodeCreatePosition}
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
                </InfiniteCanvas>

                <CanvasCollaborationLayer
                    key={`${canvasStorageScope}:${projectId}`}
                    canvasId={projectId}
                    enabled={projectLoaded}
                    containerRef={containerRef}
                    nodesRef={nodesRef}
                    viewportRef={viewportRef}
                />
                <CanvasActiveTaskPanel tasks={activeTasksQuery.data || []} />

                {showEmptyCanvasHint ? (
                    <CanvasFreeformEmptyState
                        onCreate={(type) => createNode(type, getCanvasCenter())}
                        onUpload={() => handleUploadRequest(undefined, getCanvasCenter())}
                        onOpenAssetLibrary={() => {
                            assetInsertPositionRef.current = getCanvasCenter();
                            setAssetPickerTab("library");
                            setAssetPickerOpen(true);
                        }}
                    />
                ) : null}

                {referencePickerNodeId ? <button type="button" className={`absolute left-1/2 top-4 z-[90] -translate-x-1/2 rounded-full border px-4 py-2 text-sm font-medium shadow-lg ${CANVAS_GLASS_BACKDROP_CLASS}`} style={{ ...canvasGlassSurface(colorTheme), color: theme.node.text }} onClick={exitNodeReferenceSelection}>从画布选择参考 · ESC 返回输入框</button> : null}

                {openDirectorNode?.type === CanvasNodeType.Director ? (
                    <CanvasDirector
                        nodeId={openDirectorNode.id}
                        project={openDirectorNode.metadata?.directorProject}
                        panoramas={directorPanoramasByNodeId.get(openDirectorNode.id) || []}
                        theme={colorTheme}
                        onClose={() => setOpenDirectorNodeId(null)}
                        onProjectChange={handleDirectorProjectChange}
                        onPanoramaRemoved={handleDirectorPanoramaRemoved}
                        onCapturesSent={handleDirectorCapturesSent}
                        onVideoSent={handleDirectorVideoSent}
                    />
                ) : null}

                <CanvasNodeHoverToolbar
                    node={isNodeDragging || nodeImageSettingsOpen ? null : toolbarNode}
                    viewport={viewport}
                    onKeep={keepNodeToolbar}
                    onLeave={hideNodeToolbar}
                    onInfo={(node) => setInfoNodeId(node.id)}
                    onToggleDialog={(node) => setDialogNodeId((current) => (current === node.id ? null : node.id))}
                    onGenerateImage={generateImageFromTextNode}
                    onUpload={(node) => handleUploadRequest(node.id)}
                    onExtractAudio={(node) => void extractAudio(node)}
                    onTrimAudio={(node) => setAudioTrimNodeId(node.id)}
                    onDownload={downloadNodeImage}
                    onSaveAsset={(node) => void saveNodeAsset(node)}
                    onUploadMediaToCloud={(node) => void uploadNodeMediaToCloud(node)}
                    onUploadImageToCloud={(node) => void uploadNodeImageToCloud(node)}
                    onMaskEdit={(node) => {
                        const nodeConfig = buildGenerationConfig(effectiveConfig, node, "image");
                        setMaskEditModel(nodeConfig.model);
                        setMaskEditChannelId(nodeConfig.imageChannelId || nodeConfig.activeChannelId || "");
                        setMaskEditNodeId(node.id);
                    }}
                    onCrop={(node) => setCropNodeId(node.id)}
                    onSplit={(node) => setSplitNodeId(node.id)}
                    onUpscale={(node) => setUpscaleNodeId(node.id)}
                    onSuperResolve={(node) => setSuperResolveNodeId(node.id)}
                    onAngle={(node) => setAngleNodeId(node.id)}
                    onViewImage={(node) => setPreviewNodeId(node.id)}
                    onReversePrompt={createImageReversePromptNodes}
                    onRotateImage={(node, direction) => void rotateImageNode(node.id, direction)}
                    onRetry={(node) => void handleRetryNode(node)}
                    onToggleFreeResize={(node) => toggleNodeFreeResize(node.id)}
                    onDelete={(node) => deleteNodes(new Set([node.id]))}
                />

                <CanvasToolbar
                    selectedCount={selectedNodeIds.size}
                    canvasTool={canvasTool}
                    canUndo={historyState.canUndo}
                    canRedo={historyState.canRedo}
                    onAddImage={() => createNode(CanvasNodeType.Image)}
                    onAddVideo={() => createNode(CanvasNodeType.Video)}
                    onAddAudio={() => createNode(CanvasNodeType.Audio)}
                    onAddText={() => createNode(CanvasNodeType.Text)}
                    onAddPanorama={() => createNode(CanvasNodeType.Panorama)}
                    onAddDirector={() => createNode(CanvasNodeType.Director)}
                    onAddConfig={() => createNode(CanvasNodeType.Config)}
                    onUndo={undoCanvas}
                    onRedo={redoCanvas}
                    onUpload={() => handleUploadRequest()}
                    onDelete={() => deleteNodes(new Set(selectedNodeIds))}
                    onClear={() => setClearConfirmOpen(true)}
                    onCanvasToolChange={setCanvasTool}
                    backgroundMode={backgroundMode}
                    showImageInfo={showImageInfo}
                    onBackgroundModeChange={setBackgroundMode}
                    onShowImageInfoChange={setShowImageInfo}
                />

                <CanvasZoomControls
                    scale={viewport.k}
                    containerRef={containerRef}
                    onScaleChange={setZoomScale}
                    onFitContent={fitCanvasContent}
                    onAutoArrange={autoArrangeCanvasNodes}
                    isMiniMapOpen={miniMapOpen}
                    onToggleMiniMap={() => setMiniMapOpen((current) => !current)}
                    hideNodeConnections={hideNodeConnections}
                    onHideNodeConnectionsChange={setHideNodeConnections}
                    onOpenShortcuts={() => setShortcutsOpen(true)}
                />

                {miniMapOpen ? (
                    <CanvasMinimap
                        nodes={minimapNodes}
                        viewport={viewport}
                        viewportSize={size}
                        canvasContainerRef={containerRef}
                        onViewportPreviewChange={setViewport}
                        onViewportChange={(next) => {
                            setViewport(next);
                            setContextMenu(null);
                        }}
                    />
                ) : null}

                {contextMenu ? (
                    <CanvasNodeContextMenu
                        menu={contextMenu}
                        canCaptureVideoFrame={contextMenuNode?.type === CanvasNodeType.Video && Boolean(contextMenuNode.metadata?.content)}
                        onClose={() => setContextMenu(null)}
                        onCaptureVideoFrame={(position) => {
                            if (contextMenu.type !== "node") return;
                            void captureVideoNodeFrame(contextMenu.nodeId, position);
                        }}
                        onDecomposeLayers={
                            contextMenuNode?.type === CanvasNodeType.Image && contextMenuNode.metadata?.content
                                ? () => {
                                    setLayerDecomposeNodeId(contextMenuNode.id);
                                    setContextMenu(null);
                                }
                                : undefined
                        }
                        onRegionEdit={
                            contextMenuNode?.type === CanvasNodeType.Image && contextMenuNode.metadata?.content
                                ? () => {
                                    setRegionEditNodeId(contextMenuNode.id);
                                    setContextMenu(null);
                                }
                                : undefined
                        }
                        onCopyGenerationConfig={
                            contextMenuNode?.metadata && contextMenuNode.type !== CanvasNodeType.Group && contextMenuNode.type !== CanvasNodeType.Director
                                ? () => {
                                    duplicateNode(contextMenuNode.id, true);
                                    setContextMenu(null);
                                }
                                : undefined
                        }
                        onDuplicate={() => {
                            if (contextMenu.type !== "node") return;
                            duplicateNode(contextMenu.nodeId);
                            setContextMenu(null);
                        }}
                        onDelete={() => {
                            if (contextMenu.type === "node") {
                                deleteNodes(new Set([contextMenu.nodeId]));
                            } else {
                                deleteConnection(contextMenu.connectionId);
                            }
                            setContextMenu(null);
                        }}
                    />
                ) : null}

                {pendingPanoramaImport ? (
                    <div
                        className={`fixed left-1/2 top-1/2 z-[130] w-56 -translate-x-1/2 -translate-y-1/2 overflow-hidden rounded-lg border shadow-xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
                        style={canvasGlassSurface(colorTheme)}
                        onMouseDown={(event) => event.stopPropagation()}
                        onPointerDown={(event) => event.stopPropagation()}
                    >
                        <button
                            type="button"
                            className="flex h-10 w-full items-center px-3 text-left text-sm transition-colors"
                            style={{ color: theme.toolbar.item }}
                            onClick={() => finishPanoramaImport(CanvasNodeType.Panorama)}
                            onMouseEnter={(event) => { event.currentTarget.style.background = theme.toolbar.itemHover; }}
                            onMouseLeave={(event) => { event.currentTarget.style.background = "transparent"; }}
                        >
                            作为全景图导入
                        </button>
                        <div className="h-px" style={{ background: theme.toolbar.border }} />
                        <button
                            type="button"
                            className="flex h-10 w-full items-center px-3 text-left text-sm transition-colors"
                            style={{ color: theme.toolbar.item }}
                            onClick={() => finishPanoramaImport(CanvasNodeType.Image)}
                            onMouseEnter={(event) => { event.currentTarget.style.background = theme.toolbar.itemHover; }}
                            onMouseLeave={(event) => { event.currentTarget.style.background = "transparent"; }}
                        >
                            作为普通图片导入
                        </button>
                    </div>
                ) : null}
                <input ref={imageInputRef} type="file" accept="image/*,video/*,audio/mpeg,audio/wav,audio/x-wav,.mp3,.wav" className="hidden" onChange={handleImageInputChange} />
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

                <Modal
                    title="截取音频"
                    open={Boolean(audioTrimNode)}
                    centered
                    width={360}
                    confirmLoading={trimmingAudio}
                    closable={!trimmingAudio}
                    okText="确认截取"
                    cancelText="取消"
                    okButtonProps={{ disabled: audioTrimTooShort }}
                    cancelButtonProps={{ disabled: trimmingAudio }}
                    onCancel={() => {
                        if (!trimmingAudio) setAudioTrimNodeId(null);
                    }}
                    onOk={async () => {
                        if (!audioTrimNode || audioTrimTooShort) return;

                        audioTrimRef.current?.pause();
                        const id = await extractAudio(audioTrimNode, {
                            start: audioTrimStart,
                            end: audioTrimEnd,
                        });
                        if (id) setAudioTrimNodeId(null);
                    }}
                    modalRender={(content) => <div className="select-none" data-canvas-no-zoom>{content}</div>}
                >
                    <div className="space-y-4 py-2">
                        <Slider
                            {...{ allowCross: false, pushable: 0.5 }}
                            range={{ draggableTrack: true }}
                            min={0}
                            max={audioTrimDuration || 1}
                            step={0.01}
                            value={[audioTrimStart, audioTrimEnd]}
                            disabled={trimmingAudio || audioTrimDuration < 0.5}
                            ariaLabelForHandle={["截取开始时间", "截取结束时间"]}
                            tooltip={{ formatter: (value) => `${(value ?? 0).toFixed(2)} 秒` }}
                            onChange={(value: number | number[]) => {
                                if (!Array.isArray(value)) return;
                                const [start, end] = value;
                                if (Math.round((end - start) * 100) < 50) return;
                                audioTrimRef.current?.pause();
                                if (audioTrimRef.current) audioTrimRef.current.currentTime = start;
                                setAudioTrimStart(start);
                                setAudioTrimEnd(end);
                            }}
                        />

                        <div className="flex justify-between text-xs tabular-nums opacity-60">
                            <span>{audioTrimStart.toFixed(2)} 秒</span>
                            <span>选中 {(audioTrimEnd - audioTrimStart).toFixed(2)} 秒</span>
                            <span>{audioTrimEnd.toFixed(2)} 秒</span>
                        </div>

                        <div className="flex justify-center">
                            <Button
                                type="text"
                                shape="circle"
                                aria-label={audioTrimPlaying ? "暂停" : "播放"}
                                disabled={trimmingAudio || audioTrimTooShort}
                                icon={audioTrimPlaying ? <Pause className="size-4" /> : <Play className="size-4" />}
                                onClick={() => {
                                    const audio = audioTrimRef.current;
                                    if (!audio) return;

                                    if (!audio.paused) {
                                        audio.pause();
                                        return;
                                    }

                                    if (audio.currentTime < audioTrimStart || audio.currentTime >= audioTrimEnd) {
                                        audio.currentTime = audioTrimStart;
                                    }

                                    void audio.play().catch((error) => {
                                        if (error.name !== "AbortError") message.error("音频试听失败");
                                    });
                                }}
                            />
                        </div>
                    </div>
                </Modal>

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
                        onConfirm={(payload) => void maskEditImageNode(maskEditNode!, payload)}
                    />
                ) : null}

                {splitNode?.metadata?.content ? <CanvasNodeSplitDialog dataUrl={splitNode.metadata.content} open={Boolean(splitNode)} onClose={() => setSplitNodeId(null)} onConfirm={(params) => splitImageNode(splitNode!, params)} /> : null}

                {upscaleNode?.metadata?.content ? <CanvasNodeUpscaleDialog dataUrl={upscaleNode.metadata.content} open={Boolean(upscaleNode)} onClose={() => setUpscaleNodeId(null)} onConfirm={(params) => void upscaleImageNode(upscaleNode!, params)} /> : null}

                <Modal title="AI 超分" open={Boolean(superResolveNode?.metadata?.content)} centered footer={null} onCancel={() => setSuperResolveNodeId(null)}>
                    <div className="py-8 text-center text-base font-medium">暂未实现</div>
                </Modal>

                {angleNode?.metadata?.content ? <CanvasNodeAngleDialog dataUrl={angleNode.metadata.content} open={Boolean(angleNode)} onClose={() => setAngleNodeId(null)} onConfirm={(params) => void generateAngleNode(angleNode!, params)} /> : null}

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
                            proxyGeneratedPanorama={activeItemNode.type === CanvasNodeType.Panorama && Boolean(activeItemNode.metadata?.imageTaskId || activeItemNode.metadata?.imageTaskResultId) && !activeItemNode.metadata?.storageKey}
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
            </section>
            {assistantMounted ? (
                <CanvasAssistantPanel
                    canvasId={projectId}
                    nodes={nodes}
                    selectedNodeIds={selectedNodeIds}
                    referenceNodeClick={agentReferenceNodeClick}
                    sessions={chatSessions}
                    activeSessionId={activeChatId}
                    agentConfig={resolvedAgentConfig}
                    width={agentPanel.width}
                    onWidthChange={(width) => setAgentPanel((current) => ({ ...current, width }))}
                    onFocusNode={focusNode}
                    onSessionsChange={handleAssistantSessionsChange}
                    onAgentConfigChange={handleAgentConfigChange}
                    onPasteImage={pasteAssistantImage}
                    onOpenUpload={() => handleUploadRequest()}
                    onOpenAssets={() => {
                        assetInsertPositionRef.current = null;
                        setAssetPickerTab("my-assets");
                        setAssetPickerOpen(true);
                    }}
                    getAgentContext={getCanvasAgentContext}
                    onExecuteAction={executeCanvasAgentAction}
                    onCollapseStart={() =>
                        setAgentPanel((current) => ({ ...current, open: false }))
                    }
                    onCollapse={() => setAssistantMounted(false)}
                    initialRequest={initialAgentRequest}
                    onInitialRequestConsumed={() => setInitialAgentRequest(null)}
                />
            ) : null}
        </main>
    );
}

async function hydrateCanvasImages(nodes: CanvasNodeData[]) {
    return Promise.all(
        nodes.map(async (node) => {
            const content = node.metadata?.content;
            if ((node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio) && node.metadata?.storageKey) return { ...node, metadata: { ...node.metadata, content: await resolveMediaUrl(node.metadata.storageKey, content, node.type === CanvasNodeType.Video ? node.metadata.mimeType || "video/mp4" : node.metadata.mimeType) } };
            if (!isCanvasImageNodeType(node.type) || (!content && !node.metadata?.storageKey)) return node;
            if (node.metadata?.storageKey) return { ...node, metadata: { ...node.metadata, content: await resolveImageUrl(node.metadata.storageKey, content) } };
            if (!content || !content.startsWith("data:image/")) return node;
            return { ...node, metadata: { ...node.metadata, ...imageMetadata(await uploadImage(content, { localOnly: true })) } };
        }),
    );
}

