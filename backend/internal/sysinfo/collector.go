package sysinfo

import (
	"fmt"
	"os"
	"runtime"

	s "github.com/ARZU-V/viman/internal/models"
	"github.com/jaypipes/ghw"
	"github.com/shirou/gopsutil/mem"
)

type Collector struct{}

func NewCollector() *Collector {
	return &Collector{}
}

func (c *Collector) Collect() (s.ServerInfo, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return s.ServerInfo{}, err
	}
	ram, err := mem.VirtualMemory()
	if err != nil {
		return s.ServerInfo{}, err
	}

	// GPU info
	var gpuInfo []s.GPUInfo
	gpu, err := ghw.GPU()
	if err != nil {
		fmt.Printf("Warning: failed to collect GPU info: %v\n", err)
	} else if gpu != nil {
		for _, card := range gpu.GraphicsCards {
			var name, vendor string
			var nodeID int

			if card.DeviceInfo != nil {
				if card.DeviceInfo.Product != nil {
					name = card.DeviceInfo.Product.Name
				}
				if card.DeviceInfo.Vendor != nil {
					vendor = card.DeviceInfo.Vendor.Name
				}
			}
			if card.Node != nil {
				nodeID = card.Node.ID
			}

			gpuInfo = append(gpuInfo, s.GPUInfo{Product: name, Vendor: vendor, VRAM: (uint64(nodeID))})
		}
	}
	info := s.ServerInfo{
		OS:           runtime.GOOS,
		Hostname:     hostname,
		Architecture: runtime.GOARCH,
		CPUCores:     runtime.NumCPU(),
		TotalRAM:     ram.Total / 1024 / 1024,
		UsedRAM:      ram.Used / 1024 / 1024,
		GPUs:         gpuInfo,
	}
	fmt.Printf("%s\n", info.OS)
	fmt.Printf("%d\n", info.UsedRAM)
	fmt.Printf("%d\n", info.TotalRAM)
	fmt.Printf("%s\n", info.Architecture)

	for _, card := range info.GPUs {
		fmt.Printf("%s\n", card.Product)

	}
	return info, nil
}
