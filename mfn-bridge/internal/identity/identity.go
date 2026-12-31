// Package identity 管理本机设备 Ed25519 密钥对、binding.json 与跨平台系统密钥库。
package identity

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mfncanvas/bridge/internal/protocol"
)

// KeystoreServiceID 是跨端冻结的系统密钥库服务标识。
const KeystoreServiceID = "cn.meifannao.bridge"

// ServerBinding 仅持久化非敏感配对元数据（~/.mfn-bridge/binding.json，权限 0600）。
// Ed25519 私钥与 AccessToken/RefreshToken 严格保存在操作系统密钥库或 0600 受限文件中。
type ServerBinding struct {
	ServerOrigin     string    `json:"serverOrigin"`
	DeviceID         string    `json:"deviceId"`
	DeviceName       string    `json:"deviceName,omitempty"`
	UserID           string    `json:"userId"`
	Username         string    `json:"username,omitempty"`
	UserDisplayName  string    `json:"userDisplayName,omitempty"`
	UserEmail        string    `json:"userEmail,omitempty"`
	DeviceInstanceID string    `json:"deviceInstanceId"`
	PublicKey        string    `json:"publicKey"`
	KeyThumbprint    string    `json:"keyThumbprint"`
	PairedAt         time.Time `json:"pairedAt"`
}

type SecretBundle struct {
	PrivateKeyB64 string `json:"privateKey"`
	AccessToken   string `json:"accessToken,omitempty"`
	RefreshToken  string `json:"refreshToken,omitempty"`
}

type Store struct {
	dir string
}

// DefaultDir 返回本机配置主目录（支持 MFN_BRIDGE_HOME 环境变量覆盖，默认 ~/.mfn-bridge）。
func DefaultDir() string {
	if custom := strings.TrimSpace(os.Getenv("MFN_BRIDGE_HOME")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".mfn-bridge"
	}
	return filepath.Join(home, ".mfn-bridge")
}

func NewStore(dir string) (*Store, error) {
	if dir == "" {
		dir = DefaultDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	_ = os.Chmod(dir, 0o700)
	return &Store{dir: dir}, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) bindingPath() string { return filepath.Join(s.dir, "binding.json") }

func (s *Store) LoadBinding() (*ServerBinding, error) {
	raw, err := os.ReadFile(s.bindingPath())
	if err != nil {
		return nil, err
	}
	var b ServerBinding
	if err := json.Unmarshal(raw, &b); err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Store) SaveBinding(b *ServerBinding) error {
	raw, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.bindingPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.bindingPath()); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(s.bindingPath(), 0o600)
}

func (s *Store) ClearBinding() error {
	if b, err := s.LoadBinding(); err == nil && b.DeviceID != "" {
		_ = deleteSecret(secretAccount(b.ServerOrigin), s.fallbackSecretPath(b.ServerOrigin))
	}
	if err := os.Remove(s.bindingPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func secretAccount(serverOrigin string) string {
	return "mfn-bridge:" + protocol.HashToken(strings.TrimRight(strings.TrimSpace(serverOrigin), "/"))[:16]
}

func (s *Store) fallbackSecretPath(serverOrigin string) string {
	return filepath.Join(s.dir, "secrets-"+protocol.HashToken(strings.TrimRight(strings.TrimSpace(serverOrigin), "/"))[:16]+".key")
}

func (s *Store) EnsureKeypair(serverOrigin string) (pubB64, thumb, instanceID string, bundle *SecretBundle, keystoreStatus string, err error) {
	normalizedOrigin := strings.TrimRight(strings.TrimSpace(serverOrigin), "/")
	if b, loadErr := s.LoadBinding(); loadErr == nil && b.ServerOrigin == normalizedOrigin && b.PublicKey != "" {
		sec, status, serr := s.LoadSecrets(normalizedOrigin)
		if serr == nil && sec.PrivateKeyB64 != "" {
			return b.PublicKey, b.KeyThumbprint, b.DeviceInstanceID, sec, status, nil
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", "", nil, "", err
	}
	pubB64 = base64.RawStdEncoding.EncodeToString(pub)
	privB64 := base64.RawStdEncoding.EncodeToString(priv)
	thumb, err = protocol.KeyThumbprint(pubB64)
	if err != nil {
		return "", "", "", nil, "", err
	}
	inst, err := protocol.GenerateOpaqueToken("inst_", 12)
	if err != nil {
		return "", "", "", nil, "", err
	}
	bundle = &SecretBundle{PrivateKeyB64: privB64}
	keystoreStatus, err = s.SaveSecrets(normalizedOrigin, bundle)
	if err != nil {
		return "", "", "", nil, "", err
	}
	return pubB64, thumb, inst, bundle, keystoreStatus, nil
}

func (s *Store) LoadSecrets(serverOrigin string) (*SecretBundle, string, error) {
	raw, status, err := loadSecret(secretAccount(serverOrigin), s.fallbackSecretPath(serverOrigin))
	if err != nil {
		return nil, status, err
	}
	var bundle SecretBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, status, fmt.Errorf("invalid secret bundle: %w", err)
	}
	return &bundle, status, nil
}

func (s *Store) SaveSecrets(serverOrigin string, bundle *SecretBundle) (string, error) {
	raw, err := json.Marshal(bundle)
	if err != nil {
		return "", err
	}
	return saveSecret(secretAccount(serverOrigin), s.fallbackSecretPath(serverOrigin), raw)
}

func (s *Store) KeystoreStatus(serverOrigin string) string {
	_, status, err := loadSecret(secretAccount(serverOrigin), s.fallbackSecretPath(serverOrigin))
	if err != nil {
		return platformKeystoreName()
	}
	return status
}

func (s *Store) Sign(bundle *SecretBundle, message []byte) (string, error) {
	if bundle == nil {
		return "", errors.New("secret bundle is nil")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(bundle.PrivateKeyB64))
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return "", errors.New("invalid ed25519 private key")
	}
	sig := ed25519.Sign(ed25519.PrivateKey(raw), message)
	return base64.RawStdEncoding.EncodeToString(sig), nil
}

func writeFallbackSecret(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Chmod(path, 0o600)
}

func readFallbackSecret(path string) ([]byte, error) {
	return os.ReadFile(path)
}
