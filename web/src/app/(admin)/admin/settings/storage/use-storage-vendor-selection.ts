"use client";

import type { FormInstance } from "antd";
import { useCallback, useEffect, useState } from "react";

import { applyStorageVendorSelection, detectActiveStorageVendor, inferProviderVendor, type StorageVendor } from "@/lib/storage-vendor";
import type { AdminSettings, AdminStorageProvider } from "@/services/api/admin";

const PROVIDER_LIST_PATH = ["private", "storage", "providers"] as const;

function readProviders(form: FormInstance<AdminSettings>) {
    return (form.getFieldValue(PROVIDER_LIST_PATH) || []) as AdminStorageProvider[];
}

export function useStorageVendorSelection(form: FormInstance<AdminSettings>, settings: AdminSettings) {
    const [activeVendor, setActiveVendor] = useState<StorageVendor>("local");
    const [providers, setProviders] = useState<AdminStorageProvider[]>([]);
    const [drafts, setDrafts] = useState<Partial<Record<StorageVendor, AdminStorageProvider>>>({});

    const configuredVendor = detectActiveStorageVendor(settings.private.storage.providers || []);

    useEffect(() => {
        const nextProviders = readProviders(form);
        const legacyProviders = settings.private.storage.legacyProviders || [];
        setProviders(nextProviders);
        setActiveVendor(detectActiveStorageVendor(nextProviders));
        setDrafts((current) => {
            const next = { ...current };
            for (const item of [...nextProviders, ...legacyProviders]) {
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
                legacy: settings.private.storage.legacyProviders || [],
            });
            const storage = form.getFieldValue(["private", "storage"]) || {};
            form.setFieldsValue({
                private: {
                    ...form.getFieldValue("private"),
                    storage: {
                        ...storage,
                        providers: next,
                    },
                },
            });
            setDrafts(nextDrafts);
            setProviders(next);
            setActiveVendor(vendor);
        },
        [drafts, form, settings],
    );

    return { activeVendor, configuredVendor, providers, selectVendor };
}