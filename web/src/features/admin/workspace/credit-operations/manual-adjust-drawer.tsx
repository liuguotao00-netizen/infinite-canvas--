import { App, Button, Drawer, Form, Input, InputNumber, Modal, Select, type FormInstance } from "antd";

import type { AdminUser } from "@/features/admin";
import { adjustPoolLabel, adjustPoolOptions, type AdjustForm } from "./credit-operations-helpers";

type ManualAdjustDrawerProps = {
    open: boolean;
    form: FormInstance<AdjustForm>;
    saving: boolean;
    users: AdminUser[];
    onSearchUsers: (keyword: string) => void;
    pendingAdjust: AdjustForm | null;
    onClose: () => void;
    onRequestConfirm: (values: AdjustForm) => void;
    onCancelConfirm: () => void;
    onConfirmAdjust: () => void;
};

/** 人工调账抽屉与资金增减二次确认弹窗。 */
export function ManualAdjustDrawer({
    open,
    form,
    saving,
    users,
    onSearchUsers,
    pendingAdjust,
    onClose,
    onRequestConfirm,
    onCancelConfirm,
    onConfirmAdjust,
}: ManualAdjustDrawerProps) {
    const { message } = App.useApp();

    return (
        <>
            <Drawer
                title="人工调账"
                open={open}
                size={520}
                onClose={onClose}
                extra={
                    <Button type="primary" disabled={saving} onClick={() => form.submit()}>
                        核对并继续
                    </Button>
                }
            >
                <Form
                    form={form}
                    layout="vertical"
                    initialValues={{ pool: "general" }}
                    onFinish={(values) => {
                        if (!values.amount) {
                            message.error("算力变化不能为 0");
                            return;
                        }
                        onRequestConfirm({ ...values, pool: values.pool || "general", note: values.note.trim() });
                    }}
                >
                    <Form.Item name="userId" label="目标用户" rules={[{ required: true, message: "请选择用户" }]}>
                        <Select
                            showSearch
                            filterOption={false}
                            onSearch={onSearchUsers}
                            placeholder="搜索用户名"
                            options={users.map((user) => ({ value: user.id, label: user.username }))}
                        />
                    </Form.Item>
                    <Form.Item name="pool" label="算力池" rules={[{ required: true, message: "请选择算力池" }]}>
                        <Select options={adjustPoolOptions} />
                    </Form.Item>
                    <Form.Item name="amount" label="算力变化" extra="正数增加，负数扣减；扣减只能使用所选池的可用算力。" rules={[{ required: true, message: "请填写算力变化" }]}>
                        <InputNumber className="w-full" precision={6} />
                    </Form.Item>
                    <Form.Item name="note" label="调整原因" rules={[{ required: true, whitespace: true, message: "请填写处理依据" }]}>
                        <Input.TextArea rows={4} maxLength={500} showCount />
                    </Form.Item>
                </Form>
            </Drawer>

            <Modal
                title={pendingAdjust && pendingAdjust.amount < 0 ? "确认扣减用户算力" : "确认增加用户算力"}
                open={Boolean(pendingAdjust)}
                confirmLoading={saving}
                okButtonProps={{ danger: Boolean(pendingAdjust && pendingAdjust.amount < 0) }}
                onCancel={onCancelConfirm}
                onOk={onConfirmAdjust}
            >
                {pendingAdjust ? (
                    <div className="space-y-1 text-sm">
                        <p>用户：{users.find((user) => user.id === pendingAdjust.userId)?.username || pendingAdjust.userId}</p>
                        <p>算力池：{adjustPoolLabel(pendingAdjust.pool)}</p>
                        <p>变化：{pendingAdjust.amount}</p>
                        <p>依据：{pendingAdjust.note}</p>
                    </div>
                ) : null}
            </Modal>
        </>
    );
}
