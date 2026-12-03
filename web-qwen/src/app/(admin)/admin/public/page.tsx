import { Suspense } from "react";

import { PublicSettingsView } from "./public-settings-view";

export default function AdminPublicSettingsPage() {
    return (
        <Suspense fallback={null}>
            <PublicSettingsView />
        </Suspense>
    );
}
