"use client";

import { Suspense, useEffect } from "react";
import { useRouter, useSearchParams } from "@/lib/rr-compat/navigation";
import { App } from "antd";

import { fetchCurrentUser } from "@/services/api/auth";
import { useUserStore } from "@/stores/use-user-store";

import { LoginView } from "./login-view";

function safeRedirect(value: string | null): string {
    const cleaned = (value ?? "").replace(/[\t\n\r]/g, "");
    if (!cleaned.startsWith("/") || cleaned.startsWith("//") || cleaned.startsWith("/\\")) {
        return "/";
    }
    return cleaned;
}

export default function LoginPage() {
    return (
        <Suspense fallback={null}>
            <LoginContent />
        </Suspense>
    );
}

function LoginContent() {
    const { message } = App.useApp();
    const router = useRouter();
    const searchParams = useSearchParams();
    const setSession = useUserStore((state) => state.setSession);
    const redirect = safeRedirect(searchParams.get("redirect"));

    useEffect(() => {
        const token = searchParams.get("token");
        const error = searchParams.get("error");
        if (error) message.error(error);
        if (!token) return;
        void fetchCurrentUser(token).then((user) => {
            setSession(token, "", user);
            message.success("登录成功");
            router.replace(redirect);
            router.refresh();
        });
    }, [message, redirect, router, searchParams, setSession]);

    return (
        <main className="hover-scrollbar relative flex h-full min-h-0 items-center justify-center overflow-y-auto bg-gradient-to-b from-stone-50 via-stone-50 to-stone-100/90 px-4 py-12 dark:from-stone-950 dark:via-stone-950 dark:to-stone-900">
            <div
                aria-hidden
                className="pointer-events-none absolute inset-0 bg-[radial-gradient(#d6d3d1_1px,transparent_1px)] [background-size:20px_20px] opacity-50 dark:bg-[radial-gradient(rgba(120,113,108,0.35)_1px,transparent_1px)] dark:opacity-40"
            />
            <LoginView redirect={redirect} />
        </main>
    );
}