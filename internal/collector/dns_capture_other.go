//go:build !linux

package collector

import (
	"context"
	"errors"
)

func WatchDNS(context.Context, func(), func(DNSPacket) error, func(UDPFlow) error) error {
	return errors.New("DNS 实时采集仅支持 Linux")
}
