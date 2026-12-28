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
