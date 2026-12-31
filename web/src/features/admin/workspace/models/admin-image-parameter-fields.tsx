import { Select, Tooltip, Typography } from "antd";
import { useMemo } from "react";

import type { AdminChannelModelBindableProtocol } from "@/features/admin/services/channel-models";
import {
    imageCapabilityFromRecord,
    imageResponseFormatDefault,
    mergeImageCapabilityIntoRecord,
    patchImageResponseFormat,
} from "@/shared/lib/image-capability-bridge";
import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import { resolveImageParameters, updateImageParameterSchema } from "@/shared/lib/image-parameters";
import type { ImageCapabilityConfig, ImageParameter, ImageParameterValue, ImageResponseFormat } from "@/shared/types/image-capability";

import { ImageParameterSchemaEditor, ImageParameterSizeEditor } from "./admin-image-parameter-editors";
import { AdminImageProtocolPanel } from "./admin-image-protocol-fields";

export function manifestImageParametersFromProtocol(items?: AdminChannelModelBindableProtocol["imageParameters"]): ImageParameter[] {
    if (!items?.length) return [];
    return items.map((p) => ({
        name: p.name,
        label: p.label?.trim() || p.name,
        type: (p.type === "number" || p.type === "integer" || p.type === "boolean" ? p.type : "string") as ImageParameter["type"],
        values: p.values as ImageParameterValue[] | undefined,
        pricing: p.pricing,
        enabled: p.enabled,
    }));
}

/** 图片模型输出规格编辑区（单轨：参数声明型走矩阵 + Schema 单轴行，自由协议型走 AdminImageProtocolPanel）。 */
export function AdminImageParametersPanel({
    config,
    protocol,
    modelKey,
    protocolImageParameters,
    disabled,
    imageMatrixToolsHost,
    onPatchRoot,
}: {
    config: Record<string, unknown>;
    protocol: string;
    modelKey?: string;
    protocolImageParameters?: ImageParameter[];
    disabled?: boolean;
    imageMatrixToolsHost?: HTMLElement | null;
    onPatchRoot: (next: Record<string, unknown>) => void;
}) {
    const definitions = useMemo(() => {
        if (protocolImageParameters?.length) return protocolImageParameters;
        const stored = imageCapabilityFromRecord(config);
        return (stored?.parameters ?? []) as ImageParameter[];
    }, [protocolImageParameters, config]);

    const profile = useMemo(() => {
        if (!definitions.length) return null;
        const stored = imageCapabilityFromRecord(config) ?? emptyAdminImageCapability();
        return resolveImageParameters(stored, definitions, modelKey || "", protocol);
    }, [config, definitions, modelKey, protocol]);

    if (!definitions.length) {
        return (
            <AdminImageProtocolPanel
                config={config}
                protocol={protocol}
                disabled={disabled}
                imageMatrixToolsHost={imageMatrixToolsHost}
                onPatchRoot={onPatchRoot}
            />
        );
    }

    if (!profile?.parameters?.length) {
        return (
            <div className="amd-panel-body">
                <Typography.Text type="secondary">无法解析图片参数，请尝试从协议同步或套用默认模板。</Typography.Text>
            </div>
        );
    }

    const defsForSchema = protocolImageParameters?.length ? protocolImageParameters : profile.parameters;
    const size = profile.parameters.find((p) => p.name === "size");
    const specs = profile.parameters.filter((field) => field.name === "imageResolution" || field.name === "quality");
    const outputs = profile.parameters.filter((field) => field !== size && !specs.includes(field));

    const applyImage = (image: ImageCapabilityConfig) => {
        onPatchRoot(mergeImageCapabilityIntoRecord(config, image));
    };

    const changeParameters = (changed: ImageParameter[]) => {
        const parameters = profile.parameters!.map((field) => changed.find((next) => next.name === field.name) || field);
        applyImage(updateImageParameterSchema(profile, parameters, defsForSchema, protocol));
    };

    const resolutionField = specs.find((field) => field.name === "imageResolution");
    const nonResolutionSpecs = specs.filter((field) => field.name !== "imageResolution");
    const matrixControlsResolution = Boolean(size && size.enabled !== false && profile.resolution.supported);

    const handleChangeTiers = (nextTiers: string[], nextDefaultTier: string) => {
        if (!resolutionField) return;
        changeParameters([
            {
                ...resolutionField,
                enabled: true,
                values: nextTiers,
                default: nextDefaultTier || nextTiers[0],
            },
        ]);
    };

    return (
        <div className="min-w-0">
            {size ? (
                <ImageParameterSizeEditor
                    profile={profile}
                    protocol={protocol}
                    definition={defsForSchema.find((field) => field.name === "size") || size}
                    disabled={disabled}
                    toolsHost={imageMatrixToolsHost}
                    onChangeTiers={resolutionField ? handleChangeTiers : undefined}
                    onChange={applyImage}
                />
            ) : null}
            {matrixControlsResolution ? (
                nonResolutionSpecs.length > 0 ? (
                    <ImageParameterSchemaEditor definitions={defsForSchema} parameters={nonResolutionSpecs} disabled={disabled} onChange={changeParameters} />
                ) : null
            ) : specs.length > 0 ? (
                <ImageParameterSchemaEditor definitions={defsForSchema} parameters={specs} disabled={disabled} onChange={changeParameters} />
            ) : null}
            {outputs.length > 0 ? (
                <ImageParameterSchemaEditor definitions={defsForSchema} parameters={outputs} disabled={disabled} onChange={changeParameters} />
            ) : null}
            <div className="amd-rows has-top-border">
                <div className="amd-row">
                    <span className="amd-row-k">
                        <span>响应格式</span>
                        <Tooltip title="responseFormat">
                            <span className="amd-tip-icon">?</span>
                        </Tooltip>
                    </span>
                    <div className="amd-row-v">
                        <Select
                            style={{ width: 220 }}
                            disabled={disabled}
                            value={imageResponseFormatDefault(config)}
                            options={[
                                { label: "自动（交由上游默认）", value: "auto" },
                                { label: "URL（url）", value: "url" },
                                { label: "Base64（b64_json）", value: "b64_json" },
                            ]}
                            onChange={(next) => {
                                onPatchRoot(patchImageResponseFormat(config, next as ImageResponseFormat));
                            }}
                        />
                    </div>
                </div>
            </div>
        </div>
    );
}
