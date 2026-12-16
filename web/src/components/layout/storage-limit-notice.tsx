"use client";

import { App, Button } from "antd";
import { useRouter } from "@/lib/rr-compat/navigation";
import { useEffect, useRef } from "react";

import { registerStorageLimitHandler } from "@/services/api/request";

const NOTICE_KEY = "storage-limit-notice";
const NOTICE_INTERVAL_MS = 20_000;
export const STORAGE_USAGE_REFRESH_EVENT = "infinite-canvas:storage-usage-refresh";

/**
 * 业务请求因容量不足或只读被拒时，刷新用量并给出清理素材 / 购买空间入口。
 * 原有错误提示保持不变。
 */
export function StorageLimitNotice() {
    const { notification } = App.useApp();
    const router = useRouter();
    const lastNoticeAt = useRef(0);

    useEffect(() => {
        registerStorageLimitHandler((reason) => {
            window.dispatchEvent(new Event(STORAGE_USAGE_REFRESH_EVENT));
            const now = Date.now();
            if (now - lastNoticeAt.current <= NOTICE_INTERVAL_MS) return;
            lastNoticeAt.current = now;
            const readOnly = reason === "storage_read_only";
            notification.warning({
                key: NOTICE_KEY,
                title: readOnly ? "存储空间只读" : "存储空间不足",
                description: readOnly ? "账号文件已超额且宽限期结束，上传与生成会失败。清理素材或购买空间后即可继续。" : "账号文件容量不足，上传与生成已暂停。可以清理素材，或购买存储空间。",
                actions: (
                    <span style={{ display: "inline-flex", gap: 8 }}>
                        <Button
                            size="small"
                            onClick={() => {
                                notification.destroy(NOTICE_KEY);
                                router.push("/assets");
                            }}
                        >
                            清理素材
                        </Button>
                        <Button
                            size="small"
                            type="primary"
                            onClick={() => {
                                notification.destroy(NOTICE_KEY);
                                router.push("/recharge?tab=storage");
                            }}
                        >
                            购买空间
                        </Button>
                    </span>
                ),
            });
        });
        return () => registerStorageLimitHandler(null);
    }, [notification, router]);

    return null;
}
