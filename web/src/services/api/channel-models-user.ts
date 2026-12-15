import { sanitizeChannelModelCatalogItem } from "@/lib/channel-model-catalog";
import { LOCAL_CHANNEL_DENIED_MESSAGE, LOGIN_REQUIRED_MESSAGE } from "@/lib/auth-gate";
import type { ChannelModelCatalogItem } from "@/services/api/channel-models";
import { apiPost } from "@/services/api/request";
import type { LocalModelChannel } from "@/stores/use-config-store";

export type ChannelModelFetchResult = { models: string[]; catalog: ChannelModelCatalogItem[] };

export async function fetchChannelModelsViaBackend(
    channel: Pick<LocalModelChannel, "baseUrl" | "apiKey" | "apiFormat">,
    token: string,
): Promise<ChannelModelFetchResult> {
    if (!token) throw new Error(LOGIN_REQUIRED_MESSAGE);
    const payload = await apiPost<{ models?: unknown[] }>(
        "/api/v1/ai/models",
        {
            baseUrl: channel.baseUrl,
            apiKey: channel.apiKey,
            apiFormat: channel.apiFormat === "gemini" ? "gemini" : "openai",
        },
        token,
    );
    const catalog = (payload.models || []).map(sanitizeChannelModelCatalogItem).filter((item): item is ChannelModelCatalogItem => Boolean(item));
    const models = catalog.map((item) => item.id).sort((a, b) => a.localeCompare(b));
    if (!models.length) throw new Error("上游模型列表为空");
    return { models, catalog };
}

export function channelModelsAuthErrorMessage(error: unknown) {
    const message = error instanceof Error ? error.message : String(error);
    if (message.includes("未登录") || message.includes(LOGIN_REQUIRED_MESSAGE)) return LOGIN_REQUIRED_MESSAGE;
    if (message.includes("本地直连") || message.includes(LOCAL_CHANNEL_DENIED_MESSAGE)) return LOCAL_CHANNEL_DENIED_MESSAGE;
    return message;
}