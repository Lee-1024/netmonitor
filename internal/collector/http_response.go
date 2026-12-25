package collector

import (
	"bufio"
	"bytes"
	"net/http"
	"time"
)

type responseHead struct {
	request HTTPPreview
	start   time.Time
	next    uint32
	data    []byte
	offset  int
}

// 请求首段 ACK 给出预期的服务端序号。缺段时放弃关联，避免误用复用连接的下一次响应。
func (h *httpTracker) response(k httpKey, seq uint32, flags byte, data []byte, now time.Time) *HTTPPreview {
	v := h.responses[k]
	if v == nil {
		return nil
	}
	elapsed := now.Sub(v.start)
	if flags&6 != 0 || elapsed < 0 || elapsed >= h.timeout() {
		delete(h.responses, k)
		return nil
	}
	if flags&1 != 0 {
		defer delete(h.responses, k)
	}
	if len(data) == 0 {
		return nil
	}
	if seq != v.next {
		delta := int32(v.next - seq)
		if delta >= int32(len(data)) && int(delta) <= len(v.data) && bytes.Equal(v.data[len(v.data)-int(delta):][:len(data)], data) {
			return nil
		}
		delete(h.responses, k)
		return nil
	}
	limit := h.headerLimit()
	v.next += uint32(len(data))
	v.data = append(v.data, data[:min(len(data), limit-len(v.data))]...)
	for {
		i := bytes.Index(v.data[v.offset:], []byte("\r\n\r\n"))
		if i < 0 {
			if len(v.data) == limit {
				if h.policy != nil {
					h.policy.ResponseHeaderLimitHits.Add(1)
				}
				delete(h.responses, k)
			}
			return nil
		}
		end := v.offset + i + 4
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(v.data[v.offset:end])), &http.Request{Method: v.request.Method})
		if err != nil || resp.ProtoMajor != 1 || resp.ProtoMinor > 1 || resp.StatusCode < 100 || resp.StatusCode > 599 {
			delete(h.responses, k)
			return nil
		}
		if resp.StatusCode < 200 && resp.StatusCode != 101 {
			v.offset = end
			continue
		}
		out := v.request
		out.Kind = "http_response"
		out.ObservedAt = now.UTC()
		out.Status = resp.StatusCode
		ns := elapsed.Nanoseconds()
		out.HeaderDurationNS = &ns
		// 最终响应只消费一次请求 ID，后续正文不能产生第二条状态记录。
		delete(h.responses, k)
		if flags&1 != 0 || resp.StatusCode == 101 {
			delete(h.pending, k)
		}
		return &out
	}
}
