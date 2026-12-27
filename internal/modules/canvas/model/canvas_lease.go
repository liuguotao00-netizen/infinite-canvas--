package model

import "time"

// CanvasEditLeaseTTL 是节点级编辑租约的默认有效期（服务端时间为准）。
const CanvasEditLeaseTTL = 30 * time.Second

// CanvasLeaseActive 判断租约在服务端当前时间下是否仍然有效。
func CanvasLeaseActive(lease CanvasEditLease, now time.Time) bool {
	return lease.ExpiresAt.After(now)
}

// CanvasLeaseCredentialMatches 活跃租约只认可同一 sessionId + token 的持有者。
func CanvasLeaseCredentialMatches(lease CanvasEditLease, proof CanvasEditProof) bool {
	return lease.SessionID == proof.SessionID && lease.Token == proof.Token
}
