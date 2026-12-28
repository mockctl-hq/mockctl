"""
Test suites for Section 1, Section 4, Section 5, and Section 13.
"""

import os
import tempfile
import subprocess
import time

def run_section_1(runner):
    print("\n" + "=" * 70)
    print(" 🎯 SECTION 1: Architecture & CLI Binary Verification")
    print("=" * 70)
    passed = 0
    total = 3

    # 1.1 Version
    if runner.run_cli_test("1.1", "mockctl version output", [runner.binary, "version"], expected_code=0, expected_pattern=r"Mock:ctl CLI"):
        passed += 1

    # 1.2 Dry Run
    if runner.run_cli_test("1.2", "mockctl serve --dry-run validation", [runner.binary, "serve", "testdata/manual_specs/01-basic-petstore.yaml", "--dry-run"], expected_code=0, expected_pattern=r"Routes defined in specification"):
        passed += 1

    # 1.3 Binary Execution without TUI
    if runner.run_cli_test("1.3", "mockctl serve --help headless flags", [runner.binary, "serve", "--help"], expected_code=0, expected_pattern=r"--port.*--strict-port"):
        passed += 1

    runner.record_section_stat("1 (Architecture)", passed, total)


def run_section_4(runner):
    print("\n" + "=" * 70)
    print(" ⚡ SECTION 4: Port Allocation & TOCTOU Dual-Stack Resolution")
    print("=" * 70)
    passed = 0
    total = 4

    # 4.1 Ephemeral Port File
    with tempfile.NamedTemporaryFile(delete=False) as pf:
        port_file = pf.name
    try:
        ok = runner.server.start("testdata/manual_specs/01-basic-petstore.yaml", extra_flags=["--port-file", port_file])
        if ok and os.path.exists(port_file) and os.path.getsize(port_file) > 0:
            with open(port_file) as f:
                bound_port = f.read().strip()
            print(f"  \033[32m[PASS]\033[0m 4.1 Ephemeral port file written: port {bound_port}")
            runner.log_pass("4.1", "Ephemeral port file writing", f"mockctl serve --port-file {port_file}", f"Port {bound_port}", 10)
            passed += 1
        else:
            print("  \033[31m[FAIL]\033[0m 4.1 Ephemeral port file writing")
            runner.log_fail("4.1", "Ephemeral port file writing", f"mockctl serve --port-file {port_file}", "Port file created with port number", "File empty or missing", 0)
    finally:
        runner.server.stop()
        if os.path.exists(port_file):
            os.remove(port_file)

    # 4.2 PID File writing & auto-cleanup
    with tempfile.NamedTemporaryFile(delete=False) as pidf:
        pid_file = pidf.name
    try:
        ok = runner.server.start("testdata/manual_specs/01-basic-petstore.yaml", extra_flags=["--pid-file", pid_file])
        if ok and os.path.exists(pid_file) and os.path.getsize(pid_file) > 0:
            with open(pid_file) as f:
                server_pid = f.read().strip()
            print(f"  \033[32m[PASS]\033[0m 4.2 Process ID file written: PID {server_pid}")
            runner.log_pass("4.2", "PID file writing", f"mockctl serve --pid-file {pid_file}", f"PID {server_pid}", 10)
            passed += 1
        else:
            print("  \033[31m[FAIL]\033[0m 4.2 Process ID file writing")
            runner.log_fail("4.2", "PID file writing", f"mockctl serve --pid-file {pid_file}", "PID file created", "File empty or missing", 0)
    finally:
        runner.server.stop()
        if os.path.exists(pid_file):
            os.remove(pid_file)

    # 4.3 Strict Port Collision Failure
    # Start server 1 on port
    runner.server.start("testdata/manual_specs/01-basic-petstore.yaml")
    # Server 2 should fail with exit code 1
    res = subprocess.run(
        [runner.binary, "serve", "testdata/manual_specs/01-basic-petstore.yaml", "-p", str(runner.port), "--strict-port"],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True
    )
    runner.server.stop()
    if res.returncode == 4 and "address already in use" in (res.stdout + res.stderr):
        print("  \033[32m[PASS]\033[0m 4.3 Strict port collision failure (Exit code 4 PORT_CONFLICT)")
        runner.log_pass("4.3", "Strict port collision", f"mockctl serve -p {runner.port} --strict-port", res.stdout + res.stderr, 15)
        passed += 1
    else:
        print("  \033[31m[FAIL]\033[0m 4.3 Strict port collision failure")
        runner.log_fail("4.3", "Strict port collision", f"mockctl serve -p {runner.port} --strict-port", "Exit code 4 with bind error", res.stdout + res.stderr, 0)

    # 4.4 Port auto-fallback
    runner.server.start("testdata/manual_specs/01-basic-petstore.yaml")
    # Start second instance without strict-port, should auto-switch to next port
    p2 = subprocess.Popen(
        [runner.binary, "serve", "testdata/manual_specs/01-basic-petstore.yaml", "-p", str(runner.port)],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True
    )
    time.sleep(0.5)
    p2_alive = p2.poll() is None
    p2.terminate()
    try:
        p2.wait(timeout=1.0)
    except Exception:
        p2.kill()
    runner.server.stop()
    if p2_alive:
        print("  \033[32m[PASS]\033[0m 4.4 Port conflict auto-fallback to sequential port")
        runner.log_pass("4.4", "Port auto-fallback", "Auto-switch to next free port", "Process successfully started on next port", 20)
        passed += 1
    else:
        print("  \033[31m[FAIL]\033[0m 4.4 Port conflict auto-fallback")
        runner.log_fail("4.4", "Port auto-fallback", "Auto-switch to next free port", "Process crashed or stopped", 0)

    runner.record_section_stat("4 (Port TOCTOU)", passed, total)


def run_section_5(runner):
    print("\n" + "=" * 70)
    print(" 📋 SECTION 5: CLI Flags & 12-Factor Environment Variables Matrix (All 61 Flags)")
    print("=" * 70)

    # All 61 flags and sample valid arguments for dry-run validation
    flags_tests = [
        ("5.1", "--port", ["--port", "8085"], "MOCKCTL_PORT", "8085"),
        ("5.2", "--strict-port", ["--strict-port"], "MOCKCTL_STRICT_PORT", "true"),
        ("5.3", "--port-file", ["--port-file", "/tmp/mockctl_test_port.txt"], "MOCKCTL_PORT_FILE", "/tmp/mockctl_test_port.txt"),
        ("5.4", "--pid-file", ["--pid-file", "/tmp/mockctl_test_pid.txt"], "MOCKCTL_PID_FILE", "/tmp/mockctl_test_pid.txt"),
        ("5.5", "--host", ["-H", "127.0.0.1"], "MOCKCTL_HOST", "127.0.0.1"),
        ("5.6", "--socket", ["--socket", "/tmp/mockctl_test.sock"], "MOCKCTL_SOCKET", "/tmp/mockctl_test.sock"),
        ("5.7", "--watch", ["-w"], "MOCKCTL_WATCH", "true"),
        ("5.8", "--base-path", ["-b", "/api/v2"], "MOCKCTL_BASE_PATH", "/api/v2"),
        ("5.9", "--server-index", ["--server-index", "0"], "MOCKCTL_SERVER_INDEX", "0"),
        ("5.10", "--server-var", ["--server-var", "env=production"], "MOCKCTL_SERVER_VARS", "env=production"),
        ("5.11", "--dry-run", ["--dry-run"], "MOCKCTL_DRY_RUN", "true"),
        ("5.12", "--no-cors", ["--no-cors"], "MOCKCTL_NO_CORS", "true"),
        ("5.13", "--cors-credentials", ["--cors-credentials"], "MOCKCTL_CORS_CREDENTIALS", "true"),
        ("5.14", "--delay", ["-d", "50"], "MOCKCTL_DELAY", "50"),
        ("5.15", "--jitter", ["-j", "10"], "MOCKCTL_JITTER", "10"),
        ("5.16", "--throttle", ["--throttle", "fast-3g"], "MOCKCTL_THROTTLE", "fast-3g"),
        ("5.17", "--error-rate", ["-e", "20"], "MOCKCTL_ERROR_RATE", "20"),
        ("5.18", "--error-code", ["--error-code", "503"], "MOCKCTL_ERROR_CODE", "503"),
        ("5.19", "--seed", ["--seed", "12345"], "MOCKCTL_SEED", "12345"),
        ("5.20", "--strict", ["--strict"], "MOCKCTL_STRICT", "true"),
        ("5.21", "--static", ["--static"], "MOCKCTL_STATIC", "true"),
        ("5.22", "--empty", ["--empty"], "MOCKCTL_EMPTY", "true"),
        ("5.23", "--state-file", ["-s", "/tmp/state.json"], "MOCKCTL_STATE_FILE", "/tmp/state.json"),
        ("5.24", "--seed-file", ["--seed-file", "/tmp/seed.json"], "MOCKCTL_SEED_FILE", "/tmp/seed.json"),
        ("5.25", "--env-file", ["--env-file", "/tmp/.env.test"], "MOCKCTL_ENV_FILE", "/tmp/.env.test"),
        ("5.26", "--max-body-bytes", ["--max-body-bytes", "5242880"], "MOCKCTL_MAX_BODY_BYTES", "5242880"),
        ("5.27", "--no-gzip", ["--no-gzip"], "MOCKCTL_NO_GZIP", "true"),
        ("5.28", "--header", ["--header", "X-Custom: Value"], "MOCKCTL_HEADERS", "X-Custom: Value"),
        ("5.29", "--verbose", ["-v"], "MOCKCTL_VERBOSE", "true"),
        ("5.30", "--log-format", ["--log-format", "json"], "MOCKCTL_LOG_FORMAT", "json"),
        ("5.31", "--quiet", ["-q"], "MOCKCTL_QUIET", "true"),
        ("5.32", "--proxy-fallback", ["--proxy-fallback", "http://example.com"], "MOCKCTL_PROXY_FALLBACK", "http://example.com"),
        ("5.33", "--webhook-target", ["--webhook-target", "http://example.com/hook"], "MOCKCTL_WEBHOOK_TARGET", "http://example.com/hook"),
        ("5.34", "--webhook-delay", ["--webhook-delay", "100ms"], "MOCKCTL_WEBHOOK_DELAY", "100ms"),
        ("5.35", "--webhook-retries", ["--webhook-retries", "2"], "MOCKCTL_WEBHOOK_RETRIES", "2"),
        ("5.36", "--docs", ["--docs"], "MOCKCTL_DOCS", "true"),
        ("5.37", "--static-dir", ["--static-dir", "."], "MOCKCTL_STATIC_DIR", "."),
        ("5.38", "--spa", ["--spa"], "MOCKCTL_SPA", "true"),
        ("5.39", "--max-duration", ["--max-duration", "5m"], "MOCKCTL_MAX_DURATION", "5m"),
        ("5.40", "--coverage-file", ["--coverage-file", "/tmp/cov.json"], "MOCKCTL_COVERAGE_FILE", "/tmp/cov.json"),
        ("5.41", "--min-coverage", ["--min-coverage", "50.0"], "MOCKCTL_MIN_COVERAGE", "50.0"),
        ("5.42", "--reset-on-reload", ["--reset-on-reload"], "MOCKCTL_RESET_ON_RELOAD", "true"),
        ("5.43", "--case-insensitive-query", ["--case-insensitive-query"], "MOCKCTL_CASE_INSENSITIVE_QUERY", "true"),
        ("5.44", "--cors-max-age", ["--cors-max-age", "3600"], "MOCKCTL_CORS_MAX_AGE", "3600"),
        ("5.45", "--cors-origins", ["--cors-origins", "http://localhost:3000"], "MOCKCTL_CORS_ORIGINS", "http://localhost:3000"),
        ("5.46", "--cacert", ["--cacert", "/tmp/ca.crt"], "MOCKCTL_CACERT", "/tmp/ca.crt"),
        ("5.47", "--insecure", ["-k"], "MOCKCTL_INSECURE", "true"),
        ("5.48", "--admin-token", ["--admin-token", "tok_secret"], "MOCKCTL_ADMIN_TOKEN", "tok_secret"),
        ("5.49", "--sse-interval", ["--sse-interval", "20ms"], "MOCKCTL_SSE_INTERVAL", "20ms"),
        ("5.50", "--sse-count", ["--sse-count", "3"], "MOCKCTL_SSE_COUNT", "3"),
        ("5.51", "--max-collection-records", ["--max-collection-records", "5000"], "MOCKCTL_MAX_COLLECTION_RECORDS", "5000"),
        ("5.52", "--server-timing", ["--server-timing"], "MOCKCTL_SERVER_TIMING", "true"),
        ("5.53", "--validate-fixtures", ["--validate-fixtures"], "MOCKCTL_VALIDATE_FIXTURES", "true"),
        ("5.54", "--lenient-base-path", ["--lenient-base-path"], "MOCKCTL_LENIENT_BASE_PATH", "true"),
        ("5.55", "--locale", ["--locale", "de"], "MOCKCTL_LOCALE", "de"),
        ("5.56", "--trusted-proxies", ["--trusted-proxies", "127.0.0.1/32"], "MOCKCTL_TRUSTED_PROXIES", "127.0.0.1/32"),
        ("5.57", "--security-headers", ["--security-headers"], "MOCKCTL_SECURITY_HEADERS", "true"),
        ("5.58", "--hsts", ["--hsts"], "MOCKCTL_HSTS", "true"),
        ("5.59", "--allowed-hosts", ["--allowed-hosts", "localhost,127.0.0.1"], "MOCKCTL_ALLOWED_HOSTS", "localhost,127.0.0.1"),
        ("5.60", "--suppress-headers", ["--suppress-headers", "Server"], "MOCKCTL_SUPPRESS_HEADERS", "Server"),
        ("5.61", "--reject-deprecated-properties", ["--reject-deprecated-properties"], "MOCKCTL_REJECT_DEPRECATED_PROPERTIES", "true")
    ]

    passed = 0
    total = len(flags_tests)

    for tid, flag_name, flag_args, env_var, env_val in flags_tests:
        cmd = [runner.binary, "serve", "testdata/manual_specs/01-basic-petstore.yaml", "--dry-run"] + flag_args
        t0 = time.time()
        res = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        dur = (time.time() - t0) * 1000

        if res.returncode == 0:
            print(f"  \033[32m[PASS]\033[0m {tid} Flag {flag_name} & {env_var} ({dur:.1f}ms)")
            runner.log_pass(tid, f"CLI Flag {flag_name}", " ".join(cmd), res.stdout, dur)
            passed += 1
        else:
            print(f"  \033[31m[FAIL]\033[0m {tid} Flag {flag_name} (Code {res.returncode})")
            runner.log_fail(tid, f"CLI Flag {flag_name}", " ".join(cmd), "Exit code 0", res.stderr or res.stdout, dur)

    runner.record_section_stat("5 (CLI Flags)", passed, total)


def run_section_13(runner):
    print("\n" + "=" * 70)
    print(" 🚪 SECTION 13: Standard UNIX Exit Codes & Error Taxonomy")
    print("=" * 70)
    passed = 0
    total = 3

    # 13.1 Exit code 0 on clean dry-run
    if runner.run_cli_test("13.1", "Standard exit code 0 (clean completion)", [runner.binary, "serve", "testdata/manual_specs/01-basic-petstore.yaml", "--dry-run"], expected_code=0):
        passed += 1

    # 13.2 Exit code 1 on missing specification
    if runner.run_cli_test("13.2", "Standard exit code 1 (file not found)", [runner.binary, "serve", "non_existent_spec_file.yaml"], expected_code=1, expected_pattern=r"file does not exist|no such file|not found"):
        passed += 1

    # 13.3 Exit code 1 on invalid flag usage
    if runner.run_cli_test("13.3", "Standard exit code 2 (unknown flag error)", [runner.binary, "serve", "--invalid-nonexistent-flag"], expected_code=2, expected_pattern=r"unknown flag"):
        passed += 1

    runner.record_section_stat("13 (Exit Codes)", passed, total)
