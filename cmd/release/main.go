package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"netmonitor/internal/updater"
	"os"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "发布失败：", err)
		os.Exit(1)
	}
}
func run() error {
	binary := flag.String("binary", "", "待签名二进制文件")
	keyPath := flag.String("private-key-file", "", "PKCS8 PEM 私钥")
	version := flag.String("version", "", "版本")
	targetOS := flag.String("os", "linux", "目标系统")
	arch := flag.String("arch", "amd64", "目标架构")
	artifactURL := flag.String("url", "", "下载地址")
	flag.Parse()
	data, err := os.ReadFile(*binary)
	if err != nil {
		return err
	}
	encoded, err := os.ReadFile(*keyPath)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(encoded)
	if block == nil {
		return fmt.Errorf("私钥 PEM 无效")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return fmt.Errorf("必须使用 Ed25519 私钥")
	}
	sum := sha256.Sum256(data)
	m := updater.Manifest{Version: *version, OS: *targetOS, Arch: *arch, URL: *artifactURL, SHA256: hex.EncodeToString(sum[:])}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.Canonical()))
	if err = m.Verify(key.Public().(ed25519.PublicKey), *targetOS, *arch); err != nil {
		return err
	}
	if err = updater.ValidateURL(m.URL); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(m)
}
