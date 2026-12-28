package main

import (
	"os"
	"sort"
	"time"

	"netmonitor/internal/collector"
)

type interfaceSampler struct {
	previous map[string]collector.InterfaceCounters
	at       time.Time
}

func (sampler *interfaceSampler) sample() ([]map[string]any, *trafficBucket, error) {
	file, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	current, err := collector.ReadInterfaceCounters(file)
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	names := make([]string, 0, len(current))
	for name := range current {
		names = append(names, name)
	}
	sort.Strings(names)
	rows := make([]map[string]any, 0, len(names))
	for _, name := range names {
		row := map[string]any{"name": name}
		if previous, ok := sampler.previous[name]; ok {
			for key, value := range current[name].Rates(previous, now.Sub(sampler.at).Seconds()) {
				row[key] = value
			}
		}
		rows = append(rows, row)
	}
	bucket := interfaceBucket(sampler.previous, current, sampler.at, now)
	sampler.previous, sampler.at = current, now
	return rows, bucket, nil
}
