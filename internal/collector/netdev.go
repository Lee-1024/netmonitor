package collector

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// InterfaceCounters 保存网卡累计计数，字段顺序与速率计算一致。
type InterfaceCounters [8]uint64

// ReadInterfaceCounters 读取 Linux /proc/net/dev。
func ReadInterfaceCounters(reader io.Reader) (map[string]InterfaceCounters, error) {
	result := make(map[string]InterfaceCounters)
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		name, raw, ok := strings.Cut(scanner.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(raw)
		if len(fields) != 16 {
			return nil, fmt.Errorf("网卡 %q 计数列数无效", strings.TrimSpace(name))
		}
		var counters InterfaceCounters
		for index, column := range [...]int{0, 8, 2, 10, 3, 11, 1, 9} {
			value, err := strconv.ParseUint(fields[column], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("网卡 %q 计数无效: %w", strings.TrimSpace(name), err)
			}
			counters[index] = value
		}
		result[strings.TrimSpace(name)] = counters
	}
	return result, scanner.Err()
}

// Rates 返回每秒速率。没有前一份样本或计数回退时省略对应速率。
func (current InterfaceCounters) Rates(previous InterfaceCounters, seconds float64) map[string]float64 {
	result := make(map[string]float64)
	if seconds <= 0 {
		return result
	}
	for index, name := range [...]string{"rx_bytes_per_second", "tx_bytes_per_second", "rx_errors_per_second", "tx_errors_per_second", "rx_drops_per_second", "tx_drops_per_second"} {
		if current[index] >= previous[index] {
			result[name] = float64(current[index]-previous[index]) / seconds
		}
	}
	return result
}
