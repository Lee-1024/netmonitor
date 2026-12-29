package updater

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var kernelName = regexp.MustCompile("^[0-9][a-zA-Z0-9._+-]{0,127}$")

func (m Manifest) ValidatePlatform() error {
	if m.OS != "linux" || (m.Arch != "amd64" && m.Arch != "arm64") || len(m.Kernels) > 64 {
		return fmt.Errorf("不支持的发布平台或内核列表")
	}
	for i, k := range m.Kernels {
		if !kernelName.MatchString(k) || slices.Contains(m.Kernels[:i], k) {
			return fmt.Errorf("无效或重复的内核版本")
		}
	}
	return nil
}

func (m Manifest) Compatible(system, arch, kernel string) bool {
	return m.ValidatePlatform() == nil && m.OS == system && m.Arch == arch && (len(m.Kernels) == 0 || slices.Contains(m.Kernels, kernel))
}

func LoadKeys(path string) ([]ed25519.PublicKey, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var keys []ed25519.PublicKey
	for data = bytes.TrimSpace(data); len(data) > 0; data = bytes.TrimSpace(data) {
		block, rest := pem.Decode(data)
		if !bytes.HasPrefix(data, []byte("-----BEGIN PUBLIC KEY-----")) || block == nil || block.Type != "PUBLIC KEY" || bytes.Count(data[:len(data)-len(rest)], []byte("-----BEGIN ")) != 1 {
			return nil, fmt.Errorf("公钥 PEM 无效")
		}
		parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
		key, ok := parsed.(ed25519.PublicKey)
		if err != nil || !ok {
			return nil, fmt.Errorf("公钥必须为 Ed25519")
		}
		keys = append(keys, key)
		data = rest
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("没有可信发布公钥")
	}
	return keys, nil
}

func (m Manifest) VerifyTrusted(path string) error {
	keys, err := LoadKeys(path)
	if err != nil {
		return err
	}
	for _, key := range keys {
		if m.Verify(key, m.OS, m.Arch) == nil {
			return nil
		}
	}
	return fmt.Errorf("清单无效或签名不受信任")
}

func (m *Manager) verifyRelease(item Manifest) error {
	var kernel string
	if len(item.Kernels) > 0 {
		raw, err := os.ReadFile("/proc/sys/kernel/osrelease")
		if err != nil {
			return err
		}
		kernel = strings.TrimSpace(string(raw))
	}
	if !item.Compatible(runtime.GOOS, runtime.GOARCH, kernel) {
		return fmt.Errorf("发布包与当前系统、架构或内核不兼容")
	}
	if m.KeyFile != "" {
		return item.VerifyTrusted(m.KeyFile)
	}
	return item.Verify(m.Key, runtime.GOOS, runtime.GOARCH)
}
