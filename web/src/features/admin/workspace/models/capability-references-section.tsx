"use client";

import { Checkbox, Select } from "antd";
import { Field, ParameterField, NumberField, ReferenceCard, SectionHeading } from "./capability-field-chrome";
import { getPath, setPath, transportOptionsForKind } from "./capability-config-utils";
import type { ReferenceMediaTransport } from "@/features/admin/lib/media-transport";

type CapabilityReferencesSectionProps = {
    capability: string;
    config: Record<string, any>;
    patch: (mutator: (draft: Record<string, any>) => void) => void;
    channelMediaTransport?: ReferenceMediaTransport;
};

/** 能力配置“引用与限制”页：媒体发送方式及各类引用数量/体积/时长限制。 */
export function CapabilityReferencesSection({ capability, config, patch, channelMediaTransport }: CapabilityReferencesSectionProps) {
    if (capability === "audio") {
        return <span className="text-xs opacity-60">音频模型无需配置引用与限制。</span>;
    }
    const refsRoot = capability;
            return (
            <section className="admin-model-editor-section admin-model-editor-section-stacked admin-model-editor-references">
                <SectionHeading title="引用与限制" description="按媒体类型设置数量、大小和时长。" />
                <div className="admin-capability-transport-grid">
                    <Field label="图片发送方式">
                        <Select
                            options={transportOptionsForKind("image", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "image"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "image"], value))}
                        />
                    </Field>
                    <Field label="视频发送方式">
                        <Select
                            options={transportOptionsForKind("video", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "video"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "video"], value))}
                        />
                    </Field>
                    <Field label="音频发送方式">
                        <Select
                            options={transportOptionsForKind("audio", channelMediaTransport)}
                            value={getPath(config, ["mediaTransport", "audio"], "inherit")}
                            onChange={(value) => patch((draft) => setPath(draft, ["mediaTransport", "audio"], value))}
                        />
                    </Field>
                </div>
                <div className={`admin-capability-reference-grid${capability === "image" ? " is-two" : ""}`}>
                    <ReferenceCard title={capability === "text" ? "图片识别" : "图片引用"} description="参考图数量与体积上限。">
                        <NumberField
                            label="最大参考图数"
                            value={Number(getPath(config, [refsRoot, "references", "maxImages"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImages"], value))}
                        />
                        {capability === "text" ? (
                            <NumberField
                                label="单张图片上限 MB"
                                value={Math.round((Number(getPath(config, [refsRoot, "references", "maxImageBytes"], 0)) / (1024 * 1024)) * 100) / 100}
                                onChange={(value) =>
                                    patch((draft) => setPath(draft, [refsRoot, "references", "maxImageBytes"], Math.round((value || 0) * 1024 * 1024)))
                                }
                            />
                        ) : (
                            <NumberField
                                label="单图最大字节"
                                value={Number(getPath(config, [refsRoot, "references", "maxImageBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxImageBytes"], value))}
                            />
                        )}
                        {capability === "image" ? (
                            <ParameterField
                                label="蒙版编辑"
                                description="是否支持蒙版参考"
                                supported={Boolean(getPath(config, ["image", "references", "maskSupported"], false))}
                                onChange={(checked) => patch((draft) => setPath(draft, ["image", "references", "maskSupported"], checked))}
                            />
                        ) : null}
                    </ReferenceCard>
                    {capability === "video" || capability === "text" ? (
                        <ReferenceCard title={capability === "text" ? "视频识别" : "视频引用"} description="参考视频数量与时长上限。">
                            {capability === "text" ? (
                                <>
                                    <Checkbox
                                        checked={Number(getPath(config, ["text", "references", "maxVideos"], 0)) > 0}
                                        onChange={(event) =>
                                            patch((draft) => {
                                                const current = Number(getPath(draft, ["text", "references", "maxVideos"], 0));
                                                setPath(
                                                    draft,
                                                    ["text", "references", "maxVideos"],
                                                    event.target.checked ? Math.max(1, current) : 0,
                                                );
                                            })
                                        }
                                    >
                                        支持视频识别
                                    </Checkbox>
                                    {Number(getPath(config, ["text", "references", "maxVideos"], 0)) > 0 ? (
                                        <>
                                            <NumberField
                                                label="最多识别视频数"
                                                value={Number(getPath(config, ["text", "references", "maxVideos"], 0))}
                                                onChange={(value) =>
                                                    patch((draft) => setPath(draft, ["text", "references", "maxVideos"], Math.max(1, value || 1)))
                                                }
                                            />
                                            <NumberField
                                                label="单个视频上限 MB"
                                                value={Math.round((Number(getPath(config, ["text", "references", "maxVideoBytes"], 0)) / (1024 * 1024)) * 100) / 100}
                                                onChange={(value) =>
                                                    patch((draft) =>
                                                        setPath(draft, ["text", "references", "maxVideoBytes"], Math.round((value || 0) * 1024 * 1024)),
                                                    )
                                                }
                                            />
                                        </>
                                    ) : null}
                                </>
                            ) : (
                                <NumberField
                                    label="最大参考视频数"
                                    value={Number(getPath(config, [refsRoot, "references", "maxVideos"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "maxVideos"], value))}
                                />
                            )}
                            {capability === "video" ? (
                                <NumberField
                                    label="参考视频总时长上限（秒）"
                                    value={Number(getPath(config, ["video", "references", "maxTotalVideoDurationSeconds"], 0))}
                                    onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalVideoDurationSeconds"], value))}
                                />
                            ) : null}
                        </ReferenceCard>
                    ) : null}
                    {capability === "video" ? (
                        <ReferenceCard title="音频引用" description="参考音频数量与时长上限。">
                            <NumberField
                                label="最少参考图数"
                                value={Number(getPath(config, ["video", "references", "minImages"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "minImages"], value))}
                            />
                            <NumberField
                                label="最大参考音频数"
                                value={Number(getPath(config, ["video", "references", "maxAudios"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudios"], value))}
                            />
                            <NumberField
                                label="单视频最大字节"
                                value={Number(getPath(config, ["video", "references", "maxVideoBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxVideoBytes"], value))}
                            />
                            <NumberField
                                label="单音频最大字节"
                                value={Number(getPath(config, ["video", "references", "maxAudioBytes"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxAudioBytes"], value))}
                            />
                            <NumberField
                                label="参考音频总时长上限（秒）"
                                value={Number(getPath(config, ["video", "references", "maxTotalAudioDurationSeconds"], 0))}
                                onChange={(value) => patch((draft) => setPath(draft, ["video", "references", "maxTotalAudioDurationSeconds"], value))}
                            />
                        </ReferenceCard>
                    ) : null}
                    <ReferenceCard title="通用限制" description="提示词长度等通用约束。">
                        <NumberField
                            label="提示词最大字符"
                            value={Number(getPath(config, [refsRoot, "references", "promptMaxChars"], 0))}
                            onChange={(value) => patch((draft) => setPath(draft, [refsRoot, "references", "promptMaxChars"], value))}
                        />
                    </ReferenceCard>
                </div>
            </section>
        );
}
