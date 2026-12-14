"use client";

import { App, Modal, Switch } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminBillingAutoRefund, saveAdminBillingAutoRefund } from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

export function BillingAutoRefundToggle() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const [enabled, setEnabled] = useState(false);
    const [loading, setLoading] = useState(true);
    const [saving, setSaving] = useState(false);
    const [confirmOpen, setConfirmOpen] = useState(false);

    useEffect(() => {
        if (!token) return;
        let active = true;
        void fetchAdminBillingAutoRefund(token)
            .then(({ setting }) => {
                if (active) setEnabled(Boolean(setting.enabled));
            })
            .catch((error) => {
                if (active) message.error(error instanceof Error ? error.message : "读取自动退回设置失败");
            })
            .finally(() => {
                if (active) setLoading(false);
            });
        return () => {
            active = false;
        };
    }, [message, token]);

    const save = async (next: boolean) => {
        if (!token) return;
        setSaving(true);
        try {
            const { setting } = await saveAdminBillingAutoRefund(token, next);
            setEnabled(Boolean(setting.enabled));
            setConfirmOpen(false);
            message.success(
                setting.enabled
                    ? "已开启自动退回，仅自动处理任务已失败或取消且无交付或待恢复证据的符合条件订单"
                    : "已关闭自动退回",
            );
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存自动退回设置失败");
        } finally {
            setSaving(false);
        }
    };

    return (
        <>
            <label
                className="inline-flex h-8 items-center gap-2 rounded-md px-2 text-sm"
                title="仅自动退回关联通用任务已失败或取消、且无交付或待恢复证据的符合条件冻结订单；其余仍需人工核对"
            >
                <span>自动退回</span>
                <Switch
                    aria-label="冻结算力自动退回"
                    checked={enabled}
                    loading={loading || (saving && !confirmOpen)}
                    disabled={loading || saving || !token}
                    onChange={(checked) => {
                        if (checked) setConfirmOpen(true);
                        else void save(false);
                    }}
                />
            </label>
            <Modal
                title="开启冻结算力自动退回"
                open={confirmOpen}
                okText="确认开启"
                cancelText="取消"
                okButtonProps={{ danger: true }}
                confirmLoading={saving}
                closable={!saving}
                maskClosable={!saving}
                onCancel={() => {
                    if (!saving) setConfirmOpen(false);
                }}
                onOk={() => void save(true)}
                destroyOnHidden
            >
                <p className="text-sm leading-6 text-stone-600 dark:text-stone-400">
                    开启后，系统每分钟分批检查冻结订单，仅对关联通用任务已失败或取消、且无作品交付或待恢复证据的订单自动退回预授权算力。范围包括费用待核对、仍预扣，以及计费状态超过 40 分钟未更新的运行中订单。
                </p>
                <p className="mt-3 text-sm leading-6 text-stone-600 dark:text-stone-400">
                    任务仍在排队或运行、已成功或处于文本回放、作品待恢复或结果保存失败，以及无关联通用任务的订单不会自动退回，仍需人工核对。运行时间长本身不代表可退款。
                </p>
                <p className="mt-3 text-sm leading-6 text-stone-600 dark:text-stone-400">
                    这些订单中可能有已在上游产生费用的请求，自动退回后平台将承担这部分成本。退回会写入算力流水，可随时关闭。
                </p>
            </Modal>
        </>
    );
}