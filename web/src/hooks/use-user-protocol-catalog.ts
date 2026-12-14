"use client";

import { useQuery } from "@tanstack/react-query";

import {
    catalogItemToBindableProtocol,
    fetchPluginProviderCatalog,
    USER_CUSTOM_CHANNEL_SCOPE,
    type PluginProviderCatalogItem,
} from "@/services/api/plugin-catalog";
import type { AdminChannelModelBindableProtocol } from "@/services/api/channel-models";
import { useUserStore } from "@/stores/use-user-store";

const USER_PROTOCOL_CATALOG_STALE_MS = 5 * 60_000;
const EMPTY_PROTOCOLS: AdminChannelModelBindableProtocol[] = [];

function toBindable(items: PluginProviderCatalogItem[]) {
    return items
        .filter((item) => item.enabled && !item.unavailableReason)
        .map(catalogItemToBindableProtocol);
}

/** 用户自定义渠道可选协议目录（user.custom-channel）。 */
export function useUserProtocolCatalog(enabled = true) {
    const userId = useUserStore((state) => state.user?.id) || "";
    const token = useUserStore((state) => state.token);
    const query = useQuery({
        queryKey: ["plugin-catalog", USER_CUSTOM_CHANNEL_SCOPE, userId],
        queryFn: async () => toBindable(await fetchPluginProviderCatalog(USER_CUSTOM_CHANNEL_SCOPE, undefined, token || undefined)),
        enabled: enabled && Boolean(userId) && Boolean(token),
        staleTime: USER_PROTOCOL_CATALOG_STALE_MS,
        refetchOnWindowFocus: false,
    });
    return {
        protocols: query.data ?? EMPTY_PROTOCOLS,
        loading: query.isLoading,
        error: query.error instanceof Error ? query.error.message : "",
    };
}
