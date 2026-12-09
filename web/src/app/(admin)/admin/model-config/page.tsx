"use client";

import { useEffect } from "react";
import { useRouter } from "next/navigation";

export default function AdminModelConfigRedirectPage() {
    const router = useRouter();
    useEffect(() => {
        router.replace("/admin/models");
    }, [router]);
    return <main className="p-6">正在跳转到模型管理…</main>;
}
