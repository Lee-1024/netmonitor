package updater

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys.pem")
	makeKey := func() ([]byte, ed25519.PrivateKey) {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		der, err := x509.MarshalPKIXPublicKey(pub)
		if err != nil {
			t.Fatal(err)
		}
		return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), priv
	}
	old, priv := makeKey()
	next, newPriv := makeKey()
	write := func(data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := Manifest{Version: "v1", OS: "linux", Arch: "amd64", SHA256: strings.Repeat("a", 64)}
	sign := func(key ed25519.PrivateKey) {
		m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, m.Canonical()))
	}
	check := func(want bool) {
		t.Helper()
		if err := m.VerifyTrusted(path); (err == nil) != want {
			t.Fatalf("want %t got %v", want, err)
		}
	}
	write(old)
	sign(priv)
	check(true)
	write(append(old, next...))
	check(true)
	write(next)
	check(false)
	m.Kernels = []string{"5.4.0-216-generic", "6.8.0-1"}
	sign(newPriv)
	check(true)
	if !m.Compatible("linux", "amd64", "5.4.0-216-generic") || m.Compatible("linux", "amd64", "") || m.Compatible("linux", "amd64", "5.4.0-217-generic") || m.Compatible("linux", "arm64", "6.8.0-1") {
		t.Fatal("kernel/arch mismatch")
	}
	m.Kernels[0] = "5.4.0-217-generic"
	check(false)
	m.Kernels = nil
	check(false)
	sign(newPriv)
	for _, bad := range [][]byte{nil, append(next, []byte("broken")...), append([]byte("-----BEGIN PUBLIC KEY-----\n"), next...)} {
		write(bad)
		check(false)
	}
}
