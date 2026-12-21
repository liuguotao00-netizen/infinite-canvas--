"use client";

import { useMemo } from "react";

import { ProtocolUpstreamTag } from "@/features/admin/components/protocol-upstream-tag";
import { bindableProtocolSupportsCapability } from "@/features/admin/lib/channel-model-protocol-options";
import { protocolUpstreamKind, protocolUpstreamLabels, type ProtocolUpstreamKind } from "@/features/plugins";
import type { AdminChannelModelBindableProtocol } from "@/shared/api/channel-models";
import type { RequestProtocol } from "@/features/admin/services/api/request-protocols";

import { ChoiceBrowser } from "./choice-browser";

function protocolMeta(item: AdminChannelModelBindableProtocol, catalog: RequestProtocol[]) {
    const match = catalog.find((protocol) => protocol.providerId === item.providerId || protocol.id === item.pluginId);
    const provider =
        match?.manifest?.contributes?.providers?.find((entry) => entry.id === item.providerId) ||
        match?.manifest?.contributes?.providers?.[0];
    const create = provider?.create;
    const path = typeof create?.path === "string" ? `${create.method || "POST"} ${create.path}` : "";
    const contentType = typeof create?.contentType === "string" ? create.contentType : "";
    const author = match?.manifest?.author || match?.manifest?.name || item.pluginId || "";
    const rawKind = match?.upstreamKind;
    const upstreamKind = protocolUpstreamKind(rawKind === "official" || rawKind === "relay" ? (rawKind as ProtocolUpstreamKind) : undefined);
    const capabilities = provider?.capabilities;
    return {
        path,
        contentType,
        author,
        version: item.version || match?.version || "",
        poll: Boolean(provider?.poll),
        upstreamKind,
        media: (Array.isArray(capabilities) ? capabilities : item.capabilities || []).join(" / "),
    };
}

export function ModelProtocolBrowser({
    capability,
    protocols,
    requestProtocols = [],
    value,
    onChange,
    disabled,
    loading,
    error,
}: {
    capability?: string;
    protocols: AdminChannelModelBindableProtocol[];
    requestProtocols?: RequestProtocol[];
    value?: string;
    onChange?: (value: string) => void;
    disabled?: boolean;
    loading?: boolean;
    error?: string;
}) {
    const options = useMemo(
        () =>
            protocols
                .filter((protocol) => bindableProtocolSupportsCapability(protocol, capability || ""))
                .map((protocol) => {
                    const meta = protocolMeta(protocol, requestProtocols);
                    const unavailableReason = protocol.unavailableReason?.trim() || (!protocol.enabled ? "协议当前不可用" : "");
                    return {
                        value: protocol.providerId,
                        label: protocol.label?.trim() || protocol.providerId,
                        badge: <ProtocolUpstreamTag kind={meta.upstreamKind} />,
                        subtitle: unavailableReason || meta.path || protocol.providerId,
                        vendor: meta.author,
                        disabled: !protocol.enabled,
                        searchText: [protocol.providerId, protocol.pluginId, protocol.version, meta.path, meta.author, unavailableReason, protocolUpstreamLabels[meta.upstreamKind]].filter(Boolean).join(" "),
                        details: [
                            ...(meta.version ? [{ label: "当前安装版本", value: meta.version }] : []),
                            { label: "上游", value: <ProtocolUpstreamTag kind={meta.upstreamKind} /> },
                            { label: "请求", value: <code>{meta.path || "—"}</code> },
                            { label: "请求体", value: meta.contentType || "—" },
                            { label: "响应", value: meta.poll ? "异步轮询" : "同步响应" },
                            { label: "能力", value: meta.media || "—" },
                            { label: "协议 ID", value: protocol.providerId },
                            ...(unavailableReason ? [{ label: "不可用", value: unavailableReason }] : []),
                        ],
                    };
                }),
        [capability, protocols, requestProtocols, value],
    );

    return (
        <ChoiceBrowser
            key={capability || "all"}
            label="调用协议"
            placeholder="搜索协议名称、厂商或请求路径"
            value={value}
            onChange={onChange}
            options={options}
            disabled={disabled}
            loading={loading}
            error={error}
        />
    );
}
