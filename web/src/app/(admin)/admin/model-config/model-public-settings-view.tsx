"use client";

import { Card, Flex, Form } from "antd";
import { useMemo } from "react";

import { useChannelCatalog } from "@/components/admin-settings/use-channel-catalog";
import { emptySettings } from "@/components/admin-settings/settings-constants";
import type { AdminSettings } from "@/services/api/admin";
import { filterChannelModelsByCapability } from "@/stores/use-config-store";

import { ModelCostTable } from "../public/model-cost-table";
import { useModelCostSettings } from "./use-model-cost-settings";

export function ModelCostSettingsView() {
    const [form] = Form.useForm<AdminSettings>();
    const { channels, modelCosts, setModelCosts, availableModels, availableWorkflows, isSaving, saveSettings } = useModelCostSettings(form);
    const watchedModels = Form.useWatch(["public", "modelChannel", "availableModels"], form);
    const watchedWorkflows = Form.useWatch(["public", "modelChannel", "availableWorkflows"], form);
    const publicModels = watchedModels ?? availableModels;
    const publicWorkflows = watchedWorkflows ?? availableWorkflows;
    const { modelLabel } = useChannelCatalog(channels);
    const publicVideoModels = useMemo(() => new Set(filterChannelModelsByCapability(channels, "video", publicModels)), [channels, publicModels]);

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Form form={form} layout="vertical" initialValues={emptySettings} requiredMark={false}>
                        <ModelCostTable
                            form={form}
                            modelCosts={modelCosts}
                            setModelCosts={setModelCosts}
                            publicModels={publicModels}
                            publicVideoModels={publicVideoModels}
                            publicWorkflows={publicWorkflows}
                            channels={channels}
                            modelLabel={modelLabel}
                            saving={isSaving}
                            onSave={() => void saveSettings()}
                        />
                    </Form>
                </Card>
            </Flex>
        </main>
    );
}