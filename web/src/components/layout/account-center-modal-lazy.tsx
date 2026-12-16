"use client";

import dynamic from "@/lib/rr-compat/dynamic";

/** Lazy-loaded so admin / top-nav shells do not pull billing & security views into every route compile. */
export const AccountCenterModal = dynamic(
    () => import("./account-center-modal").then((mod) => mod.AccountCenterModal),
    { ssr: false },
);