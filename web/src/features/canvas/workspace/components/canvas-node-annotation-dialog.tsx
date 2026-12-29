import { useMemo } from "react";

import {
    ImageAnnotationDialog,
    type ImageAnnotationEditPayload,
    type ImageAnnotationMode,
    type ImageAnnotationSourceLoader,
} from "@/shared/components/workbench/image-annotation-dialog";
import type { AiConfig } from "@/shared/lib/model-config-pure";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { buildGenerationConfig } from "../../generation/domain/config";

export type CanvasImageAnnotationMode = ImageAnnotationMode;
export type CanvasImageAnnotationEditPayload = ImageAnnotationEditPayload;

type CanvasNodeAnnotationDialogProps = {
    open: boolean;
    mode: CanvasImageAnnotationMode;
    node: CanvasNodeData | null;
    dataUrl?: string;
    config: AiConfig;
    /** 由画布唯一组合根 `use-canvas-editor.ts` 经 `CanvasPageModel` 显式注入的同源图片加载器。 */
    loadImageSource: ImageAnnotationSourceLoader;
    onClose: () => void;
    onMissingConfig?: () => void;
    onSaveAnnotated: (blob: Blob, width: number, height: number) => void | Promise<void>;
    onSubmitAnnotationEdit: (payload: CanvasImageAnnotationEditPayload) => void | Promise<void>;
};

/**
 * 画布节点涂鸦标注 & 按标注改图弹窗薄适配层：
 * - 复用 `@/shared/components/workbench/image-annotation-dialog` 共享纯组件，彻底消除与工作台双轨；
 * - 同源图片加载器通过 `loadImageSource` prop 由唯一组合根 `use-canvas-editor.ts` 显式注入，零全局单例与零直连适配器。
 */
export function CanvasNodeAnnotationDialog({
    open,
    mode,
    node,
    dataUrl,
    config,
    loadImageSource,
    onClose,
    onMissingConfig,
    onSaveAnnotated,
    onSubmitAnnotationEdit,
}: CanvasNodeAnnotationDialogProps) {
    const rawUrl = dataUrl || node?.metadata?.content || node?.metadata?.previewContent || "";
    const storageKey = node?.metadata?.storageKey;
    const mergedConfig = useMemo(() => buildGenerationConfig(config, node ?? undefined, "image"), [config, node]);
    const initialModel = mergedConfig.imageModel || mergedConfig.model;
    const initialChannelId = mergedConfig.imageChannelId || mergedConfig.activeChannelId || "";

    return (
        <ImageAnnotationDialog
            open={open}
            mode={mode}
            sourceUrl={rawUrl}
            storageKey={storageKey}
            resetKey={`${mode}:${node?.id || ""}:${storageKey || ""}:${rawUrl}`}
            config={mergedConfig}
            initialModel={initialModel}
            initialChannelId={initialChannelId}
            loadImageSource={loadImageSource}
            onClose={onClose}
            onMissingConfig={onMissingConfig}
            onSaveAnnotated={onSaveAnnotated}
            onSubmitAnnotationEdit={onSubmitAnnotationEdit}
        />
    );
}
