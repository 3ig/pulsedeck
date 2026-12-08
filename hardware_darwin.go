package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// platformMemory asks System Information for the memory type. Apple silicon
// reports no speed: the memory is part of the chip package.
func platformMemory() memoryModules {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "system_profiler", "SPMemoryDataType", "-json").Output()
	if err != nil {
		return memoryModules{}
	}
	var doc struct {
		Items []map[string]any `json:"SPMemoryDataType"`
	}
	if json.Unmarshal(out, &doc) != nil {
		return memoryModules{}
	}
	var m memoryModules
	var walk func(items []map[string]any)
	walk = func(items []map[string]any) {
		for _, it := range items {
			if t, _ := it["dimm_type"].(string); t != "" && m.Type == "" && !strings.EqualFold(t, "empty") {
				m.Type = t
			}
			if s, _ := it["dimm_speed"].(string); m.SpeedMHz == 0 { // "2667 MHz" on Intel Macs
				if n, err := strconv.Atoi(strings.Fields(s + " 0")[0]); err == nil {
					m.SpeedMHz = n
				}
			}
			if sub, ok := it["_items"].([]any); ok {
				var next []map[string]any
				for _, s := range sub {
					if mm, ok := s.(map[string]any); ok {
						next = append(next, mm)
					}
				}
				walk(next)
			}
		}
	}
	walk(doc.Items)
	return m
}

var reGPUCores = regexp.MustCompile(`"gpu-core-count" = (\d+)`)

// platformGPUDetail: on Apple silicon the GPU carries the chip's own name, so
// saying "Apple M4 Pro" again under the GPU card adds nothing. Its core count
// does.
func platformGPUDetail(gpu, cpuName string) string {
	if gpu != cpuName {
		return gpu
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ioreg", "-r", "-d", "1", "-w", "0", "-c", "IOAccelerator").Output()
	if err != nil {
		return gpu
	}
	if m := reGPUCores.FindSubmatch(out); m != nil {
		return string(m[1]) + "-core GPU"
	}
	return gpu
}
