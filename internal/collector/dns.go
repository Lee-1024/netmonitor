package collector

import (
	"fmt"
	"net/netip"

	"golang.org/x/net/dns/dnsmessage"
)

type DNSQuestion struct {
	Name  string `json:"name"`
	Type  uint16 `json:"type"`
	Class uint16 `json:"class"`
}

type DNSAnswer struct {
	Name  string `json:"name"`
	Type  uint16 `json:"type"`
	Value string `json:"value"`
	TTL   uint32 `json:"ttl"`
}

type DNSMessage struct {
	ID        uint16        `json:"id"`
	Response  bool          `json:"response"`
	Truncated bool          `json:"truncated"`
	RCode     uint16        `json:"rcode"`
	Questions []DNSQuestion `json:"questions"`
	Answers   []DNSAnswer   `json:"answers"`
}

// DecodeDNS 解析完整的 DNS 消息。只提取可用于域名关联的 IN 类应答。
func DecodeDNS(wire []byte) (DNSMessage, error) {
	var message dnsmessage.Message
	if len(wire) > 65535 {
		return DNSMessage{}, fmt.Errorf("DNS 消息超过协议长度上限")
	}
	if err := message.Unpack(wire); err != nil {
		return DNSMessage{}, fmt.Errorf("解析 DNS 消息: %w", err)
	}
	result := DNSMessage{
		ID: message.ID, Response: message.Response, Truncated: message.Truncated,
		RCode: uint16(message.RCode), Questions: []DNSQuestion{}, Answers: []DNSAnswer{},
	}
	for _, extra := range message.Additionals {
		if extra.Header.Type == dnsmessage.TypeOPT {
			result.RCode |= uint16(extra.Header.TTL>>24) << 4
			break
		}
	}
	for _, question := range message.Questions {
		result.Questions = append(result.Questions, DNSQuestion{
			Name: question.Name.String(), Type: uint16(question.Type), Class: uint16(question.Class),
		})
	}
	for _, answer := range message.Answers {
		if answer.Header.Class != dnsmessage.ClassINET {
			continue
		}
		var value string
		switch body := answer.Body.(type) {
		case *dnsmessage.AResource:
			value = netip.AddrFrom4(body.A).String()
		case *dnsmessage.AAAAResource:
			value = netip.AddrFrom16(body.AAAA).String()
		case *dnsmessage.CNAMEResource:
			value = body.CNAME.String()
		default:
			continue
		}
		result.Answers = append(result.Answers, DNSAnswer{
			Name: answer.Header.Name.String(), Type: uint16(answer.Header.Type), Value: value, TTL: answer.Header.TTL,
		})
	}
	return result, nil
}
