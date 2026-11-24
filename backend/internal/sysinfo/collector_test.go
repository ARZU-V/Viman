package sysinfo

import (
	"fmt"
	"testing"
)

func TestCollectorCollect(t *testing.T) {
	collector := NewCollector()
	info, err := collector.Collect()
	if err != nil {
		fmt.Printf("Some issues bro we cant run it %s", err)
	}
	if info.Architecture == "" {
		t.Errorf("Expected Architecture, got empty string")
	}
	if info.Hostname == "" {
		t.Errorf("Expected hostname, got empty string")
	}
	if info.OS == "" {
		t.Errorf("Expected OS, got empty string")
	}
	if info.CPUCores <= 0 {
		t.Errorf("Expected CPUcored, but CPUcores are less than 0 : %d", info.CPUCores)
	}
}
