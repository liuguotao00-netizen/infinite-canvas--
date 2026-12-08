package model

type AdminOpenCatalogItem struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Source     string   `json:"source"`
	ChannelIDs []string `json:"channelIds,omitempty"`
	Enabled    bool     `json:"enabled"`
}

type AdminOpenCatalogList struct {
	Items       []AdminOpenCatalogItem `json:"items"`
	Total       int                    `json:"total"`
	MatchedKeys []string               `json:"matchedKeys"`
}