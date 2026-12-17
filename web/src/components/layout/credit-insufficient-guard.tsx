"use client";

import { App } from "antd";
import { useNavigate } from "react-router";
import { useEffect } from "react";

import { registerCreditInsufficientHandler } from "@/services/api/request";

export function CreditInsufficientGuard() {
    const { modal } = App.useApp();
    const navigate = useNavigate();

    useEffect(() => {
        registerCreditInsufficientHandler(() => {
            modal.confirm({
                title: "算力点不足",
                content: "当前余额不足，是否前往充值？",
                okText: "去充值",
                cancelText: "稍后",
                onOk: () => navigate("/recharge"),
            });
        });
        return () => registerCreditInsufficientHandler(null);
    }, [modal, navigate]);

    return null;
}