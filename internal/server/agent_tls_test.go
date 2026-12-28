package server

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"netmonitor/internal/transport"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentCertificateLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := func(n string) string { return filepath.Join(dir, n) }
	write := func(n string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path(n), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	caPub, caKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, caPub, caKey)
	if err != nil {
		t.Fatal(err)
	}
	write("ca", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	issue := func(serial int64) string {
		pub, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		leaf := &x509.Certificate{SerialNumber: big.NewInt(serial), NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
		raw, err := x509.CreateCertificate(rand.Reader, leaf, ca, pub, caKey)
		if err != nil {
			t.Fatal(err)
		}
		pk, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		write("client", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw}))
		write("key", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk}))
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	old := issue(2)
	bind := func(pin string) { write("pins", []byte(fmt.Sprintf(`{"a":["%s"]}`, pin))) }
	bind(old)
	trust, err := LoadAgentTrust(path("ca"), path("pins"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := OpenPlatform(PlatformOptions{DBPath: path("test.db"), AdminToken: "admin", AgentTokens: map[string]string{"a": "one", "b": "two"}, AgentTrust: trust}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	srv := httptest.NewUnstartedServer(p.Handler())
	srv.TLS = trust.TLSConfig()
	srv.StartTLS()
	defer srv.Close()
	tr, err := transport.AgentTransport(path("client"), path("key"))
	if err != nil {
		t.Fatal(err)
	}
	tr.(*http.Transport).TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	client := &http.Client{Transport: tr, Timeout: 5 * time.Second}
	check := func(c *http.Client, token string, want int) {
		t.Helper()
		req, err := http.NewRequest("POST", srv.URL+"/api/v1/agent/heartbeat", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		io.Copy(io.Discard, res.Body)
		if res.StatusCode != want {
			t.Fatalf("got %d want %d", res.StatusCode, want)
		}
	}
	check(srv.Client(), "one", 403)
	check(client, "one", 200)
	check(client, "two", 403)
	write("pins", []byte("{}"))
	check(client, "one", 403)
	newPin := issue(3)
	bind(newPin)
	check(client, "one", 200)
	write("pins", []byte("invalid"))
	check(client, "one", 403)
	write("pins", []byte(fmt.Sprintf(`{"a":["%s"],"b":["%s"]}`, old, old)))
	if _, err := LoadAgentTrust(path("ca"), path("pins")); err == nil {
		t.Fatal("duplicate binding")
	}
}
