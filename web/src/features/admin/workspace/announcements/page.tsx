"use client";

import { Button, Flex, Typography } from "antd";
import { useState } from "react";

import { BannerAnnouncementsPanel } from "@/features/admin/workspace/announcements/banner-announcements-panel";

export default function AdminAnnouncementsPage() {
    const [createOpen, setCreateOpen] = useState(false);

    return (
        <main className="flex min-h-0 flex-1 flex-col gap-4 p-3 md:p-6">
            <Flex justify="space-between" align="center" gap={12} wrap>
                <Typography.Title level={4} className="!mb-0">
                    常驻通知
                </Typography.Title>
                <Button type="primary" onClick={() => setCreateOpen(true)}>
                    新增常驻通知
                </Button>
            </Flex>
            <BannerAnnouncementsPanel createOpen={createOpen} onCreateOpenChange={setCreateOpen} />
        </main>
    );
}
