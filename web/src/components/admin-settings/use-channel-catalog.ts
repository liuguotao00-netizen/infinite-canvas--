"use client";

import { useMemo } from "react";

import type { AdminModelChannel } from "@/services/api/admin";

import { collectChannelModels } from "./settings-normalize";

/**
 * 渠道目录的只读视图：可用模型。
 * 系统设置与公开配置两个页面共用，避免各自复制过滤逻辑。
 */
export function useChannelCatalog(channels: AdminModelChannel[]) {
    const models = useMemo(() => collectChannelModels(channels), [channels]);

    return {
        models,
        modelLabel: (model: string) => model,
    };
}
