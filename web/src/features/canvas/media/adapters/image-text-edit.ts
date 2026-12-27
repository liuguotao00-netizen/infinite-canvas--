import type { CanvasImageTask } from "@/shared/api/image";
import { runCanvasTextTask } from "@/shared/api/generation-task/generation-task";
import { parseBackendGenerationResult } from "@/shared/api/generation-task/generation-task-media";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import { imageToDataUrl } from "@/shared/media/image-storage";
import { createCanvasImageTask } from "@/shared/runtime-bridge";
import type { CanvasNodeData } from "@/shared/types/canvas";
import type { ReferenceImage } from "@/shared/types/image";
import {
    buildImageTextDetectionMessages,
    IMAGE_TEXT_DETECTION_PROMPT,
    imageTextEditModel,
} from "../domain/image-text-edit";

/** 文字模型识图适配器：把节点原图转为可发送参考图，复用现有文本任务通道与取消/错误语义。 */
export async function detectCanvasImageText(input: {
    config: AiConfig;
    node: CanvasNodeData;
    projectId: string;
    signal: AbortSignal;
}): Promise<string> {
    input.signal.throwIfAborted();
    const model = imageTextEditModel(input.config);
    const resolved: AiConfig = { ...input.config, model, textModel: model };
    const url = await imageToDataUrl({ url: input.node.metadata?.content, storageKey: input.node.metadata?.storageKey });
    input.signal.throwIfAborted();
    const task = await runCanvasTextTask({
        config: resolved,
        model,
        prompt: IMAGE_TEXT_DETECTION_PROMPT,
        messages: buildImageTextDetectionMessages(url),
        signal: input.signal,
        source: "canvas",
        sourceId: input.projectId,
        nodeId: `${input.node.id}-text-detect`,
    });
    const direct = typeof task.text === "string" ? task.text : "";
    if (direct.trim()) return direct;
    const parsed = parseBackendGenerationResult(task);
    return typeof parsed.text === "string" ? parsed.text : "";
}

/** 图片 edit 任务提交适配器：复用统一图片任务入口，结果落盘仍由 generation-runtime 驱动。 */
export function submitCanvasImageTextEditTask(input: {
    config: AiConfig;
    prompt: string;
    reference: ReferenceImage;
    projectId: string;
    nodeId: string;
    clientTaskId: string;
    signal: AbortSignal;
    onServerTask?: () => void;
    generation?: CanvasImageTask["generation"];
}): Promise<CanvasImageTask> {
    return createCanvasImageTask(
        { ...input.config, count: "1" },
        input.prompt,
        [input.reference],
        {
            signal: input.signal,
            onServerTask: input.onServerTask,
            nodeId: input.nodeId,
            sourceId: input.projectId,
            clientTaskId: input.clientTaskId,
            generation: input.generation,
        },
    );
}
