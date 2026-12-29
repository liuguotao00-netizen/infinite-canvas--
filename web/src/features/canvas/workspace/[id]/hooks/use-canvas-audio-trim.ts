import { useCallback, useEffect, useMemo, useRef, useSyncExternalStore } from "react";
import { nanoid } from "nanoid";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { uploadMediaFile } from "@/shared/media/file-storage";
import { audioMetadata } from "../../utils/canvas-node-helpers";
import type { CanvasSession } from "./use-canvas-editor";
import type { AudioClip } from "../../../media/domain/media";
import type { AudioPlaybackSnapshot, AudioPlaybackSource } from "../../../media/domain/audio-playback";
import { NODE_DEFAULT_SIZE } from "@/features/canvas/editor/node-registry";
import type { CanvasPageState } from "./use-canvas-page-state";
import type { useCanvasRenderData } from "./use-canvas-render-data";
import { useMediaDialogNode } from "./use-media-dialog-node";

type CanvasAudioTrimDeps = Pick<CanvasPageState,
    | "message" | "audioTrimStart" | "setAudioTrimStart" | "audioTrimEnd" | "setAudioTrimEnd" | "setTrimmingAudio"
>;

const EMPTY_SNAPSHOT: AudioPlaybackSnapshot = { nodeId: null, phase: "idle", currentTimeMs: 0, durationMs: 0 };

/** 音频裁剪试听复用全画布唯一播放通道，只负责选区与 FFmpeg 派生提交。 */
export function useCanvasAudioTrim(page: CanvasAudioTrimDeps, source: ReturnType<typeof useCanvasRenderData>["audioTrimNode"], { editor, media, playback, signal }: CanvasSession) {
    const { message, audioTrimStart, setAudioTrimStart, audioTrimEnd, setAudioTrimEnd, setTrimmingAudio } = page;
    const resolvedNode = useMediaDialogNode(source, message, media);
    const audioTrimNode = resolvedNode?.type === CanvasNodeType.Audio ? resolvedNode : null;
    const nodeId = audioTrimNode?.id ?? null;
    const storageKey = audioTrimNode?.metadata?.storageKey;
    const content = audioTrimNode?.metadata?.content;
    const mimeType = audioTrimNode?.metadata?.mimeType;
    const metadataDurationMs = audioTrimNode?.metadata?.durationMs;
    const sourceUrl = content?.trim() || "";
    const trimKey = audioTrimNode ? `${audioTrimNode.id}\u0000${storageKey ?? ""}\u0000${sourceUrl}` : "";

    const subscribe = useCallback((listener: () => void) => (nodeId ? playback.subscribe(nodeId, listener) : () => undefined), [playback, nodeId]);
    const getSnapshot = useCallback(() => (nodeId ? playback.getSnapshot(nodeId) : EMPTY_SNAPSHOT), [playback, nodeId]);
    const snapshot = useSyncExternalStore(subscribe, getSnapshot, getSnapshot);

    const playbackSource = useMemo<AudioPlaybackSource | null>(
        () =>
            audioTrimNode && nodeId && sourceUrl
                ? { nodeId, url: sourceUrl, storageKey, content, mimeType, durationMs: metadataDurationMs }
                : null,
        [audioTrimNode, content, metadataDurationMs, mimeType, nodeId, sourceUrl, storageKey],
    );
    const rawSeconds = snapshot.nodeId === nodeId && snapshot.durationMs > 0 ? snapshot.durationMs / 1000 : (metadataDurationMs || 0) / 1000;
    const duration = rawSeconds > 0 ? Math.floor(rawSeconds * 100) / 100 : 0;
    const playing = Boolean(nodeId && snapshot.nodeId === nodeId && snapshot.phase === "playing");

    const initializedRef = useRef("");
    const previewTouchedRef = useRef(false);
    useEffect(() => {
        if (!trimKey) {
            initializedRef.current = "";
            return;
        }
        if (initializedRef.current !== trimKey) {
            initializedRef.current = trimKey;
            setAudioTrimStart(0);
            setAudioTrimEnd(duration > 0 ? duration : 0);
            return;
        }
        if (duration > 0) {
            setAudioTrimEnd((current) => (current <= 0 ? duration : Math.min(current, duration)));
        }
    }, [duration, setAudioTrimEnd, setAudioTrimStart, trimKey]);

    useEffect(() => {
        previewTouchedRef.current = false;
        if (!nodeId || !trimKey) return;
        return () => {
            if (previewTouchedRef.current) playback.stop(nodeId);
        };
    }, [nodeId, playback, trimKey]);

    useEffect(() => {
        if (!trimKey || !nodeId || !playbackSource || duration > 0) return;
        previewTouchedRef.current = true;
        void playback.seek(nodeId, 0, playbackSource).catch(() => undefined);
    }, [duration, nodeId, playback, playbackSource, trimKey]);

    useEffect(() => {
        if (!playing || !nodeId || audioTrimEnd <= 0) return;
        const endMs = Math.round(audioTrimEnd * 1000);
        let frame = 0;
        const checkEnd = () => {
            if (playback.getCurrentTimeMs(nodeId) >= endMs) {
                playback.pause(nodeId);
                return;
            }
            frame = requestAnimationFrame(checkEnd);
        };
        frame = requestAnimationFrame(checkEnd);
        return () => cancelAnimationFrame(frame);
    }, [audioTrimEnd, nodeId, playback, playing]);

    const seekPreview = useCallback(
        (seconds: number) => {
            if (!nodeId || !playbackSource) return;
            previewTouchedRef.current = true;
            if (playback.getSnapshot(nodeId).phase === "playing") playback.pause(nodeId);
            void playback.seek(nodeId, Math.round(seconds * 1000), playbackSource);
        },
        [nodeId, playback, playbackSource],
    );

    const pausePreview = useCallback(() => {
        if (nodeId) playback.pause(nodeId);
    }, [nodeId, playback]);

    const togglePreview = useCallback(async () => {
        if (!nodeId || !playbackSource) return;
        previewTouchedRef.current = true;
        const latest = playback.getSnapshot(nodeId);
        if (latest.phase === "playing") {
            playback.pause(nodeId);
            return;
        }
        const startMs = Math.round(audioTrimStart * 1000);
        const endMs = Math.round(audioTrimEnd * 1000);
        const outsideRange = latest.currentTimeMs < startMs || (endMs > 0 && latest.currentTimeMs >= endMs);
        const needsSeek = latest.phase === "idle" || latest.phase === "ended" || latest.phase === "error" || latest.phase === "loading" || outsideRange;
        try {
            if (needsSeek) await playback.seek(nodeId, startMs, playbackSource);
            await playback.toggle(playbackSource);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "音频试听失败");
        }
    }, [audioTrimEnd, audioTrimStart, message, nodeId, playback, playbackSource]);

    const extractingAudioRef = useRef(new Set<string>());
    const extractAudio = useCallback(async (node: CanvasNodeData, trim?: AudioClip, overrideDurationSeconds?: number) => {
        if (extractingAudioRef.current.has(node.id)) return;
        extractingAudioRef.current.add(node.id);
        if (trim) setTrimmingAudio(true);
        const hideLoading = message.loading(trim ? "正在截取音频..." : "正在分离音频...", 0);
        try {
            const effectiveDuration =
                typeof overrideDurationSeconds === "number" && Number.isFinite(overrideDurationSeconds) && overrideDurationSeconds > 0
                    ? overrideDurationSeconds
                    : duration > 0
                      ? duration
                      : undefined;
            const file = await media.audio(node, trim, effectiveDuration);
            if (signal.aborted) return;
            const audio = await uploadMediaFile(file, "audio");
            const size = NODE_DEFAULT_SIZE[CanvasNodeType.Audio];
            const id = nanoid();
            if (!editor.appendDerived(node, [{
                id, type: CanvasNodeType.Audio, title: file.name, width: size.width, height: size.height,
                position: { x: node.position.x + node.width + 96, y: node.position.y + (node.height - size.height) / 2 },
                metadata: { ...audioMetadata(audio), originalFileName: file.name },
            }])) return;
            editor.select([id]);
            return id;
        } catch (error) {
            if (!signal.aborted) message.error(error instanceof Error ? error.message : "音频处理失败");
        } finally {
            extractingAudioRef.current.delete(node.id);
            hideLoading();
            if (trim && !signal.aborted) setTrimmingAudio(false);
        }
    }, [duration, editor, media, message, signal, setTrimmingAudio]);

    return {
        extractAudio,
        start: audioTrimStart,
        end: audioTrimEnd,
        duration,
        playing,
        tooShort: Math.round((audioTrimEnd - audioTrimStart) * 100) < 50,
        seekPreview,
        pausePreview,
        togglePreview,
    };
}

export type CanvasAudioTrimModel = ReturnType<typeof useCanvasAudioTrim>;
