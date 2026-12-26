// muse-fast: native shim in front of the official `muse` command.
//
// It replicates, exactly, the argv/env transformations of the existing
// .muse-default-access.ps1 + .muse-fast.cjs layers and spawns the real
// muse-bin-*.exe directly, skipping cmd.exe, Node and PowerShell startup.
//
// Zero-break contract: the fast path runs only when every condition that
// could change argv, env, cwd handling, temp selection or update behavior
// is provably identical to the original chain. Any doubt (pinned-file hash
// mismatch, update due, env overrides, suspicious release metadata, temp
// dir needing relocation, ...) falls back to the original PowerShell
// launcher chain untouched. The original files are never modified.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// SHA-256 of the original chain files this shim's logic was ported from.
// If any of them changes (e.g. a muse update), the shim stops taking the
// fast path and delegates to the original chain until re-pinned.
const updateIntervalSec = 3600

// Package-level variables (not constants) so tests can point them at
// fixture hashes; the values below are the production pins.
var (
	pinMuseCmd       = "40d317c608d6c8c96d0ee947ebe047634ce042447385469acee19b977b7422bc"
	pinDefaultAccess = "87f6ccbcf37020b80cad195ba602b40be2b6218bc6ec5618788bec19adfb0d81"
	pinLauncher      = "4c6913af8d611bf41a72c17337a6c9e57a733943fb890dbaf3d8f9f06f27fde8"
	pinTempCjs       = "f6d1f4c7f1adab03cda868d134d4355eefdcc94b5b71e90810603adaa22b6dd3"
)

// Env vars whose presence routes to the original chain (mirrors the
// guard list in .muse-fast.cjs), because the launcher honors them.
// Empty/whitespace values are treated as absent: the PowerShell launcher
// checks each of these with comparisons that empty values fail exactly
// like unset ones (-eq '1', -match '^[0-9]+$', IsNullOrWhiteSpace).
var bailEnvKeys = []string{
	"muse_default_safe_mode",
	"muse_channel",
	"muse_sync_update",
	"muse_update_interval_seconds",
	"muse_internal_update",
	"muse_launcher_install",
	"muse_no_auto_update",
}

var (
	versionRe = regexp.MustCompile(`^\d+\.\d+\.\d+-R\d+(\.\d+)?$`)
	stampRe   = regexp.MustCompile(`^\d+$`)
)

// lowerEnvMap returns process env keyed by lowercase name (Windows env
// names are case-insensitive, as in PowerShell's $env: drive).
func lowerEnvMap() map[string]string {
	m := make(map[string]string)
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		m[strings.ToLower(k)] = v
	}
	return m
}

// resolveInstallDir finds the official install dir holding .muse-version
// and the muse-bin-*.exe. Works when the shim sits beside them (installed
// as muse.exe) and when it is copied elsewhere (installed as muse2.exe).
func resolveInstallDir() string {
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
	}
	candidates := []string{exeDir}
	if la := os.Getenv("LOCALAPPDATA"); la != "" {
		candidates = append(candidates, filepath.Join(la, "Programs", "muse"))
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(c, ".muse-version")); err == nil {
			return c
		}
	}
	return exeDir
}

func sha256FileHex(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func readTrimmed(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// --- mode tokens: `pin` / `@pin` / `bare` ---
// Same dialect as the JS shims: `pin` (alias `@pin`) switches the shim from
// "resolve latest / auto-update" to pinned: no network, use the version
// already installed locally, and make the official chain unable to
// auto-update. `bare` is the default spelling: check the registry, run
// latest. Tokens are stripped and never reach the child; every other token
// passes through byte-for-byte, order preserved.

// stripPin removes every exact `pin`, `@pin` or `bare` token
// (case-sensitive; not `--pin`, `--tag=@pin` or `x@pin`).
func stripPin(args []string) (out []string, pinned bool, bare bool) {
	out = make([]string, 0, len(args))
	for _, a := range args {
		switch a {
		case "@pin", "pin":
			pinned = true
			continue
		case "bare":
			bare = true
			continue
		}
		out = append(out, a)
	}
	return out, pinned, bare
}

// pinnedEnv is the complete env delta for pinned mode: exactly three vars,
// nothing else. All three keys are also in bailEnvKeys, and that is
// intentional, not a bug: setting them makes fastPlan bail at its env
// guard, so pinned mode routes through the original launcher chain (which
// honours them and skips its own update check, hence no network) instead
// of the fast path. Those keys stay in bailEnvKeys and no fast-path guard
// is weakened; pinned mode inherits the chain's argv transform.
func pinnedEnv() [][2]string {
	return [][2]string{
		{"MUSE_NO_AUTO_UPDATE", "1"},
		{"MUSE_SYNC_UPDATE", "0"},
		{"MUSE_INTERNAL_UPDATE", "0"},
	}
}

// pinEnvDelta keeps bare mode a strict no-op: empty delta, env untouched.
func pinEnvDelta(pinned bool) [][2]string {
	if !pinned {
		return nil
	}
	return pinnedEnv()
}

// versionDigits extracts the runs of digits of a version string in order,
// so versions compare numerically ("1.5.5-R11585.1" -> [1 5 5 11585 1])
// rather than lexicographically.
func versionDigits(s string) []int {
	var out []int
	cur := ""
	flush := func() {
		if cur != "" {
			n, err := strconv.Atoi(cur)
			if err != nil {
				n = 0
			}
			out = append(out, n)
		}
		cur = ""
	}
	for _, r := range s {
		if r >= '0' && r <= '9' {
			cur += string(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

// compareVersions compares two versions by their numeric parts; a longer
// numeric tail wins when one is a prefix of the other.
func compareVersions(a, b string) int {
	da, db := versionDigits(a), versionDigits(b)
	for i := 0; i < len(da) && i < len(db); i++ {
		if da[i] != db[i] {
			if da[i] < db[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(da) < len(db):
		return -1
	case len(da) > len(db):
		return 1
	}
	return 0
}

// installedVersion names the version pinned mode will run without asking
// the network: the recorded .muse-version, else the highest
// muse-bin-<ver>.exe present in dir, else "unknown". Read-only.
func installedVersion(dir string) string {
	if v, err := readTrimmed(filepath.Join(dir, ".muse-version")); err == nil && v != "" {
		return v
	}
	matches, err := filepath.Glob(filepath.Join(dir, "muse-bin-*.exe"))
	if err != nil {
		return "unknown"
	}
	best := ""
	for _, m := range matches {
		v := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "muse-bin-"), ".exe")
		if v == "" {
			continue
		}
		if best == "" || compareVersions(v, best) > 0 {
			best = v
		}
	}
	if best == "" {
		return "unknown"
	}
	return best
}

// --- argv transformation: port of .muse-default-access.ps1 ---
// PowerShell comparisons are case-insensitive; EqualFold mirrors that.

var commandNames = map[string]bool{
	"resume": true, "exec": true, "config": true, "export": true,
	"trace": true, "model-profile": true, "skills": true, "voice": true,
	"plugins": true, "sandbox": true, "schema": true, "serve": true,
	"attach": true, "acp": true, "session-message": true, "workflows": true,
	"sessions": true, "mcp": true, "auth": true, "login": true,
	"logout": true, "usage": true, "init": true,
}

var valueOptions = map[string]bool{
	"--agents": true, "--provider": true, "--preset": true, "--model": true,
	"--contributor-mode": true, "--config": true, "-c": true,
	"--reasoning-effort": true, "--effort": true, "--base-url": true,
	"--image": true, "--workspace": true, "--worktree-base": true,
	"--worktree-existing": true, "--approval-mode": true,
	"--permission-profile": true, "--approval-judge": true,
	"--echo-delay-ms": true, "--sandbox-network": true,
}

// parseCommand finds the subcommand the way the PowerShell script does:
// skip flag values, stop at the first bare token.
func parseCommand(args []string) (string, int) {
	skip := false
	for i, item := range args {
		if skip {
			skip = false
			continue
		}
		if strings.EqualFold(item, "--") {
			break
		}
		li := strings.ToLower(item)
		if valueOptions[li] {
			skip = true
			continue
		}
		if li == "-w" || li == "--worktree" {
			if i+1 < len(args) {
				switch strings.ToLower(args[i+1]) {
				case "off", "create", "existing":
					skip = true
				}
			}
			continue
		}
		if strings.HasPrefix(item, "-") {
			continue
		}
		if commandNames[li] {
			return item, i
		}
		return "", -1
	}
	return "", -1
}

func beforeDelimiter(args []string) []string {
	for i, a := range args {
		if strings.EqualFold(a, "--") {
			return args[:i]
		}
	}
	return args
}

func hasHelpToken(args []string) bool {
	for _, a := range beforeDelimiter(args) {
		if strings.EqualFold(a, "--help") || strings.EqualFold(a, "-h") ||
			strings.EqualFold(a, "--version") || strings.EqualFold(a, "-V") {
			return true
		}
	}
	return false
}

func hasOverrideToken(args []string) bool {
	names := []string{"yolo", "approval-mode", "permission-profile",
		"disable-approval", "disable-sandbox", "sandbox-network"}
	for _, a := range beforeDelimiter(args) {
		// PowerShell's -match uses .NET regex, where $ also matches just
		// before a single trailing newline. Mirror that for exact parity.
		candidates := []string{a}
		if strings.HasSuffix(a, "\n") {
			candidates = append(candidates, a[:len(a)-1])
		}
		for _, cand := range candidates {
			la := strings.ToLower(cand)
			for _, n := range names {
				if la == "--"+n || strings.HasPrefix(la, "--"+n+"=") {
					return true
				}
			}
		}
	}
	return false
}

// transformArgs injects --disable-sandbox/--disable-approval exactly where
// .muse-default-access.ps1 does. Caller guarantees MUSE_DEFAULT_SAFE_MODE
// is absent (presence bails to the original chain).
func transformArgs(args []string) []string {
	cmd, idx := parseCommand(args)
	if hasHelpToken(args) || hasOverrideToken(args) {
		return args
	}
	isExec := strings.EqualFold(cmd, "exec")
	isResume := strings.EqualFold(cmd, "resume")
	if cmd != "" && !isExec && !isResume {
		return args
	}
	if isExec && idx >= 0 {
		out := make([]string, 0, len(args)+2)
		out = append(out, args[:idx+1]...)
		out = append(out, "--disable-sandbox", "--disable-approval")
		out = append(out, args[idx+1:]...)
		return out
	}
	out := make([]string, 0, len(args)+2)
	out = append(out, "--disable-sandbox", "--disable-approval")
	out = append(out, args...)
	return out
}

// effectiveWorkspace mirrors the PowerShell scan: last --workspace before
// `--` wins (its value token is consumed, like the PS ++$i loop).
func effectiveWorkspace(args []string, cwd string) string {
	ws := cwd
	for i := 0; i < len(args); i++ {
		item := args[i]
		if strings.EqualFold(item, "--") {
			break
		}
		if strings.EqualFold(item, "--workspace") {
			if i+1 < len(args) {
				ws = args[i+1]
				i++
			}
			continue
		}
		if val, ok := workspaceEqualsValue(item); ok {
			ws = val
		}
	}
	return ws
}

// workspaceEqualsValue mirrors PowerShell's -match '^--workspace=(.+)$'
// (case-insensitive): .NET '.' does not match '\n', and '$' also matches
// immediately before a single trailing '\n'.
func workspaceEqualsValue(item string) (string, bool) {
	const prefix = "--workspace="
	if len(item) < len(prefix) || !strings.EqualFold(item[:len(prefix)], prefix) {
		return "", false
	}
	rest := item[len(prefix):]
	if rest == "" {
		return "", false
	}
	if idx := strings.IndexByte(rest, '\n'); idx >= 0 {
		if idx == len(rest)-1 && idx > 0 {
			return rest[:idx], true
		}
		return "", false
	}
	return rest, true
}

// --- temp selection: port of .muse-temp.cjs (alternates = process env only,
// exactly as .muse-fast.cjs calls it) ---

func resolvedDir(value string) string {
	if value == "" {
		return ""
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return ""
	}
	info, err := os.Stat(real)
	if err != nil || !info.IsDir() {
		return ""
	}
	return real
}

func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".muse-fast-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// selectTemp returns "" when the process TMP/TEMP/TMPDIR are all usable and
// outside the workspace root (nothing to change), a replacement dir when
// relocation is needed, or an error when no usable temp exists.
func selectTemp(workspace string, env map[string]string) (string, error) {
	root := resolvedDir(workspace)
	if root == "" {
		return "", fmt.Errorf("cannot resolve workspace")
	}
	for here := root; ; here = filepath.Dir(here) {
		if _, err := os.Stat(filepath.Join(here, ".git")); err == nil {
			root = here
			break
		}
		if filepath.Dir(here) == here {
			break
		}
	}
	outside := func(value string) bool {
		dir := resolvedDir(value)
		if dir == "" || !filepath.IsAbs(value) {
			return false
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			return true // different volume: node path.relative yields an absolute path
		}
		if !(filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return false
		}
		return dirWritable(dir)
	}
	var active []string
	for _, k := range []string{"tmp", "temp", "tmpdir"} {
		if v := env[k]; v != "" {
			active = append(active, v)
		}
	}
	if len(active) > 0 {
		all := true
		for _, v := range active {
			if !outside(v) {
				all = false
				break
			}
		}
		if all {
			return "", nil
		}
	}
	for _, v := range active {
		if outside(v) {
			return resolvedDir(v), nil
		}
	}
	return "", fmt.Errorf("no usable temp directory outside workspace")
}

func cleanForCompare(p string) string {
	c := filepath.Clean(p)
	return strings.TrimSuffix(c, string(filepath.Separator))
}

func samePath(a, b string) bool {
	return strings.EqualFold(cleanForCompare(a), cleanForCompare(b))
}

// isProtectedConfigCwd mirrors the .muse-fast.cjs check, widened with
// symlink-resolved comparisons. Any match bails (extra bails only cost
// speed, never correctness).
func isProtectedConfigCwd(cwd string, env map[string]string) bool {
	userProfile := env["userprofile"]
	if userProfile == "" {
		return true // cannot prove safety
	}
	protected := filepath.Join(userProfile, ".config", "muse")
	cwdAbs, err := filepath.Abs(cwd)
	if err != nil {
		return true
	}
	if samePath(cwdAbs, protected) {
		return true
	}
	if rc, err := filepath.EvalSymlinks(cwdAbs); err == nil {
		if samePath(rc, protected) {
			return true
		}
		if rp, err := filepath.EvalSymlinks(protected); err == nil && samePath(rc, rp) {
			return true
		}
	}
	if rp, err := filepath.EvalSymlinks(protected); err == nil && samePath(cwdAbs, rp) {
		return true
	}
	return false
}

// --- release metadata validation: port of the checks in .muse-fast.cjs ---

type releaseInfo struct {
	Channel          *string         `json:"channel"`
	Version          *string         `json:"version"`
	ManifestURL      *string         `json:"manifest_url"`
	Urgency          *string         `json:"urgency"`
	NotificationText *string         `json:"notification_text"`
	State            *string         `json:"state"`
	MinVersion       json.RawMessage `json:"min_version"`
}

func strPtrEq(p *string, want string) bool { return p != nil && *p == want }

func hasSpaceOrControl(s string) bool {
	for _, r := range s {
		// JS \s includes U+FEFF (BOM), which unicode.IsSpace does not.
		if r < 0x20 || r == 0xFEFF || unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

// validRelease reports whether the recorded release state is exactly the
// boring public/stable case the original fast path accepts.
func validRelease(version, channel string, meta releaseInfo) bool {
	if channel != "muse-stable" {
		return false
	}
	if !strPtrEq(meta.Channel, channel) || !strPtrEq(meta.Version, version) {
		return false
	}
	if !versionRe.MatchString(version) {
		return false
	}
	if !strPtrEq(meta.State, "public") {
		return false
	}
	if len(meta.MinVersion) > 0 && string(meta.MinVersion) != "null" {
		return false
	}
	if !strPtrEq(meta.Urgency, "none") {
		return false
	}
	if !strPtrEq(meta.NotificationText, "") {
		return false
	}
	if meta.ManifestURL == nil || hasSpaceOrControl(*meta.ManifestURL) {
		return false
	}
	u, err := url.Parse(*meta.ManifestURL)
	if err != nil {
		return false
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Hostname(), "lookaside.facebook.com") || u.User != nil {
		return false
	}
	// WHATWG URL (Node) rejects ports above 65535; Go's url.Parse accepts them.
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 {
			return false
		}
	}
	q := u.Query()
	return q.Get("version") == version && q.Get("file") == "manifest.json"
}

func childEnvWithReleaseInfo(info string) []string {
	// Launcher reads the file with ReadAllText, which strips a UTF-8 BOM.
	info = strings.TrimPrefix(info, "\ufeff")
	out := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "MUSE_RELEASE_INFO") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "MUSE_RELEASE_INFO="+info)
}

// fastPlan decides whether the direct spawn is provably identical to the
// original chain for this invocation. ok=false means: use the original
// chain; reason names the guard that fired (for MUSE_FAST_DEBUG=1).
func fastPlan(dir string, args []string, cwd string, env map[string]string) (exe string, outArgs []string, childEnv []string, reason string, ok bool) {
	for _, k := range bailEnvKeys {
		if v, present := env[k]; present && strings.TrimSpace(v) != "" {
			return "", nil, nil, "env:" + k, false
		}
	}
	if isProtectedConfigCwd(cwd, env) {
		return "", nil, nil, "protected-cwd", false
	}
	pins := []struct{ file, want string }{
		{"muse.cmd", pinMuseCmd},
		{".muse-default-access.ps1", pinDefaultAccess},
		{".muse-launcher.ps1", pinLauncher},
		{".muse-temp.cjs", pinTempCjs},
	}
	for _, p := range pins {
		got, err := sha256FileHex(filepath.Join(dir, p.file))
		if err != nil || got != p.want {
			return "", nil, nil, "pin:" + p.file, false
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".muse-update-notice")); err == nil {
		return "", nil, nil, "update-notice", false
	}
	stampStr, err := readTrimmed(filepath.Join(dir, ".muse-update-checked-at"))
	if err != nil || !stampRe.MatchString(stampStr) {
		return "", nil, nil, "stamp-unreadable", false
	}
	stamp, err := strconv.ParseInt(stampStr, 10, 64)
	if err != nil || time.Now().Unix()-stamp >= updateIntervalSec {
		return "", nil, nil, "stamp-stale", false
	}
	version, err := readTrimmed(filepath.Join(dir, ".muse-version"))
	if err != nil {
		return "", nil, nil, "read:.muse-version", false
	}
	channel, err := readTrimmed(filepath.Join(dir, ".muse-channel"))
	if err != nil {
		return "", nil, nil, "read:.muse-channel", false
	}
	infoBytes, err := os.ReadFile(filepath.Join(dir, ".muse-release-info.json"))
	if err != nil {
		return "", nil, nil, "read:.muse-release-info.json", false
	}
	var meta releaseInfo
	if err := json.Unmarshal(infoBytes, &meta); err != nil {
		return "", nil, nil, "release-json", false
	}
	if !validRelease(version, channel, meta) {
		return "", nil, nil, "release-invalid", false
	}
	exe = filepath.Join(dir, "muse-bin-"+version+".exe")
	if info, err := os.Stat(exe); err != nil || info.IsDir() {
		return "", nil, nil, "exe-missing", false
	}
	ws := effectiveWorkspace(args, cwd)
	sel, err := selectTemp(ws, env)
	if err != nil || sel != "" {
		return "", nil, nil, fmt.Sprintf("temp:%v:%q", err, sel), false
	}
	return exe, transformArgs(args), childEnvWithReleaseInfo(string(infoBytes)), "", true
}

// --- loud failure reporting ---
// Routine bailouts (user env overrides, protected cwd, hourly update
// check, temp relocation) fall back silently: the original launcher is
// behaving as designed. Integrity failures — the official files or
// release state changed under us (typically a muse update) — fall back
// too, but loudly, once per distinct fingerprint, so a human learns the
// fast path is off instead of wondering why muse got slow again.

func isLoudReason(reason string) bool {
	if strings.HasPrefix(reason, "pin:") || strings.HasPrefix(reason, "read:") {
		return true
	}
	switch reason {
	case "release-invalid", "release-json", "exe-missing", "stamp-unreadable":
		return true
	}
	return false
}

func loudDescription(reason string) string {
	switch {
	case strings.HasPrefix(reason, "pin:"):
		return "official launcher files changed since muse-fast was pinned (a muse update?)"
	case reason == "exe-missing":
		return "the active muse binary was not found for the recorded version"
	case reason == "release-invalid" || reason == "release-json":
		return "release metadata no longer matches the expected stable-release shape"
	case strings.HasPrefix(reason, "read:"):
		return "muse install state is unreadable or incomplete"
	case reason == "stamp-unreadable":
		return "update-check state is unreadable"
	}
	return reason
}

func loudFingerprint(dir, reason string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|", reason)
	for _, f := range []string{"muse.cmd", ".muse-default-access.ps1", ".muse-launcher.ps1", ".muse-temp.cjs", ".muse-version", ".muse-release-info.json", ".muse-channel"} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			fmt.Fprintf(h, "%s:<err>|", f)
			continue
		}
		fmt.Fprintf(h, "%s:%x|", f, sha256.Sum256(b))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeFileAtomic(path, content string) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}
	return nil
}

// reportLoud warns once per distinct integrity fingerprint. The state
// file lives in the install dir beside the official state files.
func reportLoud(dir, reason string, env map[string]string) {
	if env["muse_fast_quiet"] == "1" {
		return
	}
	fp := loudFingerprint(dir, reason)
	statePath := filepath.Join(dir, ".muse-fast-state")
	if cur, err := readTrimmed(statePath); err == nil && cur == fp {
		return
	}
	_ = writeFileAtomic(statePath, fp+"\n") // best effort; if unwritable we warn every run
	fmt.Fprintf(os.Stderr, "muse-fast: WARNING: %s\nmuse-fast: fast path disabled; using the original launcher until muse-fast is re-pinned (see the muse-fast README). MUSE_FAST_QUIET=1 silences this warning.\n", loudDescription(reason))
}

// --- process spawning ---

// runInherited runs a child with inherited stdio/env/cwd and returns its
// exit code. startErr=true means the child never started (safe to retry
// via the fallback path). The parent ignores SIGINT so Ctrl+C reaches the
// child (same posture as .muse-fast.cjs).
func runInherited(file string, args []string, env []string) (code int, startErr bool) {
	return runCmd(exec.Command(file, args...), env)
}

func runCmd(cmd *exec.Cmd, env []string) (code int, startErr bool) {
	signal.Ignore(os.Interrupt)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if env != nil {
		cmd.Env = env
	}
	err := cmd.Run()
	if err == nil {
		return 0, false
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		c := exitErr.ExitCode()
		if c < 0 {
			c = 1 // child died by signal; node fast path maps this to 1 too
		}
		return c, false
	}
	return 1, true
}

// fallbackPS runs the original chain's PowerShell branch exactly as
// muse.cmd's :original label does:
//
//	pwsh -NoProfile -ExecutionPolicy Bypass -File .muse-default-access.ps1 <args>
//
// This is the terminal fallback: it never re-enters this shim.
func fallbackPS(dir string, args []string) int {
	shell := ""
	if p, err := exec.LookPath("pwsh.exe"); err == nil {
		shell = p
	} else {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		shell = filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	}
	script := filepath.Join(dir, ".muse-default-access.ps1")
	full := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	code, startErr := runInherited(shell, full, nil)
	if startErr {
		fmt.Fprintf(os.Stderr, "muse-fast: WARNING: failed to start the original launcher (%s)\n", shell)
		return 1
	}
	return code
}

// terminalCmdLine builds the cmd.exe command line that runs muse.cmd with
// args. The path is always quoted and /s makes cmd strip the outer quote
// pair, so install paths containing spaces work with quoted arguments too.
func terminalCmdLine(cmdExe, cmdPath string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, `"`+cmdPath+`"`)
	for _, a := range args {
		parts = append(parts, syscall.EscapeArg(a))
	}
	return `"` + cmdExe + `" /s /c "` + strings.Join(parts, " ") + `"`
}

// terminalFallback delegates to the official muse.cmd entry point itself
// (via cmd.exe), so whatever the installed chain becomes after an update
// is what runs. MUSE_FAST_IN_SHIM=1 marks the re-entry so a future
// muse.cmd that invokes `muse` by name cannot loop through this shim;
// the marked re-entry skips the fast path and lands in fallbackPS.
func terminalFallback(dir string, args []string) int {
	env := lowerEnvMap()
	if dir != "" && env["muse_fast_in_shim"] != "1" {
		cmdPath := filepath.Join(dir, "muse.cmd")
		if _, err := os.Stat(cmdPath); err == nil {
			cmdExe := os.Getenv("ComSpec")
			if cmdExe == "" {
				root := os.Getenv("SystemRoot")
				if root == "" {
					root = `C:\Windows`
				}
				cmdExe = filepath.Join(root, "System32", "cmd.exe")
			}
			childEnv := append(os.Environ(), "MUSE_FAST_IN_SHIM=1")
			cmd := exec.Command(cmdExe)
			cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: terminalCmdLine(cmdExe, cmdPath, args)}
			if code, startErr := runCmd(cmd, childEnv); !startErr {
				return code
			}
		}
	}
	return fallbackPS(dir, args)
}

func main() { os.Exit(run()) }

func run() (code int) {
	// Mode tokens are resolved before anything else: they are stripped
	// here and never reach a child process (fast path, launcher chain, or
	// PowerShell). pin together with bare is the same hard conflict the
	// JS shims report.
	args, pinned, bare := stripPin(os.Args[1:])
	if pinned && bare {
		fmt.Fprintln(os.Stderr, "muse-fast: conflicting mode tokens: pin and bare")
		return 1
	}
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "muse-fast: WARNING: internal error (%v); using the original launcher\n", r)
			code = fallbackPS(resolveInstallDir(), args)
		}
	}()
	dir := resolveInstallDir()
	if pinned {
		// Applied to our own env so BOTH branches below inherit it: the
		// fast path (which bails on these keys) and the launcher chain.
		for _, kv := range pinEnvDelta(true) {
			_ = os.Setenv(kv[0], kv[1])
		}
		fmt.Fprintf(os.Stderr, "muse-fast: pinned: muse@%s (update check skipped)\n", installedVersion(dir))
	}
	cwd, err := os.Getwd()
	if err != nil {
		return terminalFallback(dir, args)
	}
	env := lowerEnvMap()
	debug := env["muse_fast_debug"] == "1"
	if env["muse_fast_in_shim"] == "1" {
		// Re-entry through the official entry point: never fast-path,
		// never re-delegate to muse.cmd again.
		return fallbackPS(dir, args)
	}
	if dir != "" {
		if exe, outArgs, childEnv, reason, ok := fastPlan(dir, args, cwd, env); ok {
			if c, startErr := runInherited(exe, outArgs, childEnv); !startErr {
				return c
			}
			if debug {
				fmt.Fprintln(os.Stderr, "muse-fast: binary failed to start, using original launcher")
			}
			// Child failed to start: fall through to the original chain.
		} else if !pinned {
			// Pinned mode already emitted its one line; the bail reason is
			// always the forced env key, so no second diagnostic is useful.
			if debug {
				fmt.Fprintf(os.Stderr, "muse-fast: using original launcher (%s)\n", reason)
			} else if isLoudReason(reason) {
				reportLoud(dir, reason, env)
			}
		}
	}
	return terminalFallback(dir, args)
}
