package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"github.com/ttyob/jeex-terminal/internal/store"
	"golang.org/x/crypto/ssh"
)

var errAIRecordChoiceRequired = errors.New("同目录有多个 Agent 对话，请选择当前终端正在使用的对话")
var errAIRecordChoiceAbsent = errors.New("no manual record choice")

type codexRecordCandidate struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"`
	Path      string `json:"-"`
}

type codexRecordCandidates struct {
	Items    []codexRecordCandidate `json:"items"`
	Next     string                 `json:"next"`
	Process  string                 `json:"process"`
	Selected string                 `json:"selected"`
}

// Parameters are JSON, never shell/SQL fragments. Only the remote read-only
// state DB is queried, and a selected path must still match its JSONL metadata.
const codexRecordCandidatesScript = `import glob,json,os,sqlite3,sys
r=json.loads(sys.argv[1]); files=glob.glob(os.path.join(r['home'],'.codex','state_*.sqlite'))
if not files:
    print(json.dumps({'items':[],'next':''}));sys.exit(0)
db=max(files,key=os.path.getmtime)
c=sqlite3.connect('file:'+db+'?mode=ro',uri=True,timeout=1.5)
try:
    cols={x[1] for x in c.execute('PRAGMA table_info(threads)')}
    title='title' if 'title' in cols else "''"
    sql='SELECT id,rollout_path,'+title+',updated_at FROM threads WHERE cwd=? AND archived=0'
    args=[r['cwd']]
    if r.get('id'):
        sql+=' AND id=?';args.append(r['id'])
    q=(r.get('query') or '').strip()
    if q:
        sql+=' AND (instr(lower('+title+'),lower(?))>0 OR instr(id,?)>0)';args.extend([q,q])
    cursor=r.get('cursor')
    if cursor:
        ts,tid=json.loads(cursor);sql+=' AND (updated_at<? OR (updated_at=? AND id<?))';args.extend([int(ts),int(ts),tid])
    sql+=' ORDER BY updated_at DESC,id DESC LIMIT 31'
    rows=c.execute(sql,args).fetchall()
    items=[{'id':x[0],'path':x[1],'title':(x[2] or '')[:200],'updatedAt':int(x[3] or 0)} for x in rows[:30]]
    next=json.dumps([rows[29][3],rows[29][0]]) if len(rows)>30 else ''
    print(json.dumps({'items':items,'next':next}))
finally:
    c.close()
`

func queryCodexRecordCandidates(ctx context.Context, sshClient *ssh.Client, home, cwd, id, cursor, query string) (codexRecordCandidates, error) {
	var result codexRecordCandidates
	params, _ := json.Marshal(map[string]string{"home": home, "cwd": cwd, "id": id, "cursor": cursor, "query": query})
	command := "python3 -c " + shellQuote(codexRecordCandidatesScript) + " " + shellQuote(string(params))
	// runRemoteCommand's returned tail is only 4 KiB. Capture the complete
	// JSON line instead, so a full candidate page cannot lose its prefix.
	var payload string
	var payloadMu sync.Mutex
	out, err := runRemoteCommand(ctx, sshClient, command, func(line string) {
		if len(line) <= 256<<10 && json.Valid([]byte(line)) {
			payloadMu.Lock()
			payload = line
			payloadMu.Unlock()
		}
	})
	payloadMu.Lock()
	if payload != "" {
		out = payload
	}
	payloadMu.Unlock()
	if err != nil {
		return result, err
	}
	// Path is private on the HTTP model, so decode the remote result separately.
	var raw struct {
		Items []struct {
			ID        string `json:"id"`
			Path      string `json:"path"`
			Title     string `json:"title"`
			UpdatedAt int64  `json:"updatedAt"`
		} `json:"items"`
		Next string `json:"next"`
	}
	if err = json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return result, err
	}
	result.Items = []codexRecordCandidate{}
	for _, item := range raw.Items {
		candidate, parseErr := parseCodexSQLiteResult(`{"path":`+jsonString(item.Path)+`}`, home)
		if parseErr == nil && transcriptFilenameMatchesID(candidate, item.ID) {
			result.Items = append(result.Items, codexRecordCandidate{ID: item.ID, Path: candidate, Title: item.Title, UpdatedAt: item.UpdatedAt})
		}
	}
	result.Next = raw.Next
	return result, nil
}

func jsonString(s string) string { raw, _ := json.Marshal(s); return string(raw) }

func codexRecordChoicePathValid(files *sftp.Client, home, name string) bool {
	root := path.Clean(path.Join(home, ".codex", "sessions"))
	clean := path.Clean(name)
	if !strings.HasPrefix(clean, root+"/") || !strings.HasSuffix(clean, ".jsonl") {
		return false
	}
	info, err := files.Stat(clean)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return false
	}
	file, err := files.Open(clean)
	if err != nil {
		return false
	}
	defer file.Close()
	// Read the leading metadata without allowing another directory to be
	// selected implicitly. Empty directory means "validate the record itself".
	id, cwd := codexTranscriptMetadata(file)
	return id != "" && path.IsAbs(path.Clean(cwd)) && transcriptFilenameMatchesID(clean, id)
}

func codexTranscriptMetadata(file io.ReadSeeker) (id, cwd string) {
	scanner := bufio.NewScanner(io.LimitReader(file, 256<<10))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		var record struct {
			Type    string `json:"type"`
			Payload struct {
				ID  string `json:"id"`
				CWD string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(scanner.Bytes(), &record) == nil && record.Type == "session_meta" {
			return record.Payload.ID, record.Payload.CWD
		}
	}
	return "", ""
}

func claudeTranscriptMetadata(file io.ReadSeeker) (id, cwd, title string) {
	scanner := bufio.NewScanner(io.LimitReader(file, 256<<10))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		var record struct {
			Type        string          `json:"type"`
			CWD         string          `json:"cwd"`
			SessionID   string          `json:"sessionId"`
			Message     json.RawMessage `json:"message"`
			IsMeta      bool            `json:"isMeta"`
			IsSidechain bool            `json:"isSidechain"`
		}
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue
		}
		if cwd == "" && record.CWD != "" {
			cwd = record.CWD
		}
		if id == "" && record.SessionID != "" {
			id = record.SessionID
		}
		if title != "" || record.Type != "user" || record.IsMeta || record.IsSidechain || len(record.Message) == 0 {
			continue
		}
		var message map[string]any
		if json.Unmarshal(record.Message, &message) != nil {
			continue
		}
		text := strings.TrimSpace(transcriptText(message["content"], "user"))
		if text != "" && !strings.HasPrefix(text, "<") {
			runes := []rune(text)
			title = string(runes[:min(200, len(runes))])
		}
		if id != "" && cwd != "" && title != "" {
			break
		}
	}
	return id, cwd, title
}

func claudeProjectFolderName(directory string) string {
	var name strings.Builder
	for _, r := range path.Clean(directory) {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			name.WriteRune(r)
		} else {
			name.WriteByte('-')
		}
	}
	return name.String()
}

// queryClaudeRecordCandidates lists only direct session JSONL files, never the
// nested subagent transcripts. Claude does not keep a title database, so the
// first user message supplies a bounded, local-only label.
func queryClaudeRecordCandidates(ctx context.Context, files *sftp.Client, home, cwd, id, cursor, query string) (codexRecordCandidates, error) {
	type candidate struct {
		path     string
		id       string
		title    string
		modified int64
	}
	projectsRoot := path.Join(home, ".claude/projects")
	root := path.Join(projectsRoot, claudeProjectFolderName(cwd))
	filesByTime := []struct {
		path     string
		modified int64
	}{}
	collect := func(scanRoot string, depth int, directOnly bool) {
		_ = walkRemoteFiles(ctx, files, scanRoot, depth, func(name string, size, modified int64) bool {
			if ctx.Err() != nil {
				return false
			}
			if directOnly && path.Dir(name) != scanRoot {
				return true
			}
			if size <= 0 || size > 512<<20 || !strings.HasSuffix(name, ".jsonl") {
				return true
			}
			stem := strings.TrimSuffix(path.Base(name), ".jsonl")
			if parsed, err := uuid.Parse(stem); err != nil || parsed.String() != stem {
				return true
			}
			filesByTime = append(filesByTime, struct {
				path     string
				modified int64
			}{path: path.Clean(name), modified: modified})
			return true
		})
	}
	collect(root, 1, true)
	if len(filesByTime) == 0 {
		// Older Claude versions encoded project names differently. Fall back to
		// the flat session scan, while still rejecting nested subagent records.
		collect(projectsRoot, 2, false)
	}
	sort.Slice(filesByTime, func(i, j int) bool { return filesByTime[i].modified > filesByTime[j].modified })
	// Candidate pages are an explicit user action, but still bound the number of
	// remote files inspected when an account has years of Claude history.
	if len(filesByTime) > 200 {
		filesByTime = filesByTime[:200]
	}
	matched := []candidate{}
	var lastErr error
	for _, item := range filesByTime {
		if ctx.Err() != nil {
			return codexRecordCandidates{}, ctx.Err()
		}
		stem := strings.TrimSuffix(path.Base(item.path), ".jsonl")
		if id != "" && stem != id {
			continue
		}
		file, err := files.Open(item.path)
		if err != nil {
			lastErr = err
			continue
		}
		sessionID, recordCWD, title := claudeTranscriptMetadata(file)
		file.Close()
		if sessionID == "" {
			sessionID = stem
		}
		if sessionID != stem || recordCWD == "" || path.Clean(recordCWD) != path.Clean(cwd) {
			continue
		}
		matched = append(matched, candidate{path: item.path, id: stem, title: title, modified: item.modified})
		if id != "" {
			break
		}
	}
	if len(matched) == 0 && lastErr != nil {
		return codexRecordCandidates{}, lastErr
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].modified == matched[j].modified {
			return matched[i].id > matched[j].id
		}
		return matched[i].modified > matched[j].modified
	})
	cursorModified := int64(0)
	cursorID := ""
	if cursor != "" {
		var values []json.RawMessage
		if err := json.Unmarshal([]byte(cursor), &values); err != nil || len(values) != 2 ||
			json.Unmarshal(values[0], &cursorModified) != nil || json.Unmarshal(values[1], &cursorID) != nil {
			return codexRecordCandidates{}, errors.New("invalid Claude record cursor")
		}
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	filtered := make([]candidate, 0, len(matched))
	for _, item := range matched {
		if cursor != "" && (item.modified > cursorModified || item.modified == cursorModified && item.id >= cursorID) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(item.title+" "+item.id), needle) {
			continue
		}
		filtered = append(filtered, item)
	}
	page := filtered
	next := ""
	if len(page) > 30 {
		page = page[:30]
		next = string(mustJSON([]any{page[len(page)-1].modified, page[len(page)-1].id}))
	}
	result := codexRecordCandidates{Items: make([]codexRecordCandidate, 0, len(page)), Next: next}
	for _, item := range page {
		result.Items = append(result.Items, codexRecordCandidate{ID: item.id, Title: item.title, UpdatedAt: time.Unix(0, item.modified).Unix(), Path: item.path})
	}
	return result, nil
}

func mustJSON(value any) []byte {
	data, _ := json.Marshal(value)
	return data
}

func claudeRecordChoicePathValid(files *sftp.Client, home, name string) bool {
	root := path.Clean(path.Join(home, ".claude", "projects"))
	clean := path.Clean(name)
	stem := strings.TrimSuffix(path.Base(clean), ".jsonl")
	parsed, parseErr := uuid.Parse(stem)
	if parseErr != nil || parsed.String() != stem || !strings.HasPrefix(clean, root+"/") || !strings.HasSuffix(clean, ".jsonl") {
		return false
	}
	info, err := files.Stat(clean)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return false
	}
	file, err := files.Open(clean)
	if err != nil {
		return false
	}
	defer file.Close()
	id, cwd, _ := claudeTranscriptMetadata(file)
	return (id == "" || id == stem) && path.IsAbs(path.Clean(cwd))
}

func (a *API) resolveAIRecord(ctx context.Context, files *sftp.Client, home string, meta store.TerminalSession, panePID, cli, directory string, sshClient *ssh.Client) (string, error) {
	if cli != "codex" && cli != "claude" {
		return resolveAIProcessTranscript(ctx, files, "/proc", home, meta.ID, panePID, cli, directory, sshClient)
	}
	choose := func(process string) (string, error) {
		choice, err := a.store.AIRecordChoice(meta.UserID, meta.ID)
		if err != nil {
			return "", err
		}
		if choice.Process == process && choice.Path != "" {
			// A long-lived Codex process may switch to a thread with a different
			// session_meta cwd while its OS process cwd stays unchanged. The
			// choice was produced by an explicit picker selection or an exact
			// post-send prompt match, so validate that it is a trusted rollout rather
			// than incorrectly comparing it with the process cwd.
			valid := codexRecordChoicePathValid(files, home, choice.Path)
			if cli == "claude" {
				valid = claudeRecordChoicePathValid(files, home, choice.Path)
			}
			if valid {
				return choice.Path, nil
			}
		}
		var candidates codexRecordCandidates
		var queryErr error
		if cli == "claude" {
			candidates, queryErr = queryClaudeRecordCandidates(ctx, files, home, directory, "", "", "")
		} else {
			candidates, queryErr = queryCodexRecordCandidates(ctx, sshClient, home, directory, "", "", "")
		}
		if queryErr != nil {
			return "", queryErr
		}
		if len(candidates.Items) == 0 {
			return "", errAITranscriptPending
		}
		if len(candidates.Items) == 1 && candidates.Next == "" {
			return candidates.Items[0].Path, nil
		}
		return "", errAIRecordChoiceRequired
	}
	return resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, panePID, cli, directory, choose, sshClient)
}

func (a *API) sessionAIRecordCandidates(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, 404, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, _ := detectAICLI(lines)
	if err != nil || (cli != "codex" && cli != "claude") {
		writeError(w, 409, "ai_cli_not_running", "当前终端没有运行 Codex 或 Claude Code")
		return
	}
	agentLabel := "Codex"
	if cli == "claude" {
		agentLabel = "Claude Code"
	}
	client := live.SSHClient()
	if client == nil {
		writeError(w, 404, "session_not_attached", "终端当前未连接")
		return
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		writeError(w, 502, "transcript_unavailable", "无法读取对话记录")
		return
	}
	defer files.Close()
	home, err := files.Getwd()
	if err != nil {
		writeError(w, 502, "transcript_unavailable", "无法读取对话目录")
		return
	}
	meta := live.Meta()
	pane := ""
	if meta.SessionMode != "normal" {
		pane, err = runRemoteCommand(ctx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
		if err != nil {
			writeError(w, 502, "transcript_unavailable", "无法读取当前终端进程")
			return
		}
		pane = strings.TrimSpace(pane)
		if pane == "" {
			writeError(w, 409, "ai_process_changed", "无法确认当前终端进程")
			return
		}
	}
	directory, err := foregroundCLIDirectory(ctx, files, "/proc", pane, cli)
	if err != nil {
		writeError(w, 409, "ai_process_changed", "无法确认当前 "+agentLabel+" 工作目录")
		return
	}
	process := ""
	resolved, resolveErr := resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, pane, cli, directory, func(key string) (string, error) { process = key; return "", errAIRecordChoiceAbsent }, client)
	if process == "" {
		writeError(w, 409, "ai_process_changed", "无法确认唯一的前台 "+agentLabel+" 进程")
		return
	}
	queryCandidates := func(queryID, queryCursor, search string) (codexRecordCandidates, error) {
		if cli == "claude" {
			return queryClaudeRecordCandidates(ctx, files, home, directory, queryID, queryCursor, search)
		}
		return queryCodexRecordCandidates(ctx, client, home, directory, queryID, queryCursor, search)
	}
	if r.Method == http.MethodPost {
		var input struct {
			ID      string `json:"id"`
			Process string `json:"process"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Process != process {
			writeError(w, 409, "ai_process_changed", agentLabel+" 进程已变化，请刷新后重新选择")
			return
		}
		if parsed, parseErr := uuid.Parse(input.ID); parseErr != nil || parsed.String() != input.ID {
			writeError(w, 400, "invalid_record", "对话 ID 无效")
			return
		}
		page, queryErr := queryCandidates(input.ID, "", "")
		if queryErr != nil || len(page.Items) != 1 {
			writeError(w, 404, "record_not_found", "当前目录已找不到这条对话，请刷新后重试")
			return
		}
		candidate := page.Items[0]
		if resumeID := resumeSessionID(lines, cli); resumeID != "" && resumeID != input.ID {
			writeError(w, 409, "ai_record_explicit", "终端正在恢复另一条明确的对话，请在终端切换后重试")
			return
		}
		// Explicit process evidence takes precedence over a display-only choice.
		if resolveErr == nil && resolved != "" && resolved != candidate.Path {
			writeError(w, 409, "ai_record_explicit", "当前进程已明确关联另一条对话，请在终端确认")
			return
		}
		valid, readErr := aiTranscriptFileMatches(files, candidate.Path, cli, directory, input.ID)
		if readErr != nil || !valid {
			writeError(w, 409, "invalid_record", "对话记录与当前目录或会话 ID 不一致")
			return
		}
		// Recheck the process after querying so a stale dialog cannot bind a restarted CLI.
		check := ""
		_, _ = resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, pane, cli, directory, func(key string) (string, error) { check = key; return "", errAIRecordChoiceAbsent }, client)
		if check != process {
			writeError(w, 409, "ai_process_changed", agentLabel+" 进程已变化，请重新选择")
			return
		}
		if err = a.store.SaveAIRecordChoice(meta.UserID, meta.ID, store.AIRecordChoice{Process: process, Path: candidate.Path}); err != nil {
			writeError(w, 500, "record_save_failed", "保存选择失败")
			return
		}
		writeJSON(w, 200, map[string]any{"id": candidate.ID})
		return
	}
	if id := r.URL.Query().Get("preview"); id != "" {
		if parsed, parseErr := uuid.Parse(id); parseErr != nil || parsed.String() != id {
			writeError(w, 400, "invalid_record", "对话 ID 无效")
			return
		}
		page, queryErr := queryCandidates(id, "", "")
		if queryErr != nil || len(page.Items) != 1 {
			writeError(w, 404, "record_not_found", "当前目录已找不到这条对话")
			return
		}
		valid, validErr := aiTranscriptFileMatches(files, page.Items[0].Path, cli, directory, id)
		if validErr != nil || !valid {
			writeError(w, 409, "invalid_record", "对话记录已变化")
			return
		}
		tail, readErr := readAITail(files, page.Items[0].Path, 32<<10)
		if readErr != nil {
			writeError(w, 502, "record_unavailable", "读取最近消息失败")
			return
		}
		messages, _ := parseAITranscript(strings.NewReader(string(tail)), cli, 300, 32<<10)
		if len(messages) > 4 {
			messages = messages[len(messages)-4:]
		}
		for i := range messages {
			messages[i].Content = string([]rune(messages[i].Content)[:min(500, len([]rune(messages[i].Content)))])
		}
		if messages == nil {
			messages = []aiTranscriptMessage{}
		}
		writeJSON(w, 200, map[string]any{"messages": messages})
		return
	}
	cursor, query := r.URL.Query().Get("cursor"), r.URL.Query().Get("q")
	if len(cursor) > 512 || len(query) > 256 {
		writeError(w, 400, "invalid_query", "搜索条件过长")
		return
	}
	page, err := queryCandidates("", cursor, query)
	if err != nil {
		writeError(w, 502, "records_unavailable", "读取 "+agentLabel+" 对话列表失败，请刷新重试")
		return
	}
	page.Process = process
	choice, _ := a.store.AIRecordChoice(meta.UserID, meta.ID)
	resumeID := resumeSessionID(lines, cli)
	for _, item := range page.Items {
		if (resumeID != "" && item.ID == resumeID) || item.Path == resolved || (choice.Process == process && item.Path == choice.Path) {
			page.Selected = item.ID
		}
	}
	writeJSON(w, 200, page)
}
