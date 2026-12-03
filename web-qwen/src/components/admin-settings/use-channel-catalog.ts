"use client";

import { useMemo } from "react";

import { useAutoDLWorkflowNames } from "@/hooks/use-autodl-workflow";
import type { AdminModelChannel } from "@/services/api/admin";

import { collectChannelModels, collectChannelWorkflows } from "./settings-normalize";

type ChannelDraft = { protocol?: string; baseUrl?: string };

/**
 * 渠道目录的只读视图：可用模型、工作流、AutoDL 模型显示名。
 * 系统设置与公开配置两个页面共用，避免各自复制过滤逻辑。
 */
export function useChannelCatalog(channels: AdminModelChannel[], draft?: ChannelDraft) {
    const models = useMemo(() => collectChannelModels(channels), [channels]);
    const workflows = useMemo(() => collectChannelWorkflows(channels), [channels]);
    const getWorkflowName = useAutoDLWorkflowNames(draft ? [...channels, draft] : channels);

    return {
        models,
        workflows,
        modelLabel: (model: string, channel?: ChannelDraft | null) => getWorkflowName(model, channel),
    };
}
