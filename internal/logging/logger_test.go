package logging

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestJSONLogLevelAndContext(t *testing.T) {
	var out bytes.Buffer
	logger, err := New(&out, "info", "agent")
	if err != nil {
		t.Fatal(err)
	}
	logger.Debug("不应输出")
	logger.Info("启动完成", "host_id", "host-1")
	var entry map[string]any
	if err := json.Unmarshal(out.Bytes(), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["component"] != "agent" || entry["host_id"] != "host-1" || entry["msg"] != "启动完成" {
		t.Fatalf("日志上下文缺失：%v", entry)
	}
	if _, err := New(&out, "invalid", "agent"); err == nil {
		t.Fatal("非法日志级别应报错")
	}
}
