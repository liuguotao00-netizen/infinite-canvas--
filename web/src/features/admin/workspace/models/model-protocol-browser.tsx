import { Segmented } from "antd";
import { useMemo, useState } from "react";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { ProtocolUpstreamTag } from "@/features/admin/components/protocol-upstream-tag";
import { bindableProtocolSupportsCapability } from "@/features/admin/lib/channel-model-protocol-options";
import { protocolUpstreamKind, protocolUpstreamLabels, type ProtocolUpstreamKind } from "@/features/plugins";
import type { AdminChannelModelBindableProtocol } from "@/features/admin/services/channel-models";
import type { RequestProtocol } from "@/features/admin/services/api/request-protocols";

import { ChoiceBrowser } from "./choice-browser";

type ProtocolSourceTab = "all" | "official" | "relay" | "custom";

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
    const isCustom = Boolean(match && match.readOnly === false);
    const sourceTab: Exclude<ProtocolSourceTab, "all"> = isCustom ? "custom" : upstreamKind === "official" ? "official" : "relay";
    const capabilities = provider?.capabilities;
    return {
        path,
        contentType,
        author,
        version: item.version || match?.version || "",
        poll: Boolean(provider?.poll),
        upstreamKind,
        sourceTab,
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
    inDrawer = false,
}: {
    capability?: string;
    protocols: AdminChannelModelBindableProtocol[];
    requestProtocols?: RequestProtocol[];
    value?: string;
    onChange?: (value: string) => void;
    disabled?: boolean;
    loading?: boolean;
    error?: string;
    inDrawer?: boolean;
}) {
    const [sourceTab, setSourceTab] = useState<ProtocolSourceTab>("all");

    const allOptions = useMemo(
        () =>
            protocols
                .filter((protocol) => bindableProtocolSupportsCapability(protocol, capability || ""))
                .map((protocol) => {
                    const meta = protocolMeta(protocol, requestProtocols);
                    const unavailableReason = protocol.unavailableReason?.trim() || (!protocol.enabled ? "协议当前不可用" : "");
                    return {
                        value: protocol.providerId,
                        label: protocol.label?.trim() || protocol.providerId,
                        icon: <AdminProtocolIcon id={protocol.providerId} name={protocol.label} author={meta.author} size="sm" />,
                        badge: <ProtocolUpstreamTag kind={meta.upstreamKind} />,
                        subtitle: unavailableReason || meta.path || protocol.providerId,
                        vendor: meta.author,
                        sourceTab: meta.sourceTab,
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
        [capability, protocols, requestProtocols],
    );

    const counts = useMemo(() => {
        let official = 0;
        let relay = 0;
        let custom = 0;
        for (const item of allOptions) {
            if (item.sourceTab === "official") official += 1;
            else if (item.sourceTab === "relay") relay += 1;
            else custom += 1;
        }
        return { all: allOptions.length, official, relay, custom };
    }, [allOptions]);

    const options = useMemo(
        () => (sourceTab === "all" ? allOptions : allOptions.filter((item) => item.sourceTab === sourceTab)),
        [allOptions, sourceTab],
    );

    return (
        <div className={inDrawer ? "flex h-full min-h-0 flex-col gap-2.5" : "space-y-2.5"}>
            <Segmented<ProtocolSourceTab>
                size="small"
                value={sourceTab}
                onChange={(next) => setSourceTab(next)}
                options={[
                    { value: "all", label: `全部 (${counts.all})` },
                    { value: "official", label: `官方内置 (${counts.official})` },
                    { value: "relay", label: `聚合中转 (${counts.relay})` },
                    { value: "custom", label: `自定义 (${counts.custom})` },
                ]}
            />
            <div className={inDrawer ? "min-h-0 flex-1" : undefined}>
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
                    inDrawer={inDrawer}
                />
            </div>
        </div>
    );
}
