"use client";

import { Alert, App, Checkbox, Input, Modal, Select } from "antd";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { listAdminCapabilityTemplates, type AdminCapabilityTemplate } from "@/services/api/capability-templates";
import {
    updateAdminAllChannelModels,
    type AdminChannelModelBindableProtocol,
    type AdminChannelModelListItem,
} from "@/services/api/channel-models";
import { useUserStore } from "@/stores/use-user-store";

import { ChannelModelBatchConfig, type BatchGroupSelection } from "./channel-model-batch-config";
import {
    assertBatchModelSelectionCurrent,
    batchChannelModelUpdates,
    batchDraftRequiresProtocol,
    type BatchModelGroupDraft,
    type BatchModelGroupKey,
    type ChannelModelBatchDraft,
} from "./channel-model-batch-edit";

type Field = "displayName" | "description" | "enabled" | "pricingEnabled";

type Props = {
    items: AdminChannelModelListItem[];
    currentItems: AdminChannelModelListItem[];
    contextKey: string;
    protocols: AdminChannelModelBindableProtocol[];
    protocolLoading: boolean;
    protocolError: string;
    onClose: () => void;
    onSaved: () => Promise<void>;
};

export function ChannelModelBatchEditDialog({
    items,
    currentItems,
    contextKey,
    protocols,
    protocolLoading,
    protocolError,
    onClose,
    onSaved,
}: Props) {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [openedContext] = useState(contextKey);
    const [capabilityTemplates, setCapabilityTemplates] = useState<AdminCapabilityTemplate[]>([]);
    const [capabilityError, setCapabilityError] = useState("");
    const [selected, setSelected] = useState<Partial<Record<Field, boolean>>>({});
    const [groupSelections, setGroupSelections] = useState<Partial<Record<BatchModelGroupKey, BatchGroupSelection>>>({});
    const [displayName, setDisplayName] = useState("");
    const [description, setDescription] = useState("");
    const [enabled, setEnabled] = useState(true);
    const [pricingEnabled, setPricingEnabled] = useState(true);
    const [saving, setSaving] = useState(false);
    const [submitError, setSubmitError] = useState("");
    const saveLock = useRef(false);
    const latestCallbacks = useRef({ onClose, onSaved });
    latestCallbacks.current = { onClose, onSaved };

    const hasChanges =
        Object.values(selected).some(Boolean) ||
        Object.values(groupSelections).some((group) => group && Object.values(group).some((value) => value !== undefined));

    useEffect(() => {
        let active = true;
        void listAdminCapabilityTemplates(undefined, token)
            .then((result) => {
                if (!active) return;
                setCapabilityTemplates(result.templates || []);
                setCapabilityError("");
            })
            .catch((error) => {
                if (!active) return;
                setCapabilityTemplates([]);
                setCapabilityError(error instanceof Error ? error.message : "无法读取能力模板");
            });
        return () => {
            active = false;
        };
    }, [token]);

    const prepare = () => {
        if (contextKey !== openedContext) throw new Error("当前筛选已变化，请关闭后重新打开批量修改");
        assertBatchModelSelectionCurrent(items, currentItems);
        const draft: ChannelModelBatchDraft = { groups: {} };
        for (const [key, selection] of Object.entries(groupSelections) as Array<[BatchModelGroupKey, BatchGroupSelection | undefined]>) {
            if (!selection) continue;
            const changes: BatchModelGroupDraft = { capability: selection.capability, protocol: selection.protocol };
            draft.groups![key] = changes;
            if (selection.capabilityId) {
                const saved = capabilityTemplates.find((item) => item.id === selection.capabilityId);
                if (!saved) throw new Error("能力模板已变更，请关闭后重新打开批量修改");
                changes.capabilityTemplate = { saved };
            }
        }
        if (selected.displayName) draft.displayName = displayName;
        if (selected.description) draft.description = description;
        if (selected.enabled) draft.enabled = enabled;
        if (selected.pricingEnabled) draft.pricingEnabled = pricingEnabled;
        if (batchDraftRequiresProtocol(draft)) {
            if (protocolLoading) throw new Error("正在读取协议，请稍候");
            if (protocolError) throw new Error(protocolError);
        }
        return batchChannelModelUpdates(items, draft, protocols);
    };

    let validationError = "";
    if (hasChanges) {
        try {
            prepare();
        } catch (error) {
            validationError = error instanceof Error ? error.message : "请检查修改内容";
        }
    }

    const save = async () => {
        if (saveLock.current) return;
        let payload;
        try {
            payload = prepare();
        } catch (error) {
            setSubmitError(error instanceof Error ? error.message : "请检查修改内容");
            return;
        }
        saveLock.current = true;
        setSaving(true);
        setSubmitError("");
        let updated = 0;
        try {
            const result = await updateAdminAllChannelModels(payload, token);
            updated = result.updated;
        } catch (error) {
            setSubmitError(error instanceof Error ? error.message : "批量修改失败");
            saveLock.current = false;
            setSaving(false);
            return;
        }
        try {
            await latestCallbacks.current.onSaved();
            message.success(`已修改 ${updated} 个模型`);
        } catch {
            message.warning("已保存，刷新失败，请手动刷新列表");
        } finally {
            latestCallbacks.current.onClose();
        }
    };

    const row = (field: Field, label: string, content: ReactNode) => (
        <div className="grid grid-cols-1 items-center gap-2 sm:grid-cols-[136px_minmax(0,1fr)]" key={field}>
            <Checkbox
                aria-label={`修改${label}`}
                checked={Boolean(selected[field])}
                disabled={saving}
                onChange={(event) => {
                    setSelected((current) => ({ ...current, [field]: event.target.checked }));
                    setSubmitError("");
                }}
            >
                {label}
            </Checkbox>
            {content}
        </div>
    );

    return (
        <Modal
            title={`批量修改 · ${items.length} 个模型`}
            open
            centered
            width={760}
            styles={{ body: { maxHeight: "calc(100vh - 190px)", overflowY: "auto" } }}
            onCancel={() => {
                if (!saveLock.current) onClose();
            }}
            closable={!saving}
            maskClosable={!saving}
            keyboard={!saving}
            confirmLoading={saving}
            cancelButtonProps={{ disabled: saving }}
            okButtonProps={{ disabled: !hasChanges || Boolean(validationError) }}
            okText="保存"
            cancelText="取消"
            onOk={() => void save()}
        >
            <div className="space-y-4">
                <ChannelModelBatchConfig
                    items={items}
                    selection={groupSelections}
                    protocols={protocols}
                    capabilityTemplates={capabilityTemplates}
                    capabilityError={capabilityError}
                    saving={saving}
                    protocolLoading={protocolLoading}
                    protocolError={protocolError}
                    onChange={(key, value) => {
                        setGroupSelections((current) => ({ ...current, [key]: value }));
                        setSubmitError("");
                    }}
                />
                {capabilityError ? <Alert type="warning" showIcon title={capabilityError} /> : null}
                {protocolError && !validationError ? <Alert type="warning" showIcon title={protocolError} /> : null}
                <p className="border-t border-[var(--ant-color-border)] pt-3 text-xs text-[var(--ant-color-text-secondary)]">
                    以下项目仅修改勾选项
                </p>
                {row(
                    "displayName",
                    "模型展示名",
                    <Input
                        aria-label="批量模型展示名"
                        placeholder={selected.displayName ? "留空归入未分类" : "不修改"}
                        disabled={saving || !selected.displayName}
                        value={displayName}
                        maxLength={160}
                        onChange={(event) => {
                            setDisplayName(event.target.value);
                            setSubmitError("");
                        }}
                    />,
                )}
                {row(
                    "description",
                    "备注",
                    <Input.TextArea
                        aria-label="批量备注"
                        placeholder={selected.description ? "留空清除备注" : "不修改"}
                        autoSize={{ minRows: 2, maxRows: 4 }}
                        maxLength={500}
                        disabled={saving || !selected.description}
                        value={description}
                        onChange={(event) => {
                            setDescription(event.target.value);
                            setSubmitError("");
                        }}
                    />,
                )}
                {row(
                    "enabled",
                    "模型启用",
                    <Select
                        aria-label="批量模型启用"
                        className="w-full"
                        disabled={saving || !selected.enabled}
                        value={selected.enabled ? String(enabled) : undefined}
                        placeholder="不修改"
                        options={[
                            { label: "启用", value: "true" },
                            { label: "停用", value: "false" },
                        ]}
                        onChange={(value) => {
                            setEnabled(value === "true");
                            setSubmitError("");
                        }}
                    />,
                )}
                {row(
                    "pricingEnabled",
                    "可供用户使用",
                    <Select
                        aria-label="批量可供用户使用"
                        className="w-full"
                        disabled={saving || !selected.pricingEnabled}
                        value={selected.pricingEnabled ? String(pricingEnabled) : undefined}
                        placeholder="不修改"
                        options={[
                            { label: "开启全部价格档", value: "true" },
                            { label: "关闭全部价格档", value: "false" },
                        ]}
                        onChange={(value) => {
                            setPricingEnabled(value === "true");
                            setSubmitError("");
                        }}
                    />,
                )}
                {validationError || submitError ? <Alert type="error" showIcon title={validationError || submitError} /> : null}
            </div>
        </Modal>
    );
}
