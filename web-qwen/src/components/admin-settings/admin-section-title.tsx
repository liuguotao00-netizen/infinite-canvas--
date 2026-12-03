"use client";

import { QuestionCircleOutlined } from "@ant-design/icons";
import { Flex, Space, Tooltip, Typography } from "antd";
import type { ReactNode } from "react";

type AdminSectionTitleProps = {
    children: ReactNode;
    tooltip?: string;
    extra?: ReactNode;
    className?: string;
};

/** 后台设置区块标题 + 可选右侧说明问号 */
export function AdminSectionTitle({ children, tooltip, extra, className }: AdminSectionTitleProps) {
    return (
        <Flex align="center" justify="space-between" className={className ?? "mb-3"}>
            <Typography.Text strong className="text-[15px]">
                {children}
            </Typography.Text>
            <Space size={8}>
                {extra}
                {tooltip ? (
                    <Tooltip title={tooltip}>
                        <QuestionCircleOutlined className="cursor-help text-base text-stone-400 transition-colors hover:text-stone-600 dark:hover:text-stone-300" />
                    </Tooltip>
                ) : null}
            </Space>
        </Flex>
    );
}