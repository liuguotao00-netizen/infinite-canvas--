"use client";

import { useRef, useState } from "react";

/** 画布对话框域：节点编辑/预览/媒体版本对话框与音频裁剪状态。 */
export function useCanvasDialogStore() {
    const [shareOpen, setShareOpen] = useState(false);
    const [projectReloadToken, setProjectReloadToken] = useState(0);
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

    return {
        shareOpen,
        setShareOpen,
        projectReloadToken,
        setProjectReloadToken,
        dialogNodeId,
        setDialogNodeId,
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
        audioTrimDuration,
        setAudioTrimDuration,
        audioTrimPlaying,
        setAudioTrimPlaying,
        trimmingAudio,
        setTrimmingAudio,
        audioTrimRef,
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
        superResolveNodeId,
        setSuperResolveNodeId,
        angleNodeId,
        setAngleNodeId,
        layerDecomposeNodeId,
        setLayerDecomposeNodeId,
        regionEditNodeId,
        setRegionEditNodeId,
        previewNodeId,
        setPreviewNodeId,
        mediaVersionNodeId,
        setMediaVersionNodeId,
    } as const;
}

export type CanvasDialogStore = ReturnType<typeof useCanvasDialogStore>;
