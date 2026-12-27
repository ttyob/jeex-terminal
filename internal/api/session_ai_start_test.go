package api

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAILaunchToolsRequireMarkedAbsoluteExecutable(t *testing.T) {
	tools := parseAILaunchTools("login banner\nclaude\t/bin/false\n__JEEX_AI_TOOL__claude\t/home/user/.local/bin/claude\n__JEEX_AI_TOOL__codex\tcodex\n__JEEX_AI_TOOL__agy\t/root/.local/bin/agy\n")
	if len(tools) != 3 || !tools[0].Available || tools[1].Available || !tools[2].Available {
		t.Fatalf("unexpected tools: %+v", tools)
	}
}

func TestAILaunchCommandPreservesDirectoryAndArguments(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project 'quoted' $(echo injected)")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stub := filepath.Join(root, "agent 'tool'")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\nprintf '%s\\n' \"$PWD\" \"${IS_SANDBOX:-unset}\" \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ cli, env, flag string }{
		{"claude", "1", "--dangerously-skip-permissions"},
		{"codex", "unset", "--dangerously-bypass-approvals-and-sandbox"},
	} {
		t.Run(test.cli, func(t *testing.T) {
			command, err := aiLaunchCommand(test.cli, stub, dir)
			if err != nil {
				t.Fatal(err)
			}
			run := exec.Command("/bin/sh", "-c", command)
			for _, entry := range os.Environ() {
				if !strings.HasPrefix(entry, "IS_SANDBOX=") {
					run.Env = append(run.Env, entry)
				}
			}
			output, err := run.CombinedOutput()
			lines := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
			expected := []string{dir, test.env}
			if test.cli == "claude" {
				if len(lines) != 5 || lines[2] != "--session-id" {
					t.Fatalf("output=%q error=%v", output, err)
				}
				parsed, parseErr := uuid.Parse(lines[3])
				if parseErr != nil || parsed.String() != lines[3] {
					t.Fatalf("invalid Claude session ID %q: %v", lines[3], parseErr)
				}
				expected = append(expected, lines[2], lines[3], test.flag)
			} else {
				expected = append(expected, test.flag)
			}
			if err != nil || strings.Join(lines, "\n") != strings.Join(expected, "\n") {
				t.Fatalf("output=%q error=%v", output, err)
			}
		})
	}
	command, err := aiLaunchCommand("agy", "/root/.local/bin/agy", dir)
	if err != nil || !strings.Contains(command, "TERM=xterm-256color /root/.local/bin/agy --dangerously-skip-permissions") {
		t.Fatalf("agy command=%q error=%v", command, err)
	}
}

func TestAILaunchCommandRejectsInvalidTargets(t *testing.T) {
	for _, input := range [][3]string{
		{"unknown", "/bin/agent", "/project"},
		{"claude", "/bin/agent", "../project"},
		{"codex", "/bin/agent", "/project\nwhoami"},
		{"codex", "/bin/agent", "/project\tname"},
		{"claude", "/bin/agent\x1b[A", "/project"},
		{"agy", "/other/agy", "/project"},
		{"codex", "codex", "/project"},
	} {
		if _, err := aiLaunchCommand(input[0], input[1], input[2]); err == nil {
			t.Fatalf("accepted invalid input: %q", input)
		}
	}
}
