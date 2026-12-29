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
	"strings"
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
	kernels := flag.String("kernels", "", "允许的完整内核版本，逗号分隔")
	manifest := flag.String("import-manifest", "", "导入已签名的离线清单")
	repository := flag.String("repository", "", "本地制品目录")
	public := flag.String("public-key-file", "", "可信发布公钥 PEM 文件")
	artifactURL := flag.String("url", "", "下载地址")
	flag.Parse()
	if *manifest != "" {
		if *keyPath != "" || *kernels != "" || *version != "" {
			return fmt.Errorf("导入模式不能修改签名字段或使用私钥")
		}
		m, err := importOffline(*manifest, *binary, *public, *repository, *artifactURL)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	}
	if *repository != "" || *public != "" {
		return fmt.Errorf("离线导入需要 --import-manifest")
	}
	data, err := readArtifact(*binary)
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
	if *kernels != "" {
		m.Kernels = strings.Split(*kernels, ",")
	}
	if err = validateELF(data, m.Arch); err != nil {
		return err
	}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.Canonical()))
	if err = m.Verify(key.Public().(ed25519.PublicKey), *targetOS, *arch); err != nil {
		return err
	}
	if err = updater.ValidateURL(m.URL); err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(m)
}
