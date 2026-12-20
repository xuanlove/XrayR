// Package serverstatus generate the server system status
package serverstatus

import (
	"fmt"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/mem"
)

// SystemStatus holds the node system metrics.
// Percent fields are in the 0-100 range; total/used fields are absolute bytes.
type SystemStatus struct {
	CPU       float64
	Mem       float64
	Disk      float64
	Uptime    uint64
	MemTotal  uint64
	MemUsed   uint64
	SwapTotal uint64
	SwapUsed  uint64
	DiskTotal uint64
	DiskUsed  uint64
}

// GetSystemStatus returns the detailed system status. The returned struct is
// always non-nil, even when some metrics could not be read.
func GetSystemStatus() (*SystemStatus, error) {
	status := &SystemStatus{}
	errorString := ""

	cpuPercent, err := cpu.Percent(0, false)
	// Check if cpuPercent is empty
	if len(cpuPercent) > 0 && err == nil {
		status.CPU = cpuPercent[0]
	} else {
		status.CPU = 0
		errorString += fmt.Sprintf("get cpu usage failed: %s ", err)
	}

	memUsage, err := mem.VirtualMemory()
	if err != nil {
		errorString += fmt.Sprintf("get mem usage failed: %s ", err)
	} else {
		status.Mem = memUsage.UsedPercent
		status.MemTotal = memUsage.Total
		status.MemUsed = memUsage.Used
	}

	swapUsage, err := mem.SwapMemory()
	if err != nil {
		errorString += fmt.Sprintf("get swap usage failed: %s ", err)
	} else {
		status.SwapTotal = swapUsage.Total
		status.SwapUsed = swapUsage.Used
	}

	diskUsage, err := disk.Usage("/")
	if err != nil {
		errorString += fmt.Sprintf("get disk usage failed: %s ", err)
	} else {
		status.Disk = diskUsage.UsedPercent
		status.DiskTotal = diskUsage.Total
		status.DiskUsed = diskUsage.Used
	}

	uptime, err := host.Uptime()
	if err != nil {
		errorString += fmt.Sprintf("get uptime failed: %s ", err)
	} else {
		status.Uptime = uptime
	}

	if errorString != "" {
		err = fmt.Errorf("%s", errorString)
	}

	return status, err
}

// GetSystemInfo get the system info of a given periodic
func GetSystemInfo() (Cpu float64, Mem float64, Disk float64, Uptime uint64, err error) {
	status, err := GetSystemStatus()
	return status.CPU, status.Mem, status.Disk, status.Uptime, err
}
