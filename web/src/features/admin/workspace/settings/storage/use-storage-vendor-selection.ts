import type { FormInstance } from "antd";
import { useCallback, useEffect, useState } from "react";

import { applyStorageVendorSelection, detectActiveStorageVendor, inferProviderVendor, type StorageVendor } from "@/features/admin/lib/storage-vendor";
import type { AdminPrivateStorageSettings, AdminStorageProvider } from "@/features/admin";

function readProviders(form: FormInstance<AdminPrivateStorageSettings>) {
    return (form.getFieldValue("providers") || []) as AdminStorageProvider[];
}

export function useStorageVendorSelection(form: FormInstance<AdminPrivateStorageSettings>, settings: AdminPrivateStorageSettings) {
    const [activeVendor, setActiveVendor] = useState<StorageVendor>("local");
    const [providers, setProviders] = useState<AdminStorageProvider[]>([]);
    const [drafts, setDrafts] = useState<Partial<Record<StorageVendor, AdminStorageProvider>>>({});

    const configuredVendor = detectActiveStorageVendor(settings.providers || []);

    useEffect(() => {
        const nextProviders = readProviders(form);
        setProviders(nextProviders);
        setActiveVendor(detectActiveStorageVendor(nextProviders));
        setDrafts((current) => {
            const next = { ...current };
            for (const item of nextProviders) {
                const vendor = inferProviderVendor(item);
                if (vendor && vendor !== "local" && !next[vendor]) next[vendor] = item;
            }
            return next;
        });
    }, [form, settings]);

    const selectVendor = useCallback(
        (vendor: StorageVendor) => {
            const currentProviders = readProviders(form);
            const currentVendor = detectActiveStorageVendor(currentProviders);
            const currentProvider = currentProviders[0];
            const nextDrafts = { ...drafts };
            if (currentVendor !== "local" && currentProvider) {
                nextDrafts[currentVendor] = currentProvider;
            }
            const next = applyStorageVendorSelection(currentProviders, vendor, {
                drafts: nextDrafts,
            });
            form.setFieldValue("mode", vendor === "local" ? "server_local" : "server_s3");
            form.setFieldValue("providers", next);
            setDrafts(nextDrafts);
            setProviders(next);
            setActiveVendor(vendor);
        },
        [drafts, form],
    );

    return { activeVendor, configuredVendor, providers, selectVendor };
}
