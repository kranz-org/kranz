//go:build linux

package runtime

import (
	"os"
	"strconv"
	"testing"
)

func TestResourceProcessLinuxStatFields(t *testing.T) {
	fields := make([]string, 22)
	fields[1], fields[2], fields[19] = "12", "13", "123456"
	fields[11], fields[12], fields[21] = "15", "4", "32"
	process, ok := resourceProcessFromLinuxFields(14, fields, 4096)
	if !ok || process.pid != 14 || process.parent != 12 || process.group != 13 || process.identity != "linux-proc-start:123456" {
		t.Fatalf("unexpected process identity: %+v", process)
	}
	if !process.cpuValid || process.cpuNS != 190_000_000 || !process.rssValid || process.rss != 131_072 {
		t.Fatalf("unexpected resource counters: %+v", process)
	}
	fields[11] = "invalid"
	process, ok = resourceProcessFromLinuxFields(14, fields, 4096)
	if !ok || process.cpuValid || !process.rssValid {
		t.Fatalf("CPU failure should preserve identity and RSS: %+v", process)
	}
}

func TestResourceProcessLinuxSkipsDifferentUID(t *testing.T) {
	otherUID := strconv.Itoa(os.Geteuid() + 1)
	if _, ok := readLinuxResourceProcess(os.Getpid(), otherUID, uint64(os.Getpagesize())); ok {
		t.Fatal("process with a different effective UID was included")
	}
}
