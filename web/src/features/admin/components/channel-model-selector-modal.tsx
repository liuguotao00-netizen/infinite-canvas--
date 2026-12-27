import { RefreshCw } from "lucide-react";
import { App, Button, Checkbox, Flex, Input, Modal, Segmented, Space, Tag, Tabs, Typography } from "antd";
import { useEffect, useMemo, useState } from "react";
import { deselectVisibleModels, filterImportModels, selectExistingImportModels, selectVisibleModels } from "@/features/admin/lib/channel-model-import-selection";
import type { ChannelModelCatalogItem } from "@/features/admin/services/channel-models";
import type { ChannelCatalogDiff } from "@/features/admin/services/channel-models";
import type { CatalogModelCost } from "@/shared/lib/model-config-pure";
import type { ModelCapability } from "@/shared/lib/model-config-pure";

type ModelSelectTabKey = "new" | "current";
const capabilityOptions: Array<{ label: string; value: ModelCapability }> = [
    { label: "生图", value: "image" },
    { label: "视频", value: "video" },
    { label: "文本", value: "text" },
    { label: "音频", value: "audio" },
];

const capabilityBadgeLabels: Record<ModelCapability, string> = {
    image: "生图",
    video: "视频",
    text: "文本",
    audio: "音频",
};

type ChannelModelSelectorModalProps = {
    variant?: "admin" | "user";
    channel?: { name?: string; modelCosts?: CatalogModelCost[] };
    models: string[];
    sourceModels?: string[];
    catalogItems?: ChannelModelCatalogItem[];
    catalogDiff?: ChannelCatalogDiff | null;
    existingImportKeys?: string[];
    onCancel: () => void;
    onConfirm: (models: string[], modelCosts?: CatalogModelCost[]) => void | Promise<void>;
    onFetchModels: () => Promise<string[] | undefined>;
    onModelsFetched?: (models: string[]) => void;
};

export function ChannelModelSelectorModal({ variant = "user", channel, models, sourceModels = [], catalogItems = [], catalogDiff = null, existingImportKeys = [], onCancel, onConfirm, onFetchModels, onModelsFetched }: ChannelModelSelectorModalProps) {
    const { message } = App.useApp();
    const [source, setSource] = useState(() => uniqueModels(sourceModels));
    const [existing, setExisting] = useState(() => uniqueModels(models));
    const [selected, setSelected] = useState(() => uniqueModels(models));
    const [keyword, setKeyword] = useState("");
    const [newModel, setNewModel] = useState("");
    const [activeTab, setActiveTab] = useState<ModelSelectTabKey | "classification">("current");
    const [fetching, setFetching] = useState(false);
    const [saving, setSaving] = useState(false);
    const [modelCosts, setModelCosts] = useState<CatalogModelCost[]>(() => [...(channel?.modelCosts || [])]);
    const isClassifying = variant === "user" && activeTab === "classification";
    const showClassification = variant === "user";

    useEffect(() => {
        setModelCosts([...(channel?.modelCosts || [])]);
    }, [channel?.modelCosts]);
    const catalogTypeByModel = useMemo(() => {
        const map = new Map<string, ModelCapability>();
        for (const item of catalogItems) {
            const id = item.id?.trim();
            const modelType = item.modelType?.trim() as ModelCapability | undefined;
            if (!id || !modelType || !capabilityOptions.some((option) => option.value === modelType)) continue;
            map.set(id, modelType);
        }
        return map;
    }, [catalogItems]);
    const groups = useMemo(() => buildModelGroups(source, existing), [source, existing]);
    const activeModels = useMemo(() => {
        const pool = activeTab === "classification" ? selected : groups[activeTab];
        return filterImportModels(pool, keyword);
    }, [activeTab, groups, keyword, selected]);
    const isAdmin = variant === "admin";
    const activeSelectedCount = activeModels.filter((model) => selected.includes(model)).length;

    const fetchModels = async () => {
        setActiveTab("new");
        setFetching(true);
        try {
            const fetchedModels = await onFetchModels();
            if (fetchedModels === undefined) return;
            onModelsFetched?.(fetchedModels);
            if (!fetchedModels.length) {
                message.warning("上游未返回模型列表，请手动输入模型名称");
                return;
            }
            const current = uniqueModels(selected);
            setExisting(current);
            setSource(uniqueModels(fetchedModels));
            if (isAdmin) {
                setSelected(selectExistingImportModels(uniqueModels(fetchedModels), existingImportKeys));
            } else {
                setSelected(uniqueModels([...fetchedModels, ...current]));
            }
            setKeyword("");
            setNewModel("");
            setActiveTab("new");
            message.success(`已获取 ${fetchedModels.length} 个模型，请选择后确认`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取模型失败");
        } finally {
            setFetching(false);
        }
    };

    const addModel = () => {
        const model = newModel.trim();
        if (!model) return;
        setExisting((current) => uniqueModels([...current, model]));
        setSelected((current) => uniqueModels([...current, model]));
        setNewModel("");
        setActiveTab("current");
    };

    const toggleModel = (model: string, checked: boolean) => {
        setSelected((current) => (checked ? uniqueModels([...current, model]) : current.filter((item) => item !== model)));
    };

    const selectActiveModels = () => setSelected((current) => selectVisibleModels(current, activeModels));
    const clearActiveModels = () => setSelected((current) => deselectVisibleModels(current, activeModels));
    const confirm = async () => {
        setSaving(true);
        try {
            const costsByModel = new Map(modelCosts.map((cost) => [cost.model, cost]));
            const nextCosts = uniqueModels(selected).map((model) => costsByModel.get(model) || { model, capability: "", protocol: "" });
            await onConfirm(uniqueModels(selected), variant === "user" ? nextCosts : undefined);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存渠道配置失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <Modal
            title={
                <Space size={12}>
                    选择渠道模型
                    <Typography.Text type="secondary">
                        已选择 {selected.length} / {uniqueModels([...source, ...existing]).length}（写入模型管理默认停用；能力/协议在「模型管理」）
                    </Typography.Text>
                </Space>
            }
            open
            width={960}
            onCancel={onCancel}
            footer={
                <Space>
                    <Button onClick={onCancel}>取消</Button>
                    <Button type="primary" loading={saving} onClick={() => void confirm()}>
                        确定
                    </Button>
                </Space>
            }
            destroyOnHidden
        >
            <Flex vertical gap={14}>
                {isAdmin && catalogDiff ? (
                    <Flex gap={8} wrap>
                        {catalogDiff.added.length ? <Tag color="green">新增 {catalogDiff.added.length}</Tag> : null}
                        {catalogDiff.missing.length ? <Tag color="orange">上游消失 {catalogDiff.missing.length}</Tag> : null}
                        {catalogDiff.disabled.length ? <Tag color="red">已停用 {catalogDiff.disabled.length}</Tag> : null}
                        {catalogDiff.unavailable.length ? <Tag>不可用 {catalogDiff.unavailable.length}</Tag> : null}
                        {catalogDiff.baselineReset ? <Tag color="purple">连接配置变更，diff 已重置</Tag> : null}
                        {catalogDiff.firstRead ? <Tag>首次读取</Tag> : null}
                    </Flex>
                ) : null}
                <Flex gap={12} wrap>
                    <Input.Search placeholder="搜索模型" allowClear value={keyword} onChange={(event) => setKeyword(event.target.value)} style={{ flex: "1 1 260px" }} />
                    <Space.Compact style={{ flex: "1 1 320px" }}>
                        <Input value={newModel} placeholder="输入模型名称" onChange={(event) => setNewModel(event.target.value)} onPressEnter={addModel} />
                        <Button onClick={addModel}>增加模型</Button>
                        <Button icon={<RefreshCw size={14} />} loading={fetching} onClick={() => void fetchModels()}>
                            拉取模型列表
                        </Button>
                    </Space.Compact>
                </Flex>
                <Tabs
                    activeKey={activeTab}
                    styles={{ indicator: { display: isClassifying ? "none" : undefined } }}
                    onChange={(key) => setActiveTab(key as ModelSelectTabKey)}
                    items={[
                        { key: "new", label: `新获取的模型 (${groups.new.length})` },
                        { key: "current", label: `已有的模型 (${groups.current.length})` },
                    ]}
                />
                <Flex justify="space-between" align="center" gap={12} wrap>
                    <Typography.Text type="secondary">
                        当前列表已选择 {activeSelectedCount} / {activeModels.length}
                    </Typography.Text>
                    <Space size={8}>
                        {showClassification ? (
                            <Button size="small" type={isClassifying ? "primary" : "default"} disabled={!selected.length} onClick={() => { setActiveTab("classification"); setKeyword(""); }}>
                                模型分类设置
                            </Button>
                        ) : null}
                        <Button size="small" disabled={isClassifying || !activeModels.length || activeSelectedCount === activeModels.length} onClick={selectActiveModels}>
                            全选当前列表
                        </Button>
                        <Button size="small" disabled={isClassifying || !activeSelectedCount} onClick={clearActiveModels}>
                            取消当前列表
                        </Button>
                    </Space>
                </Flex>
                <div style={{ maxHeight: 420, overflowY: "auto", scrollbarGutter: "stable", borderTop: "1px solid var(--ant-color-border-secondary)", paddingTop: 12 }}>
                    {activeModels.length ? (
                        <div style={{ display: "grid", gridTemplateColumns: isClassifying ? "1fr" : "repeat(2, minmax(0, 1fr))", columnGap: 24, rowGap: 12, paddingRight: isClassifying ? 5 : 0 }}>
                            {activeModels.map((model) => {
                                const catalogType = catalogTypeByModel.get(model);
                                const capabilityBadge = catalogType ? (
                                    <Tag color="blue" style={{ marginInlineStart: 8, flexShrink: 0 }}>
                                        {capabilityBadgeLabels[catalogType]}
                                    </Tag>
                                ) : null;
                                return isClassifying ? (
                                <Flex key={model} justify="space-between" align="center" gap={16}>
                                    <Flex align="center" gap={8} style={{ flex: 1, minWidth: 0 }}>
                                        <Typography.Text title={model} style={{ minWidth: 0, wordBreak: "break-all" }}>
                                            {model}
                                        </Typography.Text>
                                        {capabilityBadge}
                                    </Flex>
                                    <Segmented
                                        size="small"
                                        options={capabilityOptions}
                                        value={(modelCosts.find((cost) => cost.model === model)?.capability as ModelCapability) || catalogType || ""}
                                        onChange={(value) =>
                                            setModelCosts((current) => {
                                                const existing = current.find((cost) => cost.model === model);
                                                const next = current.filter((cost) => cost.model !== model);
                                                next.push({ model, capability: value, protocol: existing?.protocol || "" });
                                                return next;
                                            })
                                        }
                                        style={{ flexShrink: 0 }}
                                    />
                                </Flex>
                            ) : (
                                <Checkbox key={model} checked={selected.includes(model)} onChange={(event) => toggleModel(model, event.target.checked)}>
                                    <span style={{ display: "inline-flex", alignItems: "center", flexWrap: "wrap", gap: 4 }}>
                                        <Typography.Text title={model} style={{ wordBreak: "break-all" }}>{model}</Typography.Text>
                                        {capabilityBadge}
                                    </span>
                                </Checkbox>
                            );
                            })}
                        </div>
                    ) : (
                        <div style={{ padding: "48px 0", textAlign: "center" }}>
                            <Typography.Text type="secondary">没有匹配的模型</Typography.Text>
                        </div>
                    )}
                </div>
            </Flex>
        </Modal>
    );
}

function buildModelGroups(sourceModels: string[], existingModels: string[]): Record<ModelSelectTabKey, string[]> {
    const source = uniqueModels(sourceModels);
    const existing = uniqueModels(existingModels);
    const existingSet = new Set(existing);
    return { new: source.filter((model) => !existingSet.has(model)), current: existing };
}

function uniqueModels(models: string[]) {
    return Array.from(new Set(models.filter(Boolean)));
}
