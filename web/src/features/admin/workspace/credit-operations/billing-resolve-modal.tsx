import { Form, Input, InputNumber, Modal, Typography, type FormInstance } from "antd";

import { formatAdminCredits, microToCredits } from "@/features/admin";
import { needsEvidence, reservedTotal, resolveTitle, type EvidenceForm, type ResolveTarget } from "./credit-operations-helpers";

type BillingResolveModalProps = {
    target: ResolveTarget | null;
    form: FormInstance<EvidenceForm>;
    saving: boolean;
    onCancel: () => void;
    onConfirm: () => void;
};

/** 异常计费订单核查 / 结算 / 退款 / 补扣 / 免除确认弹窗。 */
export function BillingResolveModal({ target, form, saving, onCancel, onConfirm }: BillingResolveModalProps) {
    const okText =
        target?.action === "refund"
            ? "退回预授权"
            : target?.action === "reconcile"
              ? "开始核查"
              : target?.action === "restore_waive"
                ? "确认免除"
                : target?.action === "restore_charge"
                  ? "确认补扣"
                  : "确认结算";

    return (
        <Modal
            title={resolveTitle(target)}
            open={Boolean(target)}
            okText={okText}
            confirmLoading={saving}
            okButtonProps={{ danger: target?.action === "refund" || target?.action === "restore_charge" }}
            onCancel={onCancel}
            onOk={onConfirm}
        >
            <Typography.Paragraph>
                {target?.action === "settle"
                    ? "结算会依据订单计费方式确认实际费用；已有可信证据由服务端核定，缺少用量时按计费方式补录。"
                    : target?.action === "reconcile"
                      ? "核查只根据任务状态与已落库证据收敛账单。任务仍在执行时不会结算或退款。"
                      : target?.action === "restore_charge"
                        ? "补扣会从可用算力再次扣除核定金额，必须单独确认。"
                        : target?.action === "restore_waive"
                          ? "免除后账单保持已退款，不会补扣。"
                          : "退回操作只会释放待核对订单的预授权算力。"}
            </Typography.Paragraph>
            <Typography.Paragraph type="secondary">
                订单数量 {target?.ids.length || 0} 条 · 预授权总额 {formatAdminCredits(microToCredits(reservedTotal(target)))} 算力
            </Typography.Paragraph>
            {target?.orders[0]?.blockedReason ? <Typography.Paragraph type="warning">{target.orders[0].blockedReason}</Typography.Paragraph> : null}
            <Form form={form} layout="vertical">
                <Form.Item name="note" label="核对依据" rules={[{ required: true, whitespace: true, message: "请填写供应商账单、任务状态或处理依据" }]}>
                    <Input.TextArea rows={4} maxLength={500} showCount />
                </Form.Item>
                {target && target.ids.length === 1 && needsEvidence(target.orders[0], target.action) ? (
                    <>
                        {target.orders[0].billingUnit === "durationMs" ? (
                            <Form.Item name="durationMs" label="实测时长（毫秒）" rules={[{ required: true, message: "请填写实测时长" }]}>
                                <InputNumber className="w-full" min={1} precision={0} />
                            </Form.Item>
                        ) : null}
                        {target.orders[0].billingUnit === "token" ? (
                            <>
                                <Form.Item name="inputTokens" label="输入 Token" rules={[{ required: true, message: "请填写输入 Token" }]}>
                                    <InputNumber className="w-full" min={0} precision={0} />
                                </Form.Item>
                                <Form.Item name="outputTokens" label="输出 Token" rules={[{ required: true, message: "请填写输出 Token" }]}>
                                    <InputNumber className="w-full" min={0} precision={0} />
                                </Form.Item>
                                <Form.Item name="cachedTokens" label="缓存读取 Token">
                                    <InputNumber className="w-full" min={0} precision={0} />
                                </Form.Item>
                                <Form.Item name="cacheWriteTokens" label="缓存写入 Token">
                                    <InputNumber className="w-full" min={0} precision={0} />
                                </Form.Item>
                            </>
                        ) : null}
                        {target.orders[0].billingUnit !== "durationMs" && target.orders[0].billingUnit !== "token" ? (
                            <Form.Item name="amountCredits" label="核定金额（算力）" rules={[{ required: true, message: "请填写核定金额" }]}>
                                <InputNumber className="w-full" min={0} precision={6} />
                            </Form.Item>
                        ) : null}
                        <Form.Item name="providerRequestId" label="供应商请求号">
                            <Input maxLength={190} />
                        </Form.Item>
                    </>
                ) : null}
            </Form>
        </Modal>
    );
}
