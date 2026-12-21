"use client";

import { Alert, App, Button, Form, InputNumber, Select, Spin, Switch, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

import { ADMIN_CREDIT_SCALE, fetchAdminUserGroups, fetchMembershipSales, saveMembershipCard, saveMembershipSales, type MembershipCard, type MembershipStatus, type MembershipTerm } from "@/features/admin";
import { isAbortError } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";

const TERM_DEFS: { term: MembershipTerm; name: string; durationDays: number }[] = [
    { term: "week", name: "周卡", durationDays: 7 },
    { term: "month", name: "月卡", durationDays: 30 },
    { term: "quarter", name: "季卡", durationDays: 90 },
    { term: "year", name: "年卡", durationDays: 365 },
];

type Values = { price: number; currency: string; membershipGroup: string; credits: number; enabled: boolean };

function CardForm({ card, groups, onSaved }: { card: MembershipCard; groups: { label: string; value: string }[]; onSaved: () => Promise<void> }) {
    const { message } = App.useApp();
    const token = useUserStore((s) => s.user?.id ?? "");
    const def = TERM_DEFS.find((item) => item.term === card.term);
    const saveMutation = useMutation({
        mutationFn: (values: Values) =>
            saveMembershipCard(card.term, {
                ...card,
                enabled: values.enabled,
                amountFen: Math.round(values.price * 100),
                currency: values.currency,
                membershipGroup: values.membershipGroup,
                creditsMicrocredits: Math.round(values.credits * ADMIN_CREDIT_SCALE),
                name: def?.name || card.name,
                durationDays: def?.durationDays || card.durationDays,
            }),
        onSuccess: async () => {
            await onSaved();
            message.success(`${def?.name || card.name}已保存`);
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "保存会员卡失败"),
    });
    async function save(values: Values) {
        if (!token) return;
        saveMutation.mutate(values);
    }
    const busy = saveMutation.isPending;
    return (
        <section style={{ borderBottom: "1px solid var(--ant-color-border)", padding: "12px 0" }}>
            <Typography.Title level={5} style={{ marginTop: 0 }}>
                {def?.name} · {def?.durationDays} 天
            </Typography.Title>
            <Form
                layout="vertical"
                style={{ maxWidth: 560 }}
                onFinish={save}
                initialValues={{
                    price: card.amountFen > 0 ? card.amountFen / 100 : undefined,
                    currency: card.currency || "CNY",
                    membershipGroup: card.membershipGroup,
                    credits: (card.creditsMicrocredits || 0) / ADMIN_CREDIT_SCALE,
                    enabled: card.enabled,
                }}
            >
                <Form.Item name="price" label="售价" rules={[{ required: true }]}>
                    <InputNumber min={0.01} max={1_000_000} precision={2} style={{ width: "100%" }} />
                </Form.Item>
                <Form.Item name="currency" label="币种" extra="支付渠道需支持所选货币；国内支付渠道通常只接受人民币。">
                    <Select options={[{ value: "CNY", label: "CNY" }, { value: "USD", label: "USD" }]} />
                </Form.Item>
                <Form.Item name="membershipGroup" label="用户组" rules={[{ required: true }]}>
                    <Select options={groups} />
                </Form.Item>
                <Form.Item name="credits" label="到账算力">
                    <InputNumber min={0} max={1_000_000_000} precision={6} style={{ width: "100%" }} />
                </Form.Item>
                <Form.Item name="enabled" label="上架" valuePropName="checked">
                    <Switch />
                </Form.Item>
                <Button htmlType="submit" loading={busy}>
                    保存{def?.name}
                </Button>
            </Form>
        </section>
    );
}

export function MembershipPanel() {
    const token = useUserStore((s) => s.user?.id ?? "");
    const { message } = App.useApp();
    const queryClient = useQueryClient();

    const statusQuery = useQuery({
        queryKey: ["admin", "membership-sales", token],
        queryFn: ({ signal }) => fetchMembershipSales(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const groupsQuery = useQuery({
        queryKey: ["admin", "user-groups", token],
        queryFn: ({ signal }) => fetchAdminUserGroups(signal),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const error = statusQuery.error || groupsQuery.error;
        if (error && !isAbortError(error)) message.error(error instanceof Error ? error.message : "读取会员卡失败");
    }, [groupsQuery.error, message, statusQuery.error]);

    const reload = async () => {
        await queryClient.invalidateQueries({ queryKey: ["admin", "membership-sales"] });
    };

    const toggleMutation = useMutation({
        mutationFn: (value: boolean) => saveMembershipSales(value),
        onSuccess: () => {
            void reload();
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "设置销售开关失败"),
    });

    const status: MembershipStatus | null = statusQuery.data ?? null;
    const groups = (groupsQuery.data?.groups || []).map((item) => ({ label: `${item.name}（${item.code}）`, value: item.code }));
    const loading = Boolean(token) && statusQuery.isPending && !status;
    const busy = toggleMutation.isPending;

    const cards = TERM_DEFS.map((def) => {
        const found = (status?.allCards || status?.cards || []).find((item) => item.term === def.term);
        return {
            term: def.term,
            name: found?.name || def.name,
            enabled: found?.enabled === true,
            currency: found?.currency || "CNY",
            amountFen: found?.amountFen ?? 0,
            membershipGroup: found?.membershipGroup || "",
            creditsMicrocredits: found?.creditsMicrocredits ?? 0,
            durationDays: def.durationDays,
        } as MembershipCard;
    });

    if (loading) return <Spin />;

    return (
        <div>
            <div style={{ display: "flex", alignItems: "center", gap: 8, padding: "12px 0" }}>
                <Switch
                    checked={status?.salesEnabled === true}
                    loading={busy}
                    onChange={(value) => {
                        if (!token) return;
                        toggleMutation.mutate(value);
                    }}
                />
                开放会员卡销售
            </div>
            <Alert type="info" showIcon style={{ marginBottom: 12 }} message="关闭后停止新购和续费，已创建的订单和已购权益继续履约。换卡从已购时段结束时生效，到账算力在支付确认时入账。" />
            {cards.map((card) => (
                <CardForm key={`${card.term}-${card.amountFen}-${card.membershipGroup}-${card.enabled}`} card={card} groups={groups} onSaved={reload} />
            ))}
        </div>
    );
}
