import { InputNumber, Select, Switch } from "antd";
import { memo } from "react";

import type { ReferenceMediaTransport } from "@/features/admin/lib/media-transport";

import { getPath, setPath, transportOptionsForKind, type CapabilityConfigRecord } from "./capability-config-utils";

type CapabilityReferencesSectionProps = {
    capability: string;
    config: CapabilityConfigRecord;
    patch: (mutator: (draft: CapabilityConfigRecord) => void) => void;
    channelMediaTransport?: ReferenceMediaTransport;
};

function bytesToMB(bytes: unknown): number {
    const n = Number(bytes) || 0;
    if (n <= 0) return 0;
    return Math.round((n / (1024 * 1024)) * 100) / 100;
}

function mbToBytes(mb: number | null | undefined): number {
    if (!mb || mb <= 0) return 0;
    return Math.round(mb * 1024 * 1024);
}

/** 能力配置“输入与限制”区：统一采用单轴设置行，按媒体类型配置数量、单文件上限（MB）、时长与发送方式。 */
export const CapabilityReferencesSection = memo(function CapabilityReferencesSection({ capability, config, patch, channelMediaTransport }: CapabilityReferencesSectionProps) {
    if (capability === "audio") {
        return (
            <div className="amd-panel-body text-xs opacity-60">
                音频模型无需配置输入素材限制。
            </div>
        );
    }
    const refsRoot = capability;
    const textVideoEnabled = Number(getPath(config, ["text", "references", "maxVideos"], 0)) > 0;

    return (
        <div className="amd-rows">
            {/* 图片参考 / 图片识别 */}
            <div className="amd-row">
                <span className="amd-row-k">{capability === "text" ? "图片识别" : "参考图"}</span>
                <div className="amd-row-v">
                    {capability === "video" ? (
                        <>
                            <span className="amd-inline-kv">
                                最少
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={Number(getPath(config, ["video", "references", "minImages"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "minImages"], value || 0))}
                                />
                            </span>
                            <span className="amd-sep-dot">·</span>
                        </>
                    ) : null}
                    <span className="amd-inline-kv">
                        最多
                        <InputNumber
                            size="small"
                            min={0}
                            style={{ width: 76 }}
                            value={Number(getPath(config, [refsRoot, "references", "maxImages"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImages"], value || 0))}
                        />
                        张
                    </span>
                    <span className="amd-sep-dot">·</span>
                    <span className="amd-inline-kv">
                        单图上限
                        <InputNumber
                            size="small"
                            min={0}
                            style={{ width: 76 }}
                            value={bytesToMB(getPath(config, [refsRoot, "references", "maxImageBytes"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImageBytes"], mbToBytes(value)))}
                        />
                        MB
                    </span>
                </div>
            </div>

            {/* 蒙版编辑（仅图片模型） */}
            {capability === "image" ? (
                <div className="amd-row">
                    <span className="amd-row-k">蒙版编辑</span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={Boolean(getPath(config, ["image", "references", "maskSupported"], false))}
                            onChange={(checked) => patch((draft) => setPath(draft, ["image", "references", "maskSupported"], checked))}
                        />
                        <span className="text-xs opacity-55">
                            {Boolean(getPath(config, ["image", "references", "maskSupported"], false)) ? "支持蒙版参考" : "关闭"}
                        </span>
                    </div>
                </div>
            ) : null}

            {/* 视频识别（文本模型） / 参考视频（视频模型） */}
            {capability === "text" ? (
                <div className="amd-row">
                    <span className="amd-row-k">视频识别</span>
                    <div className="amd-row-v">
                        <Switch
                            size="small"
                            checked={textVideoEnabled}
                            onChange={(checked) =>
                                patch((draft) => {
                                    const current = Number(getPath(draft, ["text", "references", "maxVideos"], 0));
                                    setPath(draft, ["text", "references", "maxVideos"], checked ? Math.max(1, current) : 0);
                                })
                            }
                        />
                        {textVideoEnabled ? (
                            <>
                                <span className="amd-inline-kv">
                                    最多
                                    <InputNumber
                                        size="small"
                                        min={1}
                                        style={{ width: 76 }}
                                        value={Number(getPath(config, ["text", "references", "maxVideos"], 1))}
                                        onChange={(value) => patch((draft) => setPath(draft, ["text", "references", "maxVideos"], Math.max(1, value || 1)))}
                                    />
                                    段
                                </span>
                                <span className="amd-sep-dot">·</span>
                                <span className="amd-inline-kv">
                                    单文件
                                    <InputNumber
                                        size="small"
                                        min={0}
                                        style={{ width: 76 }}
                                        value={bytesToMB(getPath(config, ["text", "references", "maxVideoBytes"], 0))}
                                        onChange={(value) => patch((draft) => setPath(draft, ["text", "references", "maxVideoBytes"], mbToBytes(value)))}
                                    />
                                    MB
                                </span>
                            </>
                        ) : (
                            <span className="text-xs opacity-50">关闭</span>
                        )}
                    </div>
                </div>
            ) : null}

            {capability === "video" ? (
                <>
                    <div className="amd-row">
                        <span className="amd-row-k">参考视频</span>
                        <div className="amd-row-v">
                            <span className="amd-inline-kv">
                                最多
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={Number(getPath(config, ["video", "references", "maxVideos"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxVideos"], value || 0))}
                                />
                                段
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                单文件
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={bytesToMB(getPath(config, ["video", "references", "maxVideoBytes"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxVideoBytes"], mbToBytes(value)))}
                                />
                                MB
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                总时长
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={Number(getPath(config, ["video", "references", "maxTotalVideoDurationSeconds"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalVideoDurationSeconds"], value || 0))}
                                />
                                秒
                            </span>
                        </div>
                    </div>

                    <div className="amd-row">
                        <span className="amd-row-k">参考音频</span>
                        <div className="amd-row-v">
                            <span className="amd-inline-kv">
                                最多
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={Number(getPath(config, ["video", "references", "maxAudios"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudios"], value || 0))}
                                />
                                段
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                单文件
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={bytesToMB(getPath(config, ["video", "references", "maxAudioBytes"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudioBytes"], mbToBytes(value)))}
                                />
                                MB
                            </span>
                            <span className="amd-sep-dot">·</span>
                            <span className="amd-inline-kv">
                                总时长
                                <InputNumber
                                    size="small"
                                    min={0}
                                    style={{ width: 76 }}
                                    value={Number(getPath(config, ["video", "references", "maxTotalAudioDurationSeconds"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalAudioDurationSeconds"], value || 0))}
                                />
                                秒
                            </span>
                        </div>
                    </div>
                </>
            ) : null}

            {/* 提示词上限 */}
            <div className="amd-row">
                <span className="amd-row-k">提示词上限</span>
                <div className="amd-row-v">
                    <span className="amd-inline-kv">
                        <InputNumber
                            size="small"
                            min={0}
                            style={{ width: 100 }}
                            value={Number(getPath(config, [refsRoot, "references", "promptMaxChars"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "promptMaxChars"], value || 0))}
                        />
                        字符（0 不限）
                    </span>
                </div>
            </div>

            {/* 3 路媒体发送方式同行紧凑排列 */}
            <div className="amd-row">
                <span className="amd-row-k">媒体发送方式</span>
                <div className="amd-row-v">
                    <span className="amd-inline-kv">
                        图片
                        <Select
                            size="small"
                            style={{ width: 156 }}
                            options={transportOptionsForKind("image", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "image"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "image"], value))}
                        />
                    </span>
                    <span className="amd-inline-kv">
                        视频
                        <Select
                            size="small"
                            style={{ width: 156 }}
                            options={transportOptionsForKind("video", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "video"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "video"], value))}
                        />
                    </span>
                    <span className="amd-inline-kv">
                        音频
                        <Select
                            size="small"
                            style={{ width: 156 }}
                            options={transportOptionsForKind("audio", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "audio"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "audio"], value))}
                        />
                    </span>
                </div>
            </div>
        </div>
    );
});
