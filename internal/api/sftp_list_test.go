package api

import (
	"os"
	"testing"
	"time"
)

type sftpListTestInfo struct {
	name    string
	size    int64
	mode    os.FileMode
	modTime time.Time
	dir     bool
}

func (i sftpListTestInfo) Name() string       { return i.name }
func (i sftpListTestInfo) Size() int64        { return i.size }
func (i sftpListTestInfo) Mode() os.FileMode  { return i.mode }
func (i sftpListTestInfo) ModTime() time.Time { return i.modTime }
func (i sftpListTestInfo) IsDir() bool        { return i.dir }
func (i sftpListTestInfo) Sys() any           { return nil }

func TestRequestedSFTPListLimit(t *testing.T) {
	if got := requestedSFTPListLimit(""); got != defaultSFTPListLimit {
		t.Fatalf("default limit = %d", got)
	}
	if got := requestedSFTPListLimit("250"); got != 250 {
		t.Fatalf("requested limit = %d", got)
	}
	if got := requestedSFTPListLimit("999999"); got != maxSFTPListLimit {
		t.Fatalf("maximum limit = %d", got)
	}
	for _, value := range []string{"-1", "zero", "0"} {
		if got := requestedSFTPListLimit(value); got != defaultSFTPListLimit {
			t.Fatalf("invalid limit %q = %d", value, got)
		}
	}
}

func TestBuildSFTPListEntriesLimitsAndFiltersDirectories(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	entries := []os.FileInfo{
		sftpListTestInfo{name: "src", mode: os.ModeDir | 0o755, modTime: now, dir: true},
		sftpListTestInfo{name: "a.txt", size: 10, mode: 0o644, modTime: now},
		sftpListTestInfo{name: "docs", mode: os.ModeDir | 0o755, modTime: now, dir: true},
		sftpListTestInfo{name: "link", mode: os.ModeSymlink | 0o777, modTime: now},
	}
	out, total := buildSFTPListEntries("/project", entries, 2, false)
	if total != 4 || len(out) != 2 || out[0]["name"] != "src" || out[1]["name"] != "a.txt" {
		t.Fatalf("limited entries total=%d out=%#v", total, out)
	}
	directories, total := buildSFTPListEntries("/project", entries, 10, true)
	if total != 2 || len(directories) != 2 || directories[0]["name"] != "src" || directories[1]["name"] != "docs" {
		t.Fatalf("directory entries total=%d out=%#v", total, directories)
	}
	if out[0]["path"] != "/project/src" || out[0]["directory"] != true {
		t.Fatalf("unexpected path metadata: %#v", out[0])
	}
}
