"use client";

import { useMemo } from "react";
import { App } from "antd";
import { useNavigate } from "react-router";

import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useAssetStore } from "@/features/asset-state";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasAgentConfig } from "@/shared/types/canvas";
import { useCanvasDocumentStore, type CanvasDocumentStore } from "./use-canvas-document-store";
import { useCanvasUiStore, type CanvasUiStore } from "./use-canvas-ui-store";
import { useCanvasDialogStore, type CanvasDialogStore } from "./use-canvas-dialog-store";
import { useCanvasGenerationStore, type CanvasGenerationStore } from "./use-canvas-generation-store";

type CanvasSharedState = ReturnType<typeof useCanvasSharedState>;

function useCanvasSharedState(agentConfig: CanvasDocumentStore["agentConfig"]) {
    const { message } = App.useApp();
    const authReady = useUserStore((state) => state.isReady);
    const authUser = useUserStore((state) => state.user);
    const navigate = useNavigate();
    const config = useConfigStore((state) => state.config);
    const effectiveConfig = useEffectiveConfig();
    const isAiConfigReady = useConfigStore((state) => state.isAiConfigReady);
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const cleanupAssetImages = useAssetStore((state) => state.cleanupImages);
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const resolvedAgentConfig = useMemo<CanvasAgentConfig>(
        () => {
            const defaults = { textApiMode: "chat" as const, autoGenerateMedia: false };
            return agentConfig ? { ...defaults, ...agentConfig } : {
                textApiMode: "chat",
                autoGenerateMedia: false,
                imageQuality: effectiveConfig.quality,
                imageSize: effectiveConfig.size,
                vquality: effectiveConfig.vquality,
                videoSize: effectiveConfig.videoSize,
            };
        },
        [agentConfig, effectiveConfig.quality, effectiveConfig.size, effectiveConfig.videoSize, effectiveConfig.vquality],
    );
    const agentEffectiveConfig = useMemo(
        () => ({ ...effectiveConfig, quality: resolvedAgentConfig.imageQuality, size: resolvedAgentConfig.imageSize, vquality: resolvedAgentConfig.vquality, videoSize: resolvedAgentConfig.videoSize, count: "1", canvasImageCount: "1" }),
        [effectiveConfig, resolvedAgentConfig],
    );
    return {
        message,
        authReady,
        authUser,
        navigate,
        config,
        effectiveConfig,
        isAiConfigReady,
        openConfigDialog,
        cleanupAssetImages,
        colorTheme,
        theme,
        resolvedAgentConfig,
        agentEffectiveConfig,
    } as const;
}

/**
 * 画布页面状态组合根：由文档 / 选择 UI / 对话框 / 生成队列四个领域 store 组成，
 * 不再由单一 hook 平铺持有 150+ 状态键；子 hook 只通过显式 Pick 依赖消费领域字段。
 */
export function useCanvasPageState(projectId: string) {
    const document = useCanvasDocumentStore(projectId);
    const ui = useCanvasUiStore();
    const dialogs = useCanvasDialogStore();
    const generation = useCanvasGenerationStore(document.nodes);
    const shared = useCanvasSharedState(document.agentConfig);
    return { projectId, ...document, ...ui, ...dialogs, ...generation, ...shared } as const;
}

export type CanvasPageState = CanvasDocumentStore & CanvasUiStore & CanvasDialogStore & CanvasGenerationStore & CanvasSharedState & { projectId: string };
