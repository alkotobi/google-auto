package chrome

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	portRangeStart = 9400
	portRangeEnd   = 9460
	googleURL      = "https://www.google.com/"
)

type Options struct {
	ProfileDir string
	StateFile  string
	ChromeBin  string
	CDPPort    int
	cachedPort int
}

type State struct {
	PID       int   `json:"pid"`
	Port      int   `json:"port"`
	StartedAt int64 `json:"startedAt"`
	Headless  bool  `json:"headless"`
}

type SpawnResult struct {
	PID      int  `json:"pid"`
	Port     int  `json:"port"`
	Headless bool `json:"headless"`
}

type Status struct {
	Profile  string `json:"profile"`
	State    string `json:"state_file"`
	PID      int    `json:"pid,omitempty"`
	Port     int    `json:"port"`
	Alive    bool   `json:"alive"`
	Headless bool   `json:"headless,omitempty"`
	Lock     string `json:"lock"`
}

func (o *Options) Normalize() {
	if o.ProfileDir == "" {
		o.ProfileDir = filepath.Join("data", "google-profile")
	}
	if !filepath.IsAbs(o.ProfileDir) {
		if wd, err := os.Getwd(); err == nil {
			o.ProfileDir = filepath.Join(wd, o.ProfileDir)
		}
	}
	o.ProfileDir = filepath.Clean(o.ProfileDir)
	if o.StateFile == "" {
		o.StateFile = filepath.Join(filepath.Dir(o.ProfileDir), filepath.Base(o.ProfileDir)+"-cdp.json")
	}
	if !filepath.IsAbs(o.StateFile) {
		if wd, err := os.Getwd(); err == nil {
			o.StateFile = filepath.Join(wd, o.StateFile)
		}
	}
	o.StateFile = filepath.Clean(o.StateFile)
}

func (o *Options) DataDir() string {
	o.Normalize()
	return o.ProfileDir
}

func (o *Options) StatePath() string {
	o.Normalize()
	return o.StateFile
}

func (o *Options) ReadState() *State {
	raw, err := os.ReadFile(o.StatePath())
	if err != nil {
		return nil
	}
	var st State
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil
	}
	return &st
}

func (o *Options) WriteState(st State) error {
	if err := os.MkdirAll(filepath.Dir(o.StatePath()), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(o.StatePath(), append(raw, '\n'), 0o644)
}

func (o *Options) ClearState() {
	_ = os.Remove(o.StatePath())
	o.ResetPortCache()
}

func (o *Options) ResetPortCache() { o.cachedPort = 0 }

func (o *Options) CdpPort() (int, error) {
	if o.cachedPort != 0 {
		return o.cachedPort, nil
	}
	if o.CDPPort != 0 {
		o.cachedPort = o.CDPPort
		return o.cachedPort, nil
	}
	if st := o.ReadState(); st != nil && st.Port > 0 {
		if o.CdpAliveOn(st.Port, 600*time.Millisecond) && o.statePortBelongsToUs(st) {
			o.cachedPort = st.Port
			return o.cachedPort, nil
		}
	}
	for port := portRangeStart; port <= portRangeEnd; port++ {
		if portFree(port) {
			o.cachedPort = port
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free CDP port in %d-%d; use --cdp-port", portRangeStart, portRangeEnd)
}

func (o *Options) CdpEndpoint() (string, error) {
	port, err := o.CdpPort()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port), nil
}

func portFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

func (o *Options) ChromePath() (string, error) {
	if o.ChromeBin != "" {
		if _, err := os.Stat(o.ChromeBin); err == nil {
			return o.ChromeBin, nil
		}
		return "", fmt.Errorf("Chrome not found at --chrome-path %q", o.ChromeBin)
	}
	candidates := []string{
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Google Chrome Beta.app/Contents/MacOS/Google Chrome Beta",
		"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		"/usr/bin/google-chrome",
		"/usr/bin/google-chrome-stable",
		"/opt/google/chrome/chrome",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, nil
		}
	}
	return "", fmt.Errorf("Google Chrome not found; install it or pass --chrome-path")
}

func (o *Options) fetchVersion(port int, timeout time.Duration) (string, bool) {
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/json/version", port))
	if err != nil {
		return "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", false
	}
	var info struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return "", false
	}
	return info.WebSocketDebuggerURL, info.WebSocketDebuggerURL != ""
}

func (o *Options) CdpAliveOn(port int, timeout time.Duration) bool {
	_, ok := o.fetchVersion(port, timeout)
	return ok
}

func (o *Options) CdpWebSocketURL(port int, timeout time.Duration) (string, error) {
	ws, ok := o.fetchVersion(port, timeout)
	if !ok {
		return "", fmt.Errorf("no CDP endpoint on port %d", port)
	}
	return ws, nil
}

func (o *Options) CdpAlive(timeout time.Duration) bool {
	port, err := o.CdpPort()
	if err != nil {
		return false
	}
	return o.CdpAliveOn(port, timeout)
}

func (o *Options) WaitForCdp(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if o.CdpAlive(500 * time.Millisecond) {
			return true
		}
		time.Sleep(200 * time.Millisecond)
	}
	return false
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return syscall.Kill(pid, 0) == nil
}

func listeningPID(port int) int {
	out, err := exec.Command("lsof", "-nP", fmt.Sprintf("-iTCP:%d", port), "-sTCP:LISTEN", "-t").Output()
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(out), "\n") {
		if pid, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && pid > 0 {
			return pid
		}
	}
	return 0
}

func cmdline(pid int) string {
	if pid <= 0 {
		return ""
	}
	switch runtime.GOOS {
	case "darwin", "freebsd", "openbsd", "netbsd":
		out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "command=").Output()
		if err != nil {
			return ""
		}
		return string(out)
	case "linux":
		raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			return ""
		}
		return strings.ReplaceAll(string(raw), "\x00", " ")
	default:
		return ""
	}
}

func (o *Options) statePortBelongsToUs(st *State) bool {
	dir := o.DataDir()
	pid := st.PID
	if !pidAlive(pid) || !strings.Contains(cmdline(pid), dir) {
		pid = listeningPID(st.Port)
	}
	return pid > 0 && strings.Contains(cmdline(pid), dir)
}

func (o *Options) LockPath() string { return filepath.Join(o.DataDir(), "SingletonLock") }

func (o *Options) lockHolderPID() int {
	target, err := os.Readlink(o.LockPath())
	if err != nil {
		return 0
	}
	parts := strings.Split(target, "-")
	pid, err := strconv.Atoi(parts[len(parts)-1])
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}

func isZombie(pid int) bool {
	if pid <= 0 {
		return false
	}
	out, err := exec.Command("ps", "-ww", "-p", strconv.Itoa(pid), "-o", "state=").Output()
	if err != nil {
		return false
	}
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(string(out))), "Z")
}

func (o *Options) lockHolderReal() (int, bool) {
	pid := o.lockHolderPID()
	if pid <= 0 || !pidAlive(pid) || isZombie(pid) {
		return pid, false
	}
	return pid, strings.Contains(cmdline(pid), o.DataDir())
}

func (o *Options) ProfileLockedByOther() int {
	pid, real := o.lockHolderReal()
	if !real {
		return 0
	}
	return pid
}

func (o *Options) ClearStaleLock(force bool) (bool, int) {
	if _, err := os.Lstat(o.LockPath()); err != nil {
		return false, 0
	}
	pid, real := o.lockHolderReal()
	if real && !force {
		return false, pid
	}
	_ = os.Remove(o.LockPath())
	_ = os.Remove(filepath.Join(o.DataDir(), "SingletonCookie"))
	return true, pid
}

func (o *Options) Spawn(headless bool, url string) (*SpawnResult, error) {
	dataDir := o.DataDir()
	if holder := o.ProfileLockedByOther(); holder > 0 {
		return nil, fmt.Errorf("profile is locked by live Chrome pid %d; run `google browser kill` first", holder)
	}
	o.ClearStaleLock(false)
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	port, err := o.CdpPort()
	if err != nil {
		return nil, err
	}
	bin, err := o.ChromePath()
	if err != nil {
		return nil, err
	}
	if url == "" {
		url = googleURL
	}
	args := []string{
		"--user-data-dir=" + dataDir,
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"--remote-allow-origins=*",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-blink-features=AutomationControlled",
		"--no-sandbox",
		"--disable-setuid-sandbox",
		"--disable-features=Translate,OptimizationHints,MediaRouter",
		"--window-size=1440,900",
	}
	if headless {
		args = append(args, "--headless=new")
	}
	args = append(args, url)

	cmd := exec.Command(bin, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	pid := cmd.Process.Pid
	_ = cmd.Process.Release()
	if err := o.WriteState(State{PID: pid, Port: port, StartedAt: time.Now().UnixMilli(), Headless: headless}); err != nil {
		return nil, err
	}
	o.cachedPort = port
	if !o.WaitForCdp(25 * time.Second) {
		return nil, fmt.Errorf("Chrome pid %d started but CDP on port %d did not come up", pid, port)
	}
	return &SpawnResult{PID: pid, Port: port, Headless: headless}, nil
}

func (o *Options) isChromePID(pid int) bool {
	if pid <= 0 || pid == os.Getpid() || pid == os.Getppid() {
		return false
	}
	line := strings.ToLower(cmdline(pid))
	return strings.Contains(line, "chrome") || strings.Contains(line, "chromium")
}

func (o *Options) KillAllForProfile() (int, error) {
	out, err := exec.Command("pgrep", "-f", o.DataDir()).Output()
	if err != nil {
		return 0, nil
	}
	killed := 0
	for _, line := range strings.Split(string(out), "\n") {
		pid, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || !o.isChromePID(pid) {
			continue
		}
		if syscall.Kill(pid, syscall.SIGTERM) == nil {
			killed++
		}
	}
	if killed > 0 {
		time.Sleep(1500 * time.Millisecond)
	}
	out, err = exec.Command("pgrep", "-f", o.DataDir()).Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			pid, err := strconv.Atoi(strings.TrimSpace(line))
			if err != nil || !o.isChromePID(pid) {
				continue
			}
			if syscall.Kill(pid, syscall.SIGKILL) == nil {
				killed++
			}
		}
	}
	o.ClearState()
	o.ClearStaleLock(true)
	return killed, nil
}

func (o *Options) Stop() (bool, int, string, error) {
	st := o.ReadState()
	killed, err := o.KillAllForProfile()
	if err != nil {
		return false, 0, "", err
	}
	pid := 0
	port := 0
	headless := false
	if st != nil {
		pid = st.PID
		port = st.Port
		headless = st.Headless
	}
	if pid > 0 && pidAlive(pid) && !o.isChromePID(pid) {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
	if pid == 0 {
		port, _ = o.CdpPort()
	}
	return killed > 0 || pid > 0, pid, fmt.Sprintf("profile=%s port=%d headless=%v killed=%d", o.DataDir(), port, headless, killed), nil
}

func (o *Options) Status() Status {
	st := o.ReadState()
	status := Status{Profile: o.DataDir(), State: o.StatePath(), Lock: "none"}
	if holder, real := o.lockHolderReal(); real {
		status.Lock = fmt.Sprintf("held by pid %d", holder)
	} else if holder > 0 {
		status.Lock = fmt.Sprintf("stale (pid %d)", holder)
	}
	if st != nil {
		status.PID = st.PID
		status.Port = st.Port
		status.Headless = st.Headless
		status.Alive = o.CdpAliveOn(st.Port, 500*time.Millisecond)
	} else if port, err := o.CdpPort(); err == nil {
		status.Port = port
		status.Alive = o.CdpAliveOn(port, 500*time.Millisecond)
	}
	return status
}
