package transport

import (
	"crypto/tls"
	"errors"
	"net/http"
)

// AgentTransport 只用于控制端。每次连接重新加载证书，避免撤销后在旧连接上持续重试。
func AgentTransport(cert, key string) (http.RoundTripper, error) {
	if cert == "" && key == "" {
		return http.DefaultTransport, nil
	}
	if cert == "" || key == "" {
		return nil, errors.New("客户端证书和私钥必须成对提供")
	}
	if _, err := tls.LoadX509KeyPair(cert, key); err != nil {
		return nil, err
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DisableKeepAlives = true
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) {
		pair, err := tls.LoadX509KeyPair(cert, key)
		return &pair, err
	}}
	return tr, nil
}
