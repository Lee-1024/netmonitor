package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"netmonitor/internal/updater"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineImport(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	key := write("pub.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	data := make([]byte, 128)
	copy(data, "\x7fELF\x02\x01\x01")
	binary.LittleEndian.PutUint16(data[16:], 2)
	binary.LittleEndian.PutUint16(data[18:], 62)
	binary.LittleEndian.PutUint32(data[20:], 1)
	binary.LittleEndian.PutUint64(data[24:], 4096)
	binary.LittleEndian.PutUint16(data[52:], 64)
	binary.LittleEndian.PutUint64(data[32:], 64)
	binary.LittleEndian.PutUint16(data[54:], 56)
	binary.LittleEndian.PutUint16(data[56:], 1)
	binary.LittleEndian.PutUint32(data[64:], 1)
	binary.LittleEndian.PutUint32(data[68:], 5)
	binary.LittleEndian.PutUint64(data[80:], 4096)
	binary.LittleEndian.PutUint64(data[96:], 128)
	binary.LittleEndian.PutUint64(data[104:], 128)
	if validateELF(data, "arm64") == nil {
		t.Fatal("wrong arch")
	}
	file := write("agent", data)
	m := updater.Manifest{Version: "v2", OS: "linux", Arch: "amd64", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Kernels: []string{"5.4.0-216-generic"}}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.Canonical()))
	raw, _ := json.Marshal(m)
	meta := write("m.json", raw)
	repo := filepath.Join(dir, "repo")
	load := func() (updater.Manifest, error) {
		return importOffline(meta, file, key, repo, "https://example.test/artifacts")
	}
	for range 2 {
		got, err := load()
		if err != nil || !strings.HasSuffix(got.URL, "/artifacts/agent-"+m.SHA256) || got.VerifyTrusted(key) != nil {
			t.Fatal(got, err)
		}
	}
	write("agent", []byte("bad"))
	if _, err = load(); err == nil {
		t.Fatal("tampered binary")
	}
	write("agent", data)
	write("repo/agent-"+m.SHA256, []byte("existing"))
	if _, err = load(); err == nil {
		t.Fatal("overwritten artifact")
	}
}
