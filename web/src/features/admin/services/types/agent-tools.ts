export type AdminAgentToolCondition = {
    key: string;
    label: string;
    description: string;
    source: string;
};

export type AdminAgentToolItem = {
    name: string;
    description: string;
    domain: string;
    risk: string;
    conditions: AdminAgentToolCondition[];
    enabled: boolean;
};

export type AdminAgentToolPolicy = {
    revision: number;
    disabledTools: string[];
    tools: AdminAgentToolItem[];
};

export type AdminAgentToolPolicySavePayload = {
    expectedRevision: number;
    disabledTools: string[];
};
