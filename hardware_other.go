//go:build !darwin

package main

func platformGPUDetail(gpu, cpuName string) string { return gpu }
