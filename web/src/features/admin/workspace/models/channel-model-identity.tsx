"use client";

import { Tag, Typography } from "antd";

import { ModelLogo } from "@/shared/components/workbench/model-logo";
import type { AdminChannelModelListItem } from "@/shared/api/channel-models";

const capabilityNames: Record<string, string> = { text: "文本", image: "图片", video: "视频", audio: "音频", "": "待配置" };

export function ChannelModelIdentity({ item }: { item: AdminChannelModelListItem }) {
    const name = item.displayName?.trim() || "未分类";
    const secondary = [
        name !== item.modelKey ? item.modelKey : "",
        item.providerModelKey && item.providerModelKey !== item.modelKey ? `上游 ${item.providerModelKey}` : "",
    ]
        .filter(Boolean)
        .join(" · ");

    return (
        <div className="flex min-w-0 items-center gap-2">
            <span className="admin-channel-model-icon">
                <ModelLogo icon={item.icon} size={18} />
            </span>
            <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-1.5">
                    <Tag className="!m-0 shrink-0">{capabilityNames[item.capability] || item.capability || "—"}</Tag>
                    <Typography.Text className="truncate" title={name}>
                        {name}
                    </Typography.Text>
                </div>
                {secondary ? (
                    <Typography.Text type="secondary" className="block truncate font-mono text-xs" title={secondary}>
                        {secondary}
                    </Typography.Text>
                ) : null}
            </div>
        </div>
    );
}