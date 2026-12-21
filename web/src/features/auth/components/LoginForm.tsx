"use client";

import { LockOutlined, UserOutlined } from "@ant-design/icons";
import { Button, Flex, Form, Input } from "antd";

import { LegalAgreementCheckbox } from "./legal-agreement";
import { AUTH_SUBMIT_BUTTON_CLASS, type AuthLegalInfo } from "./auth-form-shared";

export type PasswordLoginFormValues = { username: string; password: string };

type LoginFormProps = {
    isLoading: boolean;
    allowRegister: boolean;
    legal: AuthLegalInfo;
    agreed: boolean;
    onAgreedChange: (agreed: boolean) => void;
    onFinish: (values: PasswordLoginFormValues) => void | Promise<void>;
    onGoReset: () => void;
    onGoRegister: () => void;
};

/** 账号密码登录表单（从 login-view 拆出，独立承载表单校验与协议勾选）。 */
export function LoginForm({ isLoading, allowRegister, legal, agreed, onAgreedChange, onFinish, onGoReset, onGoRegister }: LoginFormProps) {
    return (
        <Form<PasswordLoginFormValues> layout="vertical" size="large" requiredMark={false} onFinish={onFinish}>
            <Form.Item name="username" label="昵称" rules={[{ required: true, message: "请输入昵称" }]}>
                <Input prefix={<UserOutlined className="text-zinc-400" />} autoComplete="username" placeholder="注册时填写的昵称" />
            </Form.Item>
            <Form.Item name="password" label="密码" rules={[{ required: true, message: "请输入密码" }]}>
                <Input.Password prefix={<LockOutlined className="text-zinc-400" />} autoComplete="current-password" placeholder="请输入密码" />
            </Form.Item>
            <Flex justify="space-between" align="center" className="mb-1">
                <button type="button" className="text-sm text-zinc-500 transition hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100" onClick={onGoReset}>
                    忘记密码
                </button>
                {allowRegister ? (
                    <button type="button" className="text-sm font-medium text-zinc-700 transition hover:text-zinc-950 dark:text-zinc-300 dark:hover:text-white" onClick={onGoRegister}>
                        注册账号
                    </button>
                ) : null}
            </Flex>
            <LegalAgreementCheckbox legal={legal} checked={agreed} onChange={onAgreedChange} className="mt-8 mb-6" />
            <Button block type="primary" htmlType="submit" loading={isLoading} className={AUTH_SUBMIT_BUTTON_CLASS}>
                登录
            </Button>
        </Form>
    );
}
