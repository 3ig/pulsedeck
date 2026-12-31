package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestHwmonFans(t *testing.T) {
	root := t.TempDir()
	for name, value := range map[string]string{
		// Readings on the hwmon entry itself; the parent must not add duplicates.
		"hwmon0/fan1_input":        "900",
		"hwmon0/device/fan1_input": "900",
		// applesmc: readings only on the parent device, label padded with spaces.
		"hwmon1/device/fan1_input": "1801",
		"hwmon1/device/fan1_label": "Exhaust  ",
		"hwmon1/device/fan1_max":   "4800",
		// No fans at all.
		"hwmon2/temp1_input": "42000",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := []fanReading{{Label: "Fan 1", RPM: 900}, {Label: "Exhaust", RPM: 1801, Max: 4800}}
	if got := hwmonFans(root); !reflect.DeepEqual(got, want) {
		t.Errorf("hwmonFans = %+v, want %+v", got, want)
	}
}
