package api

import (
	"net"
	"strings"
	"testing"
)

func TestInteractiveShell(t *testing.T) {
	for _, value := range []string{"bash", "/bin/zsh", "-fish", `C:\\Program Files\\PowerShell\\pwsh.exe`, "cmd.exe"} {
		if !interactiveShell(value) {
			t.Fatalf("interactiveShell(%q)=false", value)
		}
	}
	for _, value := range []string{"vim", "vim /tmp/file", "htop", ""} {
		if interactiveShell(value) {
			t.Fatalf("interactiveShell(%q)=true", value)
		}
	}
}

func TestWindowsSessionAgentScriptFramesPowerShellCommand(t *testing.T) {
	script := windowsSessionAgentScript("Get-Process | Select-Object -First 1", "__BEGIN__", "__END__", "__DONE__")
	for _, value := range []string{"__BEGIN__", "__END__", "__DONE__", "Get-Process", "$LASTEXITCODE"} {
		if !strings.Contains(script, value) {
			t.Fatalf("Windows session script missing %q: %s", value, script)
		}
	}
}

func TestWindowsSSHManagementCommands(t *testing.T) {
	terminate := windowsSSHSessionTerminateCommand(42, "developer")
	if !strings.Contains(terminate, "Stop-Process") || !strings.Contains(terminate, "GetOwner") {
		t.Fatalf("unexpected Windows terminate command: %s", terminate)
	}
	block := windowsSSHAddressFirewallCommand(net.ParseIP("192.0.2.10"), true)
	if !strings.Contains(block, "New-NetFirewallRule") || !strings.Contains(block, "192.0.2.10") {
		t.Fatalf("unexpected Windows firewall block command: %s", block)
	}
}

func TestParseSessionAgentOutput(t *testing.T) {
	value := "prompt\n__BEGIN__\nhello\nworld\n__END__:7\nnew prompt\n"
	output, code, ok := parseSessionAgentOutput(value, "__BEGIN__", "__END__")
	if !ok || code != 7 || output != "hello\nworld" {
		t.Fatalf("output=%q code=%d ok=%v", output, code, ok)
	}
}

func TestParseSessionAgentOutputUsesLatestCompleteMarker(t *testing.T) {
	value := "__BEGIN__\nstale\n__END__:1\n__BEGIN__\nlatest\n__END__:0\n"
	output, code, ok := parseSessionAgentOutput(value, "__BEGIN__", "__END__")
	if !ok || code != 0 || output != "latest" {
		t.Fatalf("output=%q code=%d ok=%v", output, code, ok)
	}
	if _, _, ok := parseSessionAgentOutput("__BEGIN__\nwaiting", "__BEGIN__", "__END__"); ok {
		t.Fatal("partial output must not complete")
	}
}

func TestStripTerminalEscapes(t *testing.T) {
	value := "\x1b[31mred\x1b[0m\r\n\x1b]0;title\x07done\n\x1b[38;5;116mcyan\x1b[39m \x1b[38;2;166;227;161mgreen\x1b[0m"
	if got := stripTerminalEscapes(value); got != "red\ndone\ncyan green" {
		t.Fatalf("stripTerminalEscapes=%q", got)
	}
}

func TestStripTerminalEscapesKeepsLastCarriageReturnPass(t *testing.T) {
	value := "loading 10%\rloading 90%\ncomplete\x1b[0m"
	if got := stripTerminalEscapes(value); got != "loading 90%\ncomplete" {
		t.Fatalf("stripTerminalEscapes=%q", got)
	}
}
