"use client";

import { Input, Modal, Space, Typography } from "antd";

type SmsCaptchaModalProps = {
    open: boolean;
    captchaImage: string;
    captchaCode: string;
    onCaptchaCodeChange: (value: string) => void;
    onCancel: () => void;
    onConfirm: () => void;
};

/** 发送短信前的图形验证码弹窗（登录 / 账号安全共用） */
export function SmsCaptchaModal({ open, captchaImage, captchaCode, onCaptchaCodeChange, onCancel, onConfirm }: SmsCaptchaModalProps) {
    return (
        <Modal title="图形验证" open={open} onCancel={onCancel} onOk={onConfirm} okText="发送短信" destroyOnHidden>
            <Space orientation="vertical" className="w-full" size="middle">
                {captchaImage ? <img src={captchaImage} alt="验证码" className="mx-auto max-h-20" /> : null}
                <Input value={captchaCode} onChange={(event) => onCaptchaCodeChange(event.target.value)} placeholder="输入图形验证码" maxLength={6} />
                <Typography.Text type="secondary">发送前需先通过图形验证，防止短信被恶意刷取。</Typography.Text>
            </Space>
        </Modal>
    );
}