// Package hardware detects NVIDIA GPUs and their driver's CUDA support.
package hardware

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

type GPUInfo struct {
	Name           string
	MaxCUDAVersion string // Highest version supported by the driver.
}

// DetectGPU reports the first GPU listed by nvidia-smi and its driver's maximum CUDA version.
func DetectGPU() (GPUInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "nvidia-smi", "-q", "-x").Output()
	if err != nil {
		return GPUInfo{}, fmt.Errorf("query NVIDIA GPU: %w", cmp.Or(ctx.Err(), err))
	}

	var report struct {
		Names          []string `xml:"gpu>product_name"`
		CUDAUMDVersion string   `xml:"cuda_umd_version"`
		CUDAVersion    string   `xml:"cuda_version"` // Older drivers.
	}
	if err := xml.Unmarshal(out, &report); err != nil {
		return GPUInfo{}, fmt.Errorf("parse nvidia-smi output: %w", err)
	}
	if len(report.Names) == 0 || strings.TrimSpace(report.Names[0]) == "" {
		return GPUInfo{}, fmt.Errorf("no NVIDIA GPU detected")
	}

	info := GPUInfo{
		Name:           strings.TrimSpace(report.Names[0]),
		MaxCUDAVersion: strings.TrimSpace(cmp.Or(report.CUDAUMDVersion, report.CUDAVersion)),
	}
	var major, minor uint
	if _, err := fmt.Sscanf(info.MaxCUDAVersion, "%d.%d", &major, &minor); err != nil {
		return info, fmt.Errorf("nvidia-smi reported an invalid CUDA version %q", info.MaxCUDAVersion)
	}
	return info, nil
}
