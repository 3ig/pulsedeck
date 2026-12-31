package main

// Proxmox VE: on a Proxmox host the server lists the virtual machines and
// containers with their state, CPU and memory, for the "Proxmox guests"
// widget. The data comes from pvesh, Proxmox's own command-line view of its
// API, so no API token is needed. pvesh reads the cluster's configuration,
// which only root may do, so the server has to run as root on the host.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"sort"
	"time"
)

type pveGuest struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`   // "vm" or "ct"
	Status string  `json:"status"` // running, stopped, paused...
	Node   string  `json:"node,omitempty"`
	CPU    float64 `json:"cpu"`    // % of the guest's own cores
	Mem    float64 `json:"mem"`    // bytes in use
	MaxMem float64 `json:"maxmem"` // bytes assigned
	Uptime float64 `json:"uptime"` // seconds
}

// pveResource is one entry of `pvesh get /cluster/resources --type vm`.
type pveResource struct {
	VMID     int     `json:"vmid"`
	Name     string  `json:"name"`
	Type     string  `json:"type"` // qemu or lxc
	Status   string  `json:"status"`
	Node     string  `json:"node"`
	CPU      float64 `json:"cpu"` // fraction of maxcpu
	Mem      float64 `json:"mem"`
	MaxMem   float64 `json:"maxmem"`
	Uptime   float64 `json:"uptime"`
	Template int     `json:"template"`
}

const pveInterval = 5 * time.Second

func pveAvailable() bool {
	if _, err := os.Stat("/etc/pve"); err != nil {
		return false
	}
	_, err := exec.LookPath("pvesh")
	return err == nil
}

func readPVE() ([]pveGuest, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	out, err := quiet(exec.CommandContext(ctx, "pvesh", "get", "/cluster/resources", "--type", "vm", "--output-format", "json")).Output()
	if err != nil {
		return nil, err
	}
	return parsePVE(out)
}

// parsePVE turns pvesh output into widget rows: templates left out, running
// guests first, then by ID so the list does not jump around.
func parsePVE(data []byte) ([]pveGuest, error) {
	var res []pveResource
	if err := json.Unmarshal(data, &res); err != nil {
		return nil, err
	}
	guests := make([]pveGuest, 0, len(res))
	for _, r := range res {
		if r.Template == 1 {
			continue
		}
		g := pveGuest{ID: r.VMID, Name: r.Name, Type: "vm", Status: r.Status, Node: r.Node,
			CPU: round(r.CPU*100, 1), Mem: r.Mem, MaxMem: r.MaxMem, Uptime: r.Uptime}
		if r.Type == "lxc" {
			g.Type = "ct"
		}
		if g.Status != "running" {
			g.CPU, g.Mem, g.Uptime = 0, 0, 0
		}
		guests = append(guests, g)
	}
	sort.SliceStable(guests, func(i, j int) bool {
		ri, rj := guests[i].Status == "running", guests[j].Status == "running"
		if ri != rj {
			return ri
		}
		return guests[i].ID < guests[j].ID
	})
	return guests, nil
}

func pveSummary(guests []pveGuest) map[string]any {
	running := 0
	for _, g := range guests {
		if g.Status == "running" {
			running++
		}
	}
	return map[string]any{"pve.guests": guests, "pve.running": float64(running), "pve.total": float64(len(guests))}
}

func (c *Collector) pveLoop() {
	for {
		time.Sleep(pveInterval)
		if guests, err := readPVE(); err == nil {
			c.setSlow(pveSummary(guests))
		}
	}
}
