"use client";

import { App } from "antd";
import { useRouter } from "next/navigation";
import { useEffect } from "react";

import { registerCreditInsufficientHandler } from "@/services/api/request";
import { useQwenEmbedStore } from "@/stores/use-qwen-embed-store";
import { useUserStore } from "@/stores/use-user-store";

export function CreditInsufficientGuard() {
    const { modal } = App.useApp();
    const router = useRouter();
    const qwenEmbed = useQwenEmbedStore((state) => state.active);
    const qwenLinked = useUserStore((state) => state.user?.qwenLinked);

    useEffect(() => {
        registerCreditInsufficientHandler(() => {
            if (qwenEmbed || qwenLinked) {
                modal.warning({
                    title: "千问积分不足",
                    content: "当前千问积分不足。请在千问办公内充值或更换套餐后重试；嵌入模式下不使用自有算力充值。",
                    okText: "知道了",
                });
                return;
            }
            modal.confirm({
                title: "算力点不足",
                content: "当前余额不足，是否前往充值？",
                okText: "去充值",
                cancelText: "稍后",
                onOk: () => router.push("/recharge"),
            });
        });
        return () => registerCreditInsufficientHandler(null);
    }, [modal, qwenEmbed, qwenLinked, router]);

    return null;
}