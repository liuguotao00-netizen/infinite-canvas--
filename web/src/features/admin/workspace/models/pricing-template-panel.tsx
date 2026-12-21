"use client";

import { App, Button, Flex, Input, Modal, Select, Space, Typography } from "antd";
import { Form, type FormInstance } from "antd";
import { useEffect, useState } from "react";

import { useUserStore } from "@/shared/stores/use-user-store";

import type { EditorForm } from "@/shared/types/admin-model-editor";
import {
    applyPricingTemplate,
    deletePricingTemplate,
    PRICING_TEMPLATES_CHANGED,
    readPricingTemplates,
    savePricingTemplate,
    type SavedPricingTemplate,
} from "./saved-pricing-templates";

type Props = {
    form: FormInstance<EditorForm>;
    disabled?: boolean;
};

export function PricingTemplatePanel({ form, disabled }: Props) {
    const { message, modal } = App.useApp();
    const scope = useUserStore((state) => state.user?.id || "guest");
    const capability = Form.useWatch("capability", form) || "text";
    const [templates, setTemplates] = useState<SavedPricingTemplate[]>([]);
    const [selectedId, setSelectedId] = useState<string>();
    const [saveOpen, setSaveOpen] = useState(false);
    const [saveName, setSaveName] = useState("");

    const refresh = () => {
        try {
            if (scope === "guest") {
                setTemplates([]);
                return;
            }
            setTemplates(readPricingTemplates(scope).filter((item) => item.capability === capability));
        } catch (error) {
            message.error(error instanceof Error ? error.message : "读取积分模板失败");
            setTemplates([]);
        }
    };

    useEffect(() => {
        refresh();
    }, [scope, capability]);

    useEffect(() => {
        const onChanged = (event: Event) => {
            if ((event as CustomEvent<string>).detail === scope) refresh();
        };
        window.addEventListener(PRICING_TEMPLATES_CHANGED, onChanged);
        return () => window.removeEventListener(PRICING_TEMPLATES_CHANGED, onChanged);
    }, [scope]);

    const selected = templates.find((item) => item.id === selectedId);

    const applySelected = () => {
        if (!selected) return;
        try {
            const current = form.getFieldsValue(true) as EditorForm;
            const patch = applyPricingTemplate(current, selected);
            form.setFieldsValue(patch);
            message.success(`已套用模板「${selected.name}」`);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "套用失败");
        }
    };

    const confirmSave = () => {
        try {
            if (scope === "guest") throw new Error("请登录后再保存积分模板");
            const values = form.getFieldsValue(true) as EditorForm;
            const overwrite = selected && selectedId === selected.id ? selected : undefined;
            savePricingTemplate(scope, saveName || selected?.name || "", values, overwrite);
            message.success("积分模板已保存");
            setSaveOpen(false);
            setSaveName("");
            refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存模板失败");
        }
    };

    const confirmDelete = () => {
        if (!selected) return;
        modal.confirm({
            title: `删除模板「${selected.name}」？`,
            onOk: () => {
                try {
                    deletePricingTemplate(scope, selected.id);
                    setSelectedId(undefined);
                    refresh();
                    message.success("已删除");
                } catch (error) {
                    message.error(error instanceof Error ? error.message : "删除失败");
                }
            },
        });
    };

    return (
        <section className="admin-model-editor-section" aria-label="定价模板">
            <Typography.Text type="secondary" className="block text-xs">
                本机保存的积分价档模板（按管理员账号隔离）；套用会覆盖当前定价 Tab 的价档，不改动协议与能力合同。
            </Typography.Text>
            <Flex wrap gap={8} className="mt-2">
                <Select
                    className="min-w-[12rem]"
                    placeholder={templates.length ? "选择模板" : "暂无模板"}
                    allowClear
                    disabled={disabled || !templates.length}
                    value={selectedId}
                    options={templates.map((item) => ({ value: item.id, label: item.name }))}
                    onChange={setSelectedId}
                />
                <Button disabled={disabled || !selected} onClick={applySelected}>
                    套用
                </Button>
                <Button disabled={disabled || scope === "guest"} onClick={() => setSaveOpen(true)}>
                    {selected ? "另存为 / 覆盖" : "保存当前为模板"}
                </Button>
                <Button danger disabled={disabled || !selected} onClick={confirmDelete}>
                    删除
                </Button>
            </Flex>
            <Modal title="保存积分模板" open={saveOpen} onCancel={() => setSaveOpen(false)} onOk={confirmSave} destroyOnHidden>
                <Space orientation="vertical" className="w-full">
                    <Input placeholder="模板名称（1–48 字）" value={saveName} maxLength={48} onChange={(event) => setSaveName(event.target.value)} />
                    {selected ? <Typography.Text type="secondary">将覆盖已选模板「{selected.name}」</Typography.Text> : null}
                </Space>
            </Modal>
        </section>
    );
}