package server

import (
	"fmt"
	"net/http"
	"time"
)

func (p *Platform) live(w http.ResponseWriter, r *http.Request) {
	p.streamStatus(w, r, 5*time.Second)
}

// 仅发送刷新信号。重连时立即同步当前数据，无需保存或重放敏感的历史状态。
func (p *Platform) streamStatus(w http.ResponseWriter, r *http.Request, interval time.Duration) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	ctrl := http.NewResponseController(w)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var last uint64
	var syncAt time.Time
	for {
		if p.opts.Accounts {
			user := p.sessionUser(r)
			if !allowedConsole(p.role(r, user), r) {
				return
			}
		}
		now := time.Now()
		revision := p.hostRevision.Load()
		frame := ": heartbeat\n\n"
		if revision != last || now.Sub(syncAt) >= 30*time.Second {
			frame = fmt.Sprintf("data: %d\n\n", revision)
			last, syncAt = revision, now
		}
		if err := ctrl.SetWriteDeadline(now.Add(10 * time.Second)); err != nil {
			return
		}
		if _, err := fmt.Fprint(w, frame); err != nil {
			return
		}
		if ctrl.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
