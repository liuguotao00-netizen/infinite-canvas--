"use client";

import { Button } from "antd";

export function OpenToggleButton({ enabled, onChange }: { enabled: boolean; onChange: (enabled: boolean) => void }) {
    if (enabled) {
        return (
            <Button type="link" size="small" danger className="!px-0" onClick={() => onChange(false)}>
                关闭
            </Button>
        );
    }
    return (
        <Button type="link" size="small" className="!px-0" onClick={() => onChange(true)}>
            开启
        </Button>
    );
}