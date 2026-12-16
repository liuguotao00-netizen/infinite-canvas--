import { useMemo, type ReactNode } from "react";
import { useLocation, useNavigate, useParams as useRouterParams, useSearchParams as useRouterSearchParams } from "react-router";

/** Next.js App Router `useRouter` subset used by this app. */
export function useRouter() {
    const navigate = useNavigate();
    return useMemo(
        () => ({
            push: (href: string) => {
                void navigate(href);
            },
            replace: (href: string) => {
                void navigate(href, { replace: true });
            },
            back: () => {
                void navigate(-1);
            },
            prefetch: (_href: string) => undefined,
        }),
        [navigate],
    );
}

export function usePathname() {
    return useLocation().pathname;
}

export function useParams<T extends Record<string, string | undefined> = Record<string, string | undefined>>() {
    return useRouterParams() as T;
}

/** Next.js-compatible: returns ReadonlyURLSearchParams-like object (no setter tuple). */
export function useSearchParams() {
    const [params] = useRouterSearchParams();
    return params;
}

/** Server `redirect()` is not used under Vite; keep export for accidental imports. */
export function redirect(_href: string): never {
    throw new Error("redirect() is not available in the Vite SPA; use <Navigate> or useRouter().replace");
}

export function useServerInsertedHTML(_callback: () => ReactNode) {
    // No-op: theme bootstrap lives in index.html for the SPA.
}
