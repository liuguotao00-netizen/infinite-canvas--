"use client";

import { LockOutlined, MobileOutlined, UserOutlined } from "@ant-design/icons";
import { Button, Checkbox, Form, Input, type FormInstance } from "antd";

import { cn } from "@/shared/lib/utils";
import { formatPhoneInput } from "@/shared/lib/phone-format";
import { LegalAgreementLabel } from "./legal-agreement";
import { AUTH_SUBMIT_BUTTON_CLASS, type AuthCooldownState, type AuthLegalInfo } from "./auth-form-shared";
import type { SmsFormValues } from "./SmsLoginForm";

export type RegisterFormValues = SmsFormValues & { accountName: string; password: string; confirmPassword: string; agreed: boolean };

type RegisterFormProps = {
    form: FormInstance<RegisterFormValues>;
    isLoading: boolean;
    cooldown: AuthCooldownState;
    legal: AuthLegalInfo;
    onFinish: (values: RegisterFormValues) => void | Promise<void>;
    onRequestCode: () => void;
    onBackToLogin: () => void;
};

/** 注册账号表单（昵称/手机/短信/密码/协议）。 */
export function RegisterForm({ form, isLoading, cooldown, legal, onFinish, onRequestCode, onBackToLogin }: RegisterFormProps) {
    return (
        <Form<RegisterFormValues> form={form} layout="vertical" size="large" requiredMark={false} onFinish={onFinish}>
            <Form.Item
                name="accountName"
                label="昵称"
                extra="用于登录与展示，2～32 个字符，不能包含空格"
                rules={[
                    { required: true, message: "请输入昵称" },
                    { min: 2, max: 32, message: "昵称长度为 2～32 个字符" },
                    { pattern: /^\S+$/, message: "昵称不能包含空格" },
                ]}
            >
                <Input prefix={<UserOutlined className="text-zinc-400" />} placeholder="请输入昵称" maxLength={32} />
            </Form.Item>
            <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="11 位手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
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
            <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="设置登录密码" />
            </Form.Item>
            <Form.Item name="confirmPassword" label="确认密码" rules={[{ required: true, message: "请再次输入密码" }]}>
                <Input.Password prefix={<LockOutlined className="text-zinc-400" />} placeholder="再次输入密码" />
            </Form.Item>
            <Form.Item
                name="agreed"
                valuePropName="checked"
                className="!mt-8 !mb-6"
                rules={[{ validator: (_, value) => (value ? Promise.resolve() : Promise.reject(new Error("请先同意协议"))) }]}
            >
                <Checkbox>
                    <LegalAgreementLabel legal={legal} />
                </Checkbox>
            </Form.Item>
            <Button block type="primary" htmlType="submit" loading={isLoading} className={AUTH_SUBMIT_BUTTON_CLASS}>
                注册
            </Button>
            <Button block className="!mt-3 !h-11 !rounded-xl" onClick={onBackToLogin}>
                返回登录
            </Button>
        </Form>
    );
}
