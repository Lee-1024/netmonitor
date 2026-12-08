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

var udpRateFields = map[string]string{
	"InDatagrams":  "received_per_second",
	"OutDatagrams": "sent_per_second",
	"InErrors":     "receive_errors_per_second",
	"NoPorts":      "no_port_per_second",
	"RcvbufErrors": "receive_buffer_errors_per_second",
	"SndbufErrors": "send_buffer_errors_per_second",
}

func readProtocolCounters(reader io.Reader, protocol string, rateFields map[string]string, gauge string) (map[string]uint64, error) {
	scanner := bufio.NewScanner(reader)
	var header []string
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 || fields[0] != protocol+":" {
			continue
		}
		if header == nil {
			header = fields
			continue
		}
		if len(fields) != len(header) {
			return nil, fmt.Errorf("%s 计数列数与标题不一致", protocol)
		}
		metrics := make(map[string]uint64)
		for index, field := range header {
			if _, ok := rateFields[field]; !ok && field != gauge {
				continue
			}
			value, err := strconv.ParseUint(fields[index], 10, 64)
			if err != nil {
				return nil, fmt.Errorf("解析 %s 计数 %s: %w", protocol, field, err)
			}
			metrics[field] = value
		}
		return metrics, nil
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("缺少 %s 计数", protocol)
}

type protocolSampler struct {
	previous map[string]uint64
	at       time.Time
}

func (sampler *protocolSampler) sample(protocol string, rateFields map[string]string, gauge, gaugeName string) (map[string]float64, error) {
	file, err := os.Open("/proc/net/snmp")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := readProtocolCounters(file, protocol, rateFields, gauge)
	if err != nil {
		return nil, err
	}
	return sampler.rates(current, time.Now(), rateFields, gauge, gaugeName), nil
}

// IPv6 的 SNMP 计数按字段逐行记录，与 IPv4 使用独立采样基线。
func (sampler *protocolSampler) sampleUDP6() (map[string]float64, error) {
	file, err := os.Open("/proc/net/snmp6")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	current, err := readUDP6Counters(file)
	if err != nil {
		return nil, err
	}
	return sampler.rates(current, time.Now(), udpRateFields, "", ""), nil
}

func readUDP6Counters(reader io.Reader) (map[string]uint64, error) {
	current := make(map[string]uint64)
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		field, ok := strings.CutPrefix(fields[0], "Udp6")
		if _, known := udpRateFields[field]; !ok || !known {
			continue
		}
		if len(fields) != 2 {
			return nil, fmt.Errorf("IPv6 UDP 计数 %s 格式无效", field)
		}
		value, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("解析 IPv6 UDP 计数 %s: %w", field, err)
		}
		current[field] = value
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(current) == 0 {
		return nil, fmt.Errorf("缺少 IPv6 UDP 计数")
	}
	return current, nil
}

func (sampler *protocolSampler) rates(current map[string]uint64, now time.Time, rateFields map[string]string, gauge, gaugeName string) map[string]float64 {
	result := make(map[string]float64)
	if count, ok := current[gauge]; ok {
		result[gaugeName] = float64(count)
	}
	seconds := now.Sub(sampler.at).Seconds()
	for field, rate := range rateFields {
		previous, sampled := sampler.previous[field]
		count, available := current[field]
		if sampled && available && count >= previous && seconds > 0 {
			result[rate] = float64(count-previous) / seconds
		}
	}
	sampler.previous, sampler.at = current, now
	return result
}
