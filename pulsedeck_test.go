package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"/": "root", "C:": "c", "/Volumes/My Disk": "volumes_my_disk", "Tp0D": "tp0d"} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTempLabelsAndKinds(t *testing.T) {
	if got := tempLabel("k10temp_tctl", 1); got != "CPU tctl" {
		t.Errorf("tempLabel = %q", got)
	}
	if got := tempLabel("nvme_composite", 2); got != "NVMe 2 composite" {
		t.Errorf("tempLabel = %q", got)
	}
	for key, want := range map[string]string{"k10temp_tctl": "cpu", "nvme_composite": "ssd", "amdgpu_edge": "gpu", "acpitz": ""} {
		if got := tempKind(key); got != want {
			t.Errorf("tempKind(%q) = %q, want %q", key, got, want)
		}
	}
}

// Dashboards may connect from the local network; arbitrary websites may not.
func TestOriginAllowed(t *testing.T) {
	cases := map[string]bool{
		"":                         true,
		"http://192.168.1.20:7878": true,
		"http://pulsedeck.app":     true,
		"http://localhost:3000":    true,
		"https://example.com":      false,
		"https://evil.example":     false,
	}
	for origin, want := range cases {
		r := httptest.NewRequest(http.MethodGet, "http://10.0.0.5:7878/ws", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got := originAllowed(r); got != want {
			t.Errorf("originAllowed(%q) = %v, want %v", origin, got, want)
		}
	}
}

// The settings page must answer only to a browser on this computer.
func TestLocalOnly(t *testing.T) {
	ok := localOnly(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	try := func(method, remote, host string, headers map[string]string) int {
		r := httptest.NewRequest(method, "http://"+host+"/api/admin/state", nil)
		r.RemoteAddr, r.Host = remote, host
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		ok(w, r)
		return w.Code
	}
	admin := map[string]string{"X-Pulsedeck-Admin": "1"}
	if c := try("GET", "127.0.0.1:5000", "localhost:7878", nil); c != 200 {
		t.Errorf("local GET = %d", c)
	}
	if c := try("GET", "192.168.1.9:5000", "192.168.1.20:7878", nil); c != 403 {
		t.Errorf("LAN GET = %d, want 403", c)
	}
	if c := try("GET", "127.0.0.1:5000", "evil.example", nil); c != 403 {
		t.Errorf("rebinding GET = %d, want 403", c)
	}
	if c := try("POST", "127.0.0.1:5000", "localhost:7878", nil); c != 403 {
		t.Errorf("POST without header = %d, want 403", c)
	}
	if c := try("POST", "127.0.0.1:5000", "localhost:7878", admin); c != 200 {
		t.Errorf("local POST = %d", c)
	}
	if c := try("POST", "127.0.0.1:5000", "localhost:7878", map[string]string{"X-Pulsedeck-Admin": "1", "Origin": "https://evil.example"}); c != 403 {
		t.Errorf("cross-origin POST = %d, want 403", c)
	}
}

func TestParsePVE(t *testing.T) {
	list := []byte(`{
"version": 12,
"ids": {
"100": { "node": "pve", "type": "qemu", "version": 3 },
"101": { "node": "pve", "type": "qemu", "version": 4 },
"200": { "node": "pve", "type": "lxc", "version": 5 },
"300": { "node": "offline", "type": "lxc", "version": 6 },
"9000": { "node": "pve", "type": "qemu", "version": 7 }}
}
`)
	// The key changed in Proxmox 9, which also appends fields.
	for name, format := range map[string][2]string{"8": {"pve2.3-vm/", ""}, "9": {"pve-vm-9.0/", ":2200000000:0:0:0:0:0:0"}} {
		key, extra := format[0], format[1]
		stats := []byte("pve2-node/pve:86400::1767187200:0.5:8:0.1:0.01:64000000000:32000000000:0:0:0:0:0:0\n" +
			"pve2-storage/pve/local:1767187200:100000:5000\n" +
			key + "101:0:win11:stopped:0:1767187200:4:U:8589934592:U:0:0:U:U:U:U" + extra + "\n" +
			key + "200:3600:pihole:running:0:1767187200:1:0.0234:536870912:104857600:0:0:1:1:1:1" + extra + "\n" +
			key + "9000:0:tmpl:stopped:1:1767187200:2:U:2147483648:U:0:0:U:U:U:U" + extra + "\n" +
			key + "100:86400:homeassistant:running:0:1767187200:2:0.105:4294967296:2147483648:0:0:1:1:1:1" + extra + "\n\x00")
		g, err := parsePVE(list, stats)
		if err != nil {
			t.Fatal(err)
		}
		want := []pveGuest{
			{ID: 100, Name: "homeassistant", Type: "vm", Status: "running", Node: "pve", CPU: 10.5, Mem: 2147483648, MaxMem: 4294967296, Uptime: 86400},
			{ID: 200, Name: "pihole", Type: "ct", Status: "running", Node: "pve", CPU: 2.3, Mem: 104857600, MaxMem: 536870912, Uptime: 3600},
			{ID: 101, Name: "win11", Type: "vm", Status: "stopped", Node: "pve", MaxMem: 8589934592},
			{ID: 300, Type: "ct", Status: "unknown", Node: "offline"},
		}
		if !reflect.DeepEqual(g, want) {
			t.Errorf("Proxmox %s:\n got %+v\nwant %+v", name, g, want)
		}
		if s := pveSummary(g); s["pve.running"] != 2.0 || s["pve.total"] != 4.0 {
			t.Errorf("Proxmox %s: summary = %v", name, s)
		}
	}
}
