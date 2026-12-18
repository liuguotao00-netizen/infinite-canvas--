export const AUTH_TOKEN_KEY = "mfncanvas-auth-token-v1";
export const AUTH_REFRESH_KEY = "mfncanvas-refresh-token-v1";

function tokenStorage(): Storage | null {
    return typeof localStorage !== "undefined" ? localStorage : null;
}

export function readAccessToken() {
    return tokenStorage()?.getItem(AUTH_TOKEN_KEY) || "";
}

export function readRefreshToken() {
    return tokenStorage()?.getItem(AUTH_REFRESH_KEY) || "";
}

type AuthTokensListener = (token: string, refreshToken: string) => void;

const authTokensListeners = new Set<AuthTokensListener>();

export function onAuthTokensChanged(listener: AuthTokensListener) {
    authTokensListeners.add(listener);
    return () => {
        authTokensListeners.delete(listener);
    };
}

export function saveAuthTokens(token: string, refreshToken: string) {
    const storage = tokenStorage();
    if (storage) {
        storage.setItem(AUTH_TOKEN_KEY, token);
        storage.setItem(AUTH_REFRESH_KEY, refreshToken);
    }
    authTokensListeners.forEach((listener) => listener(token, refreshToken));
}

export function clearAuthTokens() {
    const storage = tokenStorage();
    if (storage) {
        storage.removeItem(AUTH_TOKEN_KEY);
        storage.removeItem(AUTH_REFRESH_KEY);
    }
    authTokensListeners.forEach((listener) => listener("", ""));
}
