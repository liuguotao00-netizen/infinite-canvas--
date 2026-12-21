"use client";

import { MobileOutlined } from "@ant-design/icons";
import { Button, Form, Input, type FormInstance } from "antd";

import { cn } from "@/shared/lib/utils";
import { formatPhoneInput } from "@/shared/lib/phone-format";
import { LegalAgreementCheckbox } from "./legal-agreement";
import { AUTH_SUBMIT_BUTTON_CLASS, type AuthCooldownState, type AuthLegalInfo } from "./auth-form-shared";

export type SmsFormValues = { phone: string; code: string };

type SmsLoginFormProps = {
    form: FormInstance<SmsFormValues>;
    isLoading: boolean;
    cooldown: AuthCooldownState;
    legal: AuthLegalInfo;
    agreed: boolean;
    onAgreedChange: (agreed: boolean) => void;
    onFinish: (values: SmsFormValues) => void | Promise<void>;
    onRequestCode: () => void;
};

/** 短信验证码登录表单。 */
export function SmsLoginForm({ form, isLoading, cooldown, legal, agreed, onAgreedChange, onFinish, onRequestCode }: SmsLoginFormProps) {
    return (
        <Form<SmsFormValues> form={form} layout="vertical" size="large" requiredMark={false} onFinish={onFinish}>
            <Form.Item name="phone" label="手机号" rules={[{ required: true, message: "请输入手机号" }]}>
                <Input prefix={<MobileOutlined className="text-zinc-400" />} inputMode="numeric" placeholder="11 位手机号" onChange={(event) => (event.target.value = formatPhoneInput(event.target.value))} />
            </Form.Item>
            <Form.Item name="code" label="验证码" rules={[{ required: true, len: 6, message: "请输入 6 位验证码" }]}>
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
            <LegalAgreementCheckbox legal={legal} checked={agreed} onChange={onAgreedChange} className="mt-8 mb-6" />
            <Button block type="primary" htmlType="submit" loading={isLoading} className={AUTH_SUBMIT_BUTTON_CLASS}>
                登录
            </Button>
        </Form>
    );
}
