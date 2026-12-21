"use client";

import { Suspense, useEffect } from "react";
import { useSearchParams } from "react-router";
import { App } from "antd";


import { LoginView } from "@/features/auth";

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
    const [searchParams] = useSearchParams();
    const redirect = safeRedirect(searchParams.get("redirect"));

    useEffect(() => {
        const error = searchParams.get("error");
        if (error) message.error(error);
    }, [message, searchParams]);

    return (
        <main className="hover-scrollbar relative flex h-full min-h-0 items-center justify-center overflow-y-auto bg-gradient-to-b from-zinc-50 via-zinc-50 to-zinc-100/90 px-4 py-12 dark:from-zinc-950 dark:via-zinc-950 dark:to-zinc-900">
            <div
                aria-hidden
                className="pointer-events-none absolute inset-0 bg-[radial-gradient(#d4d4d8_1px,transparent_1px)] [background-size:20px_20px] opacity-50 dark:bg-[radial-gradient(rgba(120,113,108,0.35)_1px,transparent_1px)] dark:opacity-40"
            />
            <LoginView redirect={redirect} />
        </main>
    );
}