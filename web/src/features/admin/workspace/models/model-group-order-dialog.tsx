import { ArrowDown, ArrowUp, GripVertical } from "lucide-react";
import { App, Button, Modal, Tabs, Typography } from "antd";
import { useEffect, useMemo, useState } from "react";

import {
    saveAdminDisplayGroupOrder,
    saveAdminModelGroupOrder,
    type AdminModelGroupOrderConfig,
} from "@/features/admin";
import { useConfigStore } from "@/shared/stores/use-config-store";

type Props = {
    open: boolean;
    groups: string[];
    config: AdminModelGroupOrderConfig;
    onClose: () => void;
    onSaved: (next: AdminModelGroupOrderConfig) => void;
};

function mergeOrderWithGroups(saved: string[], groups: string[]): string[] {
    const known = new Set(groups);
    const picked = saved.filter((name) => known.has(name));
    const seen = new Set(picked);
    const rest = groups
        .filter((name) => !seen.has(name))
        .sort((left, right) => {
            if (left === "未分类" && right !== "未分类") return 1;
            if (right === "未分类" && left !== "未分类") return -1;
            return left.localeCompare(right, "zh-CN");
        });
    return [...picked, ...rest];
}

/** 管理端模型分组排序弹窗：分别调整后台分组序（modelGroupOrder）与前台选模器一级聚合序（displayGroupOrder）。 */
export function ModelGroupOrderDialog({ open, groups, config, onClose, onSaved }: Props) {
    const { message } = App.useApp();
    const [activeTab, setActiveTab] = useState<"display" | "admin">("display");
    const [displayOrder, setDisplayOrder] = useState<string[]>([]);
    const [adminOrder, setAdminOrder] = useState<string[]>([]);
    const [draggingIndex, setDraggingIndex] = useState<number | null>(null);
    const [saving, setSaving] = useState(false);

    const initialDisplay = useMemo(() => mergeOrderWithGroups(config.displayGroupOrder || [], groups), [config.displayGroupOrder, groups]);
    const initialAdmin = useMemo(() => mergeOrderWithGroups(config.modelGroupOrder || [], groups), [config.modelGroupOrder, groups]);

    useEffect(() => {
        if (!open) return;
        setDisplayOrder(initialDisplay);
        setAdminOrder(initialAdmin);
        setDraggingIndex(null);
    }, [initialAdmin, initialDisplay, open]);

    const currentList = activeTab === "display" ? displayOrder : adminOrder;
    const setCurrentList = activeTab === "display" ? setDisplayOrder : setAdminOrder;

    const moveItem = (fromIndex: number, toIndex: number) => {
        if (toIndex < 0 || toIndex >= currentList.length || fromIndex === toIndex) return;
        setCurrentList((prev) => {
            const next = [...prev];
            const [moved] = next.splice(fromIndex, 1);
            next.splice(toIndex, 0, moved);
            return next;
        });
    };

    const handleSave = async () => {
        setSaving(true);
        try {
            const nextConfig =
                activeTab === "display"
                    ? await saveAdminDisplayGroupOrder(displayOrder)
                    : await saveAdminModelGroupOrder(adminOrder);
            message.success(activeTab === "display" ? "前台选模器分组排序已保存" : "后台模型分组排序已保存");
            onSaved(nextConfig);
            if (activeTab === "display") {
                void useConfigStore
                    .getState()
                    .loadPublicSettings()
                    .catch(() => undefined);
            }
            onClose();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存分组排序失败");
        } finally {
            setSaving(false);
        }
    };

    const renderOrderList = (hint: string) => (
        <div className="space-y-3">
            <Typography.Paragraph type="secondary" className="!mb-0 text-xs">
                {hint}
            </Typography.Paragraph>
            <div className="max-h-[48vh] space-y-1.5 overflow-y-auto pr-1">
                {currentList.map((name, index) => (
                    <div
                        key={name}
                        draggable
                        onDragStart={() => setDraggingIndex(index)}
                        onDragOver={(event) => event.preventDefault()}
                        onDrop={() => {
                            if (draggingIndex !== null) moveItem(draggingIndex, index);
                            setDraggingIndex(null);
                        }}
                        onDragEnd={() => setDraggingIndex(null)}
                        className="flex items-center gap-2 rounded-md border border-border/80 bg-background px-2.5 py-1.5 text-sm transition-colors hover:border-primary/40"
                    >
                        <GripVertical className="size-3.5 shrink-0 cursor-grab text-muted-foreground" aria-hidden="true" />
                        <span className="w-6 shrink-0 text-xs tabular-nums text-muted-foreground">{index + 1}</span>
                        <span className="min-w-0 flex-1 truncate font-medium">{name}</span>
                        <Button
                            size="small"
                            type="text"
                            aria-label={`上移 ${name}`}
                            disabled={index === 0}
                            icon={<ArrowUp className="size-3.5" />}
                            onClick={() => moveItem(index, index - 1)}
                        />
                        <Button
                            size="small"
                            type="text"
                            aria-label={`下移 ${name}`}
                            disabled={index === currentList.length - 1}
                            icon={<ArrowDown className="size-3.5" />}
                            onClick={() => moveItem(index, index + 1)}
                        />
                    </div>
                ))}
                {currentList.length === 0 ? (
                    <div className="py-8 text-center text-xs text-muted-foreground">暂无可排序的模型分组（请先在渠道模型中设置展示名）</div>
                ) : null}
            </div>
        </div>
    );

    return (
        <Modal
            open={open}
            title="分组排序"
            width={560}
            onCancel={onClose}
            destroyOnHidden
            okText={activeTab === "display" ? "保存前台排序" : "保存后台排序"}
            cancelText="取消"
            confirmLoading={saving}
            onOk={() => void handleSave()}
        >
            <Tabs
                activeKey={activeTab}
                onChange={(key) => {
                    setActiveTab(key as "display" | "admin");
                    setDraggingIndex(null);
                }}
                items={[
                    {
                        key: "display",
                        label: "前台选模器顺序",
                        children: renderOrderList("控制用户端选模器左侧一级产品模型分组的展示顺序，支持拖拽或上下微调；未列出分组按名称排在后面。"),
                    },
                    {
                        key: "admin",
                        label: "后台模型列表分组序",
                        children: renderOrderList("控制管理端模型列表按展示名聚合时的分组展示顺序，不影响前台用户顺序与路由调度。"),
                    },
                ]}
            />
        </Modal>
    );
}
