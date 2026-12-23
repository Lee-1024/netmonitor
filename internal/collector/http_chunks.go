package collector

import (
	"bytes"
	"strconv"
)

// 只缓存未结束的长度行或尾字段行，正文按字节数跳过。
type chunkCursor struct {
	line         []byte
	left         uint64
	separator    int
	trailers     bool
	trailerBytes int
}

// 返回尚未消费的下一请求、正文是否结束、分帧是否有效。
func (c *chunkCursor) consume(data []byte) ([]byte, bool, bool) {
	for len(data) > 0 {
		if c.left > 0 {
			n := min(c.left, uint64(len(data)))
			data = data[n:]
			c.left -= n
			if c.left == 0 {
				c.separator = 2
			}
			continue
		}
		b := data[0]
		data = data[1:]
		if c.separator > 0 {
			if b != "\r\n"[2-c.separator] {
				return nil, false, false
			}
			c.separator--
			continue
		}
		if c.trailers {
			c.trailerBytes++
		}
		if len(c.line) >= 8192 || c.trailerBytes > 8192 {
			return nil, false, false
		}
		if b != '\n' {
			if len(c.line) > 0 && c.line[len(c.line)-1] == '\r' {
				return nil, false, false
			}
			c.line = append(c.line, b)
			continue
		}
		if len(c.line) == 0 || c.line[len(c.line)-1] != '\r' {
			return nil, false, false
		}
		line := c.line[:len(c.line)-1]
		c.line = c.line[:0]
		if c.trailers {
			if len(line) == 0 {
				return data, true, true
			}
			if bytes.IndexByte(line, ':') <= 0 {
				return nil, false, false
			}
			continue
		}
		size, _, _ := bytes.Cut(line, []byte(";"))
		n, err := strconv.ParseUint(string(bytes.TrimRight(size, " \t")), 16, 64)
		if err != nil {
			return nil, false, false
		}
		c.left = n
		c.trailers = n == 0
	}
	return nil, false, true
}
