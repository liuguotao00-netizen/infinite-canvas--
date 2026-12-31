import { Button, Modal, Tag, Typography } from "antd";
import { Eye } from "lucide-react";
import { useMemo } from "react";

import { ImageProfileControls } from "@/shared/components/workbench/image-profile-controls";
import { imageCapabilityFromRecord } from "@/shared/lib/image-capability-bridge";
import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import { resolveImageParameters } from "@/shared/lib/image-parameters";
import type { ImageParameter } from "@/shared/types/image-capability";

import { AdminImageCapabilityPreview } from "./admin-image-capability-preview";
import { AdminModelCapabilityPreview } from "./admin-model-capability-preview";
import {
    VIDEO_OPERATION_OPTIONS,
    getPath,
    isPlainRecord,
    resolveVideoDurationSelection,
    type CapabilityConfigRecord,
    type VideoDurationForm,
} from "./capability-config-utils";

/** 底部固定操作栏「预览效果」实感按钮。 */
export function PreviewEffectButton({ onClick, disabled }: { onClick: () => void; disabled?: boolean }) {
    return (
        <Button icon={<Eye size={14} />} disabled={disabled} onClick={onClick}>
            预览效果
        </Button>
    );
}

function VideoCapabilityPreviewBody({ config }: { config: CapabilityConfigRecord }) {
    const resolutions = Array.isArray(getPath(config, ["video", "resolutions"], [])) ? (getPath(config, ["video", "resolutions"], []) as string[]) : [];
    const defaultRes = String(getPath(config, ["video", "defaultResolution"], ""));
    const ratios = Array.isArray(getPath(config, ["video", "ratios"], [])) ? (getPath(config, ["video", "ratios"], []) as string[]) : [];
    const defaultRatio = String(getPath(config, ["video", "defaultRatio"], ""));
    const operations = Array.isArray(getPath(config, ["video", "operations"], [])) ? (getPath(config, ["video", "operations"], []) as string[]) : [];
    const defaultOp = String(getPath(config, ["video", "defaultOperation"], ""));
    const durSelection = resolveVideoDurationSelection(getPath(config, ["video", "duration"], {}) as Partial<VideoDurationForm>);
    const durDefault = Number(getPath(config, ["video", "duration", "default"], 5));
    const genAudio = Boolean(getPath(config, ["video", "generateAudio", "supported"], false));
    const watermark = Boolean(getPath(config, ["video", "watermark", "supported"], false));
    const rawDraft = getPath(config, ["video", "draft"], null);
    const draft = isPlainRecord(rawDraft) ? rawDraft : null;
    const draftResolution = draft ? String(draft.resolution || "").trim() : "";
    const draftFinals = draft && Array.isArray(draft.finalResolutions) ? (draft.finalResolutions as unknown[]).map((item) => String(item || "").trim()).filter(Boolean) : [];
    const draftReferenceOnly = Boolean(draft?.referenceOnly);
    const hasDraft = Boolean(draftResolution || draftFinals.length);
    const rawProcessing = getPath(config, ["video", "processing"], null);
    const processing = isPlainRecord(rawProcessing) ? rawProcessing : null;
    const fpsPolicy = processing ? String(processing.fpsPolicy || "").trim() : "";
    const fpsOptions = processing && Array.isArray(processing.fpsOptions) ? (processing.fpsOptions as unknown[]).map(Number).filter((item) => Number.isFinite(item) && item > 0) : [];
    const maxSourceSeconds = processing ? Number(processing.maxSourceSeconds || 0) : 0;

    return (
        <div className="space-y-3 text-xs">
            <div>
                <div className="mb-1 opacity-60">生成方式</div>
                <div className="flex flex-wrap gap-1">
                    {operations.length ? (
                        operations.map((op) => (
                            <Tag key={op} color={op === defaultOp ? "blue" : undefined}>
                                {VIDEO_OPERATION_OPTIONS.find((item) => item.value === op)?.label || op}
                            </Tag>
                        ))
                    ) : (
                        <Typography.Text type="secondary">未配置</Typography.Text>
                    )}
                </div>
            </div>
            <div>
                <div className="mb-1 opacity-60">分辨率</div>
                <div className="flex flex-wrap gap-1">
                    {resolutions.length ? (
                        resolutions.map((res) => (
                            <Tag key={res} color={res === defaultRes ? "blue" : undefined}>
                                {res}
                            </Tag>
                        ))
                    ) : (
                        <Typography.Text type="secondary">未配置</Typography.Text>
                    )}
                </div>
            </div>
            <div>
                <div className="mb-1 opacity-60">画幅</div>
                <div className="flex flex-wrap gap-1">
                    {ratios.length ? (
                        ratios.map((ratio) => (
                            <Tag key={ratio} color={ratio === defaultRatio ? "blue" : undefined}>
                                {ratio}
                            </Tag>
                        ))
                    ) : (
                        <Typography.Text type="secondary">未配置</Typography.Text>
                    )}
                </div>
            </div>
            {hasDraft ? (
                <div>
                    <div className="mb-1 opacity-60">样片</div>
                    <div className="flex flex-wrap gap-1">
                        {draftResolution ? <Tag color="purple">预览 {draftResolution}</Tag> : null}
                        {draftFinals.length ? <Tag>成片 {draftFinals.join(" / ")}</Tag> : null}
                        {draftReferenceOnly ? <Tag color="cyan">仅参考素材生样片</Tag> : null}
                    </div>
                </div>
            ) : null}
            {processing ? (
                <div>
                    <div className="mb-1 opacity-60">视频处理</div>
                    <div className="flex flex-wrap gap-1">
                        {fpsPolicy ? (
                            <Tag color="geekblue">
                                {fpsPolicy === "user_select" ? "用户选择帧率" : fpsPolicy === "keep_source" ? "保持源帧率" : fpsPolicy}
                            </Tag>
                        ) : null}
                        {fpsOptions.map((fps) => (
                            <Tag key={fps}>{fps}fps</Tag>
                        ))}
                        {Number.isFinite(maxSourceSeconds) && maxSourceSeconds > 0 ? <Tag>源时长上限 {maxSourceSeconds}s</Tag> : null}
                    </div>
                </div>
            ) : null}
            <div className="flex flex-wrap gap-2 opacity-80">
                <span>时长：{durSelection === "enum" ? `固定值（默认 ${durDefault}s）` : `范围（默认 ${durDefault}s）`}</span>
                {genAudio ? <Tag color="green">支持声音</Tag> : null}
                {watermark ? <Tag>支持水印</Tag> : null}
            </div>
        </div>
    );
}

/** 唯一权威创作端控件效果按需预览弹窗（底部操作栏「预览效果」触发）。 */
export function CapabilityEffectPreviewModal({
    open,
    onClose,
    capability,
    protocol,
    modelKey,
    config,
    protocolImageParameters,
}: {
    open: boolean;
    onClose: () => void;
    capability: string;
    protocol: string;
    modelKey: string;
    config: CapabilityConfigRecord;
    protocolImageParameters?: ImageParameter[];
}) {
    const imageDefinitions = useMemo(() => {
        if (!open) return [] as ImageParameter[];
        if (protocolImageParameters?.length) return protocolImageParameters;
        const stored = imageCapabilityFromRecord(config);
        return (stored?.parameters ?? []) as ImageParameter[];
    }, [config, open, protocolImageParameters]);

    const resolvedImageProfile = useMemo(() => {
        if (!open || capability !== "image") return null;
        const stored = imageCapabilityFromRecord(config) ?? emptyAdminImageCapability();
        if (!imageDefinitions.length) return stored;
        return resolveImageParameters(stored, imageDefinitions, modelKey, protocol);
    }, [capability, config, imageDefinitions, modelKey, open, protocol]);

    if (!open || (capability !== "image" && capability !== "video")) return null;

    return (
        <Modal title="创作端控件效果预览" open={open} onCancel={onClose} footer={null} width={440} destroyOnHidden>
            <AdminModelCapabilityPreview capability={capability} model={modelKey} detail={protocol ? `协议 · ${protocol}` : undefined}>
                {(theme) =>
                    capability === "image" && resolvedImageProfile ? (
                        imageDefinitions.length ? (
                            <AdminImageCapabilityPreview profile={resolvedImageProfile} theme={theme} />
                        ) : (
                            <ImageProfileControls
                                profile={resolvedImageProfile}
                                protocol={protocol}
                                config={{}}
                                sourceConfig={{ model: modelKey, imageModel: modelKey } as import("@/shared/lib/model-config-pure").AiConfig}
                                theme={theme}
                                showTitle={false}
                                className="min-w-0 space-y-3"
                                onConfigChange={() => {}}
                                bypassPriceGuard
                            />
                        )
                    ) : (
                        <VideoCapabilityPreviewBody config={config} />
                    )
                }
            </AdminModelCapabilityPreview>
        </Modal>
    );
}
