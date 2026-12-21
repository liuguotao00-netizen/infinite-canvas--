"use client";

import { Button, Flex, Typography } from "antd";

import { useMemo } from "react";

import type { AdminImageCapabilityConfig } from "@/shared/lib/admin-image-capability";
import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/shared/lib/admin-image-capability-bridge";
import { resolveImageParameters, updateImageParameterSchema, type ImageParameter, type ImageParameterValue } from "@/shared/lib/image-parameters";


import type { AdminChannelModelBindableProtocol } from "@/shared/api/channel-models";

import { ImageProfileControls } from "@/shared/components/workbench/image-profile-controls";

import { AdminImageCapabilityPreview } from "./admin-image-capability-preview";
import { AdminImageProtocolPanel } from "./admin-image-protocol-fields";
import { emptyAdminImageCapability } from "@/shared/lib/admin-image-capability-defaults";
export { emptyAdminImageCapability } from "@/shared/lib/admin-image-capability-defaults";
import { AdminCapabilityWorkspace } from "./admin-capability-workspace";
import { AdminModelCapabilityPreview } from "./admin-model-capability-preview";


const commonParamNames = new Set(["size", "imageResolution", "quality", "count"]);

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

import { ImageParameterSchemaEditor, ImageParameterSizeEditor } from "./admin-image-parameter-editors";

export function AdminImageParametersPanel({
    config,
    protocol,
    modelKey,
    protocolImageParameters,
    disabled,
    onPatchRoot,
}: {
    config: Record<string, unknown>;
    protocol: string;
    modelKey?: string;
    protocolImageParameters?: ImageParameter[];
    disabled?: boolean;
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

    const protocolProfile = useMemo(() => imageCapabilityFromRecord(config) ?? emptyAdminImageCapability(), [config]);

    const preview = (
        <AdminModelCapabilityPreview capability="image" model={modelKey || ""} detail={protocol ? `协议 · ${protocol}` : undefined}>
            {(theme) =>
                definitions.length && profile ? (
                    <AdminImageCapabilityPreview profile={profile} theme={theme} />
                ) : (
                    <ImageProfileControls
                        profile={protocolProfile}
                        protocol={protocol}
                        config={{}}
                        sourceConfig={{ model: modelKey || "", imageModel: modelKey || "" } as import("@/shared/lib/model-config-pure").AiConfig}
                        theme={theme}
                        showTitle={false}
                        className="min-w-0 space-y-3"
                        onConfigChange={() => {}}
                        bypassPriceGuard
                    />
                )
            }
        </AdminModelCapabilityPreview>
    );

    if (!definitions.length) {
        return (
            <AdminCapabilityWorkspace
                main={<AdminImageProtocolPanel config={config} protocol={protocol} disabled={disabled} onPatchRoot={onPatchRoot} />}
                preview={preview}
            />
        );
    }
    if (!profile?.parameters?.length) {
        return <Typography.Text type="secondary">无法解析图片参数，请尝试从协议同步或套用默认模板。</Typography.Text>;
    }

    const defsForSchema = protocolImageParameters?.length ? protocolImageParameters : profile.parameters;
    const size = profile.parameters.find((p) => p.name === "size");
    const specs = profile.parameters.filter((field) => field.name === "imageResolution" || field.name === "quality");
    const outputs = profile.parameters.filter((field) => field !== size && !specs.includes(field));

    const applyImage = (image: AdminImageCapabilityConfig) => {
        onPatchRoot(mergeImageCapabilityIntoRecord(config, image));
    };

    const changeParameters = (changed: ImageParameter[]) => {
        const parameters = profile.parameters!.map((field) => changed.find((next) => next.name === field.name) || field);
        applyImage(updateImageParameterSchema(profile, parameters, defsForSchema, protocol));
    };

    const enableCommon = () => {
        const parameters = profile.parameters!.map((param) => (commonParamNames.has(param.name) || param.required ? { ...param, enabled: true } : param));
        applyImage(updateImageParameterSchema(profile, parameters, defsForSchema, protocol));
    };

    const editor = (
        <span className="min-w-0">
            <Flex justify="flex-end" className="mb-2">
                <Button size="small" type="link" className="!px-0" onClick={enableCommon}>
                    一键启用画幅 / 分辨率 / 画质 / 数量
                </Button>
            </Flex>
            {specs.length > 0 || size ? (
                <section className="min-w-0 space-y-3">
                    <h3 className="admin-capability-block-heading">画面规格</h3>
                    <p className="admin-capability-block-hint">点选支持值，星标设为默认；关闭启用则不携带该项。</p>
                    <ImageParameterSchemaEditor definitions={defsForSchema} parameters={specs} disabled={disabled} onChange={changeParameters} />
                    {size ? (
                        <ImageParameterSizeEditor
                            profile={profile}
                            protocol={protocol}
                            definition={defsForSchema.find((field) => field.name === "size") || size}
                            disabled={disabled}
                            onChange={applyImage}
                        />
                    ) : null}
                </section>
            ) : null}
            {outputs.length > 0 ? (
                <section className="mt-4 min-w-0 space-y-3">
                    <h3 className="admin-capability-block-heading">输出与扩展</h3>
                    <ImageParameterSchemaEditor definitions={defsForSchema} parameters={outputs} disabled={disabled} onChange={changeParameters} />
                </section>
            ) : null}
        </span>
    );

  return <AdminCapabilityWorkspace main={editor} preview={preview} />;
}
