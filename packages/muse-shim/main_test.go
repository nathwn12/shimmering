package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Expectations derived by reading .muse-default-access.ps1. The
// end-to-end oracle is tests/equivalence.ps1 against goldens captured
// from the original chain; these tests pin the transform rules directly.
func TestTransformArgs(t *testing.T) {
	dis := []string{"--disable-sandbox", "--disable-approval"}
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{"bare", []string{}, dis},
		{"yolo only", []string{"--yolo"}, []string{"--yolo"}},
		{"version", []string{"--version"}, []string{"--version"}},
		{"help", []string{"--help"}, []string{"--help"}},
		{"exec bare", []string{"exec"}, []string{"exec", dis[0], dis[1]}},
		{"exec with flags", []string{"exec", "--provider", "echo", "hi"},
			[]string{"exec", dis[0], dis[1], "--provider", "echo", "hi"}},
		{"flags before exec", []string{"--provider", "echo", "exec", "hi"},
			[]string{"--provider", "echo", "exec", dis[0], dis[1], "hi"}},
		{"resume prepends", []string{"resume", "abc"},
			[]string{dis[0], dis[1], "resume", "abc"}},
		{"config no inject", []string{"config"}, []string{"config"}},
		{"config help", []string{"config", "--help"}, []string{"config", "--help"}},
		{"value opt consumes exec word", []string{"--model", "exec", "hi"},
			[]string{dis[0], dis[1], "--model", "exec", "hi"}},
		{"equals form not exact value opt", []string{"--model=exec", "hi"},
			[]string{dis[0], dis[1], "--model=exec", "hi"}},
		{"worktree value skipped", []string{"-w", "create", "exec", "hi"},
			[]string{"-w", "create", "exec", dis[0], dis[1], "hi"}},
		{"worktree non-value", []string{"-w", "exec", "hi"},
			[]string{"-w", "exec", dis[0], dis[1], "hi"}},
		{"dashdash first", []string{"--", "exec"},
			[]string{dis[0], dis[1], "--", "exec"}},
		{"help after dashdash ignored", []string{"exec", "--", "--help"},
			[]string{"exec", dis[0], dis[1], "--", "--help"}},
		{"case insensitive exec", []string{"EXEC", "hi"},
			[]string{"EXEC", dis[0], dis[1], "hi"}},
		{"override equals form", []string{"exec", "--sandbox-network=enabled", "hi"},
			[]string{"exec", "--sandbox-network=enabled", "hi"}},
		{"override approval-mode", []string{"--approval-mode", "never", "exec", "hi"},
			[]string{"--approval-mode", "never", "exec", "hi"}},
		{"plain prompt prepends", []string{"hello", "world"},
			[]string{dis[0], dis[1], "hello", "world"}},
		{"version after flag value still help", []string{"--model", "--version"},
			[]string{"--model", "--version"}},
		{"override trailing newline", []string{"--yolo\n"}, []string{"--yolo\n"}},
		{"override trailing newline equals", []string{"--yolo=\n"}, []string{"--yolo=\n"}},
		{"override crlf still injects", []string{"--yolo\r\n"},
			[]string{dis[0], dis[1], "--yolo\r\n"}},
		{"override newline mid token still injects", []string{"--yolo\nx"},
			[]string{dis[0], dis[1], "--yolo\nx"}},
		{"override prefix dash is not equals", []string{"--yolo-x"},
			[]string{dis[0], dis[1], "--yolo-x"}},
		{"help trailing newline is not help", []string{"--help\n"},
			[]string{dis[0], dis[1], "--help\n"}},
		{"uppercase value option consumes exec", []string{"--MODEL", "exec", "hi"},
			[]string{dis[0], dis[1], "--MODEL", "exec", "hi"}},
		{"uppercase worktree value skipped", []string{"-W", "CREATE", "exec", "hi"},
			[]string{"-W", "CREATE", "exec", dis[0], dis[1], "hi"}},
		{"empty arg prepends", []string{""}, []string{dis[0], dis[1], ""}},
	}
	for _, c := range cases {
		got := transformArgs(c.in)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: transformArgs(%v) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestEffectiveWorkspace(t *testing.T) {
	cwd := filepath.Dir(t.TempDir())
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"exec", "hi"}, cwd},
		{[]string{"--workspace", "A", "exec"}, "A"},
		{[]string{"--workspace=A", "--workspace", "B"}, "B"},
		{[]string{"--workspace", "--workspace", "B"}, "--workspace"},
		{[]string{"exec", "--", "--workspace", "B"}, cwd},
		{[]string{"--workspace="}, cwd},
		{[]string{"--workspace=A\n"}, "A"},
		{[]string{"--workspace=A\r\n"}, "A\r"},
		{[]string{"--workspace=A\nB"}, cwd},
		{[]string{"--workspace=\n"}, cwd},
		{[]string{"--WORKSPACE=A"}, "A"},
		{[]string{"--workspace=A", "--", "--workspace", "B"}, "A"},
		{[]string{"exec", "--workspace"}, cwd},
		{[]string{"--workspace", "A\nB"}, "A\nB"},
	}
	for _, c := range cases {
		if got := effectiveWorkspace(c.args, cwd); got != c.want {
			t.Errorf("effectiveWorkspace(%v) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestSelectTemp(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(root, "ws")
	inside := filepath.Join(ws, "tmp")
	outside, err := os.MkdirTemp(filepath.Dir(root), "musefast-outside-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(outside) })
	for _, d := range []string{ws, inside} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := func(pairs ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i+1 < len(pairs); i += 2 {
			m[pairs[i]] = pairs[i+1]
		}
		return m
	}
	if got, err := selectTemp(ws, env("tmp", outside)); err != nil || got != "" {
		t.Errorf("all-outside: got (%q,%v), want (\"\",nil)", got, err)
	}
	if got, err := selectTemp(ws, env("tmp", inside)); err == nil {
		t.Errorf("inside-only: got (%q,nil), want error (shim must bail)", got)
	}
	got, err := selectTemp(ws, env("tmp", inside, "temp", outside))
	wantOutside := resolvedDir(outside)
	if err != nil || got != wantOutside {
		t.Errorf("mixed: got (%q,%v), want (%q,nil) relocation signal", got, err, wantOutside)
	}
	if _, err := selectTemp(ws, env()); err == nil {
		t.Error("no active temp: want error")
	}
	if _, err := selectTemp(filepath.Join(root, "missing"), env("tmp", outside)); err == nil {
		t.Error("missing workspace: want error")
	}
	rootTmp := filepath.Join(root, "tmp")
	sibling := root + "-extra"
	notDir := filepath.Join(root, "notadir.txt")
	for _, d := range []string{rootTmp, sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.RemoveAll(sibling) })
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := selectTemp(ws, env("tmp", rootTmp)); err == nil {
		t.Error("temp inside repo root but outside ws subdir: want error")
	}
	if got, err := selectTemp(ws, env("tmp", sibling)); err != nil || got != "" {
		t.Errorf("sibling with shared path prefix: got (%q,%v), want (\"\",nil)", got, err)
	}
	if _, err := selectTemp(ws, env("tmp", ws)); err == nil {
		t.Error("temp equal to workspace: want error")
	}
	if _, err := selectTemp(ws, env("tmp", notDir)); err == nil {
		t.Error("temp pointing at a file: want error")
	}
	if _, err := selectTemp(ws, env("tmp", ".")); err == nil {
		t.Error("relative temp path: want error")
	}
}

func TestValidRelease(t *testing.T) {
	version := "1.5.5-R11585.1"
	good := releaseInfo{}
	for k, v := range map[string]*string{
		"channel":           ptr("muse-stable"),
		"version":           ptr(version),
		"manifest_url":      ptr("https://lookaside.facebook.com/lookaside/muse/download/?channel=muse&version=" + version + "&file=manifest.json"),
		"urgency":           ptr("none"),
		"notification_text": ptr(""),
		"state":             ptr("public"),
	} {
		switch k {
		case "channel":
			good.Channel = v
		case "version":
			good.Version = v
		case "manifest_url":
			good.ManifestURL = v
		case "urgency":
			good.Urgency = v
		case "notification_text":
			good.NotificationText = v
		case "state":
			good.State = v
		}
	}
	good.MinVersion = []byte("null")
	if !validRelease(version, "muse-stable", good) {
		t.Error("baseline release info should be valid")
	}
	bads := []struct {
		name   string
		mutate func(*releaseInfo)
	}{
		{"urgency encouraged", func(m *releaseInfo) { m.Urgency = ptr("encouraged") }},
		{"notification present", func(m *releaseInfo) { m.NotificationText = ptr("update!") }},
		{"min_version set", func(m *releaseInfo) { m.MinVersion = []byte(`"2.0.0"`) }},
		{"wrong host", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://evil.example.com/?version=" + version + "&file=manifest.json")
		}},
		{"wrong version param", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com/?version=9.9.9&file=manifest.json")
		}},
		{"http scheme", func(m *releaseInfo) {
			m.ManifestURL = ptr("http://lookaside.facebook.com/?version=" + version + "&file=manifest.json")
		}},
		{"state not public", func(m *releaseInfo) { m.State = ptr("internal") }},
		{"port too large", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com:65536/?version=" + version + "&file=manifest.json")
		}},
		{"port way too large", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com:99999/?version=" + version + "&file=manifest.json")
		}},
		{"port non-numeric", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com:abc/?version=" + version + "&file=manifest.json")
		}},
		{"bom in fragment", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com/?version=" + version + "&file=manifest.json#\ufeff")
		}},
		{"bom in path", func(m *releaseInfo) {
			m.ManifestURL = ptr("https://lookaside.facebook.com/\ufeff?version=" + version + "&file=manifest.json")
		}},
		{"manifest url null", func(m *releaseInfo) { m.ManifestURL = nil }},
		{"channel field mismatch", func(m *releaseInfo) { m.Channel = ptr("muse-canary") }},
		{"version field mismatch", func(m *releaseInfo) { m.Version = ptr("1.5.5-R1") }},
		{"notification text missing", func(m *releaseInfo) { m.NotificationText = nil }},
		{"urgency missing", func(m *releaseInfo) { m.Urgency = nil }},
		{"state missing", func(m *releaseInfo) { m.State = nil }},
		{"min_version zero", func(m *releaseInfo) { m.MinVersion = []byte("0") }},
		{"min_version empty string", func(m *releaseInfo) { m.MinVersion = []byte("\"\"") }},
	}
	for _, b := range bads {
		m := good
		b.mutate(&m)
		if validRelease(version, "muse-stable", m) {
			t.Errorf("%s: should be invalid", b.name)
		}
	}
	if validRelease(version, "muse-canary", good) {
		t.Error("non-stable channel file should be invalid")
	}
	for _, tc := range []struct{ name, url string }{
		{"port 443", "https://lookaside.facebook.com:443/?version=" + version + "&file=manifest.json"},
		{"port 65535", "https://lookaside.facebook.com:65535/?version=" + version + "&file=manifest.json"},
		{"uppercase scheme", "HTTPS://lookaside.facebook.com/?version=" + version + "&file=manifest.json"},
	} {
		m := good
		m.ManifestURL = ptr(tc.url)
		if !validRelease(version, "muse-stable", m) {
			t.Errorf("%s: should be valid", tc.name)
		}
	}
	absent := good
	absent.MinVersion = nil
	if !validRelease(version, "muse-stable", absent) {
		t.Error("min_version absent should be valid")
	}
	badVer := good
	badVer.Version = ptr("1.5.5")
	badVer.ManifestURL = ptr("https://lookaside.facebook.com/?version=1.5.5&file=manifest.json")
	if validRelease("1.5.5", "muse-stable", badVer) {
		t.Error("version without -R suffix should be invalid")
	}
}

func TestHasSpaceOrControl(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"empty", "", false},
		{"plain", "https://lookaside.facebook.com/a?b=c", false},
		{"del allowed", "a\x7fb", false},
		{"zero width space allowed", "a\u200bb", false},
		{"tab", "a\tb", true},
		{"newline", "a\nb", true},
		{"c0 max", "a\x1fb", true},
		{"nbsp", "a\u00a0b", true},
		{"bom", "a\ufeffb", true},
		{"nel", "a\u0085b", true},
		{"ideographic space", "a\u3000b", true},
	}
	for _, c := range cases {
		if got := hasSpaceOrControl(c.in); got != c.want {
			t.Errorf("%s: hasSpaceOrControl(%q) = %v, want %v", c.name, c.in, got, c.want)
		}
	}
}

func TestChildEnvWithReleaseInfo(t *testing.T) {
	t.Setenv("MUSE_RELEASE_INFO", "stale")
	env := childEnvWithReleaseInfo("\ufeff{\"channel\":\"muse-stable\"}")
	var found []string
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "MUSE_RELEASE_INFO") {
			found = append(found, v)
		}
	}
	if len(found) != 1 || found[0] != "{\"channel\":\"muse-stable\"}" {
		t.Errorf("MUSE_RELEASE_INFO entries = %q, want one BOM-stripped value", found)
	}
}

func TestTerminalFallbackSpacePath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("official muse.cmd chain is Windows-only")
	}
	t.Setenv("MUSE_FAST_IN_SHIM", "0")
	dir := filepath.Join(t.TempDir(), "space dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "@echo off\r\necho ARGS=[%*]\r\n"
	if err := os.WriteFile(filepath.Join(dir, "muse.cmd"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := terminalFallback(dir, []string{"hello shim"})
	_ = w.Close()
	os.Stdout = old
	outBytes, _ := io.ReadAll(r)
	_ = r.Close()
	if code != 0 {
		t.Fatalf("terminalFallback exit = %d, want 0 (stdout %q)", code, string(outBytes))
	}
	want := "ARGS=[\"hello shim\"]\r\n"
	if string(outBytes) != want {
		t.Errorf("stdout = %q, want %q", string(outBytes), want)
	}
}

func TestStripPin(t *testing.T) {
	cases := []struct {
		name       string
		in         []string
		want       []string
		wantPinned bool
	}{
		{"no pin", []string{"exec", "hi"}, []string{"exec", "hi"}, false},
		{"no pin empty", []string{}, []string{}, false},
		{"trailing pin", []string{"exec", "hi", "@pin"}, []string{"exec", "hi"}, true},
		{"pin in the middle", []string{"exec", "@pin", "hi"}, []string{"exec", "hi"}, true},
		{"leading pin", []string{"@pin", "exec", "hi"}, []string{"exec", "hi"}, true},
		{"multiple pins", []string{"@pin", "exec", "@pin", "hi", "@pin"}, []string{"exec", "hi"}, true},
		{"tag equals untouched", []string{"--tag=@pin"}, []string{"--tag=@pin"}, false},
		{"suffix untouched", []string{"x@pin"}, []string{"x@pin"}, false},
		{"prefix untouched", []string{"@pinx"}, []string{"@pinx"}, false},
		{"dash pin untouched", []string{"--pin"}, []string{"--pin"}, false},
		{"case sensitive", []string{"@PIN", "@Pin"}, []string{"@PIN", "@Pin"}, false},
		{"pin only", []string{"@pin"}, []string{}, true},
		{"pins only", []string{"@pin", "@pin"}, []string{}, true},
		{"order preserved", []string{"exec", "--provider", "echo", "hi", "@pin"},
			[]string{"exec", "--provider", "echo", "hi"}, true},
		{"help with pin", []string{"--help", "@pin"}, []string{"--help"}, true},
		{"version with pin", []string{"@pin", "--version"}, []string{"--version"}, true},
	}
	cases = append(cases,
		struct {
			name       string
			in         []string
			want       []string
			wantPinned bool
		}{"pin word", []string{"exec", "pin", "hi"}, []string{"exec", "hi"}, true},
		struct {
			name       string
			in         []string
			want       []string
			wantPinned bool
		}{"bare word", []string{"exec", "bare", "hi"}, []string{"exec", "hi"}, false},
	)
	for _, c := range cases {
		got, pinned, _ := stripPin(c.in)
		if !reflect.DeepEqual(got, c.want) || pinned != c.wantPinned {
			t.Errorf("%s: stripPin(%q) = (%q,%v), want (%q,%v)",
				c.name, c.in, got, pinned, c.want, c.wantPinned)
		}
	}
}

func TestPinnedEnvDelta(t *testing.T) {
	want := [][2]string{
		{"MUSE_NO_AUTO_UPDATE", "1"},
		{"MUSE_SYNC_UPDATE", "0"},
		{"MUSE_INTERNAL_UPDATE", "0"},
	}
	got := pinnedEnv()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pinnedEnv() = %q, want %q", got, want)
	}
	seen := map[string]bool{}
	for _, kv := range got {
		if seen[kv[0]] {
			t.Errorf("duplicate key %q in pinnedEnv()", kv[0])
		}
		seen[kv[0]] = true
		// Every forced key must trip the fast-path env guard, which is what
		// routes pinned mode through the original launcher.
		found := false
		for _, k := range bailEnvKeys {
			if strings.EqualFold(k, kv[0]) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q is not in bailEnvKeys: pinned mode would not bail", kv[0])
		}
	}
	if delta := pinEnvDelta(false); len(delta) != 0 {
		t.Errorf("pinEnvDelta(false) = %q, want empty (bare env untouched)", delta)
	}
	if delta := pinEnvDelta(true); !reflect.DeepEqual(delta, want) {
		t.Errorf("pinEnvDelta(true) = %q, want %q", delta, want)
	}
}

// TestPinnedEnvBailsFastPath pins the routing contract: the forced keys make
// a would-be-fast-path invocation bail at the env guard, so pinned mode runs
// the original launcher (which honours them and skips its update check).
func TestPinnedEnvBailsFastPath(t *testing.T) {
	dir := newFakeInstall(t, testReleaseJSON(testVersion, testManifestURL(testVersion)))
	cwd := t.TempDir()
	for _, kv := range pinnedEnv() {
		env := fastEnv(t, cwd)
		env[strings.ToLower(kv[0])] = kv[1]
		_, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env)
		if ok {
			t.Fatalf("%s=%s: fastPlan ok = true, want false (pinned must not fast-path)", kv[0], kv[1])
		}
		if reason != "env:"+strings.ToLower(kv[0]) {
			t.Errorf("%s=%s: reason = %q, want env:%s", kv[0], kv[1], reason, strings.ToLower(kv[0]))
		}
		if isLoudReason(reason) {
			t.Errorf("%q must stay quiet: pinned mode emits exactly one stderr line", reason)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.5.5-R11585.1", "1.5.5-R11585.1", 0},
		{"1.5.5-R11585.1", "1.5.5-R9999.9", 1},
		{"1.5.5-R9999.9", "1.5.5-R11585.1", -1},
		{"1.5.10-R1", "1.5.9-R1", 1},
		{"1.5.5", "1.5.5-R11585.1", -1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestInstalledVersion(t *testing.T) {
	dir := t.TempDir()
	if got := installedVersion(dir); got != "unknown" {
		t.Errorf("empty dir: installedVersion = %q, want unknown", got)
	}
	for _, v := range []string{"1.5.5-R9999.9", "1.5.5-R11585.1", "1.4.9-R12000.1"} {
		if err := os.WriteFile(filepath.Join(dir, "muse-bin-"+v+".exe"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := installedVersion(dir); got != "1.5.5-R11585.1" {
		t.Errorf("exe scan: installedVersion = %q, want numerically highest 1.5.5-R11585.1", got)
	}
	if err := os.WriteFile(filepath.Join(dir, ".muse-version"), []byte(testVersion+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := installedVersion(dir); got != testVersion {
		t.Errorf(".muse-version: installedVersion = %q, want %q", got, testVersion)
	}
}

func ptr(s string) *string { return &s }

// TestRunPinnedMode proves the pinned contract on the real run() path:
// no @pin reaches the child, exactly one stderr line names the installed
// version, the three forced env vars are in the child env, stdout is left
// entirely to the child, and a pass-through arg still works.
func TestRunPinnedMode(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("official muse.cmd chain is Windows-only")
	}
	la := t.TempDir()
	install := filepath.Join(la, "Programs", "muse")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "$e = @('MUSE_NO_AUTO_UPDATE','MUSE_SYNC_UPDATE','MUSE_INTERNAL_UPDATE') | ForEach-Object { \"$_=\" + [Environment]::GetEnvironmentVariable($_) }; Write-Output (\"PS-PINNED:[\" + ($args -join '|') + \"]\"); Write-Output ($e -join ';'); exit 7\n"
	if err := os.WriteFile(filepath.Join(install, ".muse-default-access.ps1"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(install, ".muse-version"), []byte(testVersion+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No muse.cmd: the chain reaches the PowerShell branch directly and the
	// re-entry guard is not needed for this path.
	t.Setenv("LOCALAPPDATA", la)
	t.Setenv("MUSE_FAST_IN_SHIM", "1")
	for _, k := range []string{"MUSE_NO_AUTO_UPDATE", "MUSE_SYNC_UPDATE", "MUSE_INTERNAL_UPDATE"} {
		t.Setenv(k, "sentinel-"+k)
	}
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	os.Args = []string{"muse.exe", "exec", "--provider", "echo", "hi", "@pin"}

	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	code := run()
	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	outBytes, _ := io.ReadAll(rOut)
	_ = rOut.Close()
	errBytes, _ := io.ReadAll(rErr)
	_ = rErr.Close()
	stdout, stderr := string(outBytes), string(errBytes)

	if code != 7 {
		t.Errorf("run exit = %d, want 7 (launcher code); stderr %q", code, stderr)
	}
	if strings.Contains(stdout, "@pin") {
		t.Errorf("@pin reached the child: stdout = %q", stdout)
	}
	if !strings.Contains(stdout, "PS-PINNED:[exec|--provider|echo|hi]") {
		t.Errorf("stdout = %q, want pinned args without @pin", stdout)
	}
	for _, want := range []string{"MUSE_NO_AUTO_UPDATE=1", "MUSE_SYNC_UPDATE=0", "MUSE_INTERNAL_UPDATE=0"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("child env missing %q (stdout %q)", want, stdout)
		}
	}
	wantLine := "muse-fast: pinned: muse@" + testVersion + " (update check skipped)"
	lines := strings.Split(strings.TrimRight(stderr, "\r\n"), "\n")
	if len(lines) != 1 || strings.TrimSuffix(lines[0], "\r") != wantLine {
		t.Errorf("stderr = %q, want exactly one line %q", stderr, wantLine)
	}
}

// TestRunBareLeavesEnvAlone pins contract item 1: without @pin nothing is
// written to stderr and the forced env vars stay whatever the user had.
func TestRunBareLeavesEnvAlone(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("official muse.cmd chain is Windows-only")
	}
	la := t.TempDir()
	install := filepath.Join(la, "Programs", "muse")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "Write-Output (\"PS-BARE:[\" + ($args -join '|') + \"]\"); exit 3\n"
	if err := os.WriteFile(filepath.Join(install, ".muse-default-access.ps1"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(install, ".muse-version"), []byte(testVersion+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", la)
	t.Setenv("MUSE_FAST_IN_SHIM", "1")
	t.Setenv("MUSE_NO_AUTO_UPDATE", "")
	t.Setenv("MUSE_SYNC_UPDATE", "")
	t.Setenv("MUSE_INTERNAL_UPDATE", "")
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	os.Args = []string{"muse.exe", "--version"}

	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr
	code := run()
	_ = wOut.Close()
	_ = wErr.Close()
	os.Stdout, os.Stderr = oldOut, oldErr
	outBytes, _ := io.ReadAll(rOut)
	_ = rOut.Close()
	errBytes, _ := io.ReadAll(rErr)
	_ = rErr.Close()

	if code != 3 {
		t.Errorf("run exit = %d, want 3; stdout %q stderr %q", code, string(outBytes), string(errBytes))
	}
	if !strings.Contains(string(outBytes), "PS-BARE:[--version]") {
		t.Errorf("stdout = %q, want untouched args", string(outBytes))
	}
	if len(errBytes) != 0 {
		t.Errorf("stderr = %q, want empty in bare mode", string(errBytes))
	}
	if os.Getenv("MUSE_NO_AUTO_UPDATE") != "" || os.Getenv("MUSE_SYNC_UPDATE") != "" || os.Getenv("MUSE_INTERNAL_UPDATE") != "" {
		t.Error("bare mode mutated the forced env vars")
	}
}

func TestIsLoudReason(t *testing.T) {
	loud := []string{
		"pin:muse.cmd", "pin:.muse-launcher.ps1", "read:.muse-version",
		"release-invalid", "release-json", "exe-missing", "stamp-unreadable",
	}
	silent := []string{
		"env:muse_channel", "protected-cwd", "update-notice",
		"stamp-stale", "temp:err:\"\"", "temp:<nil>:\"C:\\\\x\"",
	}
	for _, r := range loud {
		if !isLoudReason(r) {
			t.Errorf("%q should be loud", r)
		}
	}
	for _, r := range silent {
		if isLoudReason(r) {
			t.Errorf("%q should be silent", r)
		}
	}
}

func TestLoudFingerprint(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("muse.cmd", "one")
	write(".muse-version", "1.5.5-R11585.1\n")
	fp1 := loudFingerprint(dir, "pin:muse.cmd")
	if fp2 := loudFingerprint(dir, "pin:muse.cmd"); fp1 != fp2 {
		t.Errorf("fingerprint not stable: %s vs %s", fp1, fp2)
	}
	write("muse.cmd", "two")
	if fp3 := loudFingerprint(dir, "pin:muse.cmd"); fp3 == fp1 {
		t.Error("fingerprint must change when a pinned file changes")
	}
	if loudFingerprint(dir, "exe-missing") == loudFingerprint(dir, "pin:muse.cmd") {
		t.Error("fingerprint must include the reason")
	}
}

// --- end-to-end fastPlan and run() tests over t.TempDir() fixture installs ---

const testVersion = "1.5.5-R11585.1"

var pinFiles = []struct {
	file string
	pin  *string
}{
	{"muse.cmd", &pinMuseCmd},
	{".muse-default-access.ps1", &pinDefaultAccess},
	{".muse-launcher.ps1", &pinLauncher},
	{".muse-temp.cjs", &pinTempCjs},
}

func hashHex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// pinToFixture points the package pins at the fixture files in dir and
// restores the previous pins when the test finishes.
func pinToFixture(t *testing.T, dir string) {
	t.Helper()
	saved := []string{pinMuseCmd, pinDefaultAccess, pinLauncher, pinTempCjs}
	t.Cleanup(func() {
		pinMuseCmd, pinDefaultAccess, pinLauncher, pinTempCjs = saved[0], saved[1], saved[2], saved[3]
	})
	for _, p := range pinFiles {
		b, err := os.ReadFile(filepath.Join(dir, p.file))
		if err != nil {
			t.Fatalf("fixture %s: %v", p.file, err)
		}
		*p.pin = hashHex(b)
	}
}

func testManifestURL(version string) string {
	return "https://lookaside.facebook.com/lookaside/muse/download/?channel=muse&version=" + version + "&file=manifest.json"
}

func testReleaseJSON(version, manifestURL string) string {
	return fmt.Sprintf(`{"channel":"muse-stable","version":%q,"manifest_url":%q,"urgency":"none","notification_text":"","state":"public","min_version":null}`, version, manifestURL)
}

// newFakeInstall writes a fake official install dir that passes every fast-path
// guard and pins the four launcher files to its fixture contents.
func newFakeInstall(t *testing.T, releaseJSON string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"muse.cmd":                         "@echo off\r\nrem fixture muse.cmd\r\n",
		".muse-default-access.ps1":         "# fixture default access\n",
		".muse-launcher.ps1":               "# fixture launcher\n",
		".muse-temp.cjs":                   "// fixture temp\n",
		".muse-update-checked-at":          strconv.FormatInt(time.Now().Unix(), 10) + "\n",
		".muse-version":                    testVersion + "\n",
		".muse-channel":                    "muse-stable\n",
		".muse-release-info.json":          releaseJSON,
		"muse-bin-" + testVersion + ".exe": "MZ-fake-binary",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write fixture %s: %v", name, err)
		}
	}
	pinToFixture(t, dir)
	return dir
}

// fastEnv returns a lowercase env map that passes the shim guards for cwd:
// temp dirs live outside cwd and USERPROFILE is distinct from it.
func fastEnv(t *testing.T, cwd string) map[string]string {
	t.Helper()
	tmp := t.TempDir()
	profile := t.TempDir()
	if samePath(profile, cwd) {
		t.Fatal("fixture error: USERPROFILE equals cwd")
	}
	return map[string]string{
		"userprofile": profile,
		"tmp":         tmp,
		"temp":        tmp,
		"tmpdir":      tmp,
	}
}

func releaseInfoEntries(childEnv []string) []string {
	var got []string
	for _, kv := range childEnv {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "MUSE_RELEASE_INFO") {
			got = append(got, v)
		}
	}
	return got
}

func TestFastPlanHappyPath(t *testing.T) {
	t.Setenv("MUSE_RELEASE_INFO", "stale")
	release := testReleaseJSON(testVersion, testManifestURL(testVersion))
	dir := newFakeInstall(t, release)
	cwd := t.TempDir()
	env := fastEnv(t, cwd)
	args := []string{"exec", "--provider", "echo", "hi"}
	exe, outArgs, childEnv, reason, ok := fastPlan(dir, args, cwd, env)
	if !ok {
		t.Fatalf("fastPlan bailed: %s", reason)
	}
	if want := filepath.Join(dir, "muse-bin-"+testVersion+".exe"); exe != want {
		t.Errorf("exe = %q, want %q", exe, want)
	}
	wantArgs := []string{"exec", "--disable-sandbox", "--disable-approval", "--provider", "echo", "hi"}
	if !reflect.DeepEqual(outArgs, wantArgs) {
		t.Errorf("outArgs = %q, want %q", outArgs, wantArgs)
	}
	if got := releaseInfoEntries(childEnv); len(got) != 1 || got[0] != release {
		t.Errorf("MUSE_RELEASE_INFO entries = %q, want one entry with the file contents", got)
	}
	if reason != "" {
		t.Errorf("reason = %q, want empty on ok", reason)
	}
}

func TestFastPlanBOMPrefixedReleaseInfo(t *testing.T) {
	cwd := t.TempDir()
	env := fastEnv(t, cwd)

	// Production json.Unmarshal rejects a UTF-8 BOM ahead of the opening brace,
	// so fastPlan bails as release-json (loud); the BOM-prefixed file is not
	// accepted. Node's JSON.parse rejects it too, so the fallback is safe.
	prefixed := "\ufeff" + testReleaseJSON(testVersion, testManifestURL(testVersion))
	dir := newFakeInstall(t, prefixed)
	_, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env)
	if ok {
		t.Fatal("BOM-prefixed release info: fastPlan ok = true, want false")
	}
	if reason != "release-json" {
		t.Errorf("BOM-prefixed release info: reason = %q, want %q", reason, "release-json")
	}
	if !isLoudReason(reason) {
		t.Errorf("%q should be loud", reason)
	}

	// A BOM inside manifest_url (valid JSON) is rejected as release-invalid.
	bomURL := testReleaseJSON(testVersion, "\ufeff"+testManifestURL(testVersion))
	dir2 := newFakeInstall(t, bomURL)
	_, _, _, reason, ok = fastPlan(dir2, []string{"--version"}, cwd, env)
	if ok || reason != "release-invalid" {
		t.Errorf("BOM in manifest_url: ok=%v reason=%q, want false/release-invalid", ok, reason)
	}

	// A BOM-prefixed release info still reaches the child stripped.
	got := releaseInfoEntries(childEnvWithReleaseInfo(prefixed))
	if len(got) != 1 || got[0] != testReleaseJSON(testVersion, testManifestURL(testVersion)) {
		t.Errorf("childEnvWithReleaseInfo = %q, want one BOM-stripped entry", got)
	}
}

func TestFastPlanManifestURLPorts(t *testing.T) {
	cwd := t.TempDir()
	env := fastEnv(t, cwd)
	for _, port := range []string{"65536", "99999"} {
		bad := "https://lookaside.facebook.com:" + port + "/?version=" + testVersion + "&file=manifest.json"
		dir := newFakeInstall(t, testReleaseJSON(testVersion, bad))
		_, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env)
		if ok || reason != "release-invalid" {
			t.Errorf("port %s: ok=%v reason=%q, want false/release-invalid", port, ok, reason)
		}
	}
}

func TestFastPlanTrailingNewlineArgs(t *testing.T) {
	release := testReleaseJSON(testVersion, testManifestURL(testVersion))
	dir := newFakeInstall(t, release)
	cwd := t.TempDir()
	env := fastEnv(t, cwd)

	// --yolo\n counts as an override (PowerShell -match '$' matches before a
	// trailing newline): the fast path stays on and args pass through untouched.
	exe, outArgs, _, reason, ok := fastPlan(dir, []string{"--yolo\n"}, cwd, env)
	if !ok {
		t.Fatalf("--yolo\\n: fastPlan bailed: %s", reason)
	}
	if exe == "" || !reflect.DeepEqual(outArgs, []string{"--yolo\n"}) {
		t.Errorf("--yolo\\n: exe=%q outArgs=%q, want unchanged args", exe, outArgs)
	}

	// --workspace=A\n resolves to the existing dir A: temp outside A passes.
	wsRoot := t.TempDir()
	wsA := filepath.Join(wsRoot, "A")
	if err := os.MkdirAll(wsA, 0o755); err != nil {
		t.Fatal(err)
	}
	_, outArgs, _, reason, ok = fastPlan(dir, []string{"--workspace=" + wsA + "\n", "exec", "hi"}, cwd, env)
	if !ok {
		t.Fatalf("--workspace=A\\n: fastPlan bailed: %s", reason)
	}
	wantArgs := []string{"--workspace=" + wsA + "\n", "exec", "--disable-sandbox", "--disable-approval", "hi"}
	if !reflect.DeepEqual(outArgs, wantArgs) {
		t.Errorf("outArgs = %q, want %q", outArgs, wantArgs)
	}

	// Temp inside A proves the resolved workspace root is A, not A-quoted or
	// the trailing-LF token: selection refuses an in-workspace temp.
	inA := filepath.Join(wsA, "tmp")
	if err := os.MkdirAll(inA, 0o755); err != nil {
		t.Fatal(err)
	}
	envInA := fastEnv(t, cwd)
	envInA["tmp"], envInA["temp"], envInA["tmpdir"] = inA, inA, inA
	_, _, _, reason, ok = fastPlan(dir, []string{"--workspace=" + wsA + "\n", "exec", "hi"}, cwd, envInA)
	if ok || !strings.HasPrefix(reason, "temp:") {
		t.Errorf("temp inside workspace A: ok=%v reason=%q, want temp: bail", ok, reason)
	}

	// A workspace that exists only with the literal trailing newline bails.
	missing := filepath.Join(wsRoot, "missing")
	_, _, _, reason, ok = fastPlan(dir, []string{"--workspace=" + missing + "\n", "exec", "hi"}, cwd, env)
	if ok || !strings.HasPrefix(reason, "temp:") {
		t.Errorf("missing workspace: ok=%v reason=%q, want temp: bail", ok, reason)
	}
}

func TestFastPlanPinMismatch(t *testing.T) {
	release := testReleaseJSON(testVersion, testManifestURL(testVersion))
	dir := newFakeInstall(t, release)
	cwd := t.TempDir()
	env := fastEnv(t, cwd)
	if _, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env); !ok {
		t.Fatalf("baseline fastPlan bailed: %s", reason)
	}
	for _, p := range pinFiles {
		p := p
		t.Run(p.file, func(t *testing.T) {
			want := *p.pin
			t.Cleanup(func() { *p.pin = want })
			*p.pin = strings.Repeat("0", 64)
			_, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env)
			if ok || reason != "pin:"+p.file {
				t.Errorf("ok=%v reason=%q, want false/pin:%s", ok, reason, p.file)
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "muse.cmd"), []byte("@echo off\r\nchanged\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, reason, ok := fastPlan(dir, []string{"--version"}, cwd, env); ok || reason != "pin:muse.cmd" {
		t.Errorf("mutated muse.cmd: ok=%v reason=%q, want false/pin:muse.cmd", ok, reason)
	}
}

func TestRunInShimUsesPowerShellFallbackNotMuseCmd(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("official muse.cmd chain is Windows-only")
	}
	la := t.TempDir()
	install := filepath.Join(la, "Programs", "muse")
	if err := os.MkdirAll(install, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(install, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".muse-version", testVersion+"\n")
	write(".muse-default-access.ps1", "Write-Output (\"PS-FALLBACK:[\" + ($args -join '|') + \"]\")\nexit 42\n")
	write("muse.cmd", "@echo off\r\necho SENTINEL-MUSE-CMD-RAN\r\necho ran>\"%~dp0sentinel.marker\"\r\nexit 99\r\n")
	t.Setenv("LOCALAPPDATA", la)
	t.Setenv("MUSE_FAST_IN_SHIM", "1")
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	os.Args = []string{"muse.exe", "exec", "--provider", "echo", "hi"}

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	code := run()
	_ = w.Close()
	os.Stdout = oldStdout
	outBytes, _ := io.ReadAll(r)
	_ = r.Close()
	out := string(outBytes)
	if code != 42 {
		t.Errorf("run exit = %d, want 42 (PowerShell fallback code); stdout %q", code, out)
	}
	if !strings.Contains(out, "PS-FALLBACK:[exec|--provider|echo|hi]") {
		t.Errorf("stdout = %q, want PowerShell fallback output with args", out)
	}
	if strings.Contains(out, "SENTINEL-MUSE-CMD-RAN") {
		t.Errorf("muse.cmd sentinel ran: stdout = %q", out)
	}
	if _, err := os.Stat(filepath.Join(install, "sentinel.marker")); err == nil {
		t.Error("muse.cmd marker file exists: sentinel muse.cmd ran")
	}
}
