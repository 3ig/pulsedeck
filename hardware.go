package main

// What the machine is made of: shown as a caption on the dashboard's CPU,
// memory and GPU cards. Detected once at start-up.

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
)

// Hardware is sent to clients in the hello message. Empty fields are omitted:
// a client shows only what it is given.
type Hardware struct {
	CPU    string   `json:"cpu,omitempty"`
	Memory string   `json:"memory,omitempty"`
	GPUs   []string `json:"gpus,omitempty"`
}

// memoryModules is what a platform knows about the installed memory. Zero
// values mean "unknown".
type memoryModules struct {
	Bytes    uint64 // total installed
	Type     string // DDR4, LPDDR5...
	SpeedMHz int    // configured speed
}

var (
	reCPUNoise = regexp.MustCompile(`(?i)\((r|tm|c)\)|\bcpu\b|\bprocessor\b|\b\d+-core\b|@.*$|\bwith radeon.*$`)
	reSpaces   = regexp.MustCompile(`\s+`)
)

// cleanCPUName trims the marketing padding vendors put in the model string:
// "Intel(R) Core(TM) i7-9700K CPU @ 3.60GHz" becomes "Intel Core i7-9700K".
func cleanCPUName(name string) string {
	return strings.TrimSpace(reSpaces.ReplaceAllString(reCPUNoise.ReplaceAllString(name, " "), " "))
}

func cleanGPUName(name string) string {
	name = strings.TrimSpace(name)
	for _, prefix := range []string{"NVIDIA ", "Advanced Micro Devices, Inc. ", "AMD "} {
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix)+3 {
			return strings.TrimPrefix(name, prefix)
		}
	}
	return name
}

// formatMemory renders "32 GB DDR4 · 3600 MHz", leaving out what is unknown.
func formatMemory(m memoryModules) string {
	var parts []string
	if m.Bytes > 0 {
		gb := float64(m.Bytes) / (1 << 30)
		if gb >= 10 || gb == float64(int(gb)) {
			parts = append(parts, fmt.Sprintf("%.0f GB", gb))
		} else {
			parts = append(parts, fmt.Sprintf("%.1f GB", gb))
		}
	}
	if m.Type != "" && !strings.EqualFold(m.Type, "unknown") {
		parts = append(parts, m.Type)
	}
	text := strings.Join(parts, " ")
	if m.SpeedMHz > 0 {
		if text != "" {
			text += " · "
		}
		text += fmt.Sprintf("%d MHz", m.SpeedMHz)
	}
	return text
}

func detectHardware() Hardware {
	var hw Hardware
	if info, err := cpu.Info(); err == nil && len(info) > 0 {
		hw.CPU = cleanCPUName(info[0].ModelName)
	}
	modules := platformMemory()
	if modules.Bytes == 0 {
		if vm, err := mem.VirtualMemory(); err == nil {
			// Installed memory comes in whole gigabytes; the OS reports a
			// little less than that.
			modules.Bytes = (vm.Total + (1<<30 - 1)) >> 30 << 30
		}
	}
	hw.Memory = formatMemory(modules)
	for _, g := range readGPUs() {
		hw.GPUs = append(hw.GPUs, platformGPUDetail(cleanGPUName(g.name), hw.CPU))
	}
	return hw
}
