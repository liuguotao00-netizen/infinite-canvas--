"use client";

import { Select } from "antd";

import { emptyReferenceMediaTransport, type ReferenceMediaTransport } from "@/features/admin/lib/media-transport";

const CHANNEL_TRANSPORT_OPTIONS = [
    { value: "protocol", label: "协议默认" },
    { value: "url", label: "URL" },
    { value: "base64", label: "Base64" },
];

const FIELDS = [
    ["image", "参考图片"],
    ["video", "参考视频"],
    ["audio", "参考音频"],
] as const;

type Props = {
    value?: ReferenceMediaTransport;
    onChange?: (value: ReferenceMediaTransport) => void;
};

export function ChannelMediaTransportFields({ value, onChange }: Props) {
    const model = normalizeValue(value);
    return (
        <div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                {FIELDS.map(([kind, label]) => (
                    <label key={kind} className="flex flex-col gap-2">
                        <span>{label}</span>
                        <Select
                            aria-label={`${label}发送方式`}
                            value={model[kind] || "protocol"}
                            onChange={(mode) => onChange?.({ ...model, [kind]: mode })}
                            options={CHANNEL_TRANSPORT_OPTIONS}
                        />
                    </label>
                ))}
            </div>
            <p className="mt-3 text-sm text-zinc-500 dark:text-zinc-400">
                设置发给上游的参考素材方式，不影响生成结果的返回格式。URL 使用素材访问链接；Base64 内嵌文件内容。
            </p>
        </div>
    );
}

function normalizeValue(value?: ReferenceMediaTransport) {
    const defaults = emptyReferenceMediaTransport();
    return {
        image: value?.image || defaults.image,
        video: value?.video || defaults.video,
        audio: value?.audio || defaults.audio,
    };
}