//go:build integration

package app

import (
	"bytes"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var (
	cliBuildOnce sync.Once
	cliBuildPath string
	cliBuildErr  error
)

// cliBinary builds the real CLI once per test run and returns its path.
func cliBinary(t *testing.T) string {
	t.Helper()
	cliBuildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "mockctl-cli-")
		if err != nil {
			cliBuildErr = err
			return
		}
		cliBuildPath = filepath.Join(dir, "mockctl")
		cmd := exec.Command("go", "build", "-o", cliBuildPath, "./cmd/mockctl")
		cmd.Dir = filepath.Join("..", "..")
		if out, err := cmd.CombinedOutput(); err != nil {
			cliBuildErr = fmt.Errorf("go build: %v: %s", err, out)
		}
	})
	if cliBuildErr != nil {
		t.Fatalf("%v", cliBuildErr)
	}
	return cliBuildPath
}

func runCLI(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(cliBinary(t), args...)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run cli: %v", err)
		}
		exitCode = exitErr.ExitCode()
	}
	return out.String(), errb.String(), exitCode
}

type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type cliProc struct {
	cmd    *exec.Cmd
	stdout *syncBuffer
	stderr *syncBuffer
	waited chan struct{}
}

var cliURLPattern = regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+`)

func startCLI(t *testing.T, args ...string) *cliProc {
	t.Helper()
	cmd := exec.Command(cliBinary(t), args...)
	p := &cliProc{cmd: cmd, stdout: &syncBuffer{}, stderr: &syncBuffer{}, waited: make(chan struct{})}
	cmd.Stdout = p.stdout
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start cli: %v", err)
	}
	go func() {
		_ = cmd.Wait()
		close(p.waited)
	}()
	t.Cleanup(func() {
		select {
		case <-p.waited:
			return
		default:
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-p.waited:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			// cmd.Wait may stay blocked if a handoff child inherited the pipes;
			// never block the test binary indefinitely on it.
			select {
			case <-p.waited:
			case <-time.After(2 * time.Second):
			}
		}
	})
	return p
}

func (p *cliProc) waitURL(t *testing.T) string {
	t.Helper()
	if !waitFor(t, 10*time.Second, func() bool { return cliURLPattern.MatchString(p.stdout.String()) }) {
		t.Fatalf("server did not print URL; stdout=%q stderr=%q", p.stdout.String(), p.stderr.String())
	}
	return cliURLPattern.FindString(p.stdout.String())
}

func tryGet(url string) (int, bool) {
	client := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := client.Get(url)
	if err != nil {
		return 0, false
	}
	_ = resp.Body.Close()
	return resp.StatusCode, true
}

func TestServe_DryRun_Validation(t *testing.T) {
	valid := writeSpec(t, simpleOrdersSpec)
	if _, stderr, code := runCLI(t, "serve", "--dry-run", valid); code != 0 {
		t.Errorf("expected exit 0 for valid spec, got %d (stderr=%s)", code, stderr)
	}

	invalid := filepath.Join(t.TempDir(), "invalid.yaml")
	if err := os.WriteFile(invalid, []byte("openapi: 3.0.3\npaths: [broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, code := runCLI(t, "serve", "--dry-run", invalid); code != 3 {
		t.Errorf("expected exit 3 for invalid spec, got %d", code)
	}
}

func TestServe_EphemeralPort0_QuietMode_Discovery(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	p := startCLI(t, "serve", specPath, "-p", "0", "-q")

	base := p.waitURL(t)
	code, ok := tryGet(base + "/orders")
	if !ok || code != 200 {
		t.Fatalf("expected 200 from discovered URL, got ok=%v code=%d", ok, code)
	}
	if got := len(cliURLPattern.FindAllString(p.stdout.String(), -1)); got != 1 {
		t.Errorf("expected a single clean URL line in quiet mode, got %d", got)
	}
}

func TestServe_NonInteractiveStdin_EOF(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	p := startCLI(t, "serve", specPath, "-p", "0", "-q")
	_ = p.waitURL(t)

	time.Sleep(300 * time.Millisecond)
	select {
	case <-p.waited:
		t.Fatalf("server exited on stdin EOF; stderr=%s", p.stderr.String())
	default:
	}
}

func TestServe_StartupBanner_LAN_IP_Display(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	p := startCLI(t, "serve", specPath, "-p", "0")

	if !waitFor(t, 10*time.Second, func() bool { return strings.Contains(p.stdout.String(), "📍 Local:") }) {
		t.Fatalf("banner not rendered; stdout=%q", p.stdout.String())
	}
	ipPattern := regexp.MustCompile(`http://(127\.0\.0\.1|192\.168\.\d+\.\d+|10\.\d+\.\d+\.\d+|172\.(1[6-9]|2\d|3[01])\.\d+\.\d+):\d+`)
	if !ipPattern.MatchString(p.stdout.String()) {
		t.Errorf("expected valid local/LAN URL in banner, got %q", p.stdout.String())
	}
}

func TestServe_Signal_SIGHUP_HotReload(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	p := startCLI(t, "serve", specPath, "-p", "0", "-q")
	base := p.waitURL(t)

	updated := strings.Replace(simpleOrdersSpec, "paths:\n", "paths:\n  /ping:\n    get:\n      responses:\n        \"200\":\n          description: OK\n", 1)
	if err := os.WriteFile(specPath, []byte(updated), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.cmd.Process.Signal(syscall.SIGHUP); err != nil {
		t.Fatalf("send SIGHUP: %v", err)
	}

	reloaded := waitFor(t, 8*time.Second, func() bool {
		code, ok := tryGet(base + "/ping")
		return ok && code == 200
	})
	if !reloaded {
		t.Errorf("expected SIGHUP hot-reload to mount /ping; stderr=%s", p.stderr.String())
	}
	select {
	case <-p.waited:
		t.Error("server terminated on SIGHUP instead of reloading")
	default:
	}
}

func TestServe_Plaintext_Port_TLS_ClientHello_Warning(t *testing.T) {
	specPath := writeSpec(t, simpleOrdersSpec)
	p := startCLI(t, "serve", specPath, "-p", "0", "-q")
	base := p.waitURL(t)

	port := base[strings.LastIndex(base, ":")+1:]
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	_, _ = conn.Write([]byte{0x16, 0x03, 0x01, 0x00, 0x05, 'h', 'e', 'l', 'l', 'o'})
	warned := waitFor(t, 5*time.Second, func() bool {
		return strings.Contains(p.stderr.String(), "HTTPS on Plaintext Port")
	})
	_ = conn.Close()
	if !warned {
		t.Errorf("expected TLS ClientHello warning; stderr=%s", p.stderr.String())
	}
}

func TestServe_CorporateProxy_Environment_Compliance(t *testing.T) {
	tr := newRemoteTransport(false, "")
	if tr.Proxy == nil {
		t.Fatal("expected ProxyFromEnvironment on remote spec transport")
	}
	if insecure := newRemoteTransport(true, ""); insecure.TLSClientConfig == nil {
		t.Error("expected TLS configuration when --insecure is enabled")
	}
	req, err := http.NewRequest("GET", "http://example.invalid/spec.yaml", nil)
	if err != nil {
		t.Fatal(err)
	}
	// The function must be callable without panicking; environment resolution is
	// delegated to net/http (HTTP_PROXY / HTTPS_PROXY / NO_PROXY).
	_, _ = tr.Proxy(req)
}
