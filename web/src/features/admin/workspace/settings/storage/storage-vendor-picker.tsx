"use client";

import { CheckOutlined, CloudOutlined, DatabaseOutlined } from "@ant-design/icons";
import { Card, Typography } from "antd";
import clsx from "clsx";
import type { KeyboardEvent } from "react";

import { STORAGE_VENDOR_OPTIONS, type StorageVendor } from "@/features/admin/lib/storage-vendor";

type StorageVendorPickerProps = {
    activeVendor: StorageVendor;
    configuredVendor: StorageVendor;
    onSelectVendor: (vendor: StorageVendor) => void;
};

export function StorageVendorPicker({ activeVendor, configuredVendor, onSelectVendor }: StorageVendorPickerProps) {
    const handleKeyDown = (vendor: StorageVendor, event: KeyboardEvent<HTMLDivElement>) => {
        if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            onSelectVendor(vendor);
        }
    };

    return (
        <Card size="small" title="1. 选择新资源存储位置">
            <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" role="radiogroup" aria-label="存储服务商">
                {STORAGE_VENDOR_OPTIONS.map((item) => {
                    const selected = activeVendor === item.id;
                    const configured = configuredVendor === item.id;
                    return (
                        <div
                            key={item.id}
                            role="radio"
                            tabIndex={0}
                            aria-checked={selected}
                            className={clsx(
                                "flex w-full cursor-pointer flex-col items-start gap-2 rounded-xl border p-4 text-left outline-none transition-colors focus-visible:ring-2 focus-visible:ring-blue-500",
                                selected ? "border-blue-500 bg-blue-50/60 dark:border-blue-400 dark:bg-blue-950/30" : "border-zinc-200 hover:border-zinc-300 dark:border-zinc-700 dark:hover:border-zinc-600",
                            )}
                            onClick={() => onSelectVendor(item.id)}
                            onKeyDown={(event) => handleKeyDown(item.id, event)}
                        >
                            <div className="flex w-full items-center gap-2">
                                {item.id === "local" ? <DatabaseOutlined className="text-lg" /> : <CloudOutlined className="text-lg" />}
                                <span className="font-medium text-zinc-900 dark:text-zinc-100">{item.label}</span>
                                <span className="ml-auto inline-flex items-center gap-2">
                                    {configured ? <span className="text-xs font-medium text-emerald-600 dark:text-emerald-400">当前配置</span> : null}
                                    {selected ? (
                                        <span className="inline-flex items-center gap-1 text-xs font-medium text-blue-600 dark:text-blue-400">
                                            <CheckOutlined />
                                            已选择
                                        </span>
                                    ) : configured ? null : (
                                        <span className="text-xs text-zinc-400">{item.short}</span>
                                    )}
                                </span>
                            </div>
                            <Typography.Text type="secondary" className="text-xs leading-relaxed">
                                {item.description}
                            </Typography.Text>
                        </div>
                    );
                })}
            </div>
        </Card>
    );
}