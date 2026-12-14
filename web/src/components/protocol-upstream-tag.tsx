"use client";

import { CheckCircleOutlined, SwapOutlined } from "@ant-design/icons";

import { protocolUpstreamKind, protocolUpstreamLabels, type ProtocolUpstreamKind } from "@/lib/plugins/protocol-upstream";

export function ProtocolUpstreamTag({ kind }: { kind?: ProtocolUpstreamKind | string }) {
    const upstream = protocolUpstreamKind(kind === "official" ? "official" : kind === "relay" ? "relay" : undefined);
    const official = upstream === "official";
    return (
        <span
            title={official ? "对接模型厂商的官方接口" : "第三方、兼容或尚未确认的接口"}
            className={`inline-flex shrink-0 items-center gap-1 whitespace-nowrap rounded-sm px-1.5 py-0.5 text-[10px] font-medium leading-4 ${
                official ? "bg-emerald-500/10 text-emerald-600" : "bg-amber-500/10 text-amber-700"
            }`}
        >
            {official ? <CheckCircleOutlined className="text-[11px]" /> : <SwapOutlined className="text-[11px]" />}
            {protocolUpstreamLabels[upstream]}
        </span>
    );
}
