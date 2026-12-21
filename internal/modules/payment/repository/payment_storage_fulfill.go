package repository

import (
	"strings"
)

func paymentReferenceKey(providerID, merchantOrderNo string) string {
	return "payment:" + strings.TrimSpace(providerID) + ":" + strings.TrimSpace(merchantOrderNo)
}

func membershipBonusReferenceKey(providerID, merchantOrderNo string) string {
	return paymentReferenceKey(providerID, merchantOrderNo) + ":membership_bonus"
}

// PaymentReferenceKey 返回支付履约幂等引用键。
func PaymentReferenceKey(providerID, merchantOrderNo string) string {
	return paymentReferenceKey(providerID, merchantOrderNo)
}

// MembershipBonusReferenceKey 返回会员赠送算力幂等引用键。
func MembershipBonusReferenceKey(providerID, merchantOrderNo string) string {
	return membershipBonusReferenceKey(providerID, merchantOrderNo)
}
