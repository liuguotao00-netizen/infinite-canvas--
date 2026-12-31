import { Button, Flex, Input, Space, Typography } from "antd";
import type { Dispatch, SetStateAction } from "react";

import type { AdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";
import { deleteAdminCapabilityTemplate, renameAdminCapabilityTemplate } from "@/features/admin/services/api/capability-templates";

type CapabilityTemplatesSectionProps = {
    templates: AdminCapabilityTemplate[];
    valueText: string;
    undoText: string | null;
    templateName: string;
    setTemplateName: Dispatch<SetStateAction<string>>;
    token: string;
    message: { success: (content: string) => void; error: (content: string) => void };
    modal: { confirm: (config: Record<string, unknown>) => void };
    onChangeText: (next: string) => void;
    setUndoText: Dispatch<SetStateAction<string | null>>;
    applyBuiltin: () => Promise<void>;
    applyConfig: (next: Record<string, unknown>) => void;
    saveTemplate: () => Promise<void>;
    loadTemplates: () => Promise<void>;
};

/** 高级配置内的服务端能力模板管理：另存、套用、改名、删除与撤销套用。 */
export function CapabilityTemplatesSection(props: CapabilityTemplatesSectionProps) {
    const { templates, undoText, templateName, setTemplateName, message, modal, onChangeText, setUndoText, applyConfig, saveTemplate, loadTemplates } = props;
    return (
        <Flex vertical gap={12}>
            <Flex align="center" gap={10} wrap="wrap">
                <Input
                    style={{ maxWidth: 280 }}
                    value={templateName}
                    onChange={(event) => setTemplateName(event.target.value)}
                    placeholder="输入模板名称，另存当前能力配置"
                />
                <Button onClick={() => void saveTemplate()}>另存为模板</Button>
                {undoText != null ? (
                    <Button
                        onClick={() => {
                            onChangeText(undoText);
                            setUndoText(null);
                        }}
                    >
                        撤销套用
                    </Button>
                ) : null}
            </Flex>
            {templates.length > 0 ? (
                <Space orientation="vertical" className="w-full">
                    {templates.map((item) => (
                        <Flex key={item.id} gap={8} align="center" wrap="wrap" className="rounded-md border border-solid border-neutral-200 px-3 py-2 dark:border-white/10">
                            <Typography.Text className="min-w-[140px] flex-1">{item.name}</Typography.Text>
                            <Button
                                size="small"
                                onClick={() => {
                                    applyConfig(item.capabilityConfig || { version: 1 });
                                    message.success("已套用模板（未保存）");
                                }}
                            >
                                套用
                            </Button>
                            <Button
                                size="small"
                                onClick={() => {
                                    modal.confirm({
                                        title: "重命名模板",
                                        content: (
                                            <Input
                                                defaultValue={item.name}
                                                onChange={(event) => {
                                                    (event.target as HTMLInputElement).dataset.value = event.target.value;
                                                }}
                                                id={`rename-${item.id}`}
                                            />
                                        ),
                                        onOk: async () => {
                                            const input = document.getElementById(`rename-${item.id}`) as HTMLInputElement | null;
                                            const name = (input?.dataset.value || input?.value || "").trim();
                                            if (!name) throw new Error("名称不能为空");
                                            await renameAdminCapabilityTemplate(item.id, name);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                改名
                            </Button>
                            <Button
                                size="small"
                                danger
                                onClick={() => {
                                    modal.confirm({
                                        title: "删除模板？",
                                        onOk: async () => {
                                            await deleteAdminCapabilityTemplate(item.id);
                                            await loadTemplates();
                                        },
                                    });
                                }}
                            >
                                删除
                            </Button>
                        </Flex>
                    ))}
                </Space>
            ) : null}
        </Flex>
    );
}
