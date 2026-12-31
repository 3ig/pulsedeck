package main

// Proxmox VE: on a Proxmox host the server lists the virtual machines and
// containers with their state, CPU and memory, for the "Proxmox guests"
// widget.
//
// Proxmox's own status daemon (pvestatd) already measures every guest each ten
// seconds and publishes the result in the cluster file system: /etc/pve/.vmlist
// says which guests exist, /etc/pve/.rrd holds their latest readings. Reading
// those two files costs next to nothing and needs no API token, whereas pvesh
// starts a Perl interpreter and loads all of Proxmox on every call. Root and
// the www-data group may read them.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type pveGuest struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	Type   string  `json:"type"`   // "vm" or "ct"
	Status string  `json:"status"` // running, stopped, or unknown when its node is silent
	Node   string  `json:"node,omitempty"`
	CPU    float64 `json:"cpu"`    // % of the guest's own cores
	Mem    float64 `json:"mem"`    // bytes in use
	MaxMem float64 `json:"maxmem"` // bytes assigned
	Uptime float64 `json:"uptime"` // seconds
}

const (
	pveDir      = "/etc/pve"
	pveInterval = 5 * time.Second // pvestatd refreshes every 10 s
)

// Guest lines are keyed "pve2.3-vm/100" up to Proxmox 8, "pve-vm-9.0/100" since 9.
var rePVEGuest = regexp.MustCompile(`^pve(?:2\.3-vm|-vm-[\d.]+)/(\d+)$`)

// Positions in a guest's .rrd line, after the key.
const (
	pveUptime   = 0
	pveName     = 1
	pveStatus   = 2
	pveTemplate = 3
	pveCPU      = 6 // fraction of the guest's cores
	pveMaxMem   = 7
	pveMem      = 8
	pveFields   = 9 // how many fields we need at least
)

func readPVE(dir string) ([]pveGuest, error) {
	list, err := os.ReadFile(filepath.Join(dir, ".vmlist"))
	if err != nil {
		return nil, err
	}
	stats, err := os.ReadFile(filepath.Join(dir, ".rrd"))
	if err != nil {
		return nil, err
	}
	return parsePVE(list, stats)
}

// parsePVE joins the guest list with the latest readings: templates left out,
// running guests first, then by ID so the list does not jump around.
func parsePVE(list, stats []byte) ([]pveGuest, error) {
	var vmlist struct {
		IDs map[string]struct {
			Node string `json:"node"`
			Type string `json:"type"` // qemu or lxc
		} `json:"ids"`
	}
	if err := json.Unmarshal(list, &vmlist); err != nil {
		return nil, err
	}
	readings := map[string][]string{}
	for _, line := range strings.Split(string(stats), "\n") {
		f := strings.Split(line, ":")
		if m := rePVEGuest.FindStringSubmatch(f[0]); m != nil && len(f) > pveFields {
			readings[m[1]] = f[1:]
		}
	}
	num := func(s string) float64 { // "U" means unknown
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0
		}
		return v
	}
	guests := make([]pveGuest, 0, len(vmlist.IDs))
	for vmid, info := range vmlist.IDs {
		id, err := strconv.Atoi(vmid)
		if err != nil {
			continue
		}
		g := pveGuest{ID: id, Type: "vm", Status: "unknown", Node: info.Node}
		if info.Type == "lxc" {
			g.Type = "ct"
		}
		if r := readings[vmid]; r != nil {
			if r[pveTemplate] == "1" {
				continue
			}
			g.Name, g.Status, g.MaxMem = r[pveName], r[pveStatus], num(r[pveMaxMem])
			if g.Status == "running" {
				g.CPU, g.Mem, g.Uptime = round(num(r[pveCPU])*100, 1), num(r[pveMem]), num(r[pveUptime])
			}
		}
		guests = append(guests, g)
	}
	sort.Slice(guests, func(i, j int) bool {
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

// startPVE adds the Proxmox sensors when this is a Proxmox host. At boot the
// server can be up before /etc/pve is mounted, so files that are merely
// missing are waited for; only a refused read gives up.
func (c *Collector) startPVE(add func(id, label, group, unit, kind string, min, max float64)) {
	if _, err := os.Stat(pveDir); err != nil {
		return
	}
	guests, err := readPVE(pveDir)
	if errors.Is(err, fs.ErrPermission) {
		log.Printf("proxmox: %v (run the server as root, or add its user to the www-data group, to list guests)", err)
		return
	}
	add("pve.guests", "Proxmox guests", "Proxmox", "", "list", 0, 0)
	add("pve.running", "Guests running", "Proxmox", "", "value", 0, float64(len(guests)))
	add("pve.total", "Guests", "Proxmox", "", "value", 0, 0)
	if err == nil {
		c.setSlow(pveSummary(guests))
	}
	go func() {
		for {
			time.Sleep(pveInterval)
			if guests, err := readPVE(pveDir); err == nil {
				c.setSlow(pveSummary(guests))
			}
		}
	}()
}
