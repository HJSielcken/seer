package stream

import (
	"os"
	"strconv"
	"strings"
)

// freeMemory is how much memory seer can still take, on Linux: what the computer
// has left, or its container when that is less.
func freeMemory() (int64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	free, ok := available(string(b))
	if !ok {
		return 0, false
	}
	number := func(path string) (int64, bool) {
		b, err := os.ReadFile(path)
		if err != nil {
			return 0, false
		}
		n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64) // or "max"
		return n, err == nil
	}
	if limit, ok := number("/sys/fs/cgroup/memory.max"); ok {
		if used, ok := number("/sys/fs/cgroup/memory.current"); ok {
			// What it keeps of files goes as soon as something needs the room.
			b, _ := os.ReadFile("/sys/fs/cgroup/memory.stat")
			free = min(free, max(limit-used+files(string(b)), 0))
		}
	}
	return free, true
}

func available(meminfo string) (int64, bool) {
	for line := range strings.Lines(meminfo) {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemAvailable:" {
			n, err := strconv.ParseInt(f[1], 10, 64)
			return n << 10, err == nil
		}
	}
	return 0, false
}

// files is how much of the memory of a container holds files, from memory.stat.
func files(stat string) int64 {
	sum := int64(0)
	for line := range strings.Lines(stat) {
		if f := strings.Fields(line); len(f) == 2 && (f[0] == "inactive_file" || f[0] == "active_file") {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			sum += n
		}
	}
	return sum
}
