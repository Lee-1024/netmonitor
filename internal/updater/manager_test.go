package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

type fakeService struct {
	checks, restarts int
	fail             bool
}

func (s *fakeService) Invocation(context.Context, string) (string, error) {
	return "test-instance", nil
}
func (s *fakeService) Restart(context.Context) error { s.restarts++; return nil }
func (s *fakeService) Healthy(context.Context, string) error {
	s.checks++
	if s.fail && s.checks == 1 {
		return errors.New("新版本健康检查失败")
	}
	return nil
}

// Linux 验收运行此测试，全部服务操作通过 fakeService 隔离，不操作真实 systemd。
func TestManagerRollbackAndRecovery(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("原子符号链接切换只在 Linux 验证")
	}
	for _, scenario := range []string{"success", "rollback", "remote-unavailable", "expired"} {
		t.Run(scenario, func(t *testing.T) {
			failure := scenario != "success"
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			root := t.TempDir()
			previous := filepath.Join(root, "versions", "bootstrap")
			if err := os.MkdirAll(previous, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(previous, filepath.Join(root, "current")); err != nil {
				t.Fatal(err)
			}
			data := []byte("signed test binary")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(data) }))
			defer srv.Close()
			pub, priv, _ := ed25519.GenerateKey(rand.Reader)
			sum := sha256.Sum256(data)
			item := Manifest{ID: "test-id", Version: "test-next", OS: "linux", Arch: runtime.GOARCH, URL: srv.URL, SHA256: hex.EncodeToString(sum[:])}
			item.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, item.Canonical()))
			service := &fakeService{fail: scenario == "rollback"}
			m := Manager{Dir: root, Key: pub, Service: service, ConfirmRemote: func(context.Context, string, string) error { return nil }, BeforeSwitch: func(context.Context, string) error {
				if scenario == "expired" {
					return errors.New("expired")
				}
				return nil
			}, Query: func(context.Context, string) (Health, error) {
				if scenario == "remote-unavailable" {
					cancel()
					return Health{}, errors.New("offline")
				}
				return Health{Ready: true, Version: item.Version, Invocation: "test-instance"}, nil
			}}
			err := m.Apply(ctx, item)
			if scenario == "expired" {
				if err == nil || service.restarts != 0 {
					t.Fatal("switch was not blocked")
				}
				for _, path := range []string{"transaction.json", "versions/test-next"} {
					if _, err := os.Stat(filepath.Join(root, path)); !os.IsNotExist(err) {
						t.Fatal(path, err)
					}
				}
				return
			}
			if failure && !errors.Is(err, ErrRolledBack) {
				t.Fatalf("应回滚: %v", err)
			}
			if !failure && err != nil {
				t.Fatal(err)
			}
			result, readErr := m.ReadResult()
			if readErr != nil || result == nil || result.ID != item.ID || result.Status != map[bool]string{true: "rolled_back", false: "succeeded"}[failure] {
				t.Fatal("durable outcome", result, readErr)
			}
			current, err := os.Readlink(filepath.Join(root, "current"))
			if err != nil {
				t.Fatal(err)
			}
			if failure && current != previous {
				t.Fatal("未恢复旧链接")
			}
			if !failure && current != filepath.Join(root, "versions", "test-next") {
				t.Fatal("未切换新版本")
			}
			if _, err := os.Stat(filepath.Join(root, "transaction.json")); !os.IsNotExist(err) {
				t.Fatal("事务未清理")
			}
			// 模拟切换期间中断，Recover 必须恢复已知旧版本。
			if err := atomicJSON(filepath.Join(root, "transaction.json"), journal{Previous: previous, Next: current}); err != nil {
				t.Fatal(err)
			}
			if err := m.Recover(context.Background()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRejectOutsideVersionRoot(t *testing.T) {
	m := Manager{Dir: t.TempDir()}
	if err := m.validateTarget(t.TempDir()); err == nil {
		t.Fatal("不应允许目录逃逸")
	}
}
