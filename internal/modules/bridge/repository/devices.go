package repository

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	bridgedto "mfncanvas/internal/modules/bridge/dto"
	bridgemodel "mfncanvas/internal/modules/bridge/model"
)

// CreatePairingSession 写入新的短时效设备码配对会话。
func (s *Store) CreatePairingSession(session *bridgemodel.BridgePairingSession) error {
	return s.db.Create(session).Error
}

// CountRecentPairingsByIP 统计单个 IP 散列在时间窗内的配对发起次数。
func (s *Store) CountRecentPairingsByIP(ipHash string, since time.Time) (int64, error) {
	var count int64
	err := s.db.Model(&bridgemodel.BridgePairingSession{}).
		Where("remote_ip_hash = ? AND created_at >= ?", ipHash, since).
		Count(&count).Error
	return count, err
}

// PairingByAuthorizeTokenHash 按授权令牌 SHA-256 查找授权会话。
func (s *Store) PairingByAuthorizeTokenHash(hash string) (*bridgemodel.BridgePairingSession, error) {
	var row bridgemodel.BridgePairingSession
	if err := s.db.First(&row, "authorize_token_hash = ?", hash).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// PairingByAuthorizeTokenHashForUpdate 在事务内加行锁读取授权会话，防止并发重复审批。
func (s *Store) PairingByAuthorizeTokenHashForUpdate(hash string) (*bridgemodel.BridgePairingSession, error) {
	var row bridgemodel.BridgePairingSession
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "authorize_token_hash = ?", hash).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// PairingByDeviceCodeHashForUpdate 在事务内加行锁读取配对会话，防止设备码被并发重复兑换。
func (s *Store) PairingByDeviceCodeHashForUpdate(hash string) (*bridgemodel.BridgePairingSession, error) {
	var row bridgemodel.BridgePairingSession
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "device_code_hash = ?", hash).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// SavePairingSession 保存配对会话变更。
func (s *Store) SavePairingSession(session *bridgemodel.BridgePairingSession) error {
	return s.db.Save(session).Error
}

// DeviceByID 按主键读取设备。
func (s *Store) DeviceByID(id string) (*bridgemodel.BridgeDevice, error) {
	var row bridgemodel.BridgeDevice
	if err := s.db.First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// DeviceByIDForUpdate 在事务内加行锁读取设备（用于令牌轮换、重放吊销、Epoch 递增）。
func (s *Store) DeviceByIDForUpdate(id string) (*bridgemodel.BridgeDevice, error) {
	var row bridgemodel.BridgeDevice
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// DeviceForUser 读取归属指定用户的设备。
func (s *Store) DeviceForUser(userID, id string) (*bridgemodel.BridgeDevice, error) {
	var row bridgemodel.BridgeDevice
	if err := s.db.First(&row, "id = ? AND user_id = ?", id, userID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// DeviceByUserAndInstanceForUpdate 在事务内按 (user_id, device_instance_id) 锁定读取既有绑定记录。
func (s *Store) DeviceByUserAndInstanceForUpdate(userID, instanceID string) (*bridgemodel.BridgeDevice, error) {
	var row bridgemodel.BridgeDevice
	if err := s.db.Clauses(clause.Locking{Strength: "UPDATE"}).
		First(&row, "user_id = ? AND device_instance_id = ?", userID, instanceID).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// DeviceByAccessTokenHash 按访问令牌 SHA-256 查找设备。
func (s *Store) DeviceByAccessTokenHash(hash string) (*bridgemodel.BridgeDevice, error) {
	var row bridgemodel.BridgeDevice
	if err := s.db.First(&row, "access_token_hash = ?", hash).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// CreateDevice 插入新绑定的设备记录。
func (s *Store) CreateDevice(dev *bridgemodel.BridgeDevice) error {
	return s.db.Create(dev).Error
}

// SaveDevice 保存设备整行修改。
func (s *Store) SaveDevice(dev *bridgemodel.BridgeDevice) error {
	return s.db.Save(dev).Error
}

// DevicesForUser 列出用户名下全部设备（活跃设备优先，按更新时间倒序）。
func (s *Store) DevicesForUser(userID string) ([]bridgemodel.BridgeDevice, error) {
	var rows []bridgemodel.BridgeDevice
	err := s.db.Where("user_id = ?", userID).Order("status ASC, updated_at DESC").Find(&rows).Error
	return rows, err
}

// CountActiveDevicesForUser 统计用户名下活跃未吊销的绑定设备数量（供 Agent 建 Run 冻结可见性条件）。
func (s *Store) CountActiveDevicesForUser(userID string) (int64, error) {
	var count int64
	err := s.db.Model(&bridgemodel.BridgeDevice{}).
		Where("user_id = ? AND status = ?", userID, bridgedto.DeviceStatusActive).
		Count(&count).Error
	return count, err
}

// UpdateDeviceFields 按主键局部更新设备列。
func (s *Store) UpdateDeviceFields(id string, fields map[string]any) error {
	return s.db.Model(&bridgemodel.BridgeDevice{}).Where("id = ?", id).Updates(fields).Error
}

// BumpDeviceEpoch 在新 WSS 连接建立时原子递增设备 connection_epoch 并刷新心跳时间。
func (s *Store) BumpDeviceEpoch(id string, now time.Time) (int64, error) {
	var epoch int64
	err := s.db.Transaction(func(txDB *gorm.DB) error {
		tx := &Store{db: txDB}
		dev, err := tx.DeviceByIDForUpdate(id)
		if err != nil {
			return err
		}
		if dev.Status != bridgedto.DeviceStatusActive {
			return errors.New("device revoked")
		}
		epoch = dev.ConnectionEpoch + 1
		return tx.UpdateDeviceFields(id, map[string]any{
			"connection_epoch": epoch,
			"last_seen_at":     now,
			"updated_at":       now,
		})
	})
	return epoch, err
}

// SaveCapabilitySnapshot 在事务内递增设备 capability_revision 并落盘脱敏能力快照。
func (s *Store) SaveCapabilitySnapshot(snap *bridgemodel.BridgeCapabilitySnapshot) (int64, error) {
	var rev int64
	err := s.db.Transaction(func(txDB *gorm.DB) error {
		tx := &Store{db: txDB}
		dev, err := tx.DeviceByIDForUpdate(snap.DeviceID)
		if err != nil {
			return err
		}
		rev = dev.CapabilityRevision + 1
		snap.Revision = rev
		if err := tx.db.Create(snap).Error; err != nil {
			return err
		}
		return tx.UpdateDeviceFields(dev.ID, map[string]any{
			"capability_revision": rev,
			"grant_revision":      snap.GrantRevision,
			"last_seen_at":        snap.ObservedAt,
			"updated_at":          snap.ObservedAt,
		})
	})
	return rev, err
}

// LatestCapabilitySnapshot 读取指定设备最新一版能力快照。
func (s *Store) LatestCapabilitySnapshot(userID, deviceID string) (*bridgemodel.BridgeCapabilitySnapshot, error) {
	var row bridgemodel.BridgeCapabilitySnapshot
	err := s.db.Where("user_id = ? AND device_id = ?", userID, deviceID).
		Order("revision DESC").First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}
