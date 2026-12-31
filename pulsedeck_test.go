package main

import (
	"net/http"
	"net/http/httptest"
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
	data := []byte(`[
	 {"id":"qemu/101","vmid":101,"name":"win11","type":"qemu","status":"stopped","node":"pve","cpu":0,"maxcpu":4,"mem":0,"maxmem":8589934592,"uptime":0},
	 {"id":"lxc/200","vmid":200,"name":"pihole","type":"lxc","status":"running","node":"pve","cpu":0.0234,"maxcpu":1,"mem":104857600,"maxmem":536870912,"uptime":3600},
	 {"id":"qemu/9000","vmid":9000,"name":"tmpl","type":"qemu","status":"stopped","node":"pve","template":1},
	 {"id":"qemu/100","vmid":100,"name":"homeassistant","type":"qemu","status":"running","node":"pve","cpu":0.105,"maxcpu":2,"mem":2147483648,"maxmem":4294967296,"uptime":86400}
	]`)
	g, err := parsePVE(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(g) != 3 {
		t.Fatalf("want 3 guests (template dropped), got %d", len(g))
	}
	if g[0].ID != 100 || g[1].ID != 200 || g[2].ID != 101 {
		t.Errorf("order = %d %d %d, want running first by id: 100 200 101", g[0].ID, g[1].ID, g[2].ID)
	}
	if g[1].Type != "ct" || g[0].Type != "vm" || g[0].CPU != 10.5 {
		t.Errorf("unexpected rows: %+v", g)
	}
	if s := pveSummary(g); s["pve.running"] != 2.0 || s["pve.total"] != 3.0 {
		t.Errorf("summary = %v", s)
	}
}
