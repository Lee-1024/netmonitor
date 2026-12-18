package pipeline

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQueueIdentityAndPayloadLimit(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := Options{ServerURL: "https://example.com", HostID: "a", TokenFile: token, SpoolDir: filepath.Join(dir, "queue")}
	c, err := New(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Emit(map[string]string{"kind": "test", "data": strings.Repeat("x", 256*1024)}); err == nil {
		t.Fatal("不可上传的大事件不应进入队列")
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	opts.HostID = "b"
	if c, err := New(opts, nil); err == nil {
		c.Close()
		t.Fatal("不应允许跨主机复用队列")
	}
}

func TestDurableRetry(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	os.WriteFile(token, []byte("secret"), 0600)
	ack := `{"accepted":0}`
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		w.Write([]byte(ack))
	}))
	defer s.Close()
	c, e := New(Options{ServerURL: s.URL, AllowInsecure: true, TokenFile: token, SpoolDir: filepath.Join(dir, "queue")}, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	for _, kind := range []string{"tcp_state", "udp_snapshot"} {
		if e = c.Emit(map[string]string{"kind": kind}); e != nil {
			t.Fatal(e)
		}
	}
	if e = c.send(context.Background()); e == nil {
		t.Fatal("bad acknowledgement accepted")
	}
	files, _ := filepath.Glob(filepath.Join(c.opts.SpoolDir, "*.json"))
	if len(files) != 2 {
		t.Fatal("未确认的批次必须保留")
	}
	before := c.QueueStats()
	if before.Events != 2 || before.Bytes <= 0 || before.Limit < before.Bytes {
		t.Fatal(before)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c, e = New(c.opts, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if got := c.QueueStats(); got != before {
		t.Fatalf("restart: %+v, want %+v", got, before)
	}
	ack = `{"accepted":2}`
	if e = c.send(context.Background()); e != nil {
		t.Fatal(e)
	}
	if got := c.QueueStats(); got.Events != 0 || got.Bytes >= before.Bytes {
		t.Fatal(got)
	}
	if bodies[0] != bodies[1] {
		t.Fatal("retry changed ID or payload")
	}
	var batch struct{ Events []struct{ Kind string } }
	if err := json.Unmarshal([]byte(bodies[0]), &batch); err != nil || len(batch.Events) != 2 || batch.Events[1].Kind != "udp_snapshot" {
		t.Fatalf("TCP 和 UDP 未一起上报: %+v, %v", batch, err)
	}
	files, _ = filepath.Glob(filepath.Join(c.opts.SpoolDir, "*.json"))
	if len(files) != 0 {
		t.Fatal("acked files retained")
	}
}
func TestTokenAndBounds(t *testing.T) {
	dir := t.TempDir()
	o := Options{ServerURL: "https://example.com", TokenFile: filepath.Join(dir, "token"), SpoolDir: filepath.Join(dir, "q"), MaxSpoolBytes: 1}
	if _, e := New(o, nil); e == nil {
		t.Fatal("missing token accepted")
	}
	os.WriteFile(o.TokenFile, nil, 0600)
	if _, e := New(o, nil); e == nil {
		t.Fatal("empty token accepted")
	}
	os.WriteFile(o.TokenFile, []byte("token"), 0600)
	c, e := New(o, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if e = c.Emit("x"); e == nil {
		t.Fatal("capacity ignored")
	}
	if _, e = New(o, nil); e == nil {
		t.Fatal("lock ignored")
	}
}
