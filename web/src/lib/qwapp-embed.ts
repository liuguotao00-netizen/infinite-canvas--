const EMBED_STORAGE_KEY = "mfn-qwapp-embed";

export function captureQwappEmbedFlag(): boolean {
    return isQwappEmbed();
}

export function isQwappEmbed(): boolean {
    if (isQwappRuntime()) return true;
    if (typeof window === "undefined") return false;
    try {
        if (new URLSearchParams(window.location.search).get("embed") === "1") {
            sessionStorage.setItem(EMBED_STORAGE_KEY, "1");
            return true;
        }
        return sessionStorage.getItem(EMBED_STORAGE_KEY) === "1";
    } catch {
        return new URLSearchParams(window.location.search).get("embed") === "1";
    }
}

function isQwappRuntime(): boolean {
    return process.env.NEXT_PUBLIC_MFN_RUNTIME === "qwapp";
}
