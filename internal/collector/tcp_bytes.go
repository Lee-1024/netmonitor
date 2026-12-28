package collector

import "encoding/binary"

// TCPBytes 保存关闭时内核的 TCP 数据字节累计计数。
type TCPBytes struct {
	RetransmittedSegments *uint32 `json:"retransmitted_segments,omitempty"`
	Sent                  uint64  `json:"sent"`
	Received              uint64  `json:"received"`
}

func decodeTCPBytes(header []byte) *TCPBytes {
	if len(header) < 24 {
		return nil
	}
	flags := binary.NativeEndian.Uint32(header[16:20])
	if flags != 1 && flags != 3 {
		return nil
	}
	out := &TCPBytes{Sent: binary.NativeEndian.Uint64(header[:8]), Received: binary.NativeEndian.Uint64(header[8:16])}
	if flags == 3 {
		n := binary.NativeEndian.Uint32(header[20:24])
		out.RetransmittedSegments = &n
	}
	return out
}
