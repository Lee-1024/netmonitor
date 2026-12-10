package collector

import "encoding/binary"

// TCPBytes 保存关闭时内核的 TCP 数据字节累计计数。
type TCPBytes struct {
	Sent     uint64 `json:"sent"`
	Received uint64 `json:"received"`
}

func decodeTCPBytes(header []byte) *TCPBytes {
	if len(header) < 24 || binary.NativeEndian.Uint64(header[16:24]) != 1 {
		return nil
	}
	return &TCPBytes{Sent: binary.NativeEndian.Uint64(header[:8]), Received: binary.NativeEndian.Uint64(header[8:16])}
}
