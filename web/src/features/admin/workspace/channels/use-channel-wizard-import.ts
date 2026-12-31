/**
 * 渠道抽屉第 3 步 / 模型目录 Tab 的上游模型拉取与批量导入状态 Hook：
 * 从 `channel-editor-drawer.tsx` 拆出，使抽屉保持精简聚焦向导与 Tab 壳层。
 */
import { App } from "antd";
import { useCallback, useState } from "react";

import type { AdminModelChannel } from "@/features/admin";
import type { AdminChannelModelBindableProtocol, AdminChannelModelListItem } from "@/features/admin/services/channel-models";

import { inferVendorModelDefault, type ChannelVendorPreset } from "./channel-vendor-presets";
import type { WizardModelCandidate } from "./channel-wizard-steps";

export function shouldAutoFetchChannelCatalog(
    vendor: ChannelVendorPreset,
    rawBaseUrl?: string,
    force = false,
): boolean {
    if (vendor.authMode === "bridge") return false;
    const url = String(rawBaseUrl || "").trim().toLowerCase();
    if (!url) return false;
    if (force || vendor.supportsFetchModels) return true;
    return url.includes("/compatible-mode") || url.includes("/v1") || url.includes("/openai");
}

export function useChannelWizardImport(params: {
    bindableProtocols: AdminChannelModelBindableProtocol[];
    fetchWizardChannelModels: (
        channelId: string,
    ) => Promise<{ models: string[]; latestInventory: AdminChannelModelListItem[] }>;
    batchCreateWizardModels: (
        channelId: string,
        items: Array<{ id: string; capability: string; protocol: string }>,
    ) => Promise<{
        created: number;
        succeededIds: string[];
        failedItems: Array<{ id: string; error: string }>;
        errors: string[];
    }>;
    onImported: () => void;
}) {
    const { bindableProtocols, fetchWizardChannelModels, batchCreateWizardModels, onImported } = params;
    const { message } = App.useApp();

    const [wizardModels, setWizardModels] = useState<WizardModelCandidate[]>([]);
    const [fetchingModels, setFetchingModels] = useState(false);
    const [fetchError, setFetchError] = useState("");
    const [importingModels, setImportingModels] = useState(false);

    const resolveValidProtocolForCap = useCallback(
        (cap: string, preferred: string): string => {
            const matched = bindableProtocols.filter((p) => (p.capabilities || []).includes(cap));
            if (!matched.length) return preferred;
            if (matched.some((p) => p.providerId === preferred)) return preferred;
            return matched[0].providerId;
        },
        [bindableProtocols],
    );

    const resetWizardImport = useCallback(() => {
        setWizardModels([]);
        setFetchError("");
    }, []);

    const loadModelCandidates = useCallback(
        async (channelId: string, vendor: ChannelVendorPreset, rawBaseUrl?: string, forceFetch = false) => {
            if (!shouldAutoFetchChannelCatalog(vendor, rawBaseUrl, forceFetch)) {
                setWizardModels([]);
                setFetchError("");
                return;
            }
            setFetchingModels(true);
            setFetchError("");
            try {
                const { models: remoteIds, latestInventory } = await fetchWizardChannelModels(channelId);
                const existingMap = new Map<string, { capability: string; protocol: string; enabled: boolean }>();
                for (const row of latestInventory) {
                    if (row.channelId !== channelId) continue;
                    const snap = {
                        capability: row.capability || "",
                        protocol: row.protocol || "",
                        enabled: Boolean(row.enabled),
                    };
                    if (row.modelKey) existingMap.set(row.modelKey.trim().toLowerCase(), snap);
                    if (row.providerModelKey) existingMap.set(row.providerModelKey.trim().toLowerCase(), snap);
                }
                const seen = new Set<string>();
                const freshList: WizardModelCandidate[] = [];
                const existingList: WizardModelCandidate[] = [];
                for (const rawId of remoteIds) {
                    const id = String(rawId || "").trim();
                    const lowerKey = id.toLowerCase();
                    if (!id || seen.has(lowerKey)) continue;
                    seen.add(lowerKey);
                    const existing = existingMap.get(lowerKey);
                    const inferred = inferVendorModelDefault(id, vendor, rawBaseUrl);
                    if (existing) {
                        const existingCap =
                            existing.capability === "text" ||
                            existing.capability === "image" ||
                            existing.capability === "video" ||
                            existing.capability === "audio"
                                ? existing.capability
                                : inferred.capability;
                        existingList.push({
                            id,
                            capability: existingCap,
                            protocol: existing.protocol || inferred.protocol,
                            source: "remote",
                            checked: false,
                            alreadyExists: true,
                            existingEnabled: existing.enabled,
                            existingUnconfigured: !existing.capability || !existing.protocol,
                        });
                    } else {
                        freshList.push({
                            id,
                            capability: inferred.capability,
                            protocol: resolveValidProtocolForCap(inferred.capability, inferred.protocol),
                            source: "remote",
                            checked: false,
                            alreadyExists: false,
                        });
                    }
                }
                setWizardModels([...freshList, ...existingList]);
            } catch (err) {
                setWizardModels([]);
                setFetchError(err instanceof Error ? err.message : "上游未返回模型目录");
            } finally {
                setFetchingModels(false);
            }
        },
        [fetchWizardChannelModels, resolveValidProtocolForCap],
    );

    const handleFinishImportModels = useCallback(
        async (activeChannel: AdminModelChannel | null) => {
            if (!activeChannel) return;
            const picked = wizardModels.filter((item) => item.checked && !item.alreadyExists);
            if (picked.length === 0) {
                onImported();
                return;
            }
            setImportingModels(true);
            try {
                const { created, succeededIds, failedItems, errors } = await batchCreateWizardModels(activeChannel.id, picked);
                const succeededSet = new Set(succeededIds.map((id) => id.trim().toLowerCase()));
                const failedErrorMap = new Map(failedItems.map((item) => [item.id.trim().toLowerCase(), item.error]));

                // 将本次成功的条目就地转为“已在库”，失败项保持勾选并记录失败原因，支持抽屉内直接一键重试。
                setWizardModels((prev) =>
                    prev.map((item) => {
                        const lower = item.id.trim().toLowerCase();
                        if (succeededSet.has(lower)) {
                            return {
                                ...item,
                                alreadyExists: true,
                                existingEnabled: false,
                                checked: false,
                                importError: undefined,
                            };
                        }
                        if (failedErrorMap.has(lower)) {
                            return {
                                ...item,
                                alreadyExists: false,
                                checked: true,
                                importError: failedErrorMap.get(lower),
                            };
                        }
                        return item;
                    }),
                );

                if (failedItems.length > 0 && created === 0) {
                    message.error(`导入失败（${failedItems.length} 个）：${errors[0] || "请检查模型协议后重试"}`);
                    return;
                }
                if (failedItems.length > 0) {
                    message.warning(`已导入 ${created} 个模型，仍有 ${failedItems.length} 个失败（已保留勾选，可直接点击按钮重试）`);
                    return;
                }
                message.success(`已导入 ${created} 个模型至库存（默认未启用，可在「模型管理」配置定价后启用）`);
                onImported();
            } catch (err) {
                message.error(err instanceof Error ? err.message : "导入模型失败");
            } finally {
                setImportingModels(false);
            }
        },
        [batchCreateWizardModels, message, onImported, wizardModels],
    );

    const checkedModelCount = wizardModels.filter((item) => item.checked && !item.alreadyExists).length;

    return {
        wizardModels,
        setWizardModels,
        fetchingModels,
        fetchError,
        importingModels,
        checkedModelCount,
        resetWizardImport,
        loadModelCandidates,
        handleFinishImportModels,
    };
}
