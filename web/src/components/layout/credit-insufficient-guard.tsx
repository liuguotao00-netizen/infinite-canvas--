"use client";

import { App } from "antd";
import { useRouter } from "@/lib/rr-compat/navigation";
import { useEffect } from "react";

import { registerCreditInsufficientHandler } from "@/services/api/request";

export function CreditInsufficientGuard() {
    const { modal } = App.useApp();
    const router = useRouter();

    useEffect(() => {
        registerCreditInsufficientHandler(() => {
            modal.confirm({
                title: "算力点不足",
                content: "当前余额不足，是否前往充值？",
                okText: "去充值",
                cancelText: "稍后",
                onOk: () => router.push("/recharge"),
            });
        });
        return () => registerCreditInsufficientHandler(null);
    }, [modal, router]);

    return null;
}