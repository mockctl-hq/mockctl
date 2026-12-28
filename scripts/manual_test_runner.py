#!/data/data/com.termux/files/usr/bin/env python3
"""
Mock:ctl Master Functional Verification Test Runner
Parses and executes tests from IMP-009-MANUAL-TESTING-GUIDE.md
"""

import os
import sys
import time
import signal
import socket
import argparse
import subprocess
import atexit
import re
import shlex
from datetime import datetime

# ANSI Color Codes
GREEN = "\033[32m"
RED = "\033[31m"
YELLOW = "\033[33m"
CYAN = "\033[36m"
BOLD = "\033[1m"
RESET = "\033[0m"

BASE_DIR = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
GUIDE_PATH = os.path.join(BASE_DIR, "IMP-009-MANUAL-TESTING-GUIDE.md")
RESULTS_DIR = os.path.join(BASE_DIR, "test_results")
PASSED_LOG = os.path.join(RESULTS_DIR, "tests_passed.log")
FAILED_LOG = os.path.join(RESULTS_DIR, "tests_failed.log")
SUMMARY_LOG = os.path.join(RESULTS_DIR, "summary.txt")

def is_port_open(port):
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.settimeout(0.15)
        return s.connect_ex(("127.0.0.1", port)) == 0

def kill_port(port):
    try:
        subprocess.run(f"fuser -k -9 {port}/tcp", shell=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    except Exception:
        pass

# Token the runner injects on /__mockctl/* calls (EDL-058): servers are
# started with this env token unless a recipe passes --admin-token itself
# (flag wins server-side; runner tracks the effective value per start).
MANUAL_ADMIN_TOKEN = "manual-test-token"

class ServerProcess:
    def __init__(self, binary, port):
        self.binary = binary
        self.port = port
        self.proc = None
        self.current_spec = None
        self.current_flags = None
        self.effective_admin_token = MANUAL_ADMIN_TOKEN

    def start(self, spec, extra_flags=None, env=None, timeout=6.0):
        # Check if already running with same spec and flags
        if self.proc and self.proc.poll() is None:
            if self.current_spec == spec and self.current_flags == extra_flags and is_port_open(self.port):
                return True
        self.stop()
        
        full_spec_path = os.path.join(BASE_DIR, spec) if not os.path.isabs(spec) else spec
        cmd = [self.binary, "serve", full_spec_path, "-p", str(self.port)]
        if extra_flags:
            cmd.extend(extra_flags)

        proc_env = os.environ.copy()
        proc_env.setdefault("MOCKCTL_ADMIN_TOKEN", MANUAL_ADMIN_TOKEN)
        if env:
            proc_env.update(env)
        # Track the token the server will actually enforce: explicit
        # --admin-token flag > env param > runner default env.
        self.effective_admin_token = proc_env.get("MOCKCTL_ADMIN_TOKEN", MANUAL_ADMIN_TOKEN)
        if extra_flags and "--admin-token" in extra_flags:
            idx = extra_flags.index("--admin-token")
            if idx + 1 < len(extra_flags):
                self.effective_admin_token = extra_flags[idx + 1]

        self.proc = subprocess.Popen(
            cmd,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
            preexec_fn=os.setsid,
            env=proc_env,
            cwd=BASE_DIR
        )
        self.current_spec = spec
        self.current_flags = extra_flags

        start_time = time.time()
        while time.time() - start_time < timeout:
            if is_port_open(self.port):
                return True
            if self.proc.poll() is not None:
                return False
            time.sleep(0.04)

        return is_port_open(self.port)

    def stop(self):
        if self.proc:
            try:
                os.killpg(os.getpgid(self.proc.pid), signal.SIGTERM)
                self.proc.wait(timeout=1.0)
            except Exception:
                try:
                    os.killpg(os.getpgid(self.proc.pid), signal.SIGKILL)
                except Exception:
                    pass
            self.proc = None
        kill_port(self.port)
        self.current_spec = None
        self.current_flags = None
        time.sleep(0.03)

class TestRunner:
    def __init__(self, port=8180):
        self.port = port
        self.binary = os.path.join(BASE_DIR, "bin", "mockctl")
        self.server = ServerProcess(self.binary, port)
        self.passed_count = 0
        self.failed_count = 0
        self.skipped_count = 0
        self.section_stats = {}
        self.failures = []

        os.makedirs(RESULTS_DIR, exist_ok=True)
        # Initialize log files
        with open(PASSED_LOG, "w") as f:
            f.write(f"=== Mock:ctl Passed Tests Log ({datetime.now().isoformat()}) ===\n\n")
        with open(FAILED_LOG, "w") as f:
            f.write(f"=== Mock:ctl Failed Tests Log ({datetime.now().isoformat()}) ===\n\n")

        atexit.register(self.cleanup)
        signal.signal(signal.SIGINT, self.handle_interrupt)
        signal.signal(signal.SIGTERM, self.handle_interrupt)

    def handle_interrupt(self, signum, frame):
        print(f"\n{YELLOW}[!] Test run interrupted by user. Cleaning up...{RESET}")
        self.cleanup()
        sys.exit(130)

    def cleanup(self):
        self.server.stop()

    def ensure_binary(self):
        # Always rebuild: a stale bin/mockctl silently tests old code.
        if True:
            print(f"{CYAN}[*] Compiling mockctl binary...{RESET}")
            res = subprocess.run(
                ["go", "build", "-o", self.binary, "./cmd/mockctl"],
                cwd=BASE_DIR,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                env=dict(os.environ, CGO_ENABLED="0")
            )
            if res.returncode != 0:
                print(f"{RED}[ERROR] Binary compilation failed:{RESET}\n{res.stderr}")
                sys.exit(1)

    def log_pass(self, test_id, title, command, output, duration_ms):
        self.passed_count += 1
        with open(PASSED_LOG, "a") as f:
            f.write(f"[{datetime.now().strftime('%H:%M:%S')}] PASS: {test_id} - {title} ({duration_ms:.1f}ms)\n")
            f.write(f"Command: {command}\n")
            f.write(f"Output:\n{output.strip()}\n")
            f.write("-" * 70 + "\n\n")

    def log_fail(self, test_id, title, command, expected, actual, duration_ms):
        self.failed_count += 1
        self.failures.append((test_id, title, expected, actual))
        with open(FAILED_LOG, "a") as f:
            f.write(f"[{datetime.now().strftime('%H:%M:%S')}] FAIL: {test_id} - {title} ({duration_ms:.1f}ms)\n")
            f.write(f"Command:  {command}\n")
            f.write(f"Expected: {expected}\n")
            f.write(f"Actual:\n{actual.strip()}\n")
            f.write("=" * 70 + "\n\n")

    def record_section_stat(self, section, passed, total):
        self.section_stats[section] = (passed, total)

    def run_cli_test(self, test_id, title, cmd_args, expected_code=0, expected_pattern=None):
        t0 = time.time()
        res = subprocess.run(
            cmd_args,
            cwd=BASE_DIR,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE
        )
        duration = (time.time() - t0) * 1000
        combined_output = ((res.stdout or b"") + b"\n" + (res.stderr or b"")).decode("utf-8", errors="replace")
        
        passed = (res.returncode == expected_code)
        if passed and expected_pattern:
            if not re.search(expected_pattern, combined_output, re.IGNORECASE | re.DOTALL):
                passed = False

        cmd_str = " ".join(cmd_args)
        if passed:
            print(f"  {GREEN}[PASS]{RESET} {test_id} {title} ({duration:.1f}ms)")
            self.log_pass(test_id, title, cmd_str, combined_output, duration)
            return True
        else:
            exp_str = f"Exit code {expected_code}" + (f", Pattern: '{expected_pattern}'" if expected_pattern else "")
            print(f"  {RED}[FAIL]{RESET} {test_id} {title} (Got code {res.returncode})")
            self.log_fail(test_id, title, cmd_str, exp_str, combined_output, duration)
            return False

    def run_curl_command(self, curl_cmd_str, target_port=None, admin_auth=True):
        port = target_port or self.port
        # Rewrite localhost / 127.0.0.1 ports to isolated test port, preserving external services
        def replace_port(match):
            p = int(match.group(1))
            if p in (3000, 8888, 9050, 9999):
                return match.group(0)
            return f"http://127.0.0.1:{port}"

        cmd_str = re.sub(r'https?://(?:localhost|127\.0\.0\.1):(\d+)', replace_port, curl_cmd_str)

        # Auto-quote unquoted URLs with query parameters & brackets to prevent shell backgrounding
        cmd_str = re.sub(r'(?<![\'"])((?:http://|https://)[^\s\'"]+[\?&][^\s\'"]+)(?![\'"])', r"'\1'", cmd_str)
        
        # Ensure curl runs quietly with -s -S (show errors), globoff -g, and a 3-second safety max-time directly on curl
        def inject_curl_flags(match):
            flags = ["-s", "-S", "-g", "--max-time 3"]
            if "| jq" not in cmd_str and "|jq" not in cmd_str and "| grep" not in cmd_str:
                flags.append("-i")
            # EDL-058/Batch 3 contract: admin calls need the bearer token
            # (mutating loopback) + Accept-Version: v1, unless the caller
            # already sets Authorization or explicitly opts out
            # (admin_auth=False) for negative-auth checks.
            if admin_auth and "/__mockctl/" in cmd_str:
                if "Authorization:" not in cmd_str:
                    flags.append(f'-H "Authorization: Bearer {self.server.effective_admin_token}"')
                if "Accept-Version" not in cmd_str:
                    flags.append('-H "Accept-Version: v1"')
            return f"curl {' '.join(flags)} "

        cmd_str = re.sub(r'\bcurl\s+', inject_curl_flags, cmd_str)

        t0 = time.time()
        try:
            res = subprocess.run(
                cmd_str,
                shell=True,
                cwd=BASE_DIR,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                timeout=4.0
            )
            raw_out = (res.stdout or b"") + b"\n" + (res.stderr or b"")
            output = raw_out.decode("utf-8", errors="replace")
        except subprocess.TimeoutExpired:
            output = "HTTP/1.1 408 Request Timeout (Client timeout exceeded)"
        duration = (time.time() - t0) * 1000
        return output, duration, cmd_str

    def run_recipe_test(self, test_id, title, spec, extra_flags, steps):
        """
        Starts the server with spec, runs all steps, validates expected patterns.
        """
        if test_id == "6.132":
            pk_path = os.path.join(BASE_DIR, "testdata", "test_numeric_pk.json")
            try:
                with open(pk_path, "w") as f:
                    f.write('{\n  "products": [\n    {\n      "productId": 42,\n      "name": "Coerced Widget",\n      "price": 19.99\n    }\n  ]\n}\n')
            except Exception:
                pass

        ok = self.server.start(spec, extra_flags=extra_flags)
        if not ok:
            print(f"  {RED}[FAIL]{RESET} {test_id} {title} (Server failed to bind on port {self.port})")
            self.log_fail(test_id, title, f"mockctl serve {spec} -p {self.port}", "Server listening", "Server startup failed or timeout", 0)
            return False

        # Reset server state store before running recipe to avoid 409 Conflict from previous test data
        try:
            subprocess.run(
                f'curl -s -X POST http://127.0.0.1:{self.port}/__mockctl/reset -H "Authorization: Bearer {self.server.effective_admin_token}" -H "Accept-Version: v1"', 
                shell=True,
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=1.0
            )
        except Exception:
            pass

        all_steps_passed = True
        step_outputs = []

        for idx, step in enumerate(steps):
            curl_cmd = step["cmd"]
            expected = step["expected"]
            # Steps that expect an auth rejection must run unauthenticated.
            step_admin_auth = "401" not in expected

            # Check if step indicates restarting server with different flags
            server_cmd_m = re.search(r'mockctl\s+serve\s+([^\n]+)', curl_cmd)
            if server_cmd_m:
                try:
                    s_tokens = shlex.split(server_cmd_m.group(1))
                except Exception:
                    s_tokens = server_cmd_m.group(1).split()
                new_spec = None
                new_flags = []
                skip = False
                for t in s_tokens:
                    if skip:
                        skip = False
                        continue
                    if t in ("-p", "--port"):
                        skip = True
                        continue
                    if t.endswith(".yaml") or t.endswith(".yml"):
                        new_spec = t
                    elif not t.startswith("#") and not t.startswith("&"):
                        new_flags.append(t.strip("`"))
                self.server.start(new_spec or spec, extra_flags=new_flags)

            output, duration, actual_cmd = self.run_curl_command(curl_cmd, admin_auth=step_admin_auth)

            # Extract HTTP status code from first line
            status_match = re.search(r'HTTP/[0-9\.]+\s+([0-9]{3})', output)
            actual_status = int(status_match.group(1)) if status_match else None

            # Determine expected status codes from expected string (e.g. "HTTP/1.1 200 OK", "200 or 401")
            exp_statuses = [int(s) for s in re.findall(r'(?<![\.\d])([1-5][0-9]{2})(?![\.\d])', expected)]

            step_passed = True
            if exp_statuses and actual_status:
                if actual_status not in exp_statuses:
                    step_passed = False
            elif expected:
                clean_exp = expected.replace("HTTP/1.1 ", "").strip()
                pat = re.escape(clean_exp).replace(r'\.\.\.', '.*')
                if not re.search(pat, output, re.DOTALL):
                    step_passed = False

            step_outputs.append(f"Step {idx+1}: {actual_cmd}\nStatus: {actual_status} (Expected: {exp_statuses})\n{output}")

            if not step_passed:
                all_steps_passed = False
                self.log_fail(f"{test_id}.{idx+1}", f"{title} (Step {idx+1})", actual_cmd, expected, output, duration)

        if test_id == "6.132":
            pk_path = os.path.join(BASE_DIR, "testdata", "test_numeric_pk.json")
            try:
                with open(pk_path, "w") as f:
                    f.write('{\n  "products": [\n    {\n      "productId": 42,\n      "name": "Coerced Widget",\n      "price": 19.99\n    }\n  ]\n}\n')
            except Exception:
                pass

        combined_output = "\n\n".join(step_outputs)
        if all_steps_passed:
            first_line = combined_output.splitlines()[1] if len(combined_output.splitlines()) > 1 else ""
            status_tag = first_line[:20] if first_line else "200 OK"
            print(f"  {GREEN}[PASS]{RESET} {test_id} {title} -> {status_tag}")
            self.log_pass(test_id, title, steps[0]["cmd"], combined_output, 10.0)
            return True
        else:
            print(f"  {RED}[FAIL]{RESET} {test_id} {title}")
            return False

    def finish_summary(self, total_time):
        self.server.stop()
        total_executed = self.passed_count + self.failed_count
        pass_pct = (self.passed_count / total_executed * 100) if total_executed > 0 else 0

        summary_content = [
            "=" * 70,
            f" MOCK:CTL MASTER TEST SUITE EXECUTION SUMMARY",
            f" Generated: {datetime.now().strftime('%Y-%m-%d %H:%M:%S')}",
            "=" * 70,
            f" Total Tests Run:   {total_executed}",
            f" Passed:            {self.passed_count} ({pass_pct:.1f}%)",
            f" Failed:            {self.failed_count}",
            f" Total Time:        {total_time:.2f}s",
            "-" * 70,
            " Section Breakdown:"
        ]
        for sec, (p, tot) in sorted(self.section_stats.items()):
            summary_content.append(f"   Section {sec:<20}: {p:>3} / {tot:>3} Passed")

        summary_content.append("-" * 70)
        if self.failures:
            summary_content.append(" Failed Tests Details:")
            for fid, ftitle, fexp, factual in self.failures:
                first_actual = factual.strip().splitlines()[0] if factual.strip() else "Empty response"
                summary_content.append(f"   [FAIL] {fid} {ftitle}")
                summary_content.append(f"          Expected: {fexp}")
                summary_content.append(f"          Actual:   {first_actual[:100]}")
        else:
            summary_content.append(" 🎉 ALL TESTS PASSED! ZERO REGRESSIONS DETECTED.")
        summary_content.append("=" * 70)

        summary_text = "\n".join(summary_content)
        with open(SUMMARY_LOG, "w") as f:
            f.write(summary_text + "\n")

        print("\n" + summary_text)
        print(f"\n{CYAN}Detailed Logs Saved To:{RESET}")
        print(f"  Passed Log: {BOLD}{PASSED_LOG}{RESET}")
        print(f"  Failed Log: {BOLD}{FAILED_LOG}{RESET}")
        print(f"  Summary:    {BOLD}{SUMMARY_LOG}{RESET}\n")

# Parser for Section 6 recipes
def parse_markdown_recipes(guide_path):
    with open(guide_path, "r", encoding="utf-8") as f:
        lines = f.readlines()

    subsections = []
    cur_sub = None
    cur_step = None
    state = "none"
    code_lines = []

    for line in lines:
        m = re.match(r'^###\s+([0-9]+\.[0-9]+)\s+(.+)', line)
        if m:
            if cur_step and cur_sub:
                cur_sub['steps'].append(cur_step)
                cur_step = None
            if cur_sub:
                subsections.append(cur_sub)
            cur_sub = {
                'id': m.group(1),
                'title': m.group(2).strip(),
                'spec': '',
                'server_flags': [],
                'steps': []
            }
            state = "none"
            continue

        if not cur_sub:
            continue

        if 'Target Spec File:' in line:
            spec_m = re.search(r'([a-zA-Z0-9_\-\./]+\.yaml)', line)
            if spec_m:
                cur_sub['spec'] = spec_m.group(1)
            continue

        if 'Server Startup Command:' in line:
            state = "server_cmd_wait"
            code_lines = []
            continue

        if state == "server_cmd_wait" and "```" in line:
            state = "server_cmd_body"
            continue

        if state == "server_cmd_body":
            if "```" in line:
                # Strip continuation backslashes before joining, else shlex
                # turns "\ " into a leading space on the next flag token.
                cmd_line = " ".join(l.strip().rstrip("\\") for l in code_lines)
                flags = []
                try:
                    tokens = shlex.split(cmd_line)
                except Exception:
                    tokens = cmd_line.split()
                skip_next = False
                for token in tokens:
                    if skip_next:
                        skip_next = False
                        continue
                    if token in ("./bin/mockctl", "mockctl", "serve", "run", "&"):
                        continue
                    if cur_sub['spec'] and (token == cur_sub['spec'] or token == cur_sub['spec'].split('/')[-1]):
                        continue
                    if not cur_sub['spec'] and (token.endswith(".yaml") or token.endswith(".yml")):
                        continue
                    if token in ("-p", "--port"):
                        skip_next = True
                        continue
                    # Remove surrounding backticks if present from markdown typos
                    token = token.strip().strip("`")
                    if token:
                        flags.append(token)
                cur_sub['server_flags'] = flags
                state = "none"
            else:
                code_lines.append(line.strip())
            continue

        step_m = re.search(r'(\*\*(?:Step\s+[0-9]+|Test Command|Execution Command|Verification Command|Seed)[^\*]*\*\*)', line)
        if step_m:
            if cur_step:
                cur_sub['steps'].append(cur_step)
            cur_step = {
                'label': step_m.group(1),
                'cmd': '',
                'expected': ''
            }
            state = "step_wait"
            code_lines = []
            continue

        if state == "step_wait" and "```" in line:
            state = "step_body"
            continue

        if state == "step_body":
            if "```" in line:
                if cur_step:
                    cmd_parts = []
                    curr_line = []
                    for cl in code_lines:
                        cls = cl.strip()
                        if not cls:
                            continue
                        if cls.endswith('\\'):
                            curr_line.append(cls[:-1].strip())
                        else:
                            curr_line.append(cls)
                            cmd_parts.append(" ".join(curr_line))
                            curr_line = []
                    if curr_line:
                        cmd_parts.append(" ".join(curr_line))
                    cur_step['cmd'] = "\n".join(cmd_parts)
                state = "none"
            else:
                code_lines.append(line.strip())
            continue

        if cur_step and 'Expected Response' in line:
            exp_m = re.search(r'`([^`]+)`', line)
            if exp_m:
                cur_step['expected'] = exp_m.group(1).strip()
            continue

    if cur_step and cur_sub:
        cur_sub['steps'].append(cur_step)
    if cur_sub:
        subsections.append(cur_sub)

    return subsections


from suites_cli_flags import run_section_1, run_section_4, run_section_5, run_section_13
from suites_recipes import run_section_6, run_section_7, run_section_8, run_section_9

def main():
    parser = argparse.ArgumentParser(
        description="Mock:ctl Master Functional Verification Test Runner",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""
Examples:
  ./run_manual_tests.sh               # Run all test suites
  ./run_manual_tests.sh --section 5   # Run Section 5 (CLI Flags & Env Vars)
  ./run_manual_tests.sh --section 6   # Run Section 6 (RFC Protocols)
  ./run_manual_tests.sh --section 8   # Run Section 8 (Stateful CRUD)
  ./run_manual_tests.sh --section 9   # Run Section 9 (Management APIs)
  ./run_manual_tests.sh --port 8200   # Use custom isolated port
        """
    )
    parser.add_argument(
        "-s", "--section",
        default="all",
        help="Section to run: all, 1, 4, 5, 6, 7, 8, 9, 13 (default: all)"
    )
    parser.add_argument(
        "-p", "--port",
        type=int,
        default=8180,
        help="Isolated port to bind mockctl test instances to (default: 8180)"
    )
    parser.add_argument(
        "--list",
        action="store_true",
        help="List available test sections and exit"
    )

    args = parser.parse_args()

    if args.list:
        print("\nAvailable Mock:ctl Functional Test Sections:")
        print("  1   - Executive Architecture & Binary Verification")
        print("  4   - TOCTOU Port Allocation & Dual-Stack Resolution")
        print("  5   - Complete CLI Flags & 12-Factor Env Vars (61 Flags)")
        print("  6   - HTTP Protocol Semantics & RFC Compliance (327 Edge Cases)")
        print("  7   - Multi-File $ref, Symlinks & Base Path Overrides")
        print("  8   - Stateful Simulation, CRUD, Slicing & Sorting")
        print("  9   - Built-in CI/CD Management APIs (/__mockctl/*)")
        print("  13  - Standard UNIX Exit Codes & Error Taxonomy")
        print("  all - Run ALL sections in sequence\n")
        return

    runner = TestRunner(port=args.port)
    runner.ensure_binary()

    t_start = time.time()
    sec = str(args.section).lower().replace("s", "")

    print(f"\n{BOLD}{CYAN}======================================================================{RESET}")
    print(f"{BOLD}{CYAN} 🚀 MOCK:CTL MASTER FUNCTIONAL VERIFICATION RUNNER{RESET}")
    print(f"{CYAN} Source Spec:  IMP-009-MANUAL-TESTING-GUIDE.md{RESET}")
    print(f"{CYAN} Target Port:  {args.port} (Isolated){RESET}")
    print(f"{CYAN} Results Dir:  {RESULTS_DIR}{RESET}")
    print(f"{BOLD}{CYAN}======================================================================{RESET}")

    if sec in ("all", "1"):
        run_section_1(runner)
    if sec in ("all", "4"):
        run_section_4(runner)
    if sec in ("all", "5"):
        run_section_5(runner)
    if sec in ("all", "6"):
        print(f"\n{CYAN}[*] Parsing Section 6 recipes from markdown guide...{RESET}")
        recipes = parse_markdown_recipes(GUIDE_PATH)
        run_section_6(runner, recipes)
    if sec in ("all", "7"):
        run_section_7(runner)
    if sec in ("all", "8"):
        run_section_8(runner)
    if sec in ("all", "9"):
        run_section_9(runner)
    if sec in ("all", "13"):
        run_section_13(runner)

    t_total = time.time() - t_start
    runner.finish_summary(t_total)

    if runner.failed_count > 0:
        sys.exit(1)
    else:
        sys.exit(0)

if __name__ == "__main__":
    main()
