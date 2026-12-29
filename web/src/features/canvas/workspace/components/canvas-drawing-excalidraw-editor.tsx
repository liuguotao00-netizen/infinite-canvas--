import { forwardRef, useImperativeHandle, useRef } from "react";
import { Excalidraw, exportToBlob, getNonDeletedElements, serializeAsJSON } from "@excalidraw/excalidraw";
import type { ExcalidrawImperativeAPI, ExcalidrawInitialDataState } from "@excalidraw/excalidraw/types";
import "@excalidraw/excalidraw/index.css";

import type { CanvasColorTheme } from "@/shared/lib/canvas-theme";

// 显式指向同源构建资产目录，避免 Excalidraw 在内网或弱网环境下请求公共 CDN 字体资源。
if (typeof window !== "undefined") {
    (window as Window & { EXCALIDRAW_ASSET_PATH?: string }).EXCALIDRAW_ASSET_PATH = "/excalidraw-assets/";
}

const DRAWING_RENDER_MAX_DIMENSION = 2048;
const DRAWING_RENDER_PADDING = 24;

/** 涂鸦画板导出保存结果（含矢量快照与白底高清 PNG Blob）。 */
export type CanvasDrawingSaveResult = {
    snapshot: unknown;
    shapeCount: number;
    blob: Blob | null;
    width: number;
    height: number;
};

export type CanvasDrawingEditorHandle = {
    createSave: () => Promise<CanvasDrawingSaveResult>;
};

export type CanvasDrawingEditorProps = {
    snapshot: unknown;
    colorTheme: CanvasColorTheme;
    onReady?: () => void;
};

/**
 * Excalidraw 涂鸦草图核心画板（通过 React.lazy 异步挂载，不进入主 bundle）：
 * - 固定 `langCode="zh-CN"` 并同步浅/深画布主题；
 * - 首次场景恢复完成后自动切到 `freedraw` 自由画笔；
 * - `createSave()` 序列化矢量 JSON 并导出最长边 2048px 白底高清 PNG Blob。
 */
export const CanvasDrawingExcalidrawEditor = forwardRef<CanvasDrawingEditorHandle, CanvasDrawingEditorProps>(
    function CanvasDrawingExcalidrawEditor({ snapshot, colorTheme, onReady }, ref) {
        const apiRef = useRef<ExcalidrawImperativeAPI | null>(null);
        const initializedRef = useRef(false);

        useImperativeHandle(
            ref,
            () => ({
                createSave: async () => {
                    const api = apiRef.current;
                    if (!api) {
                        throw new Error("画板尚未准备完成，请稍后再试");
                    }
                    const elements = api.getSceneElementsIncludingDeleted();
                    const appState = api.getAppState();
                    const files = api.getFiles();
                    const serialized = serializeAsJSON(elements, appState, files, "local");
                    const savedSnapshot = JSON.parse(serialized) as unknown;
                    const visibleElements = getNonDeletedElements(elements);
                    if (!visibleElements.length) {
                        return {
                            snapshot: savedSnapshot,
                            shapeCount: 0,
                            blob: null,
                            width: 0,
                            height: 0,
                        };
                    }

                    let outputWidth = 1;
                    let outputHeight = 1;
                    const blob = await exportToBlob({
                        elements: visibleElements,
                        appState: {
                            ...appState,
                            exportBackground: true,
                            exportWithDarkMode: false,
                            viewBackgroundColor: "#ffffff",
                        },
                        files,
                        mimeType: "image/png",
                        exportPadding: DRAWING_RENDER_PADDING,
                        getDimensions: (width: number, height: number) => {
                            const scale = Math.min(4, DRAWING_RENDER_MAX_DIMENSION / Math.max(1, width, height));
                            outputWidth = Math.max(1, Math.round(width * scale));
                            outputHeight = Math.max(1, Math.round(height * scale));
                            return { width: outputWidth, height: outputHeight, scale };
                        },
                    });

                    return {
                        snapshot: savedSnapshot,
                        shapeCount: visibleElements.length,
                        blob,
                        width: outputWidth,
                        height: outputHeight,
                    };
                },
            }),
            [],
        );

        const initialData: ExcalidrawInitialDataState =
            snapshot && typeof snapshot === "object"
                ? { ...(snapshot as ExcalidrawInitialDataState), scrollToContent: true }
                : { elements: [], appState: { viewBackgroundColor: "#ffffff" }, files: {}, scrollToContent: true };

        return (
            <Excalidraw
                initialData={initialData}
                langCode="zh-CN"
                theme={colorTheme}
                autoFocus
                excalidrawAPI={(api) => {
                    apiRef.current = api;
                }}
                onChange={() => {
                    const api = apiRef.current;
                    if (!api || initializedRef.current) return;
                    initializedRef.current = true;
                    api.setActiveTool({ type: "freedraw" });
                    onReady?.();
                }}
                UIOptions={{ canvasActions: { loadScene: false, saveToActiveFile: false } }}
            />
        );
    },
);
