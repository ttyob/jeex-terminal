package agent

import (
	"strings"
	"testing"
)

func TestWindowsSnapshotParser(t *testing.T) {
	value, err := parseSnapshot("hostname\tWIN-01\nsystem\tWindows\narch\tAMD64\nkernel\t10.0.26100\nuptime\t3600\nload\t0.12\t0.12\t0.12\nmemory\t8388608\t4194304\ndisk\t104857600\t52428800\t52428800\n")
	if err != nil {
		t.Fatal(err)
	}
	if value.System.Hostname != "WIN-01" || value.System.OS != "windows" || value.System.Arch != "amd64" {
		t.Fatalf("unexpected Windows system info: %#v", value.System)
	}
	if value.Memory.UsedBytes != 4096*1024*1024 || value.Disks[0].UsedPercent != 50 {
		t.Fatalf("unexpected Windows resource values: memory=%#v disks=%#v", value.Memory, value.Disks)
	}
}

func TestWindowsDockerLoginCommand(t *testing.T) {
	command := dockerLoginCommandWindows("registry.example.com:5000", "user'name")
	if want := "docker login 'registry.example.com:5000' --username 'user''name' --password-stdin"; command != want {
		t.Fatalf("unexpected Windows Docker login command: %q", command)
	}
}

func TestWindowsHostDetectionByPlatform(t *testing.T) {
	if !isWindowsSSHHost(nil, "windows") {
		t.Fatal("Windows platform must select the Windows command path")
	}
}

func TestWindowsProbeAndScriptsUsePowerShell(t *testing.T) {
	for name, script := range map[string]string{
		"probe": windowsProbeScript, "snapshot": windowsSnapshotScript, "processes": windowsProcessesScript,
	} {
		command := powerShellCommand(script)
		if !strings.HasPrefix(command, "powershell.exe ") || !strings.Contains(command, "-EncodedCommand ") {
			t.Fatalf("%s did not use encoded PowerShell: %q", name, command)
		}
	}
}

func TestConnectionWrapsWindowsCommands(t *testing.T) {
	command := (&connection{os: "windows"}).command("Get-Process | Select-Object -First 1")
	if !strings.HasPrefix(command, "powershell.exe ") || !strings.Contains(command, "-EncodedCommand ") {
		t.Fatalf("Windows connection did not wrap the command: %q", command)
	}
	if plain := (&connection{os: "linux"}).command("ps aux"); plain != "ps aux" {
		t.Fatalf("Linux command was unexpectedly wrapped: %q", plain)
	}
}
