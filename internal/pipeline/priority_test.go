package pipeline

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPriorityReserveAndReplay(t *testing.T) {
	dir := t.TempDir()
	got := make(chan []string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Events []struct{ Kind string } }
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
		}
		var kinds []string
		for _, e := range b.Events {
			kinds = append(kinds, e.Kind)
		}
		got <- kinds
		json.NewEncoder(w).Encode(map[string]int{"accepted": len(kinds)})
	}))
	defer srv.Close()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	opts := Options{ServerURL: srv.URL, AllowInsecure: true, TokenFile: token, SpoolDir: filepath.Join(dir, "queue"), MaxSpoolBytes: 4096}
	c, err := New(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	emit := func(k string) error { return c.Emit(map[string]string{"kind": k, "data": strings.Repeat("a", 120)}) }
	for {
		err = emit("tcp_state")
		if err != nil {
			break
		}
	}
	if !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	if err = emit("connection_summary"); err != nil {
		t.Fatal(err)
	}
	for {
		err = emit("exec")
		if err != nil {
			break
		}
	}
	s := c.QueueStats()
	if !errors.Is(err, ErrCapacity) || s.PriorityDrops != 1 || s.RegularDrops != 1 || s.Bytes > s.Limit {
		t.Fatal(s, err)
	}
	if err = c.Close(); err != nil {
		t.Fatal(err)
	}
	c, err = New(opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.send(t.Context()); err != nil {
		t.Fatal(err)
	}
	kinds := <-got
	if len(kinds) != s.Events || kinds[0] != "connection_summary" || kinds[len(kinds)-1] != "tcp_state" || c.QueueStats().Events != 0 {
		t.Fatal(kinds)
	}
}

func TestStableBucketID(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(token, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := New(Options{ServerURL: "https://example.com", TokenFile: token, SpoolDir: filepath.Join(dir, "queue")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, end := range []string{"2026-01-01T00:00:30Z", "2026-01-01T08:00:30+08:00", "2026-01-01T00:01:00Z"} {
		if err = c.Emit(map[string]string{"kind": "interface_traffic", "from": "2026-01-01T00:00:00Z", "to": end}); err != nil {
			t.Fatal(err)
		}
	}
	files, err := filepath.Glob(filepath.Join(c.opts.SpoolDir, "*.json"))
	if err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	var ids []string
	for _, name := range files {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var batch struct{ Events []struct{ ID string } }
		if err = json.Unmarshal(raw, &batch); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, batch.Events[0].ID)
	}
	if ids[0] != ids[1] || ids[0] == ids[2] {
		t.Fatal(ids)
	}
}
