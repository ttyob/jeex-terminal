package api

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func writeCodexPromptFixture(t *testing.T, home, id, cwd, prompt string, modified time.Time) string {
	t.Helper()
	name := filepath.Join(home, ".codex", "sessions", "2026/12/19", "rollout-2026-12-19-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := modified.UTC().Format(time.RFC3339Nano)
	content := transcriptRecordJSON(t, map[string]any{
		"type": "session_meta", "timestamp": stamp,
		"payload": map[string]any{"id": id, "cwd": cwd},
	}) + "\n" + transcriptRecordJSON(t, codexUserTranscriptRecord(stamp, "message-"+id, "turn-"+id, prompt)) + "\n"
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, modified, modified); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestCodexPromptRecordCorrelationUsesExactRecentUserMessage(t *testing.T) {
	client, home := transcriptTestClient(t)
	now := time.Now()
	wrong := writeCodexPromptFixture(t, home, "wrong", "/project/other", "不要串到其它目录", now)
	right := writeCodexPromptFixture(t, home, "right", "/project/current", "实例终端已经消息发出去了", now)
	old := writeCodexPromptFixture(t, home, "old", "/project/old", "重复消息", now.Add(-2*time.Minute))
	candidates := []codexRecentRecordCandidate{
		{ID: "wrong", Path: wrong, CWD: "/project/other", UpdatedAt: now.Unix()},
		{ID: "right", Path: right, CWD: "/project/current", UpdatedAt: now.Unix()},
		{ID: "old", Path: old, CWD: "/project/old", UpdatedAt: now.Unix()},
	}
	match, err := codexPromptRecordFromCandidates(context.Background(), client, candidates, "实例终端已经消息发出去了", now)
	if err != nil || match.Path != right || match.CWD != "/project/current" {
		t.Fatalf("matched=%+v err=%v, want %s", match, err, right)
	}
	if match, err = codexPromptRecordFromCandidates(context.Background(), client, candidates, "重复消息", now); err != nil || match.Path != "" {
		t.Fatalf("old repeated prompt was accepted: %+v %v", match, err)
	}
}

func TestCodexRecordChoiceAllowsThreadCWDThatDiffersFromProcessCWD(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := writeCodexPromptFixture(t, home, "thread", "/project/current", "你好", time.Now())
	if !codexRecordChoicePathValid(client, home, name) {
		t.Fatal("valid cross-cwd Codex thread was rejected")
	}
	if codexRecordChoicePathValid(client, home, filepath.Join(home, "outside.jsonl")) {
		t.Fatal("record outside ~/.codex/sessions was accepted")
	}
}

func TestRecentCodexCandidateScriptFindsCrossCWDActiveThread(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexDir, "sessions/2026/12/19"), 0o700); err != nil {
		t.Fatal(err)
	}
	rollout := filepath.Join(codexDir, "sessions/2026/12/19/rollout-2026-12-19-01a279a0-1c5d-7d93-8dd1-615363f75774.jsonl")
	setup := `import os,sqlite3,sys,time
c=sqlite3.connect(os.path.join(sys.argv[1],'state_5.sqlite'))
c.execute('CREATE TABLE threads (id TEXT PRIMARY KEY,rollout_path TEXT,created_at INTEGER,updated_at INTEGER,cwd TEXT,archived INTEGER DEFAULT 0)')
c.execute("INSERT INTO threads VALUES ('01a279a0-1c5d-7d93-8dd1-615363f75774', ?, 1000, ?, '/project/current', 0)",(sys.argv[2],int(time.time())))
c.commit()
c.close()
`
	if out, err := exec.Command("python3", "-c", setup, codexDir, rollout).CombinedOutput(); err != nil {
		t.Fatalf("seed state db: %v: %s", err, out)
	}
	params, _ := json.Marshal(map[string]any{"home": home, "lookback": 600})
	out, err := exec.Command("python3", "-c", codexRecentRecordCandidatesScript, string(params)).CombinedOutput()
	if err != nil {
		t.Fatalf("candidate script: %v: %s", err, out)
	}
	var page struct {
		Items []struct {
			ID  string `json:"id"`
			CWD string `json:"cwd"`
		} `json:"items"`
	}
	if err = json.Unmarshal(out, &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].CWD != "/project/current" {
		t.Fatalf("unexpected candidates: %s", out)
	}
}
