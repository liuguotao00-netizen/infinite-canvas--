"use client";

import { lazy, Suspense } from "react";

/** Lazy-loaded so admin / top-nav shells do not pull billing & security views into every route compile. */
const LazyAccountCenterModal = lazy(() => import("./account-center-modal").then((mod) => ({ default: mod.AccountCenterModal })));

export function AccountCenterModal() {
    return (
        <Suspense fallback={null}>
            <LazyAccountCenterModal />
        </Suspense>
    );
}
