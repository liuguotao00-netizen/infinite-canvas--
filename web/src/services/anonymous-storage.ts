type ApiPayload<T> = {
    code?: number;
    msg?: string;
    data?: T;
};

export async function uploadAnonymousTemporaryFile(file: File) {
    const formData = new FormData();
    formData.append("file", file);
    const response = await fetch("/api/anonymous/files/temporary", { method: "POST", body: formData });
    const payload = (await response.json().catch(() => null)) as ApiPayload<string> | null;
    if (!response.ok || payload?.code !== 0 || !payload.data) {
        throw new Error(payload?.msg || "匿名上传失败");
    }
    return payload.data;
}