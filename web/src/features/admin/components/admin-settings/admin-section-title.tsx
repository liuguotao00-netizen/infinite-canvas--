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

/** 后台设置区块标题 + 紧跟标题右侧的可选说明问号 */
export function AdminSectionTitle({ children, tooltip, extra, className }: AdminSectionTitleProps) {
    return (
        <Flex align="center" justify="space-between" gap={8} className={className ?? "mb-3"}>
            <Flex align="center" gap={6} className="min-w-0">
                <Typography.Text strong className="text-[15px]">
                    {children}
                </Typography.Text>
                {tooltip ? (
                    <Tooltip title={tooltip}>
                        <QuestionCircleOutlined className="cursor-help text-base text-zinc-400 transition-colors hover:text-zinc-600 dark:hover:text-zinc-300" />
                    </Tooltip>
                ) : null}
            </Flex>
            {extra ? <Space size={8}>{extra}</Space> : null}
        </Flex>
    );
}