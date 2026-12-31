import { useState } from "react";
import type { CanvasImageAnnotationMode } from "../../components/canvas-node-annotation-dialog";
import type { CanvasVideoSegmentDialogMode } from "../../components/canvas-video-segment-dialog";

/** 画布对话框域：节点编辑/预览/媒体版本对话框与音频裁剪状态。 */
export function useCanvasDialogStore() {
    const [shareOpen, setShareOpen] = useState(false);
    const [projectReloadToken, setProjectReloadToken] = useState(0);
    const [dialogNodeId, setDialogNodeId] = useState<string | null>(null);
    const [textEditorNodeId, setTextEditorNodeId] = useState<string | null>(null);
    const [openDirectorNodeId, setOpenDirectorNodeId] = useState<string | null>(null);
    const [infoNodeId, setInfoNodeId] = useState<string | null>(null);
    const [cropNodeId, setCropNodeId] = useState<string | null>(null);
    const [outpaintNodeId, setOutpaintNodeId] = useState<string | null>(null);
    const [audioTrimNodeId, setAudioTrimNodeId] = useState<string | null>(null);
    const [audioTrimStart, setAudioTrimStart] = useState(0);
    const [audioTrimEnd, setAudioTrimEnd] = useState(0);
    const [trimmingAudio, setTrimmingAudio] = useState(false);
    const [audioStemNodeId, setAudioStemNodeId] = useState<string | null>(null);
    const [splitNodeId, setSplitNodeId] = useState<string | null>(null);
    const [upscaleNodeId, setUpscaleNodeId] = useState<string | null>(null);
    const [angleNodeId, setAngleNodeId] = useState<string | null>(null);
    const [lightingNodeId, setLightingNodeId] = useState<string | null>(null);
    const [panoramaConfigNodeId, setPanoramaConfigNodeId] = useState<string | null>(null);
    const [emotionNodeId, setEmotionNodeId] = useState<string | null>(null);
    const [layerDecomposeNodeId, setLayerDecomposeNodeId] = useState<string | null>(null);
    const [textEditNodeId, setTextEditNodeId] = useState<string | null>(null);
    const [regionEditNodeId, setRegionEditNodeId] = useState<string | null>(null);
    const [annotationDialog, setAnnotationDialog] = useState<{ nodeId: string; mode: CanvasImageAnnotationMode } | null>(null);
    const [previewNodeId, setPreviewNodeId] = useState<string | null>(null);
    const [mediaVersionNodeId, setMediaVersionNodeId] = useState<string | null>(null);
    const [videoFrameNodeId, setVideoFrameNodeId] = useState<string | null>(null);
    const [videoSegmentDialog, setVideoSegmentDialog] = useState<{ nodeId: string; mode: CanvasVideoSegmentDialogMode } | null>(null);
    const [videoEnhanceNodeId, setVideoEnhanceNodeId] = useState<string | null>(null);
    const [videoDepthNodeId, setVideoDepthNodeId] = useState<string | null>(null);
    const [anchorCardEditorNodeId, setAnchorCardEditorNodeId] = useState<string | null>(null);
    const [anchorCardLibraryOpen, setAnchorCardLibraryOpen] = useState(false);
    const [anchorCardLibraryTab, setAnchorCardLibraryTab] = useState<"character" | "product">("character");

    return {
        shareOpen,
        setShareOpen,
        projectReloadToken,
        setProjectReloadToken,
        dialogNodeId,
        setDialogNodeId,
        textEditorNodeId,
        setTextEditorNodeId,
        openDirectorNodeId,
        setOpenDirectorNodeId,
        infoNodeId,
        setInfoNodeId,
        cropNodeId,
        setCropNodeId,
        outpaintNodeId,
        setOutpaintNodeId,
        audioTrimNodeId,
        setAudioTrimNodeId,
        audioTrimStart,
        setAudioTrimStart,
        audioTrimEnd,
        setAudioTrimEnd,
        trimmingAudio,
        setTrimmingAudio,
        audioStemNodeId,
        setAudioStemNodeId,
        splitNodeId,
        setSplitNodeId,
        upscaleNodeId,
        setUpscaleNodeId,
        angleNodeId,
        setAngleNodeId,
        lightingNodeId,
        setLightingNodeId,
        panoramaConfigNodeId,
        setPanoramaConfigNodeId,
        emotionNodeId,
        setEmotionNodeId,
        layerDecomposeNodeId,
        setLayerDecomposeNodeId,
        textEditNodeId,
        setTextEditNodeId,
        regionEditNodeId,
        setRegionEditNodeId,
        annotationDialog,
        setAnnotationDialog,
        previewNodeId,
        setPreviewNodeId,
        mediaVersionNodeId,
        setMediaVersionNodeId,
        videoFrameNodeId,
        setVideoFrameNodeId,
        videoSegmentDialog,
        setVideoSegmentDialog,
        videoEnhanceNodeId,
        setVideoEnhanceNodeId,
        videoDepthNodeId,
        setVideoDepthNodeId,
        anchorCardEditorNodeId,
        setAnchorCardEditorNodeId,
        anchorCardLibraryOpen,
        setAnchorCardLibraryOpen,
        anchorCardLibraryTab,
        setAnchorCardLibraryTab,
    } as const;
}

export type CanvasDialogStore = ReturnType<typeof useCanvasDialogStore>;
