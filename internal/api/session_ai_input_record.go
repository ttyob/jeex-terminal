package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/ttyob/jeex-terminal/internal/store"
	"github.com/ttyob/jeex-terminal/internal/terminal"
	"golang.org/x/crypto/ssh"
)

// Codex TUIs can stay alive across multiple threads. During a thread switch the
// foreground PID remains the same and newer Codex versions often close their
// rollout descriptor between writes, so neither a PID-scoped choice nor an open
// fd can identify the active thread by itself. After writing a prompt, use the
// exact visible user message plus the state DB update time to bind the matching
// thread. This path only runs after a successful terminal write.
const codexRecentRecordCandidatesScript = `import glob,json,os,sqlite3,sys
r=json.loads(sys.argv[1]); files=glob.glob(os.path.join(r['home'],'.codex','state_*.sqlite')); import time
now=int(time.time()); since=now-int(r.get('lookback',20))
if not files:
    print(json.dumps({'items':[],'now':now}));sys.exit(0)
db=max(files,key=os.path.getmtime)
c=sqlite3.connect('file:'+db+'?mode=ro',uri=True,timeout=1.5)
try:
    cols={x[1] for x in c.execute('PRAGMA table_info(threads)')}
    cwd='cwd' if 'cwd' in cols else "''"
    archived='archived' if 'archived' in cols else '0'
    sql='SELECT id,rollout_path,'+cwd+',updated_at FROM threads WHERE '+archived+'=0 AND updated_at>=? ORDER BY updated_at DESC,id DESC LIMIT 24'
    rows=c.execute(sql,(since,)).fetchall()
    items=[{'id':x[0],'path':x[1],'cwd':x[2] or '','updatedAt':int(x[3] or 0)} for x in rows]
    print(json.dumps({'items':items,'now':now}))
finally:
    c.close()
`

type codexRecentRecordCandidate struct {
	ID        string
	Path      string
	CWD       string
	UpdatedAt int64
}

func queryCodexRecentRecordCandidates(ctx context.Context, sshClient *ssh.Client, home string, lookback time.Duration) ([]codexRecentRecordCandidate, time.Time, error) {
	params, _ := json.Marshal(map[string]any{"home": home, "lookback": int64(lookback / time.Second)})
	command := "python3 -c " + shellQuote(codexRecentRecordCandidatesScript) + " " + shellQuote(string(params))
	var payload string
	var payloadMu sync.Mutex
	out, err := runRemoteCommand(ctx, sshClient, command, func(line string) {
		if len(line) <= 256<<10 && json.Valid([]byte(line)) {
			payloadMu.Lock()
			payload = line
			payloadMu.Unlock()
		}
	})
	if err != nil {
		return nil, time.Time{}, err
	}
	payloadMu.Lock()
	if payload != "" {
		out = payload
	}
	payloadMu.Unlock()
	var raw struct {
		Items []struct {
			ID        string `json:"id"`
			Path      string `json:"path"`
			CWD       string `json:"cwd"`
			UpdatedAt int64  `json:"updatedAt"`
		} `json:"items"`
		Now int64 `json:"now"`
	}
	if err = json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return nil, time.Time{}, err
	}
	remoteNow := time.Unix(raw.Now, 0)
	if raw.Now <= 0 {
		remoteNow = time.Now()
	}
	result := make([]codexRecentRecordCandidate, 0, len(raw.Items))
	for _, item := range raw.Items {
		name, parseErr := parseCodexSQLiteResult(`{"path":`+jsonString(item.Path)+`}`, home)
		if parseErr != nil || !transcriptFilenameMatchesID(name, item.ID) {
			continue
		}
		result = append(result, codexRecentRecordCandidate{
			ID: item.ID, Path: name, CWD: item.CWD, UpdatedAt: item.UpdatedAt,
		})
	}
	return result, remoteNow, nil
}

// codexPromptRecordFromCandidates accepts only the transcript whose newest
// visible user row is exactly the prompt just written. File activity alone is
// intentionally insufficient because several Codex threads may be active.
func codexPromptRecordFromCandidates(ctx context.Context, files *sftp.Client, candidates []codexRecentRecordCandidate, text string, since time.Time) (codexRecentRecordCandidate, error) {
	want := strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	if want == "" {
		return codexRecentRecordCandidate{}, errors.New("empty prompt")
	}
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return codexRecentRecordCandidate{}, ctx.Err()
		}
		info, err := files.Stat(candidate.Path)
		if err != nil || info.Size() <= 0 || info.ModTime().Before(since.Add(-5*time.Second)) {
			continue
		}
		tail, err := readAITail(files, candidate.Path, 256<<10)
		if err != nil {
			continue
		}
		messages, _ := parseAITranscript(bytes.NewReader(tail), "codex", 800, 256<<10)
		for index := len(messages) - 1; index >= 0; index-- {
			message := messages[index]
			if !strings.EqualFold(message.Role, "user") {
				continue
			}
			if strings.TrimSpace(strings.ReplaceAll(message.Content, "\r\n", "\n")) != want {
				continue
			}
			if timestamp, parseErr := time.Parse(time.RFC3339Nano, message.Timestamp); parseErr == nil &&
				timestamp.Before(since.Add(-10*time.Second)) {
				continue
			}
			return candidate, nil
		}
	}
	return codexRecentRecordCandidate{}, nil
}

func resolveCodexPromptRecord(ctx context.Context, files *sftp.Client, sshClient *ssh.Client, home, text string) (codexRecentRecordCandidate, error) {
	delays := []time.Duration{0, 120 * time.Millisecond, 260 * time.Millisecond, 500 * time.Millisecond}
	for _, delay := range delays {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return codexRecentRecordCandidate{}, ctx.Err()
			case <-timer.C:
			}
		}
		candidates, remoteNow, err := queryCodexRecentRecordCandidates(ctx, sshClient, home, 20*time.Second)
		if err != nil {
			continue
		}
		if match, matchErr := codexPromptRecordFromCandidates(ctx, files, candidates, text, remoteNow); matchErr == nil && match.Path != "" {
			return match, nil
		}
	}
	return codexRecentRecordCandidate{}, nil
}

// recoverCodexInputRecord repairs a stale PID-scoped choice after a Codex TUI
// switches threads. The returned basename is a transport hint for the client;
// server-side reads still re-resolve the foreground process and use the saved
// exact process key.
func (a *API) recoverCodexInputRecord(parent context.Context, live *terminal.Session, cli, text string) (record, directory string) {
	if cli != "codex" || live == nil {
		return "", ""
	}
	sshClient := live.SSHClient()
	if sshClient == nil {
		return "", ""
	}
	files, err := sftp.NewClient(sshClient)
	if err != nil {
		return "", ""
	}
	defer files.Close()

	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	home, err := files.Getwd()
	if err != nil || home == "" {
		return "", ""
	}
	match, err := resolveCodexPromptRecord(ctx, files, sshClient, home, text)
	if err != nil || match.Path == "" {
		return "", ""
	}

	meta := live.Meta()
	panePID := ""
	if meta.SessionMode != "normal" {
		panePID, err = runRemoteCommand(ctx, sshClient,
			"tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
		if err != nil {
			return "", ""
		}
		panePID = strings.TrimSpace(panePID)
		if panePID == "" {
			return "", ""
		}
	}
	directory = match.CWD
	processDirectory, dirErr := foregroundCLIDirectory(ctx, files, "/proc", panePID, cli)
	if dirErr != nil || processDirectory == "" {
		// The process key is scoped to the OS cwd used by PID inspection. It is
		// deliberately different from a Codex thread's session_meta cwd.
		return "", ""
	}
	process := ""
	_, _ = resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, panePID, cli, processDirectory,
		func(key string) (string, error) {
			process = key
			return "", errAIRecordChoiceAbsent
		}, sshClient)
	if process == "" {
		return "", ""
	}
	if err = a.store.SaveAIRecordChoice(meta.UserID, meta.ID, store.AIRecordChoice{Process: process, Path: match.Path}); err != nil {
		return "", ""
	}
	return path.Base(match.Path), directory
}
