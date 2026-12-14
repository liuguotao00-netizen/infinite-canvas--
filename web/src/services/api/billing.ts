import { apiPost } from "@/services/api/request";
import { billingLogSummary, billingStatusLabels, creditLogTypeLabels, walletHistoryTypeOptions } from "@/lib/credit-ledger";

export { creditLogTypeLabels, walletHistoryTypeOptions, billingLogSummary, billingStatusLabels };

export type BillingQuoteRequest = {
    modelKey: string;
    channelId?: string;
    quantity?: number;
    resolution?: string;
    context?: Record<string, string>;
    imageInputs?: number;
    imageOutputs?: number;
    referenceVideoCount?: number;
    referenceVideoSeconds?: number;
};

export type BillingQuote = {
    modelKey: string;
    billingMode: string;
    priceCurrency: string;
    unitPriceMicrocredits: number;
    multiplierBasisPoints: number;
    quantity: number;
    amountMicrocredits: number;
    credits: number;
    capability: string;
    tierId?: string;
};

export async function quoteBilling(token: string, body: BillingQuoteRequest) {
    return apiPost<BillingQuote>("/api/v1/billing/quote", body, token);
}