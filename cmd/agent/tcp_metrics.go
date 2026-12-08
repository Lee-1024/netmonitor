package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

var tcpRateFields = map[string]string{
	"RetransSegs":  "retransmits_per_second",
	"AttemptFails": "attempt_failures_per_second",
	"EstabResets":  "established_resets_per_second",
}

func readTCPMetrics(reader io.Reader) (map[string]uint64, error) {
	scanner := bufio.NewScanner(reader)
	var header []string
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 || fields[0] != "Tcp:" {
			continue
		}
		if header == nil {
			header = fields
			continue
		}
		if len(fields) != len(header) {
			return nil, fmt.Errorf("TCP 计数列数与标题不一致")
		}
		metrics := make(map[string]uint64)
		for index, field := range header {
			if _, ok := tcpRateFields[field]; !ok && field != "CurrEstab" {
				continue
			}
			value, err := strconv.ParseUint(fields[index], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("解析 TCP 计数 %s: %w", field, err)
			}
			metrics[field] = value
		}
		return metrics, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("缺少 TCP 计数")
}

type tcpSampler struct {
	previous map[string]uint64
	at       time.Time
}

func (sampler *tcpSampler) sample() (map[string]float64, error) {
	file, err := os.Open("/proc/net/snmp")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := readTCPMetrics(file)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	result := make(map[string]float64)
	if count, ok := current["CurrEstab"]; ok {
		result["established_sockets"] = float64(count)
	}
	seconds := now.Sub(sampler.at).Seconds()
	for field, rate := range tcpRateFields {
		previous, sampled := sampler.previous[field]
		count, available := current[field]
		if sampled && available && count >= previous && seconds > 0 {
			result[rate] = float64(count-previous) / seconds
		}
	}
	sampler.previous, sampler.at = current, now
	return result, nil
}
