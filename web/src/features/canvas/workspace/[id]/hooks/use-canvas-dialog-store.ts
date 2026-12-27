import { useState } from "react";

/** 画布对话框域：节点编辑/预览/媒体版本对话框与音频裁剪状态。 */
export function useCanvasDialogStore() {
    const [shareOpen, setShareOpen] = useState(false);
    const [projectReloadToken, setProjectReloadToken] = useState(0);
    const [dialogNodeId, setDialogNodeId] = useState<string | null>(null);
    const [textEditorNodeId, setTextEditorNodeId] = useState<string | null>(null);
    const [openDirectorNodeId, setOpenDirectorNodeId] = useState<string | null>(null);
    const [infoNodeId, setInfoNodeId] = useState<string | null>(null);
    const [cropNodeId, setCropNodeId] = useState<string | null>(null);
    const [audioTrimNodeId, setAudioTrimNodeId] = useState<string | null>(null);
    const [audioTrimStart, setAudioTrimStart] = useState(0);
    const [audioTrimEnd, setAudioTrimEnd] = useState(0);
    const [trimmingAudio, setTrimmingAudio] = useState(false);
    const [audioStemNodeId, setAudioStemNodeId] = useState<string | null>(null);
    const [maskEditNodeId, setMaskEditNodeId] = useState<string | null>(null);
    const [maskEditModel, setMaskEditModel] = useState("");
    const [maskEditChannelId, setMaskEditChannelId] = useState("");
    const [splitNodeId, setSplitNodeId] = useState<string | null>(null);
    const [upscaleNodeId, setUpscaleNodeId] = useState<string | null>(null);
    const [angleNodeId, setAngleNodeId] = useState<string | null>(null);
    const [layerDecomposeNodeId, setLayerDecomposeNodeId] = useState<string | null>(null);
    const [textEditNodeId, setTextEditNodeId] = useState<string | null>(null);
    const [regionEditNodeId, setRegionEditNodeId] = useState<string | null>(null);
    const [previewNodeId, setPreviewNodeId] = useState<string | null>(null);
    const [mediaVersionNodeId, setMediaVersionNodeId] = useState<string | null>(null);
    const [videoFrameNodeId, setVideoFrameNodeId] = useState<string | null>(null);
    const [videoSegmentNodeId, setVideoSegmentNodeId] = useState<string | null>(null);
    const [videoEnhanceNodeId, setVideoEnhanceNodeId] = useState<string | null>(null);
    const [videoDepthNodeId, setVideoDepthNodeId] = useState<string | null>(null);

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
        maskEditNodeId,
        setMaskEditNodeId,
        maskEditModel,
        setMaskEditModel,
        maskEditChannelId,
        setMaskEditChannelId,
        splitNodeId,
        setSplitNodeId,
        upscaleNodeId,
        setUpscaleNodeId,
        angleNodeId,
        setAngleNodeId,
        layerDecomposeNodeId,
        setLayerDecomposeNodeId,
        textEditNodeId,
        setTextEditNodeId,
        regionEditNodeId,
        setRegionEditNodeId,
        previewNodeId,
        setPreviewNodeId,
        mediaVersionNodeId,
        setMediaVersionNodeId,
        videoFrameNodeId,
        setVideoFrameNodeId,
        videoSegmentNodeId,
        setVideoSegmentNodeId,
        videoEnhanceNodeId,
        setVideoEnhanceNodeId,
        videoDepthNodeId,
        setVideoDepthNodeId,
    } as const;
}

export type CanvasDialogStore = ReturnType<typeof useCanvasDialogStore>;
