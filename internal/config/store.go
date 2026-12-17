package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Format is the persisted encrypted envelope version identifier.
const Format = "sgcc-power-v1"

// Account is one 网上国网 login session. A single session may already
// cover several 户号 (households); `Only` optionally narrows the list
// to specific 户号 (matched by suffix of the plain consNo).
type Account struct {
	Name       string   `json:"name"`
	Token      string   `json:"token"`
	UserID     string   `json:"user_id,omitempty"`
	Phone      string   `json:"phone,omitempty"`
	AssocID    string   `json:"assoc_id,omitempty"`
	Only       []string `json:"only,omitempty"`
	LowBalance float64  `json:"low_balance,omitempty"`
}

// Config is the whole persisted state of the service.
type Config struct {
	Accounts       []Account `json:"accounts"`
	RefreshMinutes int       `json:"refresh_minutes,omitempty"`
}

// Store manages thread-safe reads and atomic writes of Config.
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

// Open loads the config file in dir (creating an empty config if missing).
// When SGCC_PASSPHRASE or SGCC_PASSPHRASE_FILE is set, config.enc is AES-256-GCM
// encrypted; otherwise it is stored as plain JSON.
func Open(dir string) (*Store, error) {
	path := filepath.Join(dir, "config.enc")
	s := &Store{path: path}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// 首次运行：无配置文件时创建一份空配置，短信登录后自动写入。
		s.cfg = Config{Accounts: []Account{}, RefreshMinutes: 30}
		if err := s.persistLocked(); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var blob struct {
		Format string `json:"format"`
		Salt   string `json:"salt"`
		CT     string `json:"ct"`
	}
	if err := json.Unmarshal(raw, &blob); err != nil {
		return nil, err
	}
	pass := passphrase()
	if blob.CT == "" {
		if err := json.Unmarshal(raw, &s.cfg); err != nil {
			return nil, err
		}
		return s, nil
	}
	// 兼容旧加密配置且未设置任何环境变量：自动读取同目录 passphrase 文件解密并迁移为明文保存。
	migrate := false
	if pass == "" {
		if b, err := os.ReadFile(filepath.Join(dir, "passphrase")); err == nil {
			if v := strings.TrimSpace(string(b)); v != "" {
				pass = v
				migrate = true
			}
		}
	}
	if pass == "" {
		return nil, errors.New("配置文件已加密，请设置 SGCC_PASSPHRASE 环境变量，或在数据目录放置 passphrase 文件")
	}
	salt, err := base64.StdEncoding.DecodeString(blob.Salt)
	if err != nil {
		return nil, err
	}
	ct, err := base64.StdEncoding.DecodeString(blob.CT)
	if err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, pass, salt, 600_000, 32)
	if err != nil {
		return nil, err
	}
	plain, err := DecryptAESGCM(key, ct)
	if err != nil {
		return nil, errors.New("配置解密失败，请检查 SGCC_PASSPHRASE")
	}
	if err := json.Unmarshal(plain, &s.cfg); err != nil {
		return nil, err
	}
	if migrate {
		if err := s.persistLocked(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// Dir returns the directory holding config.enc.
func (s *Store) Dir() string {
	return filepath.Dir(s.path)
}

// Get returns a snapshot of the current Config.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// Update mutates Config under lock and persists it atomically.
func (s *Store) Update(fn func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.cfg
	fn(&s.cfg)
	if err := s.persistLocked(); err != nil {
		s.cfg = old
		return err
	}
	return nil
}

func (s *Store) persistLocked() error {
	plain, err := json.Marshal(s.cfg)
	if err != nil {
		return err
	}
	pass := passphrase()
	var blob []byte
	if pass == "" {
		// 无口令时明文保存（短信登录场景默认，避免环境变量依赖）。
		blob = plain
	} else {
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return err
		}
		key, err := pbkdf2.Key(sha256.New, pass, salt, 600_000, 32)
		if err != nil {
			return err
		}
		ct, err := EncryptAESGCM(key, plain)
		if err != nil {
			return err
		}
		blob, err = json.Marshal(map[string]string{
			"format": Format,
			"salt":   base64.StdEncoding.EncodeToString(salt),
			"ct":     base64.StdEncoding.EncodeToString(ct),
		})
		if err != nil {
			return err
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// EncryptAESGCM encrypts plain with key and prepends a random GCM nonce.
func EncryptAESGCM(key, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plain, nil), nil
}

// DecryptAESGCM decrypts a nonce-prefixed AES-GCM ciphertext.
func DecryptAESGCM(key, ct []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize() {
		return nil, errors.New("ciphertext too short")
	}
	return gcm.Open(nil, ct[:gcm.NonceSize()], ct[gcm.NonceSize():], nil)
}

// MaskPhone hides the middle digits of a phone number for display.
func MaskPhone(phone string) string {
	if len(phone) < 7 {
		return phone
	}
	return phone[:3] + "****" + phone[len(phone)-4:]
}

func passphrase() string {
	if v := os.Getenv("SGCC_PASSPHRASE"); v != "" {
		return v
	}
	if p := os.Getenv("SGCC_PASSPHRASE_FILE"); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}
