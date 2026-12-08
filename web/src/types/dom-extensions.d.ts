export {};

declare global {
    interface AbortSignal {
        readonly reason?: unknown;
    }

    interface AbortSignalConstructor {
        any(signals: AbortSignal[]): AbortSignal;
    }

    interface ViewTransition {
        finished: Promise<void>;
        ready: Promise<void>;
        updateCallbackDone: Promise<void>;
        skipTransition(): void;
    }

    interface Document {
        startViewTransition?(callback: () => void | Promise<void>): ViewTransition;
    }

    interface ResponseConstructor {
        json(body: unknown, init?: ResponseInit): Response;
    }
}