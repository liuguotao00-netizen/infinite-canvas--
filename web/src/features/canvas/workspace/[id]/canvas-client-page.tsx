import { useEffect, useMemo, useState } from "react";
import { useParams } from "react-router";

import { useUserStore } from "@/shared/stores/use-user-store";
import { bakeColorGradeReference } from "../../media/adapters/color-grade-bake";
import { CanvasRefreshShell } from "./canvas-page-shared";
import type { CanvasPageModel } from "./canvas-page-model";
import { useCanvasPageState } from "./hooks/use-canvas-page-state";
import { useCanvasNodeTasks } from "./hooks/use-canvas-node-tasks";
import { useCanvasHistory } from "./hooks/use-canvas-history";
import { useCanvasProjectRestore } from "./hooks/use-canvas-project-restore";
import { useCanvasRenderData } from "./hooks/use-canvas-render-data";
import { useCanvasViewport } from "./hooks/use-canvas-viewport";
import { useCanvasNodeActions } from "./hooks/use-canvas-node-actions";
import { useCanvasStackActions } from "./hooks/use-canvas-stack-actions";
import { useCanvasNodeLayoutActions } from "./hooks/use-canvas-node-layout-actions";
import { useCanvasDirectorReferenceActions } from "./hooks/use-canvas-director-reference-actions";
import { useCanvasImports } from "./hooks/use-canvas-imports";
import { useCanvasAudioTrim } from "./hooks/use-canvas-audio-trim";
import { useCanvasAudioStem } from "./hooks/use-canvas-audio-stem";
import { useCanvasMediaActions } from "./hooks/use-canvas-media-actions";
import { useCanvasVideoActions } from "./hooks/use-canvas-video-actions";
import { useCanvasImageEditActions } from "./hooks/use-canvas-image-edit-actions";
import { useCanvasImageTextEdit } from "./hooks/use-canvas-image-text-edit";
import { useCanvasImageLayerDecomposition } from "./hooks/use-canvas-image-layer-decomposition";
import { useCanvasImageRegionEdit } from "./hooks/use-canvas-image-region-edit";
import { useCanvasImageAnnotation } from "./hooks/use-canvas-image-annotation";
import { useCanvasAgentFocus } from "./hooks/use-canvas-agent-focus";
import { useCanvasInteractions } from "./hooks/use-canvas-interactions";
import { useCanvasExtraTools } from "./hooks/use-canvas-extra-tools";
import { useCanvasVideoMerge } from "./hooks/use-canvas-video-merge";
import { useCanvasAnchorCardActions } from "./hooks/use-canvas-anchor-card-actions";
import { CanvasNodeResizeMotionProvider } from "../components/canvas-node-resize-motion";
import { CanvasPageStage } from "./components/canvas-page-stage";
import { CanvasPageOverlays } from "./components/canvas-page-overlays";
import { CanvasPageDialogs } from "./components/canvas-page-dialogs";
import { CanvasPageAssistant } from "./components/canvas-page-assistant";
import { CanvasOverlayLayerProvider } from "../components/canvas-overlay-layer";
import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "../components/canvas-media-runtime";

import { useCanvasEditor, type CanvasSession } from "./hooks/use-canvas-editor";
import type { CanvasPageState } from "./hooks/use-canvas-page-state";
import type { CanvasProjectRestoreModel } from "./hooks/use-canvas-project-restore";

/** 画布页面入口：等待客户端挂载后按键渲染具体项目，避免 SSR/首帧闪烁。 */
export default function CanvasPage() {
    const params = useParams<{ id: string }>();
    const [mounted, setMounted] = useState(false);

    useEffect(() => {
        setMounted(true);
    }, []);

    if (!mounted) return <CanvasRefreshShell />;

    return <InfiniteCanvasPage key={params.id} projectId={params.id ?? ""} />;
}

/**
 * 画布主页面装配层：只负责按稳定顺序调用各职责 hook 并聚合视图模型，
 * 具体状态、副作用与 UI 分别位于 hooks/ 与 components/ 中。
 */
function InfiniteCanvasPage({ projectId }: { projectId: string }) {
    const userId = useUserStore((store) => store.user?.id ?? "");
    const page = useCanvasPageState(projectId);
    const projectRestore = useCanvasProjectRestore(page);
    const session = useCanvasEditor(page);
    if (!session) return <CanvasRefreshShell />;
    // P1-30：挂载点绑定 `${userId}:${projectId}` key，切号或切项目时彻底重建状态树杜绝残影。
    return <ActiveCanvas key={`${userId}:${projectId}`} page={page} projectRestore={projectRestore} session={session} />;
}

/** 未加载期间只恢复项目，不挂载任何编辑命令、快捷键或预览订阅。 */
function ActiveCanvas({ page, projectRestore, session }: { page: CanvasPageState; projectRestore: CanvasProjectRestoreModel; session: CanvasSession }) {
    const { editor, media } = session;
    const nodeTasks = useCanvasNodeTasks(page, {
        compositeEmotion: media.compositeEmotion,
        bakeColorGrade: bakeColorGradeReference,
    });
    const history = useCanvasHistory(page, editor);
    const renderData = useCanvasRenderData(page);
    const viewport = useCanvasViewport(page, editor.viewport);
    const nodeActions = useCanvasNodeActions(page, {
        editor,
        cleanupCanvasFiles: history.cleanupCanvasFiles,
        getCanvasCenter: viewport.getCanvasCenter,
    });
    const stackActions = useCanvasStackActions({
        nodesRef: page.nodesRef,
        connectionsRef: page.connectionsRef,
        selectedNodeIdsRef: page.selectedNodeIdsRef,
        setNodes: page.setNodes,
        setSelectedNodeIds: page.setSelectedNodeIds,
        setSelectedConnectionId: page.setSelectedConnectionId,
        setHoveredNodeId: page.setHoveredNodeId,
        setToolbarNodeId: page.setToolbarNodeId,
        setDialogNodeId: page.setDialogNodeId,
        onNotify: (kind, text) => page.message[kind](text),
    });
    const nodeLayoutActions = useCanvasNodeLayoutActions(page, {
        controller: editor.viewport,
        toggleBatchExpanded: nodeActions.toggleBatchExpanded,
    });
    const directorReferenceActions = useCanvasDirectorReferenceActions(page, renderData);
    const imports = useCanvasImports(page, {
        signal: session.signal,
        viewport,
        createNode: nodeActions.createNode,
    });
    const audioTrim = useCanvasAudioTrim(page, renderData.audioTrimNode, session);
    const audioStem = useCanvasAudioStem(page, session);
    const mediaActions = useCanvasMediaActions(page, session);
    const video = useCanvasVideoActions(page, session, nodeTasks);
    const imageEditActions = useCanvasImageEditActions(page, session, { executeGeneration: nodeTasks.executeGeneration });
    const imageTextEdit = useCanvasImageTextEdit(page, session, nodeTasks);
    const imageLayerDecomposition = useCanvasImageLayerDecomposition(page, session);
    const imageRegionEdit = useCanvasImageRegionEdit(page, session, nodeTasks);
    const imageAnnotation = useCanvasImageAnnotation(page, session, nodeTasks);
    const extraTools = useCanvasExtraTools(page, {
        getCanvasCenter: viewport.getCanvasCenter,
        createImageFileNode: imports.createImageFileNode,
        downloadNodeMedia: (node) => media.download(node, { projectTitle: page.currentProject?.title }),
        loadAnnotationSourceImage: session.loadAnnotationSourceImage,
    });
    const videoMerge = useCanvasVideoMerge(page, {
        getCanvasCenter: viewport.getCanvasCenter,
        createVideoFileNode: imports.createVideoFileNode,
        mergeVideosToMp4: session.mergeVideosToMp4,
    });
    const anchorCards = useCanvasAnchorCardActions({
        ...page,
        projectId: page.projectId,
        getCanvasCenter: viewport.getCanvasCenter,
        signal: session.signal,
    });
    const interactions = useCanvasInteractions(page, {
        viewport,
        nodeActions,
        stackActions,
        editor,
        imports,
        extraTools,
        spatialIndexRef: renderData.spatialIndexRef,
        nodeByIdRef: renderData.nodeByIdRef,
        connectionSpatialIndexRef: renderData.connectionSpatialIndexRef,
        visibleConnectionsByIdRef: renderData.visibleConnectionsByIdRef,
    });
    useCanvasAgentFocus(page, editor.viewport);
    const mediaRuntime = useMemo<CanvasMediaRuntime>(
        () => ({
            playback: session.playback,
            waveform: session.waveform,
            persistNodeMetadata: (nodeId, patch, identity) => editor.patchNodeMetadata(nodeId, patch, { requireSource: identity }),
        }),
        [editor, session],
    );

    const view: CanvasPageModel = {
        media,
        editor,
        collageRenderers: session.collageRenderers,
        loadAnnotationSourceImage: session.loadAnnotationSourceImage,
        state: page,
        tasks: nodeTasks,
        history,
        projectRestore,
        renderData,
        viewport,
        nodeActions,
        stackActions,
        nodeLayout: nodeLayoutActions,
        directorReference: directorReferenceActions,
        imports,
        audioTrim,
        audioStem,
        mediaActions,
        video,
        imageEdit: imageEditActions,
        imageTextEdit,
        imageLayerDecomposition,
        imageRegionEdit,
        imageAnnotation,
        interactions,
        extraTools,
        videoMerge,
        anchorCards,
    };

    return (
        <main
            className="flex h-full min-h-0 overflow-hidden"
            style={{ background: view.state.theme.canvas.background, color: view.state.theme.node.text }}
            onPointerDownCapture={(event) => {
                const panel = document.querySelector("[data-canvas-agent-panel]");
                const selection = window.getSelection();
                if (selection?.toString() && panel?.contains(selection.anchorNode) && !panel.contains(event.target as Node)) selection.removeAllRanges();
            }}
        >
            <section className="relative min-w-0 flex-1 overflow-hidden">
                <CanvasOverlayLayerProvider>
                    <CanvasMediaRuntimeProvider value={mediaRuntime}>
                        <CanvasNodeResizeMotionProvider nodes={page.nodes}>
                            <CanvasPageStage view={view} />
                            <CanvasPageOverlays view={view} />
                        </CanvasNodeResizeMotionProvider>
                        <CanvasPageDialogs view={view} />
                    </CanvasMediaRuntimeProvider>
                </CanvasOverlayLayerProvider>
            </section>
            <CanvasPageAssistant view={view} />
        </main>
    );
}
