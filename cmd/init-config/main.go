// 初始化仅生成本地配置和签名密钥，不修改系统证书库或启动服务。
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "生成配置失败：", err)
		os.Exit(1)
	}
}
func run() error {
	dir := flag.String("dir", "secrets", "新建配置目录（不得已存在）")
	host := flag.String("host-id", "linux-01", "注册主机标识")
	names := flag.String("tls-names", "localhost,127.0.0.1", "证书 DNS/IP，逗号分隔")
	flag.Parse()
	if strings.TrimSpace(*host) == "" {
		return fmt.Errorf("主机标识不能为空")
	}
	if err := os.Mkdir(*dir, 0700); err != nil {
		return err
	}
	token := func() (string, error) { b := make([]byte, 32); _, e := rand.Read(b); return hex.EncodeToString(b), e }
	admin, err := token()
	if err != nil {
		return err
	}
	agent, err := token()
	if err != nil {
		return err
	}
	write := func(name string, data []byte) error { return os.WriteFile(filepath.Join(*dir, name), data, 0600) }
	creds, _ := json.MarshalIndent(map[string]any{"admin_token": admin, "agents": map[string]string{*host: agent}}, "", "  ")
	if err = write("credentials.json", creds); err != nil {
		return err
	}
	if err = write("agent.token", []byte(agent)); err != nil {
		return err
	}
	if err = write("admin.token", []byte(admin)); err != nil {
		return err
	}
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	private, _ := x509.MarshalPKCS8PrivateKey(key)
	public, _ := x509.MarshalPKIXPublicKey(pub)
	if err = write("release-private.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})); err != nil {
		return err
	}
	if err = write("release-public.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})); err != nil {
		return err
	}
	certPub, certKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "Netmonitor local TLS"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, name := range strings.Split(*names, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, certPub, certKey)
	if err != nil {
		return err
	}
	tlsKey, _ := x509.MarshalPKCS8PrivateKey(certKey)
	if err = write("tls-cert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})); err != nil {
		return err
	}
	if err = write("tls-key.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: tlsKey})); err != nil {
		return err
	}
	fmt.Println("已生成本地配置。管理员令牌位于 admin.token；仅分发 agent.token、公钥及 TLS 公共证书到受监控主机。私钥不得分发。")
	return nil
}
