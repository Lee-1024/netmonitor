package server

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"
)

type AgentTrust struct {
	roots    *x509.CertPool
	pinsFile string
}

func LoadAgentTrust(ca, pins string) (*AgentTrust, error) {
	if ca == "" && pins == "" {
		return nil, nil
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, err
	}
	t := &AgentTrust{roots: x509.NewCertPool(), pinsFile: pins}
	if !t.roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("无效的 Agent CA")
	}
	if _, err = t.pins(); err != nil {
		return nil, err
	}
	return t, nil
}

// 同一证书只能绑定一台主机。轮换期间同一主机可同时接受新旧证书。
func (t *AgentTrust) pins() (map[string]string, error) {
	data, err := os.ReadFile(t.pinsFile)
	if err != nil {
		return nil, err
	}
	var hosts map[string][]string
	if json.Unmarshal(data, &hosts) != nil || hosts == nil {
		return nil, errors.New("无效的 Agent 证书清单")
	}
	out := map[string]string{}
	for host, pins := range hosts {
		for _, pin := range pins {
			pin = strings.ToLower(pin)
			if _, err := hex.DecodeString(pin); err != nil || len(pin) != sha256.Size*2 || host == "" || out[pin] != "" {
				return nil, errors.New("Agent 证书指纹无效或重复")
			}
			out[pin] = host
		}
	}
	return out, nil
}

func (t *AgentTrust) TLSConfig() *tls.Config {
	if t == nil {
		return nil
	}
	// 同一监听器还提供管理页。Agent 路由另行强制校验已验证的证书及主机绑定。
	return &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.VerifyClientCertIfGiven, ClientCAs: t.roots}
}

func (t *AgentTrust) allows(state *tls.ConnectionState, host string) bool {
	if t == nil {
		return true
	}
	if state == nil || len(state.VerifiedChains) == 0 || len(state.VerifiedChains[0]) == 0 || host == "" {
		return false
	}
	now := time.Now()
	valid := false
	for _, chain := range state.VerifiedChains {
		ok := len(chain) > 0
		for _, cert := range chain {
			if now.Before(cert.NotBefore) || now.After(cert.NotAfter) {
				ok = false
			}
		}
		if ok {
			valid = true
			break
		}
	}
	if !valid {
		return false
	}
	pins, err := t.pins()
	if err != nil {
		return false
	}
	digest := sha256.Sum256(state.VerifiedChains[0][0].Raw)
	return pins[hex.EncodeToString(digest[:])] == host
}
