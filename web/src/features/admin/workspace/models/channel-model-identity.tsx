import { Tag, Typography } from "antd";

import { formatAdminCapabilityLabel } from "@/features/admin/lib/capability-labels";
import { ModelLogo } from "@/shared/components/workbench/model-logo";
import type { AdminChannelModelListItem } from "@/features/admin/services/channel-models";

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
            <span className="grid h-8 w-8 shrink-0 place-items-center rounded-lg bg-black/[0.03] dark:bg-white/[0.06]">
                <ModelLogo icon={item.icon} size={18} />
            </span>
            <div className="min-w-0 flex-1">
                <div className="flex min-w-0 items-center gap-1.5">
                    <Tag className="!m-0 shrink-0">{formatAdminCapabilityLabel(item.capability, item.capability || "待配置")}</Tag>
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