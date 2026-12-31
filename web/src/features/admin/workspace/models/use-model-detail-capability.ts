import { App } from "antd";
import { useQuery } from "@tanstack/react-query";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { queryErrorMessage } from "@/shared/api/client";
import { imageCapabilityFromRecord, mergeImageCapabilityIntoRecord } from "@/shared/lib/image-capability-bridge";
import { resolveImageParameters } from "@/shared/lib/image-parameters";
import type { ImageParameter } from "@/shared/types/image-capability";
import {
    createAdminCapabilityTemplate,
    fetchAdminCapabilityDefaults,
    fetchAdminVideoModelPresets,
    listAdminCapabilityTemplates,
    type AdminCapabilityTemplate,
    type AdminVideoModelPreset,
} from "@/features/admin/services/api/capability-templates";

import { emptyAdminImageCapability } from "@/shared/lib/image-capability-defaults";
import {
    isPlainRecord,
    parseConfig,
    sanitizeCapabilityConfig,
    type CapabilityConfigRecord,
    type VideoModeSpec,
} from "./capability-config-utils";

type UseModelDetailCapabilityInput = {
    capability: string;
    protocol: string;
    modelKey?: string;
    token: string;
    valueText: string;
    videoModes?: Record<string, Record<string, VideoModeSpec>>;
    protocolImageParameters?: ImageParameter[];
    loadTemplatesEnabled?: boolean;
    onChangeText: (next: string) => void;
};

/**
 * 模型详情页能力配置编排 Hook：
 * 统一管理 capabilityConfig 规范化自愈、协议参数同步、视频模型预设查询与服务端能力模板 CRUD。
 */
export function useModelDetailCapability({
    capability,
    protocol,
    modelKey,
    token,
    valueText,
    videoModes,
    protocolImageParameters,
    loadTemplatesEnabled = true,
    onChangeText,
}: UseModelDetailCapabilityInput) {
    const { message, modal } = App.useApp();
    const config = useMemo(() => parseConfig(valueText), [valueText]);
    const [undoText, setUndoText] = useState<string | null>(null);
    const [templateName, setTemplateName] = useState("");
    const healingRef = useRef(false);
    const latestMetaRef = useRef({ modelKey, videoModes, onChangeText });
    latestMetaRef.current = { modelKey, videoModes, onChangeText };

    const patch = useCallback(
        (mutator: (draft: CapabilityConfigRecord) => void) => {
            const draft = parseConfig(valueText);
            mutator(draft);
            const next = sanitizeCapabilityConfig(capability, draft, modelKey, videoModes);
            onChangeText(JSON.stringify(next, null, 2));
        },
        [capability, modelKey, onChangeText, valueText, videoModes],
    );

    const templatesQuery = useQuery({
        queryKey: ["admin", "capability-templates", token, capability],
        queryFn: ({ signal }) => listAdminCapabilityTemplates(capability || undefined, signal),
        enabled: Boolean(token && loadTemplatesEnabled),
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
        if (!token) return;
        await templatesQuery.refetch();
    }, [templatesQuery, token]);

    const videoPresetFor = useCallback(
        (proto: string, model: string) => {
            const lookupProtocol = proto === "volcengine-ark-agent-plan-video" ? "volcengine-ark-video" : proto;
            const trimmed = model.trim();
            const preset =
                videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(trimmed)) ??
                videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes("*")) ??
                videoPresets.find((entry) => entry.provider === lookupProtocol && entry.models.includes(""));
            return preset ? (structuredClone(preset.video) as Record<string, unknown>) : undefined;
        },
        [videoPresets],
    );

    // 载入或切换能力/协议导致半截合同时按能力契约自愈规范化；
    // 通过 ref 读取 modelKey，避免在「上游模型 ID」输入框敲字时每键触发双重 JSON 序列化。
    useEffect(() => {
        if (healingRef.current) return;
        if (capability !== "video" && capability !== "image" && capability !== "text") return;
        const { modelKey: mk, videoModes: vm, onChangeText: emit } = latestMetaRef.current;
        const raw = parseConfig(valueText);
        const sanitized = sanitizeCapabilityConfig(capability, raw, mk, vm);
        if (JSON.stringify(raw) === JSON.stringify(sanitized)) return;
        healingRef.current = true;
        emit(JSON.stringify(sanitized, null, 2));
        healingRef.current = false;
    }, [capability, valueText]);

    const applyConfig = useCallback(
        (next: Record<string, unknown>) => {
            setUndoText(valueText);
            const current = parseConfig(valueText);
            let merged: CapabilityConfigRecord = { ...next };
            if (current.workflow && !Object.prototype.hasOwnProperty.call(next, "workflow")) {
                merged.workflow = current.workflow;
            }
            merged = sanitizeCapabilityConfig(capability, merged, modelKey, videoModes);
            onChangeText(JSON.stringify(merged, null, 2));
        },
        [capability, modelKey, onChangeText, valueText, videoModes],
    );

    const applyBuiltin = useCallback(async () => {
        try {
            const result = await fetchAdminCapabilityDefaults(protocol, capability, modelKey);
            applyConfig(result.capabilityConfig || { version: 1 });
            message.success("已套用协议默认模板（未保存）");
        } catch (error) {
            message.error(queryErrorMessage(error, "获取默认模板失败") || "获取默认模板失败");
        }
    }, [applyConfig, capability, message, modelKey, protocol]);

    const syncProtocolParameters = useCallback(async () => {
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
            message.success("已同步协议参数（未保存）");
        } catch (error) {
            message.error(queryErrorMessage(error, "同步失败") || "同步失败");
        }
    }, [capability, message, modelKey, patch, protocol, protocolImageParameters, valueText]);

    const saveTemplate = useCallback(async () => {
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
            await createAdminCapabilityTemplate({
                name,
                capability,
                protocol: protocol || "",
                modelKey: modelKey || "",
                capabilityConfig: sanitized,
            });
            setTemplateName("");
            message.success("模板已保存");
            await loadTemplates();
        } catch (error) {
            message.error(queryErrorMessage(error, "保存模板失败") || "保存模板失败");
        }
    }, [capability, loadTemplates, message, modelKey, protocol, templateName, valueText, videoModes]);

    return {
        config,
        patch,
        templates,
        undoText,
        setUndoText,
        templateName,
        setTemplateName,
        message,
        modal,
        videoPresetFor,
        applyConfig,
        applyBuiltin,
        syncProtocolParameters,
        saveTemplate,
        loadTemplates,
    };
}
