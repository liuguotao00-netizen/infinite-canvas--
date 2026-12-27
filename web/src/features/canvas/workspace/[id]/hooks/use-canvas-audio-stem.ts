import { startTransition, useCallback, useEffect, useRef, useState } from "react";
import { nanoid } from "nanoid";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import {
    AUDIO_STEM_LABELS,
    AUDIO_STEM_MAX_BYTES,
    AUDIO_STEM_MAX_SECONDS,
    audioStemSourceIdentity,
    type AudioStemProgress,
    type AudioStemSelection,
    type AudioStemTask,
} from "../../../media/domain/audio-stem";
import type { CanvasSession } from "./use-canvas-editor";
import type { CanvasPageState } from "./use-canvas-page-state";

type CanvasAudioStemDeps = Pick<CanvasPageState,
    | "message" | "audioStemNodeId" | "setAudioStemNodeId" | "nodesRef"
    | "setSelectedNodeIds" | "setSelectedConnectionId" | "projectId"
>;

const SOURCE_LIMIT_DETAIL = "仅支持 3 分钟以内、128 MiB 以下的音频，请先裁剪";

function sourceBlocked(node: CanvasNodeData | undefined): boolean {
    return (
        !node ||
        node.type !== CanvasNodeType.Audio ||
        Boolean(node.metadata?.locked) ||
        node.metadata?.status === "loading" ||
        Boolean(node.metadata?.fileUpload) ||
        (!node.metadata?.storageKey?.trim() && !node.metadata?.content?.trim())
    );
}

function sourceOversized(node: CanvasNodeData) {
    return (node.metadata?.durationMs || 0) > AUDIO_STEM_MAX_SECONDS * 1000 || (node.metadata?.bytes || 0) > AUDIO_STEM_MAX_BYTES;
}

/** 人声/伴奏分离弹窗与后台任务编排：试听、进度与原子派生提交由会话媒体服务负责。 */
export function useCanvasAudioStem(page: CanvasAudioStemDeps, { audioStem, signal }: CanvasSession) {
    const { message, audioStemNodeId, setAudioStemNodeId, nodesRef, setSelectedNodeIds, setSelectedConnectionId, projectId } = page;
    const [task, setTask] = useState<AudioStemTask | null>(null);
    const [error, setError] = useState("");
    const controllerRef = useRef<AbortController | null>(null);
    const lifetimeRef = useRef(0);

    useEffect(() => {
        lifetimeRef.current += 1;
        setAudioStemNodeId(null);
        setError("");
        setTask(null);
        return () => {
            lifetimeRef.current += 1;
            controllerRef.current?.abort(new DOMException("画布或源音频已变化，请重新分离", "AbortError"));
        };
    }, [projectId, setAudioStemNodeId]);

    useEffect(() => {
        const abort = () => controllerRef.current?.abort(new DOMException("画布已关闭", "AbortError"));
        signal.addEventListener("abort", abort);
        return () => signal.removeEventListener("abort", abort);
    }, [signal]);

    const close = useCallback(() => {
        setError("");
        setAudioStemNodeId(null);
    }, [setAudioStemNodeId]);

    const open = useCallback(
        (node: CanvasNodeData) => {
            if (controllerRef.current) {
                message.info("音频正在后台分离，可在左下角查看进度或取消");
                return;
            }
            if (sourceBlocked(node)) {
                if (node.type === CanvasNodeType.Audio && !node.metadata?.locked && !node.metadata?.fileUpload && node.metadata?.status !== "loading") {
                    message.error("找不到原始音频，请重新上传");
                }
                return;
            }
            const capability = audioStem.capability();
            if (!capability.available) {
                message.error(capability.reason || "当前环境不支持本机音频分离");
                return;
            }
            setError(sourceOversized(node) ? SOURCE_LIMIT_DETAIL : "");
            setAudioStemNodeId(node.id);
        },
        [audioStem, message, setAudioStemNodeId],
    );

    const run = useCallback(
        async (selection: AudioStemSelection, sourceNodeId = audioStemNodeId) => {
            if (!sourceNodeId || controllerRef.current) return;
            const failBeforeStart = (detail: string) => {
                if (audioStemNodeId) setError(detail);
                else setTask((current) => (current?.nodeId === sourceNodeId ? { ...current, status: "failed", detail } : current));
            };
            const source = nodesRef.current.find((node) => node.id === sourceNodeId);
            if (sourceBlocked(source)) {
                failBeforeStart("源音频当前不可处理，请重新选择可用音频");
                return;
            }
            const capability = audioStem.capability();
            if (!capability.available) {
                failBeforeStart(capability.reason || "当前环境不支持本机音频分离");
                return;
            }
            if (sourceOversized(source!)) {
                failBeforeStart(SOURCE_LIMIT_DETAIL);
                return;
            }
            const controller = new AbortController();
            controllerRef.current = controller;
            const lifetime = lifetimeRef.current;
            const sourceKey = audioStemSourceIdentity(source!.metadata);
            const taskId = nanoid();
            const check = () => {
                controller.signal.throwIfAborted();
                audioStem.checkSource(source!.id, sourceKey);
                if (lifetime !== lifetimeRef.current) throw new DOMException("画布已切换", "AbortError");
            };
            // 不等待推理完成才发现源失效；尽早停止模型下载和持有推理模型的 Worker。
            const guard = window.setInterval(() => {
                try {
                    check();
                } catch (reason) {
                    controller.abort(reason);
                }
            }, 250);

            setError("");
            setAudioStemNodeId(null);
            setTask({
                id: taskId,
                nodeId: source!.id,
                title: source!.title || "音频",
                selection,
                status: "running",
                progress: { phase: "reading", percent: 0 },
                resultIds: [],
            });
            const updateProgress = (progress: AudioStemProgress) => {
                if (controller.signal.aborted || lifetime !== lifetimeRef.current) return;
                startTransition(() =>
                    setTask((current) => {
                        if (current?.id !== taskId || current.status !== "running") return current;
                        if (current.progress.phase === progress.phase && current.progress.percent === progress.percent) return current;
                        return { ...current, progress };
                    }),
                );
            };

            try {
                const result = await audioStem.run(source!, {
                    selection,
                    signal: controller.signal,
                    onProgress: updateProgress,
                });
                if (lifetime !== lifetimeRef.current) return;
                setTask((current) =>
                    current?.id === taskId
                        ? { ...current, status: "succeeded", detail: result.detail, resultIds: result.nodeIds, progress: { phase: "saving", percent: 100 } }
                        : current,
                );
                if (result.nodeIds.length) {
                    setSelectedNodeIds(new Set([result.nodeIds[0]]));
                    setSelectedConnectionId(null);
                }
                message.success(selection === "both" ? "已生成人声与伴奏节点" : `已生成${AUDIO_STEM_LABELS[selection]}节点`);
            } catch (reason) {
                if (lifetime !== lifetimeRef.current) return;
                const cancelled = controller.signal.aborted || (reason instanceof Error && reason.name === "AbortError");
                const detail = reason instanceof Error && reason.message ? reason.message : cancelled ? "分离已取消" : "音频分离失败";
                setTask((current) => (current?.id === taskId ? { ...current, status: cancelled ? "cancelled" : "failed", detail } : current));
                if (!cancelled) message.error(detail);
            } finally {
                window.clearInterval(guard);
                if (controllerRef.current === controller) controllerRef.current = null;
            }
        },
        [audioStem, audioStemNodeId, message, nodesRef, setAudioStemNodeId, setSelectedConnectionId, setSelectedNodeIds],
    );

    const cancel = useCallback(() => {
        if (!controllerRef.current) return;
        setTask((current) => (current?.status === "running" ? { ...current, status: "cancelling" } : current));
        controllerRef.current.abort(new DOMException("已取消分离", "AbortError"));
    }, []);

    const dismissTask = useCallback(() => {
        if (!controllerRef.current) setTask(null);
    }, []);

    const retry = useCallback(() => {
        if (task && task.status !== "running" && task.status !== "cancelling") void run(task.selection, task.nodeId);
    }, [run, task]);

    return { task, error, open, close, run, cancel, dismissTask, retry };
}

export type CanvasAudioStemModel = ReturnType<typeof useCanvasAudioStem>;
