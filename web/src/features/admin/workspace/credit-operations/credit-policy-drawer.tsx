import { Button, Drawer, Modal, Typography, type FormInstance } from "antd";

import { formatAdminCredits } from "@/features/admin";
import { CreditPolicyForm } from "./credit-policy-form";
import type { PolicyForm } from "./credit-operations-helpers";

type CreditPolicyDrawerProps = {
    open: boolean;
    form: FormInstance<PolicyForm>;
    saving: boolean;
    pendingPolicy: PolicyForm | null;
    onClose: () => void;
    onRequestConfirm: (values: PolicyForm) => void;
    onCancelConfirm: () => void;
    onSubmitPolicy: (values: PolicyForm) => void;
};

/** 算力策略编辑抽屉与正数赠送二次确认弹窗。 */
export function CreditPolicyDrawer({
    open,
    form,
    saving,
    pendingPolicy,
    onClose,
    onRequestConfirm,
    onCancelConfirm,
    onSubmitPolicy,
}: CreditPolicyDrawerProps) {
    return (
        <>
            <Drawer
                title="算力策略"
                open={open}
                size={720}
                onClose={onClose}
                extra={
                    <Button type="primary" loading={saving} disabled={saving} onClick={() => form.submit()}>
                        保存策略
                    </Button>
                }
            >
                <Typography.Paragraph type="secondary">
                    <Typography.Text strong>注册与签到赠送、算力计费倍率</Typography.Text>
                    <br />
                    赠送值只影响后续注册与签到发放，倍率只影响后续计费；不会调整或收回任何历史算力或订单。
                </Typography.Paragraph>
                <CreditPolicyForm
                    form={form}
                    onSubmit={(values) => {
                        if ((Number(values.signupBonus) || 0) > 0 || (Number(values.checkinBonus) || 0) > 0) {
                            onRequestConfirm(values);
                            return;
                        }
                        onSubmitPolicy(values);
                    }}
                />
            </Drawer>

            <Modal
                title="确认注册与签到赠送额度"
                open={Boolean(pendingPolicy)}
                confirmLoading={saving}
                okText="确认并保存赠送策略"
                onCancel={onCancelConfirm}
                onOk={() => pendingPolicy && onSubmitPolicy(pendingPolicy)}
            >
                {pendingPolicy ? (
                    <div className="space-y-2 text-sm">
                        <p>本次保存包含正数赠送，以下按 1000 个新注册账号与 1000 次签到展示对应发放量；实际发放会随注册和签到持续累积。</p>
                        <p>1000 个新账号：{formatAdminCredits((Number(pendingPolicy.signupBonus) || 0) * 1000)} 算力</p>
                        <p>1000 次签到：{formatAdminCredits((Number(pendingPolicy.checkinBonus) || 0) * 1000)} 算力</p>
                    </div>
                ) : null}
            </Modal>
        </>
    );
}
