"use client";

import { Button } from "antd";

export type SecurityRowProps = {
    label: string;
    value: string;
    actionLabel?: string;
    onAction?: () => void;
    danger?: boolean;
    disabled?: boolean;
};

export function SecurityRow({ label, value, actionLabel, onAction, danger, disabled }: SecurityRowProps) {
    return (
        <div className="flex items-center justify-between gap-4 border-b border-stone-200 py-4 last:border-b-0 dark:border-stone-800">
            <div className="min-w-0">
                <div className="text-sm font-medium text-stone-950 dark:text-stone-100">{label}</div>
                <div className="mt-1 truncate text-sm text-stone-500 dark:text-stone-400">{value}</div>
            </div>
            {actionLabel && onAction ? (
                <Button type="link" danger={danger} disabled={disabled} className="!px-0" onClick={onAction}>
                    {actionLabel}
                </Button>
            ) : null}
        </div>
    );
}