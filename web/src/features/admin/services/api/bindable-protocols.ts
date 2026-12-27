import { apiGet } from "@/shared/api/client";
import type { AdminChannelModelBindableProtocol } from "@/features/admin/services/channel-models";

type BindableProtocolsResponse = {
    protocols?: AdminChannelModelBindableProtocol[];
};

/**
 * 管理端模型可绑定协议：唯一数据源为渠道域投影。
 * GET /api/admin/channels/models/bindable-protocols?capability=...
 * 返回后端排序后的 data.protocols，含启停、不可用原因、版本、能力参数与六类工作流协议。
 */
export async function listAdminChannelModelBindableProtocols(capability?: string, signal?: AbortSignal) {
    const data = await apiGet<BindableProtocolsResponse>(
        "/api/admin/channels/models/bindable-protocols",
        capability ? { capability } : undefined,
        signal,
    );
    return Array.isArray(data.protocols) ? data.protocols : [];
}
