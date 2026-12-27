package service

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"

	gorm "gorm.io/gorm"

	workflowsdto "mfncanvas/internal/modules/workflows/dto"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"strings"
	"time"

	"github.com/google/uuid"
)

func RegisterComfyBridge(store *gorm.DB, scope, ownerID, name string) (ComfyBridgeRegistration, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 {
		return ComfyBridgeRegistration{}, errors.New("请填写 1～80 字的 Bridge 名称")
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return ComfyBridgeRegistration{}, err
	}
	token := hex.EncodeToString(secret)
	now := time.Now()
	bridge := workflowsmodel.ComfyBridge{ID: uuid.NewString(), OwnerScope: scope, OwnerID: ownerID, Name: name, TokenHash: ComfyBridgeTokenHash(token), Enabled: true, CreatedAt: now, UpdatedAt: now}
	if err := workflowsrepository.NewStore(store).SaveComfyBridge(bridge); err != nil {
		return ComfyBridgeRegistration{}, err
	}
	return ComfyBridgeRegistration{Bridge: BuildComfyBridgeSummary(bridge), Token: token}, nil
}

func ListComfyBridges(store *gorm.DB, scope, ownerID string) ([]ComfyBridgeSummary, error) {
	bridges, err := workflowsrepository.NewStore(store).ListComfyBridges(scope, ownerID)
	if err != nil {
		return nil, err
	}
	result := make([]ComfyBridgeSummary, 0, len(bridges))
	for _, bridge := range bridges {
		result = append(result, BuildComfyBridgeSummary(bridge))
	}
	return result, nil
}

// AuthenticateComfyBridge 以常量时间摘要比较校验 Bridge Token：
// 先校验 token 形状（64 位 hex），再按 SHA-256 摘要查库并用 subtle.ConstantTimeCompare 复核，
// 避免按原始 token 比较带来的时序泄漏。
func AuthenticateComfyBridge(store *gorm.DB, token string) (workflowsdto.ComfyBridge, error) {
	token = strings.TrimSpace(token)
	if len(token) != 64 {
		return workflowsdto.ComfyBridge{}, errors.New("Bridge Token 无效")
	}
	if _, err := hex.DecodeString(token); err != nil {
		return workflowsdto.ComfyBridge{}, errors.New("Bridge Token 无效")
	}
	digest := ComfyBridgeTokenHash(token)
	bridge, err := workflowsrepository.NewStore(store).GetComfyBridgeByTokenHash(digest)
	if err != nil || !bridge.Enabled {
		return workflowsdto.ComfyBridge{}, errors.New("Bridge Token 无效")
	}
	if subtle.ConstantTimeCompare([]byte(bridge.TokenHash), []byte(digest)) != 1 {
		return workflowsdto.ComfyBridge{}, errors.New("Bridge Token 无效")
	}
	return workflowsdto.ComfyBridge(bridge), nil
}

func HeartbeatComfyBridge(store *gorm.DB, bridgeID string, capabilities map[string]any) error {
	data, err := json.Marshal(capabilities)
	if err != nil || len(data) > 16<<20 {
		return errors.New("Bridge 能力信息过大或格式错误")
	}
	now := time.Now()
	bridge := workflowsmodel.ComfyBridge{ID: bridgeID, LastSeenAt: &now, CapabilitiesJSON: string(data), UpdatedAt: now}
	return workflowsrepository.NewStore(store).UpdateComfyBridgeHeartbeat(bridge)
}

func RenewComfyBridgeLease(store *gorm.DB, bridgeID, requestID, leaseToken string, checkpoint map[string]any) (time.Time, bool, error) {
	requestID = strings.TrimSpace(requestID)
	leaseToken = strings.TrimSpace(leaseToken)
	if requestID == "" || leaseToken == "" {
		return time.Time{}, false, errors.New("Bridge 租约参数无效")
	}
	var checkpointJSON *string
	if checkpoint != nil {
		encoded, err := json.Marshal(checkpoint)
		if err != nil || len(encoded) > 64<<10 {
			return time.Time{}, false, errors.New("Bridge 检查点过大或格式错误")
		}
		value := string(encoded)
		checkpointJSON = &value
	}
	leaseExpiresAt := time.Now().Add(ComfyBridgeLeaseDuration)
	accepted, err := workflowsrepository.NewStore(store).UpdateComfyBridgeLease(
		requestID,
		bridgeID,
		leaseToken,
		leaseExpiresAt,
		checkpointJSON,
	)
	return leaseExpiresAt, accepted, err
}
