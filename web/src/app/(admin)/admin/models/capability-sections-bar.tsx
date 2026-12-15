"use client";

import { Segmented } from "antd";

export type CapabilitySectionView = "parameters" | "inputs" | "templates";

/** 对齐影策：分段 + 右侧当前协议名 */
export function CapabilitySectionsBar({
    capability,
    view,
    onViewChange,
    protocolLabel,
    protocolVersion,
}: {
    capability: string;
    view: CapabilitySectionView;
    onViewChange: (view: CapabilitySectionView) => void;
    protocolLabel?: string;
    protocolVersion?: string;
}) {
    if (capability !== "image" && capability !== "video") return null;
    return (
        <div className="admin-capability-sections-bar">
            <Segmented
                aria-label={capability === "image" ? "图片能力分组" : "视频能力分组"}
                value={view}
                onChange={(key) => onViewChange(key as CapabilitySectionView)}
                options={[
                    { label: "生成参数", value: "parameters" },
                    { label: "输入素材", value: "inputs" },
                    { label: "能力模板", value: "templates" },
                ]}
            />
            {protocolLabel ? (
                <span className="admin-capability-sections-protocol">
                    {protocolLabel}
                    {protocolVersion ? <code title="插件发行版本">v{protocolVersion}</code> : null}
                </span>
            ) : null}
        </div>
    );
}