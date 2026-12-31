import { ArrowLeft, ArrowRight, Check } from "lucide-react";
import { Alert, App, Button, Drawer, Form, Input, Modal, Space, Typography } from "antd";
import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router";

import { AdminProtocolIcon } from "@/features/admin/components/admin-protocol-icon";
import { emptyChannel } from "@/features/admin/components/admin-settings/settings-constants";
import type { AdminModelChannel } from "@/features/admin";

import { ChannelBasicForm } from "./channel-basic-form";
import { resolveChannelInventory } from "./channel-inventory";
import { ChannelKeyPoolEditor } from "./channel-key-pool-editor";
import {
    CHANNEL_VENDOR_PRESETS,
    matchVendorPresetForChannel,
    type ChannelVendorPreset,
} from "./channel-vendor-presets";
import { ChannelWizardStep1Picker, ChannelWizardStep3Models } from "./channel-wizard-steps";
import { shouldAutoFetchChannelCatalog, useChannelWizardImport } from "./use-channel-wizard-import";
import type { ChannelDrawerTab, ChannelSettingsState } from "./use-channel-settings";

type ChannelEditorDrawerProps = {
    state: ChannelSettingsState;
};

/**
 * 唯一权威渠道管理抽屉（方案 A：新建走 3 步轻向导；已有渠道走「基础与连接 / 密钥池 / 模型目录」三 Tab）。
 */
export function ChannelEditorDrawer({ state }: ChannelEditorDrawerProps) {
    const { message } = App.useApp();
    const navigate = useNavigate();
    const {
        channelForm,
        editingChannel,
        editingChannelId,
        isChannelDrawerOpen,
        drawerInitialTab,
        conflictMessage,
        baseUrlChanged,
        comfyBridges,
        isLoadingComfyBridges,
        isRegisteringComfyBridge,
        isDeletingComfyBridge,
        lastRegisteredBridge,
        clearLastRegisteredBridge,
        registerComfyBridge,
        deleteComfyBridge,
        refreshComfyBridges,
        inventoryByChannelId,
        bindableProtocols,
        isSaving,
        reloadEditingChannel,
        closeChannelDrawer,
        saveChannel,
        fetchWizardChannelModels,
        batchCreateWizardModels,
    } = state;

    const [createStep, setCreateStep] = useState<1 | 2 | 3>(1);
    const [editTab, setEditTab] = useState<ChannelDrawerTab>("basic");
    const [selectedVendor, setSelectedVendor] = useState<ChannelVendorPreset>(
        () => CHANNEL_VENDOR_PRESETS[CHANNEL_VENDOR_PRESETS.length - 1],
    );
    const [wizardSavedChannel, setWizardSavedChannel] = useState<AdminModelChannel | null>(null);
    const [akInput, setAkInput] = useState("");
    const [skInput, setSkInput] = useState("");
    const [probeNotice, setProbeNotice] = useState<{ ok: boolean; text: string } | null>(null);
    const [probing, setProbing] = useState(false);

    const [registerBridgeOpen, setRegisterBridgeOpen] = useState(false);
    const [newBridgeName, setNewBridgeName] = useState("");
    const [advancedExpanded, setAdvancedExpanded] = useState(false);

    // 区分“新建轻向导流”与“已有渠道三 Tab 运维态”：
    // wizardSavedChannel 仅用于新建向导中步进暂存，编辑态严禁遮蔽随列表实时刷新的 editingChannel。
    const isCreateFlow = !editingChannelId;
    const activeChannel = isCreateFlow ? wizardSavedChannel : editingChannel;

    const handleCloseAll = useCallback(() => {
        setAdvancedExpanded(false);
        setProbeNotice(null);
        closeChannelDrawer();
    }, [closeChannelDrawer]);

    const {
        wizardModels,
        setWizardModels,
        fetchingModels,
        fetchError,
        importingModels,
        checkedModelCount,
        resetWizardImport,
        loadModelCandidates,
        handleFinishImportModels,
    } = useChannelWizardImport({
        bindableProtocols,
        fetchWizardChannelModels,
        batchCreateWizardModels,
        onImported: handleCloseAll,
    });

    useEffect(() => {
        if (!isChannelDrawerOpen) return;
        setAkInput("");
        setSkInput("");
        setProbeNotice(null);
        resetWizardImport();
        setAdvancedExpanded(false);

        if (editingChannel) {
            const matchedVendor = matchVendorPresetForChannel(editingChannel.baseUrl, editingChannel.name);
            setSelectedVendor(matchedVendor);
            setWizardSavedChannel(null);
            setEditTab(drawerInitialTab);
            if (drawerInitialTab === "models") {
                void loadModelCandidates(editingChannel.id, matchedVendor, editingChannel.baseUrl, true);
            }
        } else {
            setSelectedVendor(CHANNEL_VENDOR_PRESETS[CHANNEL_VENDOR_PRESETS.length - 1]);
            setWizardSavedChannel(null);
            setCreateStep(1);
            setEditTab("basic");
        }
        // 仅在抽屉打开或切换目标渠道时初始化，避免列表刷新重置当前页签
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [isChannelDrawerOpen, editingChannelId, drawerInitialTab]);

    const hasSavedApiKey = Boolean(activeChannel?.hasApiKey);
    const hasSavedUploadApiKey = Boolean(activeChannel?.hasUploadApiKey);
    const clearApiKey = Form.useWatch("clearApiKey", channelForm) === true;
    const clearUploadApiKey = Form.useWatch("clearUploadApiKey", channelForm) === true;
    const watchedBridgeId = Form.useWatch("bridgeId", channelForm);
    const watchedMediaTransport = Form.useWatch("mediaTransport", channelForm);

    const hasCustomMediaTransport = Boolean(
        watchedMediaTransport &&
            ((watchedMediaTransport.image && watchedMediaTransport.image !== "protocol") ||
                (watchedMediaTransport.video && watchedMediaTransport.video !== "protocol") ||
                (watchedMediaTransport.audio && watchedMediaTransport.audio !== "protocol")),
    );
    const hasAdvancedConfig = Boolean(
        hasSavedUploadApiKey ||
            (typeof watchedBridgeId === "string" && watchedBridgeId.trim() !== "") ||
            hasCustomMediaTransport,
    );
    const forceExpandAdvanced = Boolean(editingChannelId && baseUrlChanged && hasSavedUploadApiKey) || Boolean(lastRegisteredBridge);
    const advancedActiveKeys = advancedExpanded || forceExpandAdvanced ? ["advanced"] : [];

    const handleSelectVendor = (vendor: ChannelVendorPreset) => {
        setSelectedVendor(vendor);
        setAkInput("");
        setSkInput("");
        setProbeNotice(null);
        channelForm.setFieldsValue({
            name: vendor.id === "custom" ? "" : vendor.name,
            baseUrl: vendor.baseUrl,
            apiFormat: vendor.apiFormat,
            apiKey: "",
            enabled: true,
        });
        setCreateStep(2);
    };

    const resolveEffectiveApiKey = (): string | undefined => {
        if (selectedVendor.authMode === "aksk") {
            const ak = akInput.trim();
            const sk = skInput.trim();
            if (!ak && !sk) {
                if (editingChannelId && baseUrlChanged && hasSavedApiKey && !clearApiKey) {
                    if (!isCreateFlow && editTab !== "basic") {
                        setEditTab("basic");
                    }
                    throw new Error(
                        `修改接口地址后不能继承原双密钥，请重填 ${selectedVendor.akLabel || "Access Key"} 与 ${selectedVendor.skLabel || "Secret Key"}，或勾选清空凭据`,
                    );
                }
                return undefined;
            }
            if (!ak || !sk) {
                if (!isCreateFlow && editTab !== "basic") {
                    setEditTab("basic");
                }
                throw new Error(`请同时填写 ${selectedVendor.akLabel || "Access Key"} 与 ${selectedVendor.skLabel || "Secret Key"}`);
            }
            return `${ak}:${sk}`;
        }
        return undefined;
    };

    /** 跨隐藏 Tab 表单校验失败时自动切换到出错 Tab 并滚动聚焦，避免错误被 hidden 遮蔽。 */
    const handleFormValidationError = useCallback(
        (err: unknown) => {
            const errorFields = (err as { errorFields?: Array<{ name?: (string | number)[]; errors?: string[] }> })?.errorFields;
            if (!Array.isArray(errorFields) || errorFields.length === 0) return false;
            const firstErr = errorFields[0]!;
            const rootField = String(firstErr.name?.[0] ?? "");
            const isKeyPoolField = rootField === "keySelectionMode";
            if (!isCreateFlow) {
                const targetTab: ChannelDrawerTab = isKeyPoolField ? "keys" : "basic";
                if (editTab !== targetTab) setEditTab(targetTab);
            }
            if (rootField === "uploadApiKey") {
                setAdvancedExpanded(true);
            }
            const errMsg = firstErr.errors?.[0];
            if (errMsg) message.error(errMsg);
            window.setTimeout(() => {
                if (firstErr.name?.length) {
                    channelForm.scrollToField(firstErr.name, { behavior: "smooth", block: "center" });
                    try {
                        channelForm.focusField(firstErr.name);
                    } catch {
                        // 忽略不可聚焦组件
                    }
                }
            }, 60);
            return true;
        },
        [channelForm, editTab, isCreateFlow, message],
    );

    const persistCurrentChannel = async (keepOpen: boolean, silent = false) => {
        const overrideApiKey = resolveEffectiveApiKey();
        try {
            const saved = await saveChannel({
                keepOpen,
                silent,
                overrideApiKey,
                targetChannelId: activeChannel?.id,
                expectedUpdatedAt: activeChannel?.updatedAt,
            });
            if (keepOpen) {
                if (isCreateFlow) {
                    setWizardSavedChannel(saved);
                }
                channelForm.setFieldValue("updatedAt", saved.updatedAt);
                setAkInput("");
                setSkInput("");
            }
            return saved;
        } catch (err) {
            handleFormValidationError(err);
            throw err;
        }
    };

    const handleTestConnection = async () => {
        setProbeNotice(null);
        setProbing(true);
        const start = performance.now();
        try {
            const saved = await persistCurrentChannel(true, true);
            if (shouldAutoFetchChannelCatalog(selectedVendor, saved.baseUrl)) {
                const { models: list } = await fetchWizardChannelModels(saved.id);
                const ms = Math.round(performance.now() - start);
                setProbeNotice({ ok: true, text: `连接成功 · ${ms}ms · 读取到 ${list.length} 个上游模型` });
            } else {
                const ms = Math.round(performance.now() - start);
                setProbeNotice({ ok: true, text: `渠道凭据已保存（${ms}ms）· 可在下一步拉取或手动添加模型` });
            }
        } catch (err) {
            setProbeNotice({ ok: false, text: err instanceof Error ? err.message : "测试连接失败" });
        } finally {
            setProbing(false);
        }
    };

    const handleEnterCreateStep3 = async () => {
        try {
            const saved = await persistCurrentChannel(true, true);
            setCreateStep(3);
            await loadModelCandidates(saved.id, selectedVendor, saved.baseUrl);
        } catch (err) {
            if (err instanceof Error && err.message && !("errorFields" in err)) {
                message.error(err.message);
            }
        }
    };

    const handleSwitchEditTab = (next: ChannelDrawerTab) => {
        setEditTab(next);
        if (next === "models" && activeChannel && wizardModels.length === 0 && !fetchingModels) {
            void loadModelCandidates(activeChannel.id, selectedVendor, activeChannel.baseUrl, true);
        }
    };

    const handleRegisterBridge = async () => {
        const trimmed = newBridgeName.trim();
        if (!trimmed) return;
        try {
            await registerComfyBridge(trimmed);
            setNewBridgeName("");
            setRegisterBridgeOpen(false);
        } catch {
            // 错误已由 mutation 统一提示
        }
    };

    const isFullHeightView = (isCreateFlow && createStep === 3) || (!isCreateFlow && (editTab === "keys" || editTab === "models"));
    const showBasicForm = (isCreateFlow && createStep === 2) || (!isCreateFlow && editTab === "basic");
    const showKeyPoolTab = !isCreateFlow && editTab === "keys" && Boolean(activeChannel);
    const showModelsView = (isCreateFlow && createStep === 3) || (!isCreateFlow && editTab === "models");

    const poolSummary = activeChannel?.keyPool;
    const inventoryTotal = activeChannel ? resolveChannelInventory(inventoryByChannelId, activeChannel).total : 0;

    const renderDrawerHeader = () => {
        if (isCreateFlow) {
            return (
                <div className="flex flex-wrap items-center gap-3">
                    <span>新增渠道</span>
                    <div className="inline-flex items-center gap-1.5 text-xs font-normal text-[var(--ant-color-text-tertiary)]">
                        <button
                            type="button"
                            disabled={Boolean(activeChannel)}
                            onClick={() => {
                                if (!activeChannel) setCreateStep(1);
                            }}
                            className={`rounded border-0 bg-transparent px-2 py-0.5 ${
                                createStep === 1
                                    ? "bg-[var(--ant-color-fill-secondary)] font-medium text-[var(--ant-color-text)]"
                                    : "text-[var(--ant-color-success)]"
                            } ${!activeChannel ? "cursor-pointer" : "cursor-default"}`}
                        >
                            1. 选择提供商
                        </button>
                        <span>/</span>
                        <button
                            type="button"
                            disabled={createStep === 1}
                            onClick={() => {
                                if (createStep > 1) setCreateStep(2);
                            }}
                            className={`rounded border-0 bg-transparent px-2 py-0.5 ${
                                createStep === 2
                                    ? "bg-[var(--ant-color-fill-secondary)] font-medium text-[var(--ant-color-text)]"
                                    : createStep > 2
                                      ? "cursor-pointer text-[var(--ant-color-success)]"
                                      : ""
                            }`}
                        >
                            2. 连接与初始密钥
                        </button>
                        <span>/</span>
                        <span
                            className={`rounded px-2 py-0.5 ${
                                createStep === 3
                                    ? "bg-[var(--ant-color-fill-secondary)] font-medium text-[var(--ant-color-text)]"
                                    : ""
                            }`}
                        >
                            3. 获取并添加模型
                        </span>
                    </div>
                </div>
            );
        }
        return (
            <div className="flex min-w-0 items-center gap-2.5">
                <AdminProtocolIcon id={selectedVendor.id} name={activeChannel?.name || selectedVendor.name} size="sm" />
                <span className="truncate">{activeChannel?.name || "配置渠道"}</span>
            </div>
        );
    };

    const renderDrawerFooter = () => {
        if (isCreateFlow) {
            if (createStep === 1) {
                return (
                    <div className="flex items-center justify-between gap-2">
                        <Typography.Text type="secondary" className="text-xs">
                            点选任意提供商卡片，自动进入第 2 步
                        </Typography.Text>
                        <Button onClick={handleCloseAll}>取消</Button>
                    </div>
                );
            }
            if (createStep === 2) {
                return (
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <Space>
                            {!activeChannel ? (
                                <Button type="text" icon={<ArrowLeft size={14} />} onClick={() => setCreateStep(1)}>
                                    返回重选
                                </Button>
                            ) : null}
                            <Button loading={probing} onClick={() => void handleTestConnection()}>
                                测试连接
                            </Button>
                        </Space>
                        <Space>
                            <Button
                                loading={isSaving}
                                onClick={() =>
                                    void persistCurrentChannel(false).catch((err) => {
                                        if (err instanceof Error && err.message && !("errorFields" in err)) {
                                            message.error(err.message);
                                        }
                                    })
                                }
                            >
                                保存渠道
                            </Button>
                            <Button
                                type="primary"
                                loading={isSaving}
                                icon={<ArrowRight size={14} />}
                                iconPosition="end"
                                onClick={() => void handleEnterCreateStep3()}
                            >
                                下一步：获取模型
                            </Button>
                        </Space>
                    </div>
                );
            }
            return (
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <Button type="text" onClick={handleCloseAll}>
                        关闭
                    </Button>
                    <Space size={10}>
                        <Typography.Text type="secondary" className="text-xs">
                            已选 <strong>{checkedModelCount}</strong> 个新模型
                        </Typography.Text>
                        <Button
                            type="primary"
                            loading={importingModels}
                            disabled={checkedModelCount === 0}
                            icon={<Check size={14} />}
                            onClick={() => void handleFinishImportModels(activeChannel)}
                        >
                            导入 {checkedModelCount} 个模型并完成
                        </Button>
                    </Space>
                </div>
            );
        }

        // 已有渠道三 Tab 底栏
        if (editTab === "basic") {
            return (
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <Button loading={probing} onClick={() => void handleTestConnection()}>
                        测试连接
                    </Button>
                    <Space>
                        <Button onClick={handleCloseAll}>取消</Button>
                        <Button
                            type="primary"
                            loading={isSaving}
                            onClick={() =>
                                void persistCurrentChannel(false).catch((err) => {
                                    if (err instanceof Error && err.message && !("errorFields" in err)) {
                                        message.error(err.message);
                                    }
                                })
                            }
                        >
                            保存渠道
                        </Button>
                    </Space>
                </div>
            );
        }

        if (editTab === "keys") {
            return (
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <Typography.Text type="secondary" className="text-xs">
                        单 Key 增删与启停实时生效，策略调整点击右侧保存
                    </Typography.Text>
                    <Space>
                        <Button onClick={handleCloseAll}>关闭</Button>
                        <Button
                            type="primary"
                            loading={isSaving}
                            onClick={() =>
                                void persistCurrentChannel(true).catch((err) => {
                                    if (err instanceof Error && err.message && !("errorFields" in err)) {
                                        message.error(err.message);
                                    }
                                })
                            }
                        >
                            保存策略
                        </Button>
                    </Space>
                </div>
            );
        }

        return (
            <div className="flex flex-wrap items-center justify-between gap-2">
                <Button type="text" onClick={handleCloseAll}>
                    关闭
                </Button>
                <Space size={10}>
                    <Typography.Text type="secondary" className="text-xs">
                        已选 <strong>{checkedModelCount}</strong> 个新模型
                    </Typography.Text>
                    <Button
                        type="primary"
                        loading={importingModels}
                        disabled={checkedModelCount === 0}
                        icon={<Check size={14} />}
                        onClick={() => void handleFinishImportModels(activeChannel)}
                    >
                        导入 {checkedModelCount} 个模型并完成
                    </Button>
                </Space>
            </div>
        );
    };

    const editTabs: Array<{ key: ChannelDrawerTab; label: string }> = [
        { key: "basic", label: "基础与连接" },
        {
            key: "keys",
            label:
                poolSummary && poolSummary.totalKeys > 0
                    ? `密钥池 (${poolSummary.healthyKeys}/${poolSummary.totalKeys})`
                    : "密钥池",
        },
        {
            key: "models",
            label: inventoryTotal > 0 ? `模型目录 (${inventoryTotal})` : "模型目录",
        },
    ];

    return (
        <>
            <Drawer
                title={renderDrawerHeader()}
                open={isChannelDrawerOpen}
                size="min(780px, 94vw)"
                styles={{
                    body: isFullHeightView
                        ? { display: "flex", flexDirection: "column", overflow: "hidden", paddingTop: !isCreateFlow ? 0 : undefined }
                        : { paddingTop: !isCreateFlow ? 0 : undefined },
                }}
                onClose={handleCloseAll}
                destroyOnHidden
                footer={renderDrawerFooter()}
            >
                {!isCreateFlow ? (
                    <div className="-mx-6 mb-4 flex shrink-0 items-center gap-1 border-b border-[var(--ant-color-border-secondary)] px-6 text-xs">
                        {editTabs.map((tab) => {
                            const active = editTab === tab.key;
                            return (
                                <button
                                    key={tab.key}
                                    type="button"
                                    onClick={() => handleSwitchEditTab(tab.key)}
                                    className={`-mb-px cursor-pointer border-0 border-b-2 bg-transparent px-3 py-2.5 transition-colors ${
                                        active
                                            ? "border-[var(--ant-color-primary)] font-medium text-[var(--ant-color-text)]"
                                            : "border-transparent text-[var(--ant-color-text-secondary)] hover:text-[var(--ant-color-text)]"
                                    }`}
                                >
                                    {tab.label}
                                </button>
                            );
                        })}
                    </div>
                ) : null}

                {conflictMessage ? (
                    <Alert
                        type="warning"
                        showIcon
                        className="mb-4 shrink-0"
                        title="编辑版本冲突（409）"
                        description={conflictMessage}
                        action={
                            <Button size="small" type="primary" onClick={() => void reloadEditingChannel()}>
                                刷新最新数据
                            </Button>
                        }
                    />
                ) : null}

                {isCreateFlow && createStep === 1 ? <ChannelWizardStep1Picker onSelect={handleSelectVendor} /> : null}

                {showModelsView ? (
                    <ChannelWizardStep3Models
                        vendor={selectedVendor}
                        channelName={activeChannel?.name || String(channelForm.getFieldValue("name") || "")}
                        baseUrl={activeChannel?.baseUrl || String(channelForm.getFieldValue("baseUrl") || "")}
                        canFetchRemote={selectedVendor.authMode !== "bridge"}
                        models={wizardModels}
                        bindableProtocols={bindableProtocols}
                        loading={fetchingModels}
                        fetchError={fetchError}
                        onBackToStep2={() => (isCreateFlow ? setCreateStep(2) : setEditTab("basic"))}
                        onRefetch={() => {
                            if (activeChannel) {
                                void loadModelCandidates(activeChannel.id, selectedVendor, activeChannel.baseUrl, true);
                            }
                        }}
                        onGoToModels={
                            activeChannel
                                ? () => {
                                      const targetId = activeChannel.id;
                                      handleCloseAll();
                                      navigate(`/admin/models?channelId=${encodeURIComponent(targetId)}`);
                                  }
                                : undefined
                        }
                        onChangeModels={setWizardModels}
                    />
                ) : null}

                {/* 单一 Form 挂载基础连接字段与密钥池策略字段，切换 Tab 时保持表单值零丢失 */}
                <Form
                    form={channelForm}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{ ...emptyChannel, clearApiKey: false, clearUploadApiKey: false }}
                    className={
                        showKeyPoolTab
                            ? "flex min-h-0 flex-1 flex-col"
                            : showBasicForm
                              ? undefined
                              : "hidden"
                    }
                >
                    <div className={showBasicForm ? undefined : "hidden"}>
                        <ChannelBasicForm
                            isCreateMode={isCreateFlow}
                            selectedVendor={selectedVendor}
                            activeChannel={activeChannel}
                            editingChannelId={editingChannelId}
                            baseUrlChanged={baseUrlChanged}
                            hasSavedApiKey={hasSavedApiKey}
                            hasSavedUploadApiKey={hasSavedUploadApiKey}
                            clearApiKey={clearApiKey}
                            clearUploadApiKey={clearUploadApiKey}
                            akInput={akInput}
                            skInput={skInput}
                            onChangeAk={setAkInput}
                            onChangeSk={setSkInput}
                            probeNotice={probeNotice}
                            advancedActiveKeys={advancedActiveKeys}
                            hasAdvancedConfig={hasAdvancedConfig}
                            onAdvancedChange={setAdvancedExpanded}
                            comfyBridges={comfyBridges}
                            isLoadingComfyBridges={isLoadingComfyBridges}
                            isDeletingComfyBridge={isDeletingComfyBridge}
                            lastRegisteredBridge={lastRegisteredBridge}
                            onClearLastRegisteredBridge={clearLastRegisteredBridge}
                            onRefreshComfyBridges={() => void refreshComfyBridges()}
                            onOpenRegisterBridge={() => setRegisterBridgeOpen(true)}
                            onDeleteComfyBridge={(id) => void deleteComfyBridge(id).catch(() => undefined)}
                            onChangeVendor={() => setCreateStep(1)}
                        />
                    </div>

                    {showKeyPoolTab && activeChannel ? (
                        <ChannelKeyPoolEditor
                            channelId={activeChannel.id}
                            authMode={selectedVendor.authMode}
                            akLabel={selectedVendor.akLabel}
                            skLabel={selectedVendor.skLabel}
                            onPoolChanged={() => void state.loadSettings()}
                        />
                    ) : null}
                </Form>
            </Drawer>

            <Modal
                title="注册新系统 Comfy Bridge"
                open={registerBridgeOpen}
                okText="注册并绑定"
                cancelText="取消"
                confirmLoading={isRegisteringComfyBridge}
                onCancel={() => {
                    setNewBridgeName("");
                    setRegisterBridgeOpen(false);
                }}
                onOk={() => void handleRegisterBridge()}
                destroyOnHidden
            >
                <div className="space-y-2 pt-2">
                    <Typography.Text type="secondary" className="block text-xs">
                        注册成功后将生成一次性 Bridge Token，请在本地或算力节点的 comfy-bridge 启动配置中填入该 Token。
                    </Typography.Text>
                    <Input
                        value={newBridgeName}
                        onChange={(event) => setNewBridgeName(event.target.value)}
                        placeholder="例如：上海 A100 节点 / 本地工作站"
                        maxLength={80}
                        onPressEnter={() => void handleRegisterBridge()}
                    />
                </div>
            </Modal>
        </>
    );
}
