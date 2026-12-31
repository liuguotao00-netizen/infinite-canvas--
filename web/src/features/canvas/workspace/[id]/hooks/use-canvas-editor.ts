import { useLayoutEffect, useRef, useState } from "react";
import { nanoid } from "nanoid";
import { CanvasEditor } from "../../../editor/canvas-editor";
import { bindInteractions } from "../../../interaction/browser";
import { browserViewport } from "../../../viewport/browser";
import { browserMedia } from "../../../media/adapters/browser";
import { createBrowserAudioPlaybackChannel } from "../../../media/adapters/playback-channel";
import { createBrowserAudioWaveformPort } from "../../../media/adapters/waveform";
import { browserAudioStemRuntimePorts } from "../../../media/adapters/audio-stem";
import { captureAndUploadVideoFrames, mergeCanvasVideoBlobs, submitVideoProcessingGeneration, trimAndUploadVideoSegment } from "../../../media/adapters/video";
import { detectCanvasImageText, submitCanvasImageTextEditTask } from "../../../media/adapters/image-text-edit";
import { renderAndUploadOutpaintGuide } from "../../../media/adapters/image-outpaint";
import {
    inspectCanvasImageLayerSource,
    materializeCanvasImageLayerLocal,
    materializeCanvasImageLayerOutputs,
    planCanvasImageLayers,
    runCanvasImageLayerDecompositionTask,
} from "../../../media/adapters/image-layer";
import {
    loadCollageImageElement,
    renderCollageToBlob,
    resolveCollageItemUrl,
} from "../../../media/adapters/image-collage";
import {
    exportRegionMask,
    loadCanvasAnnotationSourceImage,
    loadRegionEditSourceImage,
    renderRegionAnnotatedImage,
    renderRegionThumbnail,
} from "../../../media/adapters/image-region-edit";
import { createAudioPlaybackService, type AudioPlaybackService } from "../../../media/application/audio-playback";
import { createAudioWaveformService, type AudioWaveformService } from "../../../media/application/audio-waveform";
import { createAudioStemService, type AudioStemService } from "../../../media/application/audio-stem";
import { createVideoFrameService, type VideoFrameService } from "../../../media/application/video-frames";
import { createVideoSegmentService, type VideoSegmentService } from "../../../media/application/video-segment";
import { AUDIO_STEM_LABELS } from "../../../media/domain/audio-stem";
import { appendMediaRecipeStep, createDerivedMediaRecipe } from "../../../media/domain/media-recipe";
import { formatVideoFrameTime, planVideoFrameGridLayout } from "../../../media/domain/video-frame";
import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { CanvasNodeType } from "@/shared/types/canvas";
import { NODE_DEFAULT_SIZE, nodeSupportsBottomPanel } from "@/features/canvas/editor/node-registry";
import { audioMetadata } from "../../utils/canvas-node-helpers";
import { historyPorts } from "./use-canvas-history";
import type { CanvasPageState } from "./use-canvas-page-state";

const REGION_EDIT_RENDERERS = {
    loadSourceImage: loadRegionEditSourceImage,
    renderAnnotatedImage: renderRegionAnnotatedImage,
    exportMask: exportRegionMask,
    renderThumbnail: renderRegionThumbnail,
};

const COLLAGE_RENDERERS = {
    resolveItemUrl: resolveCollageItemUrl,
    loadImage: loadCollageImageElement,
    renderToBlob: renderCollageToBlob,
};

export type CanvasSession = {
    editor: CanvasEditor;
    media: ReturnType<typeof browserMedia>;
    playback: AudioPlaybackService;
    waveform: AudioWaveformService;
    audioStem: AudioStemService;
    videoFrames: VideoFrameService;
    videoSegment: VideoSegmentService;
    submitVideoProcessing: typeof submitVideoProcessingGeneration;
    detectImageText: typeof detectCanvasImageText;
    submitImageTextEdit: typeof submitCanvasImageTextEditTask;
    planImageLayers: typeof planCanvasImageLayers;
    inspectImageLayerSource: typeof inspectCanvasImageLayerSource;
    runImageLayerDecompositionTask: typeof runCanvasImageLayerDecompositionTask;
    materializeImageLayerOutputs: typeof materializeCanvasImageLayerOutputs;
    materializeImageLayerLocal: typeof materializeCanvasImageLayerLocal;
    regionEditRenderers: typeof REGION_EDIT_RENDERERS;
    renderOutpaintGuide: typeof renderAndUploadOutpaintGuide;
    collageRenderers: typeof COLLAGE_RENDERERS;
    mergeVideosToMp4: typeof mergeCanvasVideoBlobs;
    loadAnnotationSourceImage: typeof loadCanvasAnnotationSourceImage;
    signal: AbortSignal;
};

/** 只在已提交的项目会话内装配。StrictMode 重放创建新实例，绝不复活已关闭的端口。 */
export function useCanvasEditor(page: CanvasPageState) {
    const latest = useRef(page);
    useLayoutEffect(() => { latest.current = page; });
    const [session, setSession] = useState<CanvasSession | null>(null);
    const { projectId, projectReloadToken } = page;
    const userId = page.authUser?.id;
    const ready = Boolean(page.projectLoaded && page.currentProject?.id === projectId && page.authReady && userId && page.hydrated);
    useLayoutEffect(() => {
        if (!ready) {
            setSession(null);
            return;
        }
        const lifetime = new AbortController();
        const { containerRef, viewportRef } = latest.current;
        const editor = new CanvasEditor(projectId, {
            viewport: browserViewport(containerRef, viewportRef, (next) => latest.current.setViewport(next)),
            config: () => latest.current.effectiveConfig,
            document: {
                read: () => latest.current.readCurrentProject(),
                commit(patch, options) {
                    const result = latest.current.commitProjectPatch(patch, options);
                    if (result) latest.current.connectionsRef.current = result.change.after.connections;
                    return result;
                },
            },
            selection: {
                read: () => latest.current.selectedNodeIdsRef.current,
                write(ids) {
                    const current = latest.current;
                    current.selectedNodeIdsRef.current = ids;
                    current.setSelectedNodeIds(ids);
                    current.setSelectedConnectionId(null);
                    current.setToolbarNodeId(ids.size === 1 ? [...ids][0] : null);
                    current.setDialogNodeId((id) => id && ids.size === 1 && ids.has(id) ? id : null);
                },
            },
            history: historyPorts(projectId, latest),
            settings: (node) => latest.current.setDialogNodeId((id) => (!nodeSupportsBottomPanel(node.type) ? null : id === node.id ? null : node.id)),
            preview: (node) => latest.current.setPreviewNodeId(node.id),
        });
        const unbind = bindInteractions(editor.interaction);
        const media = browserMedia(lifetime.signal);
        const playback = createAudioPlaybackService(createBrowserAudioPlaybackChannel());
        const waveform = createAudioWaveformService(createBrowserAudioWaveformPort());
        const readCurrentNode = (nodeId: string) => latest.current.readCurrentProject()?.nodes.find((node) => node.id === nodeId);
        const audioStem = createAudioStemService({
            ...browserAudioStemRuntimePorts(),
            readCurrentNode,
            commitDerived: (source, children) => editor.appendDerived(source, children),
            createResultNode: ({ source, stem, index, upload }) => {
                const label = AUDIO_STEM_LABELS[stem];
                const size = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
                return {
                    id: nanoid(),
                    type: CanvasNodeType.Audio,
                    title: `${source.title || "音频"} · ${label}`,
                    position: {
                        x: source.position.x + source.width + 96,
                        y: source.position.y + (source.height - size.height) / 2 + index * (size.height + 48),
                    },
                    width: size.width,
                    height: size.height,
                    metadata: { ...audioMetadata(upload), prompt: `从「${source.title || "音频"}」提取${label}` },
                };
            },
        });
        const resolveReadableVideoSource = async (node: Parameters<typeof media.resolve>[0]) => {
            // 视频抽帧与裁剪需要浏览器跨域读取像素/字节；平台资源优先走同源流式代理，避免 OSS 未配 CORS 触发错误回退到图片代理。
            const resourceId = resourceIdFromStorageKey(node.metadata?.storageKey);
            if (resourceId) return resourceFileUrl(resourceId, undefined, { proxy: true });
            return media.resolve(node, "video");
        };
        const videoFrames = createVideoFrameService({
            resolve: resolveReadableVideoSource,
            capture: (url, request, frameSignal, onProgress) => captureAndUploadVideoFrames(url, request, frameSignal, onProgress),
            createNodes: (source, frames) => {
                const layouts = planVideoFrameGridLayout(source, frames.map((frame) => ({ width: frame.image.width, height: frame.image.height })));
                return frames.map((frame, index) => {
                    const layout = layouts[index];
                    return {
                        id: nanoid(),
                        type: CanvasNodeType.Image,
                        title: `画面 ${formatVideoFrameTime(frame.timeMs)} · ${source.title || "视频"}`,
                        position: layout.position,
                        width: layout.width,
                        height: layout.height,
                        metadata: {
                            content: frame.image.url,
                            storageKey: frame.image.storageKey,
                            status: "success",
                            naturalWidth: frame.image.width,
                            naturalHeight: frame.image.height,
                            bytes: frame.image.bytes,
                            mimeType: frame.image.mimeType,
                            prompt: source.metadata?.prompt,
                            workflowKind: source.metadata?.workflowKind,
                            videoFrameSourceNodeId: source.id,
                            videoFrameTimeMs: frame.timeMs,
                            mediaRecipe: source.metadata?.mediaRecipe
                                ? appendMediaRecipeStep(source.metadata.mediaRecipe, { id: `frame-${frame.timeMs}`, kind: "frame", timeMs: frame.timeMs })
                                : createDerivedMediaRecipe(source, { id: `frame-${frame.timeMs}`, kind: "frame", timeMs: frame.timeMs }),
                        },
                    };
                });
            },
            readCurrentNode,
            commitDerived: (source, children) => editor.appendDerived(source, children),
        });
        const videoSegment = createVideoSegmentService({
            resolve: resolveReadableVideoSource,
            trimAndUpload: (url, range, options) => trimAndUploadVideoSegment(url, range, options),
            readCurrentNode,
            commitDerived: (source, children, edges) => editor.appendDerived(source, children, edges),
            newId: () => nanoid(),
        });
        setSession({
            editor,
            media,
            playback,
            waveform,
            audioStem,
            videoFrames,
            videoSegment,
            submitVideoProcessing: submitVideoProcessingGeneration,
            detectImageText: detectCanvasImageText,
            submitImageTextEdit: submitCanvasImageTextEditTask,
            planImageLayers: planCanvasImageLayers,
            inspectImageLayerSource: inspectCanvasImageLayerSource,
            runImageLayerDecompositionTask: runCanvasImageLayerDecompositionTask,
            materializeImageLayerOutputs: materializeCanvasImageLayerOutputs,
            materializeImageLayerLocal: materializeCanvasImageLayerLocal,
            regionEditRenderers: REGION_EDIT_RENDERERS,
            renderOutpaintGuide: renderAndUploadOutpaintGuide,
            collageRenderers: COLLAGE_RENDERERS,
            mergeVideosToMp4: mergeCanvasVideoBlobs,
            loadAnnotationSourceImage: loadCanvasAnnotationSourceImage,
            signal: lifetime.signal,
        });
        return () => {
            playback.dispose();
            editor.dispose();
            lifetime.abort();
            unbind();
        };
    }, [ready, projectId, userId, projectReloadToken]);
    return ready && session?.editor.projectId === projectId && !session.signal.aborted ? session : null;
}
