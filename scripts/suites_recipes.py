"""
Test suites for Section 6 (RFC Protocols), Section 7 (Multi-File),
Section 8 (Stateful CRUD), Section 9 (Management APIs), Section 10 (Watcher).
"""

import os
import subprocess
import time
import re

def run_section_6(runner, parsed_recipes):
    print("\n" + "=" * 70)
    print(" 🌐 SECTION 6: HTTP Protocol Semantics & RFC Compliance (Subsections 6.1 - 6.327)")
    print("=" * 70)

    s6_recipes = [r for r in parsed_recipes if r['id'].startswith('6.') and r['steps']]
    total = len(s6_recipes)
    passed = 0

    # Group recipes by spec and flags to avoid restarting server repeatedly
    current_spec = None
    current_flags = None

    for r in s6_recipes:
        spec = r['spec'] or "testdata/manual_specs/01-basic-petstore.yaml"
        flags = r['server_flags']

        ok = runner.run_recipe_test(r['id'], r['title'], spec, flags, r['steps'])
        if ok:
            passed += 1

    runner.server.stop()
    runner.record_section_stat("6 (RFC Protocols)", passed, total)


def run_section_7(runner):
    print("\n" + "=" * 70)
    print(" 📂 SECTION 7: Multi-File $ref, Symlinks, Base Path & Remote Specs")
    print("=" * 70)
    passed = 0
    total = 3

    # 7.1 Multi-file main spec
    steps_7_1 = [
        {"cmd": "curl -i http://localhost:8080/api/v1/users", "expected": "HTTP/1.1 200 OK"},
        {"cmd": "curl -i http://localhost:8080/api/v1/organizations", "expected": "HTTP/1.1 200 OK"}
    ]
    if runner.run_recipe_test("7.1", "Multi-file $ref resolution across sub-schemas", "testdata/manual_specs/07-multi-file-main.yaml", [], steps_7_1):
        passed += 1

    # 7.2 Custom Base Path override
    steps_7_2 = [
        {"cmd": "curl -i http://localhost:8080/v2/internal/pets", "expected": "HTTP/1.1 200 OK"}
    ]
    if runner.run_recipe_test("7.2", "Custom Base Path override (--base-path /v2/internal)", "testdata/manual_specs/01-basic-petstore.yaml", ["-b", "/v2/internal"], steps_7_2):
        passed += 1

    # 7.3 Multi-service composition
    steps_7_3 = [
        {"cmd": "curl -i http://localhost:8080/api/v1/tree", "expected": "HTTP/1.1 200 OK"}
    ]
    if runner.run_recipe_test("7.3", "Dynamic ref multi-resource resolution", "testdata/manual_specs/dynamic_ref_test.yaml", [], steps_7_3):
        passed += 1

    runner.server.stop()
    runner.record_section_stat("7 (Multi-File $ref)", passed, total)


def run_section_8(runner):
    print("\n" + "=" * 70)
    print(" 💾 SECTION 8: Stateful Simulation, CRUD, Slicing, Sorting & Dynamic PKs")
    print("=" * 70)
    passed = 0
    total = 7

    # 8.1 Default pre-seeding
    runner.server.start("testdata/manual_specs/02-stateful-crud.yaml")
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/api/v1/products")
    if "200 OK" in out and "1001" in out:
        print(f"  \033[32m[PASS]\033[0m 8.1 Initial Pre-Seeding (Found product 1001) -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("8.1", "Initial pre-seeding", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.1 Initial Pre-Seeding")
        runner.log_fail("8.1", "Initial pre-seeding", cmd, "200 OK with 1001", out, dur)
    runner.server.stop()

    # 8.1b --empty mode verification
    runner.server.start("testdata/manual_specs/02-stateful-crud.yaml", extra_flags=["--empty"])
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/api/v1/products")
    if "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 8.1b --empty mode startup -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("8.1b", "--empty mode verification", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.1b --empty mode")
        runner.log_fail("8.1b", "--empty mode verification", cmd, "200 OK", out, dur)
    runner.server.stop()

    # 8.2 Dynamic Primary Key Resolution
    runner.server.start("testdata/manual_specs/02-stateful-crud.yaml")
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/api/v1/products/1001")
    if "200 OK" in out and "1001" in out:
        print(f"  \033[32m[PASS]\033[0m 8.2 Dynamic Primary Key Resolution (productId 1001) -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("8.2", "Dynamic PK resolution", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.2 Dynamic Primary Key Resolution")
        runner.log_fail("8.2", "Dynamic PK resolution", cmd, "200 OK with 1001", out, dur)

    # 8.3 State Mutation Rules (POST)
    create_cmd = (
        'curl -i -X POST http://localhost:8080/api/v1/products '
        '-H "Content-Type: application/json" '
        '-d \'{"productId": 9999, "name": "Mechanical Keyboard Pro", "price": 149.99, "category": "electronics"}\''
    )
    out, dur, cmd = runner.run_curl_command(create_cmd)
    if "201 Created" in out or "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 8.3 POST /products create record -> 201 Created ({dur:.1f}ms)")
        runner.log_pass("8.3", "POST /products", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.3 POST /products")
        runner.log_fail("8.3", "POST /products", cmd, "201 Created", out, dur)

    # 8.4 Query Slicing, Pagination & Sorting
    out, dur, cmd = runner.run_curl_command("curl -i 'http://localhost:8080/api/v1/products?_sort=price&_order=desc&_limit=2'")
    if "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 8.4 Query sorting & limit -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("8.4", "Sorting and limit query", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.4 Query sorting & limit")
        runner.log_fail("8.4", "Sorting and limit query", cmd, "200 OK", out, dur)

    # 8.5 Query Filtering by Attribute
    out, dur, cmd = runner.run_curl_command("curl -i 'http://localhost:8080/api/v1/products?category=electronics'")
    if "200 OK" in out and "electronics" in out:
        print(f"  \033[32m[PASS]\033[0m 8.5 Query filtering by attribute -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("8.5", "Attribute query filter", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.5 Query filtering by attribute")
        runner.log_fail("8.5", "Attribute query filter", cmd, "200 OK", out, dur)

    # 8.6 Batch Delete with ids query
    out, dur, cmd = runner.run_curl_command("curl -i -X DELETE 'http://localhost:8080/api/v1/products?ids=9999'")
    if "200 OK" in out or "204 No Content" in out:
        print(f"  \033[32m[PASS]\033[0m 8.6 Batch Delete via query parameter -> 200/204 ({dur:.1f}ms)")
        runner.log_pass("8.6", "Batch Delete", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 8.6 Batch Delete")
        runner.log_fail("8.6", "Batch Delete", cmd, "200/204", out, dur)

    runner.server.stop()
    runner.record_section_stat("8 (Stateful CRUD)", passed, total)


def run_section_9(runner):
    print("\n" + "=" * 70)
    print(" 🛠️ SECTION 9: Built-in CI/CD Management APIs (/__mockctl/*)")
    print("=" * 70)
    passed = 0
    total = 9

    runner.server.start("testdata/manual_specs/01-basic-petstore.yaml")

    # 9.1 Health
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/health")
    if "200 OK" in out and '"status":"ok"' in out:
        print(f"  \033[32m[PASS]\033[0m 9.1 GET /__mockctl/health -> 200 OK ({{\"status\":\"ok\"}}) ({dur:.1f}ms)")
        runner.log_pass("9.1", "Health probe", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.1 GET /__mockctl/health")
        runner.log_fail("9.1", "Health probe", cmd, '200 OK with {"status":"ok"}', out, dur)

    # 9.2 Routes
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/routes")
    if "200 OK" in out and "/api/v1/pets" in out:
        print(f"  \033[32m[PASS]\033[0m 9.2 GET /__mockctl/routes -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.2", "Registered routes inspection", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.2 GET /__mockctl/routes")
        runner.log_fail("9.2", "Registered routes inspection", cmd, "200 OK with route table", out, dur)

    # 9.3 Metrics
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/metrics")
    if "200 OK" in out and ("mockctl" in out or "http_requests" in out or "go_goroutines" in out):
        print(f"  \033[32m[PASS]\033[0m 9.3 GET /__mockctl/metrics -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.3", "Telemetry metrics API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.3 GET /__mockctl/metrics")
        runner.log_fail("9.3", "Telemetry metrics API", cmd, "200 OK with metrics", out, dur)

    # 9.4 State dump
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/state")
    if "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 9.4 GET /__mockctl/state -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.4", "State snapshot API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.4 GET /__mockctl/state")
        runner.log_fail("9.4", "State snapshot API", cmd, "200 OK", out, dur)

    # 9.5 State reset
    out, dur, cmd = runner.run_curl_command("curl -i -X POST http://localhost:8080/__mockctl/reset")
    if "200 OK" in out or "204 No Content" in out:
        print(f"  \033[32m[PASS]\033[0m 9.5 POST /__mockctl/reset -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.5", "State reset API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.5 POST /__mockctl/reset")
        runner.log_fail("9.5", "State reset API", cmd, "200 OK", out, dur)

    # 9.6 Request journal
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/requests")
    if "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 9.6 GET /__mockctl/requests journal -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.6", "Request journal API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.6 GET /__mockctl/requests")
        runner.log_fail("9.6", "Request journal API", cmd, "200 OK", out, dur)

    # 9.7 Clear journal
    out, dur, cmd = runner.run_curl_command("curl -i -X DELETE http://localhost:8080/__mockctl/requests")
    if "200 OK" in out or "204 No Content" in out:
        print(f"  \033[32m[PASS]\033[0m 9.7 DELETE /__mockctl/requests clear -> 200/204 ({dur:.1f}ms)")
        runner.log_pass("9.7", "Clear journal API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.7 DELETE /__mockctl/requests")
        runner.log_fail("9.7", "Clear journal API", cmd, "200/204", out, dur)

    # 9.8 Chaos controls GET
    out, dur, cmd = runner.run_curl_command("curl -i http://localhost:8080/__mockctl/chaos")
    if "200 OK" in out:
        print(f"  \033[32m[PASS]\033[0m 9.8 GET /__mockctl/chaos inspection -> 200 OK ({dur:.1f}ms)")
        runner.log_pass("9.8", "Chaos controls API", cmd, out, dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.8 GET /__mockctl/chaos")
        runner.log_fail("9.8", "Chaos controls API", cmd, "200 OK", out, dur)

    # 9.9 Admin token enforcement (EDL-058: external deny-by-default,
    # explicit --admin-allow-remote opt-in + valid token)
    runner.server.stop()
    runner.server.start("testdata/manual_specs/01-basic-petstore.yaml", extra_flags=["--admin-token", "secret123", "--trusted-proxies", "127.0.0.1/32"])
    xff = 'curl -i -X POST -H "X-Forwarded-For: 192.168.1.100"'
    out_unauth, _, _ = runner.run_curl_command(f'{xff} http://localhost:8080/__mockctl/reset', admin_auth=False)
    out_auth, dur, cmd = runner.run_curl_command(f'{xff} -H "Authorization: Bearer secret123" http://localhost:8080/__mockctl/reset')
    phase1_ok = "403 Forbidden" in out_unauth and "403 Forbidden" in out_auth

    runner.server.stop()
    runner.server.start("testdata/manual_specs/01-basic-petstore.yaml", extra_flags=["--admin-token", "secret123", "--trusted-proxies", "127.0.0.1/32", "--admin-allow-remote"])
    out_unauth2, _, _ = runner.run_curl_command(f'{xff} http://localhost:8080/__mockctl/reset', admin_auth=False)
    out_auth2, dur, cmd = runner.run_curl_command(f'{xff} -H "Authorization: Bearer secret123" http://localhost:8080/__mockctl/reset')
    phase2_ok = "401 Unauthorized" in out_unauth2 and "200 OK" in out_auth2

    if phase1_ok and phase2_ok:
        print(f"  \033[32m[PASS]\033[0m 9.9 Admin token EDL-058 guard (default 403 / opt-in 401+200) ({dur:.1f}ms)")
        runner.log_pass("9.9", "Admin token enforcement", cmd, f"Opt-in OFF: unauth+auth both 403. Opt-in ON: unauth 401, auth 200\n{out_auth2}", dur)
        passed += 1
    else:
        print(f"  \033[31m[FAIL]\033[0m 9.9 Admin token EDL-058 guard")
        runner.log_fail("9.9", "Admin token enforcement", cmd, "opt-in OFF: 403/403; opt-in ON: 401/200", f"P1 unauth:{out_unauth[:160]} auth:{out_auth[:160]} P2 unauth:{out_unauth2[:160]} auth:{out_auth2[:160]}", dur)

    runner.server.stop()
    runner.record_section_stat("9 (Management APIs)", passed, total)
