package updater

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func TestReleaseVerification(t *testing.T) {
	public, private, _ := ed25519.GenerateKey(rand.Reader)
	sum := sha256.Sum256([]byte("binary"))
	m := Manifest{Version: "0.1.1", OS: "linux", Arch: "amd64", SHA256: hex.EncodeToString(sum[:])}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, m.Canonical()))
	if err := m.Verify(public, "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	if err := m.VerifyBinary([]byte("tampered")); err == nil {
		t.Fatal("必须拒绝篡改包")
	}
	if err := m.Verify(public, "linux", "arm64"); err == nil {
		t.Fatal("必须拒绝错误架构")
	}
	m.Version = "../../escape"
	if err := m.Verify(public, "linux", "amd64"); err == nil {
		t.Fatal("必须拒绝路径穿越")
	}
}
func TestDownloadURL(t *testing.T) {
	for _, bad := range []string{"http://example.com/a", "file:///etc/passwd", "https://user:password@example.com/a"} {
		if ValidateURL(bad) == nil {
			t.Fatalf("应拒绝 %s", bad)
		}
	}
}
