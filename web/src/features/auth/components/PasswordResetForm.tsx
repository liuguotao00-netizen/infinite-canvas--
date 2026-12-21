"use client";

import { LockOutlined, MobileOutlined } from "@ant-design/icons";
import { Button, Form, Input, type FormInstance } from "antd";

import { cn } from "@/shared/lib/utils";
import { formatPhoneInput } from "@/shared/lib/phone-format";
import { AUTH_SUBMIT_BUTTON_CLASS, type AuthCooldownState } from "./auth-form-shared";
import type { SmsFormValues } from "./SmsLoginForm";

export type PasswordResetFormValues = SmsFormValues & { newPassword: string; confirmPassword: string };

type PasswordResetFormProps = {
    form: FormInstance<PasswordResetFormValues>;
    isLoading: boolean;
    cooldown: AuthCooldownState;
    onFinish: (values: PasswordResetFormValues) => void | Promise<void>;
    onRequestCode: () => void;
    onBackToLogin: () => void;
};

/** 找回密码表单（短信验证后重置密码）。 */
export function PasswordResetForm({ form, isLoading, cooldown, onFinish, onRequestCode, onBackToLogin }: PasswordResetFormProps) {
    return (
        <Form<PasswordResetFormValues> form={form} layout="vertical" size="large" requiredMark={false} onFinish={onFinish}>
            <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="绑定的手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
            </Form.Item>
            <Form.Item name="code" label="验证码" rules={[{ required: true, len: 6, message: "请输入验证码" }]}>
                <Input
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    maxLength={6}
                    placeholder="6 位短信验证码"
                    suffix={
                        <button
                            type="button"
                            disabled={cooldown.disabled}
                            className={cn(
                                "text-sm font-medium transition",
                                cooldown.disabled ? "cursor-not-allowed text-zinc-400" : "text-zinc-700 hover:text-zinc-950 dark:text-zinc-300",
                            )}
                            onClick={onRequestCode}
                        >
                            {cooldown.disabled ? `${cooldown.seconds}s` : "获取验证码"}
                        </button>
                    }
                />
            </Form.Item>
            <Form.Item name="newPassword" label="新密码" rules={[{ required: true, message: "请输入新密码" }]}>
                <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="新密码" />
            </Form.Item>
            <Form.Item name="confirmPassword" label="确认新密码" rules={[{ required: true, message: "请再次输入新密码" }]}>
                <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="再次输入新密码" />
            </Form.Item>
            <Button block type="primary" htmlType="submit" loading={isLoading} className={AUTH_SUBMIT_BUTTON_CLASS}>
                重置密码
            </Button>
            <Button block className="!mt-3 !h-11 !rounded-xl" onClick={onBackToLogin}>
                返回登录
            </Button>
        </Form>
    );
}
