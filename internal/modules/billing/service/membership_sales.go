package service

import (
	gorm "gorm.io/gorm"

	billingrepository "mfncanvas/internal/modules/billing/repository"

	billingdto "mfncanvas/internal/modules/billing/dto"

	"strings"
)

func MembershipCardFromProduct(p billingdto.TopupProduct) billingdto.MembershipCard {
	term := strings.TrimPrefix(p.ID, "membership-")
	return billingdto.MembershipCard{
		Term: term, Enabled: p.Enabled, Currency: p.Currency, AmountFen: int(p.AmountFen),
		MembershipGroup: p.MembershipGroup, CreditsMicrocredits: p.CreditsMicrocredits,
		DurationDays: p.MembershipDays, Name: p.Name,
	}
}

func MembershipCardsFromProducts(store *gorm.DB) []billingdto.MembershipCard {
	items, err := billingrepository.NewStore(store).ListTopupProducts(string(billingdto.TopupProductKindMembership), true)
	if err != nil {
		return billingdto.DefaultMembershipCards()
	}
	byTerm := map[string]billingdto.MembershipCard{}
	for _, item := range items {
		c := MembershipCardFromProduct(item)
		byTerm[c.Term] = c
	}
	out := billingdto.DefaultMembershipCards()
	for i, card := range out {
		if got, ok := byTerm[card.Term]; ok {
			out[i] = got
		}
	}
	return out
}
