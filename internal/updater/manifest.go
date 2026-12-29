package updater

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Manifest 是发布包和控制端共用的签名元数据。
type Manifest struct {
	Kernels   []string `json:"kernels,omitempty"`
	ID        string   `json:"id,omitempty"`
	HostID    string   `json:"host_id,omitempty"`
	Version   string   `json:"version"`
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
	URL       string   `json:"url,omitempty"`
	SHA256    string   `json:"sha256"`
	Signature string   `json:"signature"`
}

func (m Manifest) Canonical() []byte {
	if len(m.Kernels) > 0 {
		return []byte("netmonitor-release-v2\n" + m.Version + "\n" + m.OS + "\n" + m.Arch + "\n" + m.SHA256 + "\n" + strings.Join(m.Kernels, ","))
	}
	return []byte(m.Version + "\n" + m.OS + "\n" + m.Arch + "\n" + m.SHA256)
}
func (m Manifest) Verify(key ed25519.PublicKey, osName, arch string) error {
	if err := m.ValidatePlatform(); err != nil {
		return err
	}
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,100}$`).MatchString(m.Version) || m.Version == "." || m.Version == ".." {
		return fmt.Errorf("版本路径无效")
	}
	if m.OS != osName || m.Arch != arch {
		return fmt.Errorf("发布包平台不匹配")
	}
	digest, err := hex.DecodeString(m.SHA256)
	if err != nil || len(digest) != 32 || m.SHA256 != strings.ToLower(m.SHA256) {
		return fmt.Errorf("摘要无效")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, m.Canonical(), sig) {
		return fmt.Errorf("签名验证失败")
	}
	return nil
}
func (m Manifest) VerifyBinary(data []byte) error {
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != m.SHA256 {
		return fmt.Errorf("文件摘要不匹配")
	}
	return nil
}
func ValidateURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("下载地址无效")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && ip != nil && ip.IsLoopback()) {
		return fmt.Errorf("必须使用 HTTPS 或回环 HTTP")
	}
	return nil
}
