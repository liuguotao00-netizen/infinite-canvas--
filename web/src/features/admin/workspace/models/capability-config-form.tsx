import { queryErrorMessage } from "@/shared/api/client";

import { App } from "antd";
import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";

import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/shared/lib/image-capability-bridge";
import { resolveImageParameters } from "@/shared/lib/image-parameters";
import type { ImageParameter } from "@/shared/types/image-capability";
import type { ReferenceMediaTransport } from "@/features/admin/lib/media-transport";
import { emptyAdminImageCapability } from "./admin-image-parameter-fields";
import {
    createAdminCapabilityTemplate,
    fetchAdminCapabilityDefaults,
    fetchAdminVideoModelPresets,
    listAdminCapabilityTemplates,
    type AdminCapabilityTemplate,
    type AdminVideoModelPreset,
} from "@/features/admin/services/api/capability-templates";
import { isPlainRecord, parseConfig, sanitizeCapabilityConfig, type CapabilityConfigRecord, type VideoModeSpec, type VideoOutputSpec } from "./capability-config-utils";
import { CapabilityTemplatesSection } from "./capability-templates-section";
import { CapabilityReferencesSection } from "./capability-references-section";
import { CapabilityParametersSection } from "./capability-parameters-section";

type Props = {
    section: "parameters" | "inputs" | "templates";
    capability: string;
    protocol: string;
    modelKey?: string;
    token: string;
    valueText: string;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    videoOutputs?: Record<string, VideoOutputSpec>;
    protocolImageParameters?: ImageParameter[];
    channelMediaTransport?: ReferenceMediaTransport;
    onChangeText: (next: string) => void;
};

export function CapabilityConfigForm({
    section,
    capability,
    protocol,
    modelKey,
    token,
    valueText,
    videoModes,
    videoOutputs,
    protocolImageParameters,
    channelMediaTransport,
    onChangeText,
}: Props) {
    const { message, modal } = App.useApp();
    const config = parseConfig(valueText);
    const [undoText, setUndoText] = useState<string | null>(null);
    const [templateName, setTemplateName] = useState("");
    const healingRef = useRef(false);

    const patch = (mutator: (draft: CapabilityConfigRecord) => void) => {
        const draft = parseConfig(valueText);
        mutator(draft);
        const next = sanitizeCapabilityConfig(capability, draft, modelKey, videoModes);
        onChangeText(JSON.stringify(next, null, 2));
    };

    const templatesQuery = useQuery({
        queryKey: ["admin", "capability-templates", token, capability],
        queryFn: ({ signal }) => listAdminCapabilityTemplates(capability || undefined, signal),
        enabled: Boolean(token && section === "templates"),
    });
    const templates: AdminCapabilityTemplate[] = templatesQuery.data?.templates || [];

    const videoPresetsQuery = useQuery({
        queryKey: ["admin", "video-model-presets", token],
        queryFn: ({ signal }) => fetchAdminVideoModelPresets(signal),
        enabled: Boolean(token && capability === "video"),
    });
    const videoPresets: AdminVideoModelPreset[] = videoPresetsQuery.data || [];

    useEffect(() => {
        const templatesText = queryErrorMessage(templatesQuery.error, "加载模板失败");
        if (templatesText) message.error(templatesText);
    }, [message, templatesQuery.error, templatesQuery.isError]);

    useEffect(() => {
        const presetsText = queryErrorMessage(videoPresetsQuery.error, "加载视频预设失败");
        if (presetsText) message.error(presetsText);
    }, [message, videoPresetsQuery.error, videoPresetsQuery.isError]);

    const loadTemplates = useCallback(async () => {
        if (!token || section !== "templates") return;
        await templatesQuery.refetch();
    }, [section, templatesQuery, token]);

    const videoPresetFor = (proto: string, model: string) => {
        const lookupProtocol = proto === "volcengine-ark-agent-plan-video" ? "volcengine-ark-video" : proto;
        const trimmed = model.trim();
        const preset =
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(trimmed)) ??
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes("*")) ??
            videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(""));
        return preset ? structuredClone(preset.video) as Record<string, unknown> : undefined;
    };

    // 根治：载入半截合同时立刻写回完整分支（硬切整包 sanitize，不浅合并修补）。
    useEffect(() => {
        if (healingRef.current) return;
        if (capability !== "video" && capability !== "image" && capability !== "text") return;
        const raw = parseConfig(valueText);
        const sanitized = sanitizeCapabilityConfig(capability, raw, modelKey, videoModes);
        if (JSON.stringify(raw) === JSON.stringify(sanitized)) return;
        healingRef.current = true;
        onChangeText(JSON.stringify(sanitized, null, 2));
        healingRef.current = false;
    }, [capability, valueText, modelKey, videoModes, onChangeText]);

    const applyConfig = (next: Record<string, unknown>) => {
        setUndoText(valueText);
        const current = parseConfig(valueText);
        // 整支替换模板内容；仅在模板未带 workflow 时保留当前 workflow。
        let merged: CapabilityConfigRecord = { ...next };
        if (current.workflow && !Object.prototype.hasOwnProperty.call(next, "workflow")) merged.workflow = current.workflow;
        merged = sanitizeCapabilityConfig(capability, merged, modelKey, videoModes);
        onChangeText(JSON.stringify(merged, null, 2));
    };

    const applyBuiltin = async () => {
        try {
            const result = await fetchAdminCapabilityDefaults(protocol, capability, modelKey);
            applyConfig(result.capabilityConfig || { version: 1 });
            message.success("已套用协议默认模板（未保存）");
        } catch (error) {
            message.error(queryErrorMessage(error, "获取默认模板失败") || "获取默认模板失败");
        }
    };

    const syncProtocolParameters = async () => {
        if (capability !== "image" || !protocol) {
            message.warning("请先选择图片能力与调用协议");
            return;
        }
        try {
            const result = await fetchAdminCapabilityDefaults(protocol, capability, modelKey);
            const defaults: CapabilityConfigRecord = result.capabilityConfig || {};
            const defaultImage = isPlainRecord(defaults.image) ? defaults.image : undefined;
            const defs: ImageParameter[] = protocolImageParameters?.length
                ? protocolImageParameters
                : Array.isArray(defaultImage?.parameters)
                  ? (defaultImage.parameters as ImageParameter[])
                  : [];
            if (!defs.length) {
                message.info("该协议没有声明 imageParameters");
                return;
            }
            const current = parseConfig(valueText);
            const currentImage = isPlainRecord(current.image) ? current.image : undefined;
            const merged: CapabilityConfigRecord = { ...current, image: { ...(currentImage || {}), ...(defaultImage || {}) } };
            const stored = imageCapabilityFromRecord(merged) ?? emptyAdminImageCapability();
            const resolved = resolveImageParameters(stored, defs, modelKey || "", protocol);
            patch((draft) => {
                const next = mergeImageCapabilityIntoRecord(draft, resolved);
                Object.assign(draft, next);
            });
            message.success("已同步协议参数（已按协议解析，未保存）");
        } catch (error) {
            message.error(queryErrorMessage(error, "同步失败") || "同步失败");
        }
    };

    const saveTemplate = async () => {
        const name = templateName.trim();
        if (!name) {
            message.error("请填写模板名称");
            return;
        }
        if (capability !== "audio" && !String(protocol || "").trim()) {
            message.error("另存模板须先选择调用协议");
            return;
        }
        try {
            const sanitized = sanitizeCapabilityConfig(capability, parseConfig(valueText), modelKey, videoModes);
            await createAdminCapabilityTemplate(
                {
                    name,
                    capability,
                    protocol: protocol || "",
                    modelKey: modelKey || "",
                    capabilityConfig: sanitized,
                },
            );
            setTemplateName("");
            message.success("模板已保存");
            await loadTemplates();
        } catch (error) {
            message.error(queryErrorMessage(error, "保存模板失败") || "保存模板失败");
        }
    };
    if (section === "templates") {
        return (
            <CapabilityTemplatesSection
                templates={templates}
                valueText={valueText}
                undoText={undoText}
                templateName={templateName}
                setTemplateName={setTemplateName}
                token={token}
                message={message}
                modal={modal}
                onChangeText={onChangeText}
                setUndoText={setUndoText}
                applyBuiltin={applyBuiltin}
                applyConfig={applyConfig}
                saveTemplate={saveTemplate}
                loadTemplates={loadTemplates}
            />
        );
    }
    if (section === "inputs") {
        return <CapabilityReferencesSection capability={capability} config={config} patch={patch} channelMediaTransport={channelMediaTransport} />;
    }
    return (
        <CapabilityParametersSection
            capability={capability}
            protocol={protocol}
            modelKey={modelKey}
            valueText={valueText}
            config={config}
            patch={patch}
            onChangeText={onChangeText}
            videoModes={videoModes}
            videoOutputs={videoOutputs}
            protocolImageParameters={protocolImageParameters}
            channelMediaTransport={channelMediaTransport}
            videoPresetFor={videoPresetFor}
            syncProtocolParameters={syncProtocolParameters}
        />
    );
}

