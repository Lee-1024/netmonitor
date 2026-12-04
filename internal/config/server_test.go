package config

import "testing"

func TestServerConfig(t *testing.T) {
	cfg, err := ParseServer(nil)
	if err != nil || cfg.Listen != "127.0.0.1:8080" || cfg.LogLevel != "info" {
		t.Fatalf("默认配置错误: %+v %v", cfg, err)
	}
	for _, args := range [][]string{{"--listen", "bad"}, {"--listen", "127.0.0.1:99999"}, {"--log-level", "oops"}, {"unexpected"}} {
		if _, err := ParseServer(args); err == nil {
			t.Fatalf("应拒绝配置 %v", args)
		}
	}
	if _, err := ParseServer([]string{"--listen", "[::1]:9090", "--log-level", "debug"}); err != nil {
		t.Fatal(err)
	}
}
