//go:build integration

// End-to-end integration test: boots PostgreSQL in Docker, builds and starts
// all six services plus the gateway, then exercises the real HTTP API.
//
// Run with:  go test -tags integration -timeout 10m ./test/integration/...
// (requires Docker; the test skips when it is unavailable)
package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"filevault/pkg/db"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	serviceToken = "itest-shared-secret"
	jwtSecret    = "itest-jwt-secret"
	// 32-byte AES key (base64) so the stack exercises encryption at rest.
	storageKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
	pgImage    = "postgres:16-alpine"
	pgName     = "filevault-itest-pg"
)

var (
	logMu    sync.Mutex
	procLogs = map[string]*bytes.Buffer{}
	exited   = map[string]chan struct{}{}
)

// ---------------- orchestration ----------------

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repo root not found from test dir: %v", err)
	}
	return root
}

func docker(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("docker", args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func startPostgres(t *testing.T) int {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker not available; skipping integration test")
	}
	if _, err := docker(t, "image", "inspect", pgImage); err != nil {
		if _, err := docker(t, "pull", pgImage); err != nil {
			t.Skipf("cannot pull %s: %v", pgImage, err)
		}
	}
	_, _ = docker(t, "rm", "-f", pgName)
	if out, err := docker(t, "run", "-d", "--rm", "--name", pgName,
		"-e", "POSTGRES_USER=filevault",
		"-e", "POSTGRES_PASSWORD=filevault",
		"-e", "POSTGRES_DB=filevault",
		"-p", "127.0.0.1::5432",
		pgImage); err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	t.Cleanup(func() { _, _ = docker(t, "rm", "-f", pgName) })

	portOut, err := docker(t, "inspect", "-f",
		`{{(index (index .NetworkSettings.Ports "5432/tcp") 0).HostPort}}`, pgName)
	if err != nil {
		t.Fatalf("inspect: %v\n%s", err, portOut)
	}
	var hostPort int
	if _, err := fmt.Sscanf(portOut, "%d", &hostPort); err != nil {
		t.Fatalf("bad host port %q: %v", portOut, err)
	}

	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if out, err := docker(t, "exec", pgName, "pg_isready", "-U", "filevault"); err == nil && strings.Contains(out, "accepting") {
			return hostPort
		}
		time.Sleep(300 * time.Millisecond)
	}
	t.Fatal("postgres never became ready")
	return 0
}

func buildBinaries(t *testing.T, root string) string {
	t.Helper()
	dir := t.TempDir()
	pkgs := []string{"audit-service", "team-service", "conflict-service",
		"auth-service", "file-service", "version-service", "gateway"}
	for _, pkg := range pkgs {
		out := filepath.Join(dir, pkg+exeSuffix())
		cmd := exec.Command("go", "build", "-o", out, "./"+pkg)
		cmd.Dir = root
		if raw, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, raw)
		}
	}
	return dir
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}

func logsFor(name string) string {
	logMu.Lock()
	defer logMu.Unlock()
	buf := procLogs[name]
	if buf == nil {
		return "(no log)"
	}
	return buf.String()
}

func startProc(t *testing.T, binDir, name string, port int, env ...string) {
	t.Helper()
	pkg := name
	if name != "gateway" {
		pkg = name + "-service"
	}
	exe := filepath.Join(binDir, pkg+exeSuffix())
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), env...)

	logMu.Lock()
	buf := &bytes.Buffer{}
	procLogs[name] = buf
	done := make(chan struct{})
	exited[name] = done
	logMu.Unlock()

	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", name, err)
	}
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
	})

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("%s exited during startup; logs:\n%s", name, logsFor(name))
		default:
		}
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			conn.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never listened on %s; logs:\n%s", name, addr, logsFor(name))
}

// setupStack boots postgres + every binary and returns the gateway base URL.
func setupStack(t *testing.T) string {
	t.Helper()
	root := repoRoot(t)
	pgPort := startPostgres(t)
	binDir := buildBinaries(t, root)

	ports := map[string]int{}
	for _, n := range []string{"audit", "team", "conflict", "auth", "file", "version", "gateway"} {
		ports[n] = freePort(t)
	}
	addr := func(n string) string { return fmt.Sprintf("127.0.0.1:%d", ports[n]) }
	dsn := fmt.Sprintf("postgres://filevault:filevault@127.0.0.1:%d/filevault?sslmode=disable", pgPort)
	storage := filepath.Join(t.TempDir(), "storage")

	common := []string{
		"DATABASE_URL=" + dsn,
		"SERVICE_TOKEN=" + serviceToken,
		"JWT_SECRET=" + jwtSecret,
		"STORAGE_ENCRYPTION_KEY=" + storageKey,
		"AUDIT_SERVICE_ADDR=" + addr("audit"),
		"STORAGE_DIR=" + storage,
	}
	svc := func(n string, extra ...string) {
		env := append(append([]string{}, common...), "SERVICE_ADDR="+addr(n))
		startProc(t, binDir, n, ports[n], append(env, extra...)...)
	}

	// leaf services first so early audit calls have somewhere to land.
	svc("audit")
	svc("team")
	svc("conflict", "FILE_SERVICE_ADDR="+addr("file"), "TEAM_SERVICE_ADDR="+addr("team"))
	svc("auth")
	svc("file", "TEAM_SERVICE_ADDR="+addr("team"), "CONFLICT_SERVICE_ADDR="+addr("conflict"))
	svc("version", "FILE_SERVICE_ADDR="+addr("file"), "TEAM_SERVICE_ADDR="+addr("team"))
	startProc(t, binDir, "gateway", ports["gateway"],
		append(common,
			"GATEWAY_ADDR="+addr("gateway"),
			"FRONTEND_DIR="+filepath.Join(root, "frontend"),
			"AUTH_SERVICE_ADDR="+addr("auth"),
			"FILE_SERVICE_ADDR="+addr("file"),
			"VERSION_SERVICE_ADDR="+addr("version"),
			"TEAM_SERVICE_ADDR="+addr("team"),
			"CONFLICT_SERVICE_ADDR="+addr("conflict"),
		)...)

	return "http://" + addr("gateway")
}

// dumpLogs prints every service log when the test failed.
func dumpLogs(t *testing.T) {
	t.Helper()
	if !t.Failed() {
		return
	}
	for _, n := range []string{"audit", "team", "conflict", "auth", "file", "version", "gateway"} {
		t.Logf("===== %s log =====\n%s", n, logsFor(n))
	}
}

// ---------------- HTTP helpers ----------------

func do(t *testing.T, method, url, token, contentType string, body io.Reader) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

func doJSON(t *testing.T, method, url, token string, payload any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(b)
	}
	status, raw := do(t, method, url, token, "application/json", body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return status, out
}

func wantStatus(t *testing.T, what string, got, want int, raw any) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: status %d, want %d — body: %v", what, got, want, raw)
	}
}

func upload(t *testing.T, url, token, filename, content, name, teamID, comment, baseVersion string) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, _ := w.CreateFormFile("file", filename)
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if name != "" {
		_ = w.WriteField("name", name)
	}
	if teamID != "" {
		_ = w.WriteField("team_id", teamID)
	}
	if comment != "" {
		_ = w.WriteField("comment", comment)
	}
	if baseVersion != "" {
		_ = w.WriteField("base_version", baseVersion)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	status, raw := do(t, http.MethodPost, url, token, w.FormDataContentType(), &buf)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return status, out
}

func dig(t *testing.T, m map[string]any, path string) any {
	t.Helper()
	cur := any(m)
	for _, seg := range strings.Split(path, ".") {
		obj, ok := cur.(map[string]any)
		if !ok {
			t.Fatalf("dig %s: not an object at %q", path, seg)
		}
		cur, ok = obj[seg]
		if !ok {
			t.Fatalf("dig %s: missing key %q", path, seg)
		}
	}
	return cur
}

func str(t *testing.T, m map[string]any, path string) string {
	t.Helper()
	s, ok := dig(t, m, path).(string)
	if !ok {
		t.Fatalf("dig %s: not a string", path)
	}
	return s
}

// ---------------- the end-to-end flow ----------------

func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}
	base := setupStack(t)
	t.Cleanup(func() { dumpLogs(t) })
	suffix := strings.ToLower(fmt.Sprintf("%x", time.Now().UnixNano()>>12))
	aliceName, bobName := "alice"+suffix, "bob"+suffix
	unique := func(s string) string { return s + "-" + suffix }

	// --- static frontend ---
	status, raw := do(t, http.MethodGet, base+"/", "", "", nil)
	wantStatus(t, "GET /", status, http.StatusOK, string(raw))
	if !strings.Contains(string(raw), "TeamVault") {
		t.Fatalf("index.html missing brand, got: %.200s", raw)
	}

	// --- correlation id is assigned and echoed ---
	traceReq, _ := http.NewRequest(http.MethodGet, base+"/", nil)
	traceReq.Header.Set("X-Request-ID", "trace-itest")
	traceRes, err := http.DefaultClient.Do(traceReq)
	if err != nil {
		t.Fatalf("trace request: %v", err)
	}
	traceRes.Body.Close()
	if got := traceRes.Header.Get("X-Request-ID"); got != "trace-itest" {
		t.Fatalf("X-Request-ID = %q, want trace-itest", got)
	}

	// --- unauthenticated access is rejected ---
	status, raw = do(t, http.MethodGet, base+"/api/files", "", "", nil)
	wantStatus(t, "unauthenticated list", status, http.StatusUnauthorized, string(raw))

	// --- registration ---
	status, body := doJSON(t, http.MethodPost, base+"/api/auth/register", "", map[string]any{
		"username": aliceName, "email": aliceName + "@test.dev", "password": "password123",
	})
	wantStatus(t, "register alice", status, http.StatusCreated, body)

	status, body = doJSON(t, http.MethodPost, base+"/api/auth/register", "", map[string]any{
		"username": bobName, "email": bobName + "@test.dev", "password": "password123",
	})
	wantStatus(t, "register bob", status, http.StatusCreated, body)

	// --- login ---
	status, body = doJSON(t, http.MethodPost, base+"/api/auth/login", "", map[string]any{
		"username": aliceName, "password": "password123",
	})
	wantStatus(t, "login alice", status, http.StatusOK, body)
	aliceTok := str(t, body, "token")
	aliceID := str(t, body, "user.id")

	status, body = doJSON(t, http.MethodPost, base+"/api/auth/login", "", map[string]any{
		"username": bobName, "password": "password123",
	})
	wantStatus(t, "login bob", status, http.StatusOK, body)
	bobTok := str(t, body, "token")

	status, body = doJSON(t, http.MethodGet, base+"/api/me", aliceTok, nil)
	wantStatus(t, "me", status, http.StatusOK, body)
	if str(t, body, "user.username") != aliceName {
		t.Fatalf("me: got %v", body)
	}

	// wrong password is rejected
	status, _ = doJSON(t, http.MethodPost, base+"/api/auth/login", "", map[string]any{
		"username": aliceName, "password": "wrong-password",
	})
	wantStatus(t, "bad password", status, http.StatusUnauthorized, nil)

	// --- upload ---
	v1Content := "line one\nline two\nline three\n"
	status, body = upload(t, base+"/api/files", aliceTok, "notes.txt", v1Content, "", "", "first draft", "")
	wantStatus(t, "upload", status, http.StatusCreated, body)
	fileID := str(t, body, "file.id")
	if got := dig(t, body, "file.currentVersion"); got != float64(1) {
		t.Fatalf("currentVersion = %v, want 1", got)
	}

	// --- list & fetch ---
	status, body = doJSON(t, http.MethodGet, base+"/api/files", aliceTok, nil)
	wantStatus(t, "list files", status, http.StatusOK, body)
	files, _ := body["files"].([]any)
	found := false
	for _, f := range files {
		if fm, ok := f.(map[string]any); ok && fm["id"] == fileID {
			found = true
		}
	}
	if !found {
		t.Fatalf("uploaded file missing from list: %v", body)
	}

	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID, aliceTok, nil)
	wantStatus(t, "get file", status, http.StatusOK, body)

	// bob has no access yet
	status, _ = doJSON(t, http.MethodGet, base+"/api/files/"+fileID, bobTok, nil)
	if status != http.StatusForbidden && status != http.StatusNotFound {
		t.Fatalf("bob access before grant: status %d, want 403/404", status)
	}

	// --- grant bob edit, then bob can read/write ---
	status, body = doJSON(t, http.MethodPost, base+"/api/files/"+fileID+"/permissions", aliceTok,
		map[string]any{"username": bobName, "role": "edit"})
	wantStatus(t, "grant", status, http.StatusCreated, body)

	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID, bobTok, nil)
	wantStatus(t, "bob read after grant", status, http.StatusOK, body)

	// --- concurrent edit → 409 conflict ---
	v2Content := "line one\nline two edited by bob\nline three\n"
	status, body = upload(t, base+"/api/files/"+fileID+"/edit", bobTok, "notes.txt", v2Content, "", "", "bob's edit", "1")
	wantStatus(t, "bob commit v2", status, http.StatusOK, body)
	if got := dig(t, body, "file.currentVersion"); got != float64(2) {
		t.Fatalf("after bob edit currentVersion = %v, want 2", got)
	}

	staleContent := "line one\nline two edited by alice\nline three\n"
	status, body = upload(t, base+"/api/files/"+fileID+"/edit", aliceTok, "notes.txt", staleContent, "", "", "alice stale edit", "1")
	wantStatus(t, "alice stale commit", status, http.StatusConflict, body)
	if body["conflict"] != true {
		t.Fatalf("expected conflict flag, got %v", body)
	}
	conflictID := str(t, body, "conflictId")

	// open conflict is listed
	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/conflicts", aliceTok, nil)
	wantStatus(t, "list conflicts", status, http.StatusOK, body)
	if len(body["conflicts"].([]any)) == 0 {
		t.Fatal("expected at least one open conflict")
	}

	// preview the three-way merge
	status, body = doJSON(t, http.MethodGet, base+"/api/conflicts/"+conflictID+"/preview", aliceTok, nil)
	wantStatus(t, "preview merge", status, http.StatusOK, body)
	if _, ok := body["mergedContent"].(string); !ok {
		t.Fatalf("preview missing mergedContent: %v", body)
	}

	// resolve by keeping the server version
	status, body = doJSON(t, http.MethodPost, base+"/api/conflicts/"+conflictID+"/resolve", aliceTok,
		map[string]any{"strategy": "keep_current"})
	wantStatus(t, "resolve conflict", status, http.StatusOK, body)

	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/conflicts", aliceTok, nil)
	wantStatus(t, "conflicts after resolve", status, http.StatusOK, body)
	if len(body["conflicts"].([]any)) != 0 {
		t.Fatalf("conflict still open after resolve: %v", body)
	}

	// --- history, diff, revert, download ---
	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/versions", aliceTok, nil)
	wantStatus(t, "history", status, http.StatusOK, body)
	versions, _ := body["versions"].([]any)
	if len(versions) < 2 {
		t.Fatalf("expected >= 2 versions, got %d", len(versions))
	}

	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/diff?from=1&to=2", aliceTok, nil)
	wantStatus(t, "diff", status, http.StatusOK, body)
	add, _ := body["additions"].(float64)
	del, _ := body["deletions"].(float64)
	if add+del == 0 {
		t.Fatalf("diff reported no changes: %v", body)
	}

	status, body = doJSON(t, http.MethodPost, base+"/api/files/"+fileID+"/revert", aliceTok,
		map[string]any{"version": 1, "comment": "undo the conflict mess"})
	wantStatus(t, "revert", status, http.StatusOK, body)
	if got := dig(t, body, "version.number"); got != float64(3) {
		t.Fatalf("after revert version.number = %v, want 3", got)
	}

	status, raw = do(t, http.MethodGet, base+"/api/files/"+fileID+"/download", aliceTok, "", nil)
	wantStatus(t, "download current", status, http.StatusOK, string(raw))
	if string(raw) != v1Content {
		t.Fatalf("reverted content = %q, want %q", raw, v1Content)
	}
	status, raw = do(t, http.MethodGet, base+"/api/files/"+fileID+"/versions/2/download", aliceTok, "", nil)
	wantStatus(t, "download v2", status, http.StatusOK, string(raw))
	if string(raw) != v2Content {
		t.Fatalf("v2 content = %q, want %q", raw, v2Content)
	}

	// --- teams & inheritance ---
	status, body = doJSON(t, http.MethodPost, base+"/api/teams", aliceTok,
		map[string]any{"name": unique("team"), "description": "integration team"})
	wantStatus(t, "create team", status, http.StatusCreated, body)
	teamID := str(t, body, "team.id")

	status, body = doJSON(t, http.MethodPost, base+"/api/teams/"+teamID+"/members", aliceTok,
		map[string]any{"username": bobName, "role": "member"})
	wantStatus(t, "add member", status, http.StatusCreated, body)

	status, body = doJSON(t, http.MethodGet, base+"/api/teams/"+teamID+"/members", aliceTok, nil)
	wantStatus(t, "list members", status, http.StatusOK, body)
	if len(body["members"].([]any)) != 2 {
		t.Fatalf("expected 2 members, got %v", body["members"])
	}

	status, body = doJSON(t, http.MethodGet, base+"/api/teams/"+teamID, aliceTok, nil)
	wantStatus(t, "get team detail", status, http.StatusOK, body)
	if got := str(t, body, "team.role"); got != "owner" {
		t.Fatalf("alice team role = %q, want owner", got)
	}

	teamContent := "shared with the whole team\n"
	status, body = upload(t, base+"/api/files", aliceTok, "shared.txt", teamContent, "", teamID, "team file", "")
	wantStatus(t, "upload team file", status, http.StatusCreated, body)
	teamFileID := str(t, body, "file.id")

	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+teamFileID, bobTok, nil)
	wantStatus(t, "bob reads team file", status, http.StatusOK, body)

	// --- permissions listing & revocation ---
	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/permissions", aliceTok, nil)
	wantStatus(t, "list permissions", status, http.StatusOK, body)
	perms, _ := body["permissions"].([]any)
	if len(perms) == 0 {
		t.Fatal("expected bob's grant in permissions list")
	}
	permID, _ := perms[0].(map[string]any)["id"].(string)
	status, body = doJSON(t, http.MethodDelete, base+"/api/permissions/"+permID, aliceTok, nil)
	wantStatus(t, "revoke permission", status, http.StatusOK, body)

	status, _ = doJSON(t, http.MethodGet, base+"/api/files/"+fileID, bobTok, nil)
	if status == http.StatusOK {
		t.Fatal("bob still reads private file after revocation")
	}

	// a caller without access cannot list a file's conflicts (IDOR guard)
	status, body = doJSON(t, http.MethodGet, base+"/api/files/"+fileID+"/conflicts", bobTok, nil)
	if status == http.StatusOK {
		t.Fatalf("bob listed conflicts for a file he cannot access: %v", body)
	}

	// --- audit trails are per-actor ---
	status, body = doJSON(t, http.MethodGet, base+"/api/audit?limit=200", aliceTok, nil)
	wantStatus(t, "alice audit", status, http.StatusOK, body)
	entries, _ := body["entries"].([]any)
	if len(entries) == 0 {
		t.Fatal("alice's audit trail is empty")
	}
	for _, e := range entries {
		if e.(map[string]any)["actorId"] != aliceID {
			t.Fatalf("alice sees foreign audit entry: %v", e)
		}
	}

	status, body = doJSON(t, http.MethodGet, base+"/api/audit?limit=200", bobTok, nil)
	wantStatus(t, "bob audit", status, http.StatusOK, body)
	for _, e := range body["entries"].([]any) {
		if e.(map[string]any)["actorId"] == aliceID {
			t.Fatalf("bob sees alice's audit entry: %v", e)
		}
	}

	// --- delete ---
	status, body = doJSON(t, http.MethodDelete, base+"/api/files/"+teamFileID, aliceTok, nil)
	wantStatus(t, "delete", status, http.StatusOK, body)
	if body["deleted"] != true {
		t.Fatalf("deleted flag = %v", body["deleted"])
	}
}

// TestLegacyMigrationUpgrade simulates a database that was migrated by an older
// build (schema_migrations without a checksum column), then ensures Migrate
// recovers instead of crashing on the NULL checksum and backfills it.
func TestLegacyMigrationUpgrade(t *testing.T) {
	port := startPostgres(t)
	dsn := fmt.Sprintf("postgres://filevault:filevault@127.0.0.1:%d/filevault?sslmode=disable", port)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	// The official image briefly restarts after initdb; wait for a stable ping.
	pingDeadline := time.Now().Add(60 * time.Second)
	for {
		if err := pool.Ping(ctx); err == nil {
			break
		}
		if time.Now().After(pingDeadline) {
			t.Fatalf("database never became reachable")
		}
		time.Sleep(300 * time.Millisecond)
	}

	if _, err := pool.Exec(ctx, `CREATE TABLE schema_migrations (
		version INT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES (1)"); err != nil {
		t.Fatalf("seed legacy row: %v", err)
	}

	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("Migrate on legacy database: %v", err)
	}

	var checksum string
	if err := pool.QueryRow(ctx,
		"SELECT checksum FROM schema_migrations WHERE version=1").Scan(&checksum); err != nil {
		t.Fatalf("read backfilled checksum: %v", err)
	}
	if checksum == "" {
		t.Fatal("legacy migration checksum was not backfilled")
	}
}
