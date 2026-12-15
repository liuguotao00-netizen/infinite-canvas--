"use client";

import type { ReactNode } from "react";

/** 能力与参数 Tab：左侧可滚动配置，右侧固定宽度创作端预览。 */
export function AdminCapabilityWorkspace({ main, preview }: { main: ReactNode; preview?: ReactNode }) {
    if (!preview) {
        return <div className="admin-capability-workspace admin-capability-workspace--solo">{main}</div>;
    }
    return (
        <div className="admin-capability-workspace">
            <div className="admin-capability-workspace__main">{main}</div>
            <div className="admin-capability-workspace__aside">{preview}</div>
        </div>
    );
}