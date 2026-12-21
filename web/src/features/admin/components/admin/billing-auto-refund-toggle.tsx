"use client";

import { queryErrorMessage } from "@/shared/api/client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { App, Modal, Switch } from "antd";
import { useEffect, useState } from "react";

import { fetchAdminBillingAutoRefund, saveAdminBillingAutoRefund } from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";

export function BillingAutoRefundToggle() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.user?.id ?? "");
    const queryClient = useQueryClient();
    const [confirmOpen, setConfirmOpen] = useState(false);
    const queryKey = ["admin", "billing-auto-refund", token] as const;

    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAdminBillingAutoRefund(signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const text = queryErrorMessage(query.error, "读取自动退回设置失败");
        if (text) message.error(text);
    }, [message, query.error, query.isError]);

    const saveMutation = useMutation({
        mutationFn: (next: boolean) => saveAdminBillingAutoRefund(next),
        onSuccess: ({ setting }) => {
            queryClient.setQueryData(queryKey, { setting });
            setConfirmOpen(false);
            message.success(
                setting.enabled
                    ? "已开启自动退回，仅自动处理任务已失败或取消且无交付或待恢复证据的符合条件订单"
                    : "已关闭自动退回",
            );
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存自动退回设置失败"),
    });

    const enabled = Boolean(query.data?.setting.enabled);
    const loading = query.isPending && Boolean(token);
    const saving = saveMutation.isPending;

    const save = (next: boolean) => {
        if (!token) return;
        saveMutation.mutate(next);
    };

    return (
        <>
            <label
                className="inline-flex h-8 items-center gap-2 rounded-md px-2 text-sm"
                title="仅自动退回关联通用任务已失败或取消、且无交付或待恢复证据的符合条件冻结订单；其余仍需人工核对"
            >
                <span>自动退回</span>
                <Switch
                    size="small"
                    checked={enabled}
                    loading={loading || saving}
                    onChange={(next) => {
                        if (!token) return;
                        if (next) setConfirmOpen(true);
                        else save(false);
                    }}
                />
            </label>
            <Modal
                title="开启自动退回？"
                open={confirmOpen}
                okText="确认开启"
                cancelText="取消"
                confirmLoading={saving}
                onCancel={() => setConfirmOpen(false)}
                onOk={() => save(true)}
            >
                <p className="m-0 text-sm">
                    开启后会定期自动退回关联通用任务已失败或取消、且无交付或待恢复证据的符合条件冻结订单；其余订单仍保留人工核对。
                </p>
            </Modal>
        </>
    );
}
