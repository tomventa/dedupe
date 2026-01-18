package utils

import "syscall"

// Detect total system memory in bytes
func GetTotalSystemMemory() (uint64, error) {
	var stat syscall.Sysinfo_t
	err := syscall.Sysinfo(&stat)
	if err != nil {
		return 0, err
	}
	return stat.Totalram * uint64(stat.Unit), nil
}
