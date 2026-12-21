package service

import (
	"encoding/json"
)

type BatchModelCapabilityTemplate struct {
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}

type BatchModelPricingTemplate struct {
	PriceCurrency         string                            `json:"priceCurrency"`
	ReferenceVideoBilling bool                              `json:"referenceVideoBilling"`
	PriceTiers            []AdminChannelModelPriceTierInput `json:"priceTiers"`
}

func (c BatchChannelModelChanges) HasFields() bool {
	return c.Capability != nil || c.Protocol != nil || c.ProtocolRelease != nil ||
		c.DisplayName != nil || c.Description != nil || c.Enabled != nil || c.PricingEnabled != nil ||
		c.CapabilityTemplate != nil || c.PricingTemplate != nil
}

func (c BatchChannelModelChanges) RequiresModelContract() bool {
	return c.Capability != nil || c.Protocol != nil || c.ProtocolRelease != nil ||
		c.CapabilityTemplate != nil || c.PricingTemplate != nil ||
		(c.Enabled != nil && *c.Enabled) || (c.PricingEnabled != nil && *c.PricingEnabled)
}

func (c BatchChannelModelChanges) ProtocolOnly() bool {
	if c.Protocol == nil && c.ProtocolRelease == nil {
		return false
	}
	return c.Capability == nil && c.DisplayName == nil && c.Description == nil &&
		c.Enabled == nil && c.PricingEnabled == nil && c.CapabilityTemplate == nil && c.PricingTemplate == nil
}
