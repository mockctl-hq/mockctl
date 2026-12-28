# 🛠️ IMP-009: Headless Mock Server CLI (`mockctl serve` / `mockctl run`)

> **Plan ID:** IMP-009  
> **Version:** 1.1 (Comprehensive Architectural Specification; post-audit amendments — see note below)  
> **Epic:** Core Developer Experience & Headless CLI Execution  
> **Status:** 🟢 Complete (All Phases 1–6 Implemented & Verified)  
> **Complexity:** Medium-High  
> **Target Branch:** `feat/imp-009-headless-cli-serve`  
> **PKS Traceability:** PKS-010, PKS-013 (FR-004, FR-007, FR-009, FR-010, FR-011, FR-013, FR-014, FR-016–FR-018, FR-023–FR-025), PKS-015 (MVP-002, MVP-003, MVP-005, MVP-006, MVP-007), PKS-020, PKS-023, PKS-026, PKS-027 (v1.1), PKS-028 (v1.1), PKS-030 (v1.1)
> **Post-Audit Amendment (2026-12-27):** Following the IMP-009 PKS-compliance audit (Steps 1–2.5), the admin-access behavior in §§6.190/9.15 is superseded by decision **EDL-058** (PKS-027 v1.1): external admin access is denied by default (403, even with a valid token) and enabled only via the new opt-in `--admin-allow-remote` (`MOCKCTL_ADMIN_ALLOW_REMOTE`) plus a valid token (401 on missing/invalid). Loopback GET is token-free; mutating admin calls require the token; `/__mockctl/health` is unauthenticated. Code landed in Step 3 (Batches 1–6) and was re-verified in Step 4 (2026-12-28) — see the internal PKS compliance audit's re-audit summary for the final finding-by-finding status.  

---

## 🎯 1. Executive Summary & Problem Statement

Provide a frictionless, single-command headless CLI execution engine for Mock:ctl:
```bash
mockctl serve [spec-path-or-url] [flags]
# Shortcut alias:
mockctl run [spec-path-or-url] [flags]
```

### Problem Statement & Developer Workflow
Currently, Mock:ctl provides two entrypoints:
1. `mockctl daemon`: Hosts multiple projects dynamically under `/{projectName}/*` with an Admin REST API.
2. `mockctl studio`: Interactive full-screen Terminal User Interface (TUI).

During modern frontend development, automated testing, and CI/CD pipelines, developers need to **mock a single OpenAPI specification file directly from the command line with zero ceremony**:
- **Direct Root Routing & Trailing Slash Normalization:** Endpoints must be accessible directly at root (`http://127.0.0.1:8080/users`) or custom base path, and trailing slashes (`/users/`) are seamlessly normalized to prevent 404 mismatches.
- **Remote Spec URL Loading (`http://` & `https://`):** Allows developers to mock hosted specifications directly (e.g. `mockctl serve https://api.example.com/openapi.yaml`) with 10s fetch timeouts and local memory caching without requiring manual downloads.
- **CI/CD Validation & Dry-Run Mode (`--dry-run`):** Parses the spec, verifies relative `$ref`s, builds the route table, and exits with code 0 without binding a network port, perfect for pre-commit git hooks and CI lint stages.
- **9-Candidate Auto-Discovery (YAML/YML/JSON):** Detects `openapi.yaml`, `openapi.yml`, `openapi.json`, `api.yaml`, `api.yml`, `api.json`, `swagger.yaml`, `swagger.yml`, and `swagger.json` automatically when no spec path is provided.
- **Frictionless Port Conflict Resolution & Ephemeral Port Discovery:** If port 8080 is occupied, Mock:ctl automatically selects the next available port (e.g. 8081). When ephemeral port 0 is used with `--quiet`, Mock:ctl outputs a clean URL (`http://127.0.0.1:<port>`) for parent test runner discovery.
- **Dual-Stack Loopback Resolution:** Listen on both IPv4 (`127.0.0.1`) and IPv6 (`[::1]`) when bound to `localhost` to eliminate the infamous Node.js 18+ / Vite / Next.js `ECONNREFUSED` connection failure.
- **Zero-Downtime Socket Preservation during Hot-Reload:** Live file watching (`--watch`) updates routing and schemas without restarting or rebinding the TCP listener, ensuring active HTTP keep-alive connections are never dropped.
- **Transparent Request Body Decompression (`Content-Encoding: gzip / deflate`):** Transparently decompresses incoming gzip and deflate payloads before size validation and state ingestion, supporting compressed mobile, IoT, and curl payloads.
- **RFC 9110 Content Negotiation (`Accept` Header & `406 Not Acceptable`):** In `--strict` mode, rejects requests with `406 Not Acceptable` when requested MIME types in `Accept` cannot be satisfied by the spec. Selects the most appropriate schema when multiple media types are available.
- **RFC 7396 JSON Merge Patch & Dynamic Primary Key Immutability:** Fully conforms to RFC 7396 for `PATCH` operations (merging properties and removing keys set to `null`) while strictly enforcing URI path parameter ID immutability over payload IDs.
- **Client Disconnection Awareness during Latency (`r.Context().Done()`):** Chaos delay waits on `select` between latency timers and `r.Context().Done()`, aborting instantly when clients or test runners cancel requests to prevent goroutine leaks.
- **Sensitive Header Redaction in Access Logs:** Automatically masks `Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, and `X-Api-Key` in `--verbose` and JSON logs to prevent credential leakage in CI/CD, recordings, and terminal streams.
- **OpenAPI Parameter Location `in: cookie` Validation:** Enforces presence and format rules for parameters marked `in: cookie` in `--strict` mode, returning `400 Bad Request` if a required cookie is absent.
- **Stateful Sub-Resource Relational Linking (`/parents/{parentId}/children`):** Automatically injects parent foreign keys on child `POST` resource creations and scopes child `GET` queries by parent ID.
- **Cross-Platform Windows `$ref` Normalization (`filepath.ToSlash`):** Normalizes relative schema reference paths to forward-slash URIs across all operating systems, preventing broken `$ref` resolution on Windows.
- **RFC 9110 `415 Unsupported Media Type` Enforcement:** In `--strict` mode, rejects request payloads with unaccepted `Content-Type` headers with 415 status codes and descriptive MIME requirements.
- **Conditional Requests & ETag Validation (`304 Not Modified`):** Supports `If-None-Match` conditional requests matching generated or spec-defined ETags, returning `304 Not Modified` with zero body.
- **OpenAPI 3.0/3.1 Nullability Support:** Correctly accepts explicit `null` values in `--strict` mode when schemas define `nullable: true` (OAS 3.0) or `type: ["string", "null"]` (OAS 3.1).
- **Stateful Collection Filtering, Sorting & Pagination:** Slices in-memory collections using field matching (`?role=admin`), multi-column sorting (`?sort=name&order=desc`), and pagination (`?page=1&limit=10`).
- **RFC 9110 `Location` Header on `201 Created` Mutations:** Injects the standard `Location: <basePath>/<resource>/<newId>` header on stateful `POST` resource creations, enabling frontend navigation hooks and automated assertions to operate seamlessly.
- **OpenAPI `readOnly` & `writeOnly` Schema Safety:** Omits `writeOnly` fields (e.g. `password`) from mock responses, while protecting `readOnly` fields from client overwrites in `--strict` mode.
- **Format Validation in `--strict` Mode (`email`, `uuid`, `date-time`, `ipv4`):** Strictly verifies string formats against OpenAPI specifications, returning `400 Bad Request` on invalid formatting.
- **Dynamic `422 Unprocessable Entity` vs `400 Bad Request`:** In `--strict` mode, checks if the endpoint declares a `422` response block in its OpenAPI specification for validation errors; returns `422` if declared, otherwise falling back to `400 Bad Request`.
- **Schema `default:` Value Injection on Stateful Mutations:** Automatically populates any optional properties with declared schema `default:` values when omitted by the client during `POST`/`PUT` state mutations, preventing frontend `undefined` runtime errors.
- **Strict JSON Array Serialization (`[]` vs `null`):** Guarantees empty collections and filtered queries serialize as empty JSON arrays (`[]`) rather than Go `null`, preventing JavaScript `TypeError: data.map is not a function`.
- **Dynamic Mock Generator Recursion Depth Limiter:** Enforces a strict max recursion depth (depth = 3) on self-referential schemas (e.g. `Category.subcategories`), terminating deeper branches with `null` or `[]` to prevent stack overflow panics.
- **OpenAPI Numeric, String & Array Constraint Enforcement:** Enforces `minimum`, `maximum`, `exclusiveMinimum`, `exclusiveMaximum`, `multipleOf`, `minLength`, `maxLength`, `pattern` (regex), `minItems`, `maxItems`, and `uniqueItems` in `--strict` mode and respects them during dynamic fake data generation.
- **Universal Query Array & Bracket Notation Parsing:** Normalizes comma-separated (`?tags=a,b`), repeated (`?tags=a&tags=b`), bracketed (`?tags[]=a`), and DeepObject (`?filter[status]=active`) query parameter styles for seamless state filtering.
- **Strict RFC 3339 / ISO 8601 UTC Formatting:** Generates all mock `date-time` strings in standard RFC 3339 UTC format (`YYYY-MM-DDTHH:MM:SSZ`) and dates as `YYYY-MM-DD`, preventing timezone shift discrepancies across client date libraries.
- **W3C Private Network Access (PNA) Preflight (`Access-Control-Allow-Private-Network`):** Automatically injects `Access-Control-Allow-Private-Network: true` on CORS preflight checks, preventing Chrome 104+ from blocking localhost calls from public/staging web apps (e.g. Vercel, Netlify previews).
- **Stateful In-Memory Global Full-Text Search (`?q=` / `?search=`):** Supports case-insensitive substring searching across all string attributes in records when `?q=` or `?search=` is supplied, enabling immediate frontend search box functionality.
- **Stateful Pagination Metadata Header (`X-Total-Count`) Auto-Injection:** Auto-computes and exposes `X-Total-Count: <totalCount>` on paginated queries, enabling frontend pagination components to accurately compute total pages.
- **In-Memory State Snapshot Export & Import Endpoints (`GET /__mockctl/state` & `POST /__mockctl/state`):** Exposes live state inspection and fixture restoration APIs for fast test fixture loading and checkpointing.
- **OpenAPI Polymorphic `discriminator` Request Validation:** In `--strict` mode, validates incoming polymorphic payloads (`oneOf`/`anyOf`) against the exact variant mapped in `discriminator.mapping` based on `discriminator.propertyName`.
- **Piped STDIN Spec Input (`mockctl serve -`):** Allows UNIX pipelines to stream OpenAPI specifications directly from `os.Stdin` into memory, automatically disabling file watching with descriptive notice.
- **Interactive TTY Quick-Help Screen (`?` / `h` Hotkey Overlay):** Pressing `?` or `h` in interactive raw mode toggles a clean help box detailing all available keyboard shortcuts.
- **Custom Global Response Headers via CLI (`--header "Key: Value"`):** Repeatable `--header` flag allows developers to inject static custom headers into every mock response for environment and tenancy simulation.
- **Operation-Level `security: []` Anonymous Exemption:** Respects OpenAPI 3.x operation-level security overrides (`security: []`), exempting public endpoints (e.g. `/login`, `/register`) from global authentication requirements in `--strict` mode.
- **OpenAPI `enum` Constraint Validation & Fake Generation:** Validates path parameters, query parameters, headers, and request bodies against defined `enum` sets in `--strict` mode, and synthesizes fake data strictly from the declared enum values.
- **OpenAPI `requestBody.required: true` Enforcement:** Rejects empty payloads with `400 Bad Request` in `--strict` mode when operations mark `requestBody.required: true`.
- **Stateful Sub-Resource Cascading Deletion:** When a parent entity is deleted (`DELETE /parents/{id}`), cascades and automatically removes all dependent child records across collections sharing that foreign key ID, maintaining relational data integrity.
- **RFC 3986 URL-Encoded Path Parameter Decoding:** Safely decodes path parameter values via `url.PathUnescape()` prior to primary key matching and schema validation, supporting complex values like emails (`john%2Bwork%40example.com`) and slugs.
- **5-Second Graceful Connection Drain on Shutdown:** Uses a 5-second graceful context timeout on server shutdown, allowing active in-flight requests to complete without triggering connection resets or broken pipe errors in automated test suites.
- **CORS Credentials Reflection for `Access-Control-Allow-Headers`:** Dynamically reflects incoming `Access-Control-Request-Headers` rather than sending a wildcard `*` when `CORSCredentials` is enabled, guaranteeing strict compliance with W3C Fetch and Safari/WebKit.
- **Custom Base Path CLI Override (`--base-path <path>`):** Allows mounting mock routes under a specified base path prefix (e.g. `--base-path /api/v1`) or overriding the spec-detected base path without modifying the OpenAPI spec file.
- **Physical Mobile / Wi-Fi Device Testing (LAN IP Display):** Automatically detects non-loopback network interfaces and displays the local network IP (`http://192.168.x.x:<port>`) in the startup banner for direct mobile and tablet testing.
- **Stateful Auto-Timestamp Injection (`createdAt` & `updatedAt`):** Automatically injects current RFC 3339 UTC timestamps on `POST` for schemas defining `createdAt` or `updatedAt` (`format: date-time`), and automatically refreshes `updatedAt` on `PUT`/`PATCH`.
- **OpenAPI `additionalProperties: false` Strict Validation:** In `--strict` mode, strictly rejects client payloads containing undeclared properties with `422/400 Validation Error` when schemas declare `additionalProperties: false`.
- **Enterprise OpenAPI Security Schemes (`oauth2` & `openIdConnect`):** In `--strict` mode, validates standard RFC 6750 `Authorization: Bearer <token>` for endpoints secured by `type: oauth2` or `type: openIdConnect`.
- **RFC 7231 `Retry-After` Header on 429 & 503 Chaos Errors:** Automatically injects `Retry-After: 1` (or matching delay jitter) on simulated rate-limit (`429`) or server unavailable (`503`) chaos responses to verify frontend retry interceptors.
- **POSIX `SIGHUP` Signal for Zero-Downtime Daemon Reload:** Traps `syscall.SIGHUP` on POSIX systems to trigger zero-downtime spec reload in headless Docker and CI/CD containers where stdin is detached.
- **Multi-Reader Request Body Rewind Pipeline:** Implements a buffered rewind mechanism (`bytes.Buffer` + `io.NopCloser`) after size validation so decompression, verbose logging, schema validation, and state ingestion can read `r.Body` without `io.EOF` exhaustion.
- **HTTP Basic Authentication Support (RFC 7617):** In `--strict` mode, validates `Authorization: Basic <base64>` for operations secured by `type: http, scheme: basic`, returning `401 Unauthorized` with `WWW-Authenticate: Basic realm="Mockctl"` on invalid or missing credentials.
- **Stateful Primary Key Collision Rejection (`409 Conflict`):** In stateful mode, rejects `POST /resource` requests containing an ID that already exists in the collection with RFC 9110 `409 Conflict`, preserving in-memory database integrity.
- **MIME Media Type Parameter Normalization (`mime.ParseMediaType`):** Extracts base media types via `mime.ParseMediaType` before content matching in `--strict` mode, preventing false 415 rejections on headers like `Content-Type: application/json; charset=utf-8`.
- **Deterministic 4-Tier Named Example Resolution:** Resolves mock response data through a strict deterministic hierarchy: (1) Request `Prefer: example` override, (2) first key in operation `examples` map, (3) singular schema `example`, and (4) synthetic data generator.
- **Framework Pagination Aliases (`size`, `page_size`, `page[number]`):** Maps Spring Boot (`size`), Django (`page_size`), and JSON:API (`page[number]`/`page[size]`) query parameter conventions directly to pagination slicing.
- **Raw Socket Severing / TCP Reset Chaos Simulation (`http.Hijacker`):** Supports `--error-code 0` or `Prefer: error=disconnect` to hijack the underlying TCP connection and close the socket abruptly, simulating real `ECONNRESET` and mobile network drops.
- **Selective In-Memory Collection Reset (`POST /__mockctl/reset?collection=name`):** Enables automated test suites to reset a single target collection without clearing the rest of the in-memory state or session records.
- **Cross-Platform Windows OS Signal Decoupling (`//go:build !windows`):** Decouples POSIX-specific signals (`syscall.SIGHUP`, `syscall.SIGWINCH`) using Go build tags, ensuring 100% clean compilation across Linux, macOS, and Windows.
- **Optimistic Concurrency Control (RFC 9110 `If-Match` & `412 Precondition Failed`):** On stateful `PUT`, `PATCH`, and `DELETE` requests, checks incoming `If-Match: "<etag>"` against the stored record's ETag, rejecting mismatches with `412 Precondition Failed` to prevent lost updates in concurrent test runs.
- **Mandatory `Vary: Origin, Accept-Encoding` Caching Compliance:** Injects `Vary: Origin, Accept-Encoding` on all responses when CORS origin reflection or gzip compression is active, preventing browser and proxy cache cross-origin pollution.
- **Path Parameter Schema Type & Format Validation:** In `--strict` mode, validates path parameters (e.g. `{userId}`) against declared schema types (`integer`, `string`, `uuid`), returning `400 Bad Request` instead of misleading 404s when non-conforming parameters are supplied.
- **Stateful Query Comparison Filter Operators:** Supports comparison query suffixes (`_gt`, `_gte`, `_lt`, `_lte`, `_ne` and bracket forms `[gt]`, `[gte]`) on numbers and RFC 3339 dates for realistic frontend data table range filtering.
- **Detailed Malformed JSON Syntax Errors:** Captures Go `*json.SyntaxError` and returns `400 Bad Request` detailing the exact byte offset where syntax parsing failed, eliminating guesswork during debugging.
- **Lightweight CI/CD Collection Metadata API (`GET /__mockctl/collections`):** Provides a fast, low-overhead endpoint listing active in-memory collections, primary keys, and item counts without dumping entire database snapshots.
- **Headless Process Backgrounding & Job Control Safety (`SIGTTIN` Guard):** Detects background process execution (`mockctl serve &` or `bg`) and safely suspends keyboard raw stdin reading to prevent Linux/Termux `SIGTTIN` process suspension.
- **OpenAPI `default` Query & Header Parameter Value Fallback:** Automatically applies schema `default:` values to omitted query parameters and request headers during stateful filtering and mock generation.
- **Response Envelope Wrapping for Collection Schemas:** Inspects operation 200 response schema; if an object envelope is defined (e.g. `{ data: [...], total: N }`), wraps sliced collection records and populates count attributes instead of returning a naked array.
- **Fintech & Payment Idempotency Key Replay:** Replays identical cached responses with `X-Mockctl-Idempotent-Replay: true` on repeated `POST` requests bearing matching `Idempotency-Key` or `X-Idempotency-Key` headers without duplicate mutations.
- **Recursive Deep `writeOnly` Stripping:** Traverses nested objects and array elements to strip `writeOnly: true` properties (e.g. passwords, card CVVs) from all mock responses.
- **RFC 7807 Problem Details (`application/problem+json`):** Formats validation and chaos error payloads into standard RFC 7807 structures (`type`, `title`, `status`, `detail`, `instance`) when declared in operation specs or configured.
- **Desktop & Webview CORS (`Origin: null`):** Accurately reflects `Access-Control-Allow-Origin: null` when requests originate from Electron, Tauri, or local `file://` webviews with credentials enabled.
- **Streaming Chunked Request DoS Guard:** Enforces `opts.MaxBodyBytes` on chunked transfer streams (`Transfer-Encoding: chunked`) lacking `Content-Length`, aborting with `413 Payload Too Large` to prevent memory exhaustion.
- **RFC 6902 JSON Patch Stateful Mutations:** Implements sequential `add`, `replace`, and `remove` atomic patch operations for `Content-Type: application/json-patch+json` payloads alongside RFC 7396 merge patch.
- **Strict Object Schema Bounds (`minProperties` / `maxProperties`):** Enforces minimum and maximum object property count boundaries on incoming request bodies in `--strict` mode.
- **Decompression Bomb Protection (CWE-409):** Defends against gzip/deflate zip bombs by wrapping decompressed body readers with bounded byte limiters, rejecting streams exceeding `opts.MaxBodyBytes` with `413 Payload Too Large` before memory exhaustion occurs.
- **OpenAPI 3.1 `const` Keyword Validation & Generation:** Enforces exact scalar/object equality in `--strict` mode for schemas utilizing JSON Schema 2020-12 `const: "val"` constraints and ensures synthetic mock generation deterministically outputs the constant.
- **HTTP `206 Partial Content` & `Range` Header Support (RFC 9110):** Implements byte-range serving for binary endpoints (`application/pdf`, `audio/*`, `video/*`, `image/*`), returning `206 Partial Content` with `Content-Range` and `Accept-Ranges: bytes` headers to support Safari and iOS media streaming.
- **Stateful Batch / Bulk Deletion:** Supports batch record removal on `DELETE /resource?ids=1,2,3` or via JSON array body (`[1, 2, 3]`), atomically deleting matching entities from memory.
- **Multi-Server Localhost Auto-Priority & `--server-index` Flag:** Auto-prioritizes localhost/127.0.0.1 URLs from OpenAPI `servers:` lists to prevent accidental remote production routing, while providing `--server-index <N>` for explicit target selection.
- **Automatic Local `.env` File Discovery:** Automatically detects and loads `MOCKCTL_*` configuration variables from a `.env` file in the working directory (precedence: CLI Flags > Shell Env > `.env` > Defaults).
- **Stateful Set Membership Filtering (`_in` / `[in]`):** Slices collections using set membership operators (e.g. `?status_in=pending,active`), matching records whose field value exists within the supplied list.
- **Multipart Form Binary File Part Validation:** In `--strict` mode, inspects `multipart/form-data` uploads to verify that all mandatory file parameters (`format: binary`) are attached, returning `400 Bad Request` if missing.
- **Per-Request Latency & Chaos Overrides (`Prefer: wait=N` / `?__delay=N`):** Supports standard RFC 7240 `Prefer: wait=<seconds>` or millisecond URL query override `?__delay=<ms>`, allowing frontend developers to test loading skeletons and timeouts on isolated requests without slowing down entire test suites with global `--delay`.
- **RFC 9110 `PUT` Create-or-Replace Semantics (`201 Created` vs `200 OK`):** Fully adheres to RFC 9110 Section 9.3.4 for stateful `PUT /resource/{id}`: if the entity does not exist, creates it and returns `201 Created` with a `Location` header; if it already exists, replaces it and returns `200 OK`.
- **RFC 9110 HTTP Date Conditional Caching (`Last-Modified`, `If-Modified-Since`, `If-Unmodified-Since`):** Evaluates HTTP-date conditional headers against entity timestamps: returns `304 Not Modified` on unchanged `GET`/`HEAD` requests and `412 Precondition Failed` on stale `PUT`/`PATCH`/`DELETE` mutations.
- **Nested Dot-Notation & Deep-Path Query Filtering (`?profile.role=admin` / `?address.city=Berlin`):** Enables stateful collection queries to traverse nested object hierarchies using dot-delimited or bracket paths, accurately filtering complex nested documents.
- **Sparse Fieldsets & Dynamic Field Projection (`?fields=id,name` / `?_select=id,name`):** Projects only requested fields in mock responses when `?fields=` or `?_select=` is supplied, omitting unrequested attributes to conserve bandwidth and test frontend UI resilience.
- **OpenAPI Array Boundary & Uniqueness Enforcement (`minItems`, `maxItems`, `uniqueItems`):** Enforces array length boundaries and item uniqueness on request bodies in `--strict` mode, and synthesizes fake arrays deterministically within `minItems` and `maxItems` to prevent client schema parser (Zod, Yup, Pydantic) failures.
- **Relational Sub-Resource Parent Scoping Guard (`GET /parents/{parentId}/children/{childId}`):** Guarantees relational isolation by verifying that the child's foreign key matches `parentId`, returning RFC standard `404 Not Found` on parent-child mismatches to prevent cross-tenant state leaks.
- **OpenAPI Parameter-Level Deprecation Warnings (RFC 8594):** Detects `deprecated: true` on individual query parameters and request headers, emitting an RFC 8594 `Deprecation` header and rendering a yellow terminal log badge (`⚠️ [Deprecated Param]`) to alert developers before breaking API changes.
- **Plaintext HTTP/2 (`h2c`) Protocol Multiplexing (RFC 9113):** Wraps server handler with `golang.org/x/net/http2/h2c`, allowing standard HTTP/1.1 and cleartext HTTP/2 prior-knowledge traffic (`curl --http2-prior-knowledge` and gRPC-Web test utilities) to multiplex seamlessly on the same port without TLS.
- **Cursor-Based Pagination for Infinite Scrolling (`?cursor=XYZ` / `?after=ID`):** Supports modern cursor-based pagination models (Stripe/GitHub style), slicing collections after the given ID and returning `X-Next-Cursor` response headers and envelope metadata for frontend infinite scroll testing.
- **Stateful Batch / Bulk Partial Updates (`PATCH /resource` with Array):** Supports batch updating records via `PATCH /resource` with an array of objects `[{"id": 1, ...}, {"id": 2, ...}]`, applying atomic partial updates to each matched entity by primary key.
- **Deterministic Seed-Derived Primary Key Generation:** Derives auto-generated UUIDs and numerical IDs from the server PRNG seed (`opts.Seed`) during `POST` resource creations, guaranteeing 100% reproducible ID sequences across repeated automated test runs.
- **OpenAPI 3.1 `dependentRequired` Conditional Property Validation:** In `--strict` mode, validates conditional schema dependencies (e.g. if field `credit_card` is provided, `cvv` and `expiry` become required), returning structured `422/400 Validation Error` on omission.
- **OpenAPI `allowEmptyValue: true` on Query Parameters & Valueless Flags:** Recognizes `allowEmptyValue: true` on query parameter specifications, permitting valueless boolean and string query flags (e.g. `GET /export?csv` or `?dry_run=`) without false validation rejections in `--strict` mode.
- **Zero-Trust MIME-Sniffing Defense (`X-Content-Type-Options: nosniff`):** Automatically injects `X-Content-Type-Options: nosniff` on all mock responses, preventing browser drive-by attacks and MIME sniffing on SVG, JSON, and binary endpoints.
- **JSON Schema `contentMediaType` and `contentEncoding` Validation:** In `--strict` mode, verifies that string properties declaring `contentEncoding: base64` or `contentMediaType: application/json` contain valid Base64 or stringified JSON payloads, and synthesizes conforming strings during mock data generation.
- **Stateful Deep-Clone & Snapshot Isolation:** Enforces deep cloning across all `MemoryStateStore` read and write boundaries (`GET`, `POST`, `PUT`, `PATCH`), preventing pointer sharing and eliminating Go runtime `fatal error: concurrent map read and map write` panics during parallel tests.
- **CLI `--state-file <path>` Fixture Preloading & Auto-Save:** Pre-populates the in-memory database on startup from a specified JSON fixture file and automatically persists the latest mutated state back to disk upon graceful shutdown (SIGINT/SIGTERM), eliminating manual curl import/export steps.
- **POSIX `SIGUSR1` Headless Snapshot Dump:** Traps `syscall.SIGUSR1` (`kill -USR1 <pid>`) to dump an instant JSON snapshot (`mockctl-snapshot-<timestamp>.json`) directly into the working directory without interrupting active traffic, providing immediate post-mortem debugging for headless CI/CD pipelines.
- **RFC 6570 Multi-Parameter Path Segment Decomposition:** Compiles composite URI path segments sharing a single slash boundary (e.g. `/files/{name}.{ext}` or `/coords/{lat},{lng}`) into named regular expressions, cleanly extracting individual variables for state lookups and schema validation.
- **Stateful Non-PK Unique Constraint Enforcement:** Validates uniqueness constraints on non-primary-key attributes (e.g. `email`, `username`) marked `x-unique: true`, rejecting duplicate values with RFC 9110 `409 Conflict` to test frontend duplicate-account error handling.
- **OpenAPI 3.1 `prefixItems` Positional Tuple Validation:** In `--strict` mode, validates fixed-length positional array tuples declared via `prefixItems`, enforcing distinct schema types per array index.
- **OpenAPI 3.1 `oneOf` Exact-Match Ambiguity Validation:** In `--strict` mode, validates input payloads against non-discriminator `oneOf` unions to ensure the payload matches *exactly one* variant, rejecting ambiguous payloads matching multiple or zero schemas with structured `422/400 Validation Error`.
- **OWASP CWE-200 Information Disclosure Defense:** Sets a sanitized, non-disclosing `Server: Mockctl` header and prevents leakage of internal host paths, Go runtime versions, or OS architectures in HTTP headers and error responses.
- **Live Request Journaling & Automated Test Verification (`/__mockctl/requests`):** Maintains an in-memory rolling circular buffer of the last 100 received HTTP requests (`GET /__mockctl/requests` and `DELETE /__mockctl/requests`), enabling Cypress, Playwright, and Jest suites to programmatically verify outbound request headers, bodies, and query parameters.
- **OpenAPI 3.1 `if` / `then` / `else` Conditional Schema Validation:** In `--strict` mode, evaluates complex conditional schema assertions (e.g. if `user_type == "business"` then require `vat_number` and `company_name`), returning structured `422/400 Validation Error` on failure.
- **IETF RFC 9264 RateLimit Response Headers on Simulated 429 Chaos:** Injects standardized `RateLimit-Limit`, `RateLimit-Remaining: 0`, and `RateLimit-Reset` headers alongside `Retry-After` on simulated rate-limit chaos responses for realistic frontend countdown UI testing.
- **Per-Request Custom Response Header Overrides (`Prefer: header=Key:Val` / `?__header=Key:Val`):** Dynamically injects arbitrary response headers into specific requests without requiring global server configuration changes or restarts.
- **OpenAPI `operationId` & `summary` Diagnostics in Access Logs:** Displays the spec-defined `operationId` and human-readable `summary` in terminal console lines and structured JSON logs, enabling immediate identification of routed operations in large multi-endpoint contracts.
- **Stateful Foreign Key RESTRICT Deletion Guard (`onDelete: restrict` / `?cascade=false`):** Supports relational deletion restriction: if dependent child records exist, aborts deletion and returns RFC 9110 `409 Conflict`, allowing frontend teams to test delete-blocker dialogs and warning modals.
- **RFC 6570 Matrix (`;id=123`) & Label (`.123`) Path Parameter Serialization:** Parses advanced OpenAPI 3.x path parameter styles (`style: matrix` and `style: label`), extracting parameter values from path segments containing semicolon or dot notation.
- **MemoryStateStore Slice Bounds Clamping & Out-of-Range Guard:** Strictly clamps pagination offsets and window limits when clients request out-of-bounds pages (`?page=99999`), safely returning empty arrays (`[]`) with `X-Total-Count` and eliminating Go slice boundary panics.
- **Server-Sent Events (SSE / `text/event-stream`) Live Chunk Streaming Simulation:** Detects `text/event-stream` response contracts or `Accept: text/event-stream` headers, utilizing `http.Flusher` to stream sequential SSE data frames (`data: {...}\n\n`) at simulated intervals with `data: [DONE]\n\n` termination and client disconnect awareness (`r.Context().Done()`), enabling seamless testing of AI/LLM streaming and live feeds.
- **OpenAPI 3.1 `unevaluatedProperties` & `unevaluatedItems` Strict Schema Validation:** Enforces modern JSON Schema 2020-12 composition rules in `--strict` mode, tracking evaluated properties across all `allOf`, `oneOf`, and `if`/`then` branches and rejecting payloads with un-evaluated attributes via RFC 9110 `422 Unprocessable Entity`.
- **OpenAPI 3.1 `patternProperties` Regex-Key Schema Validation & Synthesis:** In `--strict` mode, validates dynamic dictionary keys against declared regex patterns (e.g. `^x-.*$`), and synthesizes conforming key-value pairs during mock data generation.
- **Request-Aware Dynamic Field Echoing & Response Interpolation:** Automatically merges and echoes incoming request body fields, path variables, and query parameters into matching response schema properties, making mock mutation endpoints (`POST`, `PUT`, `PATCH`) return realistic user-submitted values rather than generic synthetic data.
- **Asynchronous OpenAPI Callback & Webhook Simulation (`callbacks` / `webhooks`):** Automatically schedules and dispatches asynchronous simulated HTTP POST webhooks in background goroutines to client-provided `callbackUrl` values (or `--webhook-target`) based on OpenAPI `callbacks:` definitions, enabling end-to-end webhook architecture testing.
- **Stateful Soft-Delete & Array Filtering Operators (`_null`, `_not_null`, `_exists`, `_contains`):** Extends `MemoryStateStore` query filtering with operators for active/soft-deleted record segregation (`?deletedAt_null=true`, `?deletedAt_exists=false`) and array element membership (`?tags_contains=urgent`).
- **Multi-Word Tokenized Full-Text Search in Stateful Collections (`?q=` / `?search=`):** Splits search queries by whitespace into multiple search tokens (AND logic) and supports quoted phrases `?q="phrase"`, enabling realistic search bar and auto-complete testing across all string/numeric fields.
- **Hybrid Reverse-Proxy Pass-Through for Unmatched Routes (`--proxy-fallback`):** When `--proxy-fallback <url>` is passed, transparently proxies any incoming requests that do not match the OpenAPI spec to an upstream target server via `httputil.NewSingleHostReverseProxy`, enabling zero-friction hybrid mock/staging environments during incremental API migrations.
- **Interactive OpenAPI Documentation UI (`GET /__mockctl/docs` / `--docs`):** Serves an embedded, self-contained single-page API documentation explorer (Scalar/Swagger UI) directly at `/__mockctl/docs` connecting to the live spec endpoint, featuring an interactive "Try It Out" console and banner URL display.
- **Stateful Multi-Field Composite Sorting (`?sort=priority:desc,createdAt:asc`):** Supports multi-column slice sorting across in-memory collections using comma-delimited directives (`?sort=priority:desc,createdAt:asc`) and repeated parameters, enabling production-grade table sorting simulation.
- **OpenAPI Parameter Serialization Styles: `pipeDelimited` & `spaceDelimited` (RFC 6570):** Adheres to OpenAPI 3.x parameter serialization rules, parsing pipe-delimited (`?filter=admin|editor`) and space-delimited (`?filter=admin%20editor`) query arrays into structured slices.
- **Static Assets & Public Directory File Serving (`--static-dir <dir>`):** Mounts a static asset file server via `http.FileServer` to serve mock user avatars, dummy PDF invoices, SVG icons, and SPA frontend bundles from disk alongside the mock REST API.
- **Stateful Relational Foreign Key `onDelete: set-null` Deletion Policy:** Supports the standard relational `SET-NULL` deletion behavior: when a parent record is deleted, child records referencing it have their foreign key attribute updated to `null` rather than cascading or rejecting.
- **Progressive Slow-Drip Latency Simulation (`Prefer: drip=N` / `?__drip=N`):** Simulates slow 2G/3G connections and progressive JSON rendering by chunking response bodies (e.g. 64-byte chunks) and flushing them progressively with `N` ms intervals using `http.Flusher`.
- **Per-Request Dynamic Response Cookie Injection (`Prefer: cookie=` / `?__cookie=`):** Dynamically injects RFC 6265 compliant `Set-Cookie` headers into mock responses (e.g. `Prefer: cookie="sid=mock_123; Path=/; HttpOnly"` or `?__cookie=sid:mock_123`), enabling effortless session login testing.
- **OpenAPI 3.1 `propertyNames` Pattern & Key Length Validation in Strict Mode:** In `--strict` mode, validates that all JSON object keys/properties satisfy declared `propertyNames` string constraints (regex pattern, minLength, maxLength), rejecting non-conforming property keys via RFC 9110 `422 Unprocessable Entity`.
- **Multi-Tenant Parallel Test Session Isolation (`X-Mockctl-Session: <id>` / `?__session=<id>`):** Partitions `MemoryStateStore` and request journals by session ID, allowing parallel CI runners (Playwright workers, Cypress parallel nodes) to execute concurrent tests and selective resets (`POST /__mockctl/reset`) against a single server instance without state cross-contamination.
- **Distributed Tracing & W3C Traceparent Header Propagation:** Detects incoming W3C Trace Context (`traceparent`, `tracestate`) and microservice correlation headers (`X-Correlation-ID`, `X-Request-ID`), cleanly propagating them into mock HTTP response headers to preserve distributed trace continuity in APM observability tools (Datadog, OpenTelemetry, Sentry).
- **W3C HAR (HTTP Archive 1.2) Export (`GET /__mockctl/requests?format=har`):** Exports captured request journal interactions in the standard W3C HAR 1.2 specification format, enabling instant visual drag-and-drop trace inspection in Chrome DevTools Network tab, Postman, Insomnia, and Charles Proxy.
- **OpenAPI 3.1 Multi-Type Union Schemas (`type: ["string", "integer"]`):** Fully supports JSON Schema 2020-12 multi-type lists in `--strict` mode, validating that incoming values match at least one permitted type and synthesizing conformant sample types during mock generation.
- **OpenAPI 3.1 `not` Logical Schema Constraint Validation in Strict Mode:** In `--strict` mode, validates incoming payloads against declared `not` schemas, rejecting forbidden payload structures with RFC 9110 `422 Unprocessable Entity` ("Payload satisfies forbidden 'not' schema assertion").
- **RFC 8594 `Sunset` HTTP Response Header (`x-sunset`):** When an operation has `deprecated: true` and specifies an `x-sunset` date, Mockctl automatically formats and injects the standardized RFC 1123 `Sunset: <HTTP-date>` response header alongside `Deprecation: @true`.
- **Per-Request Asynchronous Webhook Event Selector (`Prefer: callback=eventName` / `?__callback=eventName`):** Enables client requests to explicitly select which named OpenAPI callback event to trigger from the `callbacks:` map (e.g. `paymentFailed`, `subscriptionCancelled`), dispatching the corresponding event schema to the webhook URL.
- **Example Selection Diagnostics & Strict Warning Header (`X-Mockctl-Warning`):** In `--strict` mode, requesting an unmapped example via `Prefer: example=` returns `400 Bad Request` listing valid options; in standard mode, falls back to the default example while injecting an `X-Mockctl-Warning` response header.
- **Negative Field Projection & Property Omission (`?_omit=field1,field2` / `?fields=-field1`):** Recursively omits specified keys from stateful collections and mock response objects, allowing clients to strip heavy or private attributes without exhaustively enumerating all wanted properties.
- **Dynamic Mock Response Template Macros (`{{$uuid}}`, `{{$isoTimestamp}}`, `{{$randomInt}}`):** Evaluates dynamic template macros within mock examples and string schemas, generating non-static UUIDs, current RFC 3339 timestamps, randomized ranges, and request property interpolations.
- **Standardized Network Throttling Presets (`--throttle slow-3g | fast-3g | lte | offline`):** Configures standardized latency, jitter, and drip simulation profiles modeled on Chrome DevTools network throttling presets directly via CLI flag or per-request `Prefer: throttle=preset` header.
- **OpenAPI 3.1 `contains`, `minContains`, and `maxContains` Array Schema Validation:** In `--strict` mode, validates array payloads to ensure the number of elements matching the `contains` sub-schema falls within declared `minContains` and `maxContains` bounds.
- **OpenAPI Parameter Serialization Style: `style: deepObject` (RFC 6570):** Parses complex nested bracket query notation (e.g. `?filter[status]=active&filter[tags][]=urgent`) into recursive maps and slices for schema validation and deep state filtering.
- **Fintech Idempotency Cache TTL & Eviction Protection:** Enforces a 1-hour sliding TTL and max 10,000 keys capacity limit with FIFO eviction on in-memory idempotency replay caches, preventing memory leaks during high-throughput load tests.
- **Property-Level OpenAPI Deprecation Warning Headers (`X-Mockctl-Deprecated-Properties`):** Detects response properties marked `deprecated: true` in the OpenAPI schema, injecting `X-Mockctl-Deprecated-Properties: <fields>` headers and displaying terminal warning badges to accelerate client field migrations.
- **Pristine Immutable Seed Fixture (`--seed-file <path>`):** Preloads an immutable baseline JSON fixture into memory on startup and re-seeds from it on every `POST /__mockctl/reset`, guaranteeing reproducible initial test state without persisting mutations back to disk.
- **Per-Request Dynamic Response Body & Fixture Injection (`Prefer: body=` / `?__body=` and `Prefer: file=` / `?__file=`):** Allows test runners to inject arbitrary one-off JSON response bodies or stream local disk fixture files on a per-request basis without modifying the root OpenAPI spec YAML.
- **OpenAPI 3.0/3.1 `externalValue` URI Resolution in Response Examples:** Automatically resolves relative file URIs defined in OpenAPI `ExampleObject.externalValue` attributes, streaming exact fixture content from disk with appropriate `Content-Type` headers.
- **OpenAPI Standard String `format` Validation in Strict Mode:** In `--strict` mode, validates string schemas against RFC standard formats (`email`, `uuid`, `uri`, `ipv4`, `ipv6`, `hostname`, `date-time`, `date`, `time`, `byte`), rejecting malformed values with RFC 9110 `422 Unprocessable Entity`.
- **CORS Dynamic Header Exposure (`Access-Control-Expose-Headers`):** Dynamically aggregates all outgoing custom response headers (warnings, deprecations, idempotency, rate limits, custom spec headers) into `Access-Control-Expose-Headers`, enabling browser JavaScript (`fetch()` / `axios`) to inspect them.
- **CI/CD Ephemeral Port File Artifact (`--port-file <path>` / `MOCKCTL_PORT_FILE`):** Atomically writes the allocated TCP port number to a local file immediately upon listener binding when using `-p 0`, eliminating brittle stdout log scraping in automated CI shell scripts.
- **OpenAPI Query Parameter `allowReserved: true` Decoding (RFC 3986):** Preserves unencoded RFC 3986 reserved characters (`:/?#[]@!$&'()*+,;=`) in query parameter values when declared with `allowReserved: true`.
- **Live Prometheus & Health Metrics Endpoint (`/__mockctl/metrics`):** Exposes `GET /__mockctl/metrics` in Prometheus text format (and JSON) reporting live request counters by status and route, active connections, latency histograms, goroutine counts, and memory allocations.
- **OpenAPI 3.0 vs 3.1 `exclusiveMinimum` / `exclusiveMaximum` Dual Compatibility:** Intelligently accommodates both OpenAPI 3.0 boolean semantics (`exclusiveMinimum: true`) and OpenAPI 3.1 numeric bounds (`exclusiveMinimum: 5`) during strict validation and fake data generation without type assertion panics.
- **OpenAPI 3.1 `dependentSchemas` Conditional Validation in Strict Mode:** In `--strict` mode, validates incoming payloads against declared `dependentSchemas`, enforcing complex dependent sub-schemas whenever the triggering property is present.
- **OpenAPI `readOnly: true` Request Payload Rejection in Strict Mode:** Strictly rejects incoming `POST`, `PUT`, or `PATCH` payloads containing properties marked `readOnly: true` with RFC 9110 `422 Unprocessable Entity` ("Property 'id' is readOnly and cannot be supplied by client").
- **`application/x-www-form-urlencoded` Schema Validation & Coercion in Strict Mode:** Parses URL-encoded form bodies, coerces values to declared Go schema types, and validates required fields, enums, and constraints against OpenAPI requestBody schemas.
- **RFC 6750 OAuth2 / OpenID Connect Scope Enforcement (`403 Forbidden`):** In `--strict` mode, inspects bearer token claims (or `X-Mockctl-Scope` header) against operation-required OAuth2 scopes, returning RFC 6750 `403 Forbidden` with `WWW-Authenticate: Bearer error="insufficient_scope"` when permissions are missing.
- **Automatic `Content-Disposition` Header Synthesis for Binary & File Downloads (RFC 6266):** Automatically injects `Content-Disposition: attachment; filename="<name>.<ext>"` for file download payloads (PDF, CSV, ZIP, octet-stream), supporting inline viewing via `Prefer: disposition=inline`.
- **OpenAPI 3.0/3.1 `links` to RFC 8288 `Link` Header Translation (HATEOAS Navigation):** Evaluates runtime response expressions defined in OpenAPI `links:` maps and injects standard RFC 8288 `Link: </path>; rel="name"` headers for automated hypermedia test navigation.
- **OpenAPI XML Element & Attribute Serialization (`application/xml`, `text/xml`):** Serializes mock payloads into valid XML according to OpenAPI `xml:` metadata, respecting `xml.name`, `xml.attribute: true`, and `xml.wrapped: true` when `Accept: application/xml` is requested.
- **Hot-Reload Route Delta Diagnostics in Terminal Logs:** During spec hot-reloads (`--watch`), calculates and logs the exact route diff (`+N added, ~N modified, -N removed`) alongside reload duration in milliseconds.
- **HTTP 3xx Redirection Semantics & Dynamic `Location` Header (`301`, `302`, `303`, `307`, `308`):** Handles redirection responses by dynamically injecting RFC 9110 `Location: <url>` headers (from spec examples, per-request `Prefer: location=` overrides, or default `/`) with minimal redirect payloads for seamless automated client navigation.
- **RFC 9110 ETag Weak vs Strong Comparison & Comma-Separated List Parsing:** Accurately evaluates conditional requests against comma-separated ETag lists, supporting weak comparison (`W/"..."`) for `If-None-Match` while strictly requiring strong comparison for mutating `If-Match` optimistic locking.
- **OpenAPI 3.1 Plural `schema.examples` Array & Index Selector:** Extends example resolution to support OpenAPI 3.1 / JSON Schema 2020-12 plural `schema.examples` lists, defaulting to `examples[0]` and enabling deterministic index selection via `Prefer: example-index=N` / `?__example_index=N`.
- **CI/CD Self-Terminating Execution Guard (`--max-duration <duration>` / `MOCKCTL_MAX_DURATION`):** Automatically triggers a graceful shutdown and clean zero exit code after a specified operational duration, preventing orphaned background servers from burning CI/CD runner minutes.
- **Stateful Collection Bulk Upsert Semantics (`PUT /resource` with Array Body `[...]`):** Atomically updates existing entities and inserts new records when clients submit batch arrays to collection `PUT` endpoints, providing seamless bulk synchronization for catalog and inventory workflows.
- **OpenAPI `discriminator` Implicit Schema Name Mapping:** Automatically maps discriminator property values to target schema names when the explicit `mapping:` block is omitted, adhering strictly to OpenAPI 3.0/3.1 specification defaults.
- **OpenAPI Security Schemes `in: query` API Key Validation in Strict Mode:** In `--strict` mode, validates query-based API keys (`type: apiKey, in: query`), rejecting requests with RFC 9110 `401 Unauthorized` when the required query parameter is missing or empty.
- **HTTP/1.1 `Keep-Alive` Connection Header Synthesis & `Connection: close` Handling:** Injects `Keep-Alive: timeout=60, max=1000` headers on persistent connections to optimize HTTP client connection pools, while cleanly closing sockets when clients send `Connection: close`.
- **OpenAPI Spec Contract Coverage Tracking (`/__mockctl/coverage`, `--coverage-file`, `--min-coverage`):** Tracks invoked OpenAPI operations in-memory, exposes live test coverage stats via `GET /__mockctl/coverage`, logs contract test coverage on exit, dumps JSON coverage reports to `--coverage-file`, and enforces CI quality gates via `--min-coverage`.
- **HTTP Method Tunneling (`X-HTTP-Method-Override`, `X-Method-Override`, `?_method=`):** Seamlessly rewrites incoming POST requests to target HTTP verbs (`PUT`, `PATCH`, `DELETE`) before route resolution, supporting legacy enterprise environments, restrictive corporate proxies, and HTML form clients.
- **Stateful Reset-on-Reload Flag (`--reset-on-reload`):** Automatically flushes and re-seeds the in-memory state store from baseline fixtures whenever spec changes trigger hot-reload in `--watch` mode, eliminating stale data artifacts across schema iterations.
- **OpenAPI 3.1 JSON Schema `$anchor` and `$defs` Scoped Resolution:** Resolves OpenAPI 3.1 / JSON Schema 2020-12 `$defs` and `$anchor: "name"` fragment references (`$ref: "#name"`), maintaining spec compliance for modern schema definitions.
- **Mid-Stream Partial Response Truncation Fault Injection (`Prefer: error=truncate` / `?__error=truncate`):** Flushes partial response headers and the first chunk of body bytes before abruptly severing the TCP socket via `http.Hijacker`, accurately simulating cloud pod evictions, proxy timeout cutoffs, and client stream recovery.
- **Case-Insensitive Query Parameter Matching (`--case-insensitive-query`):** Performs case-insensitive matching for URL query parameters against OpenAPI parameter schemas, bridging casing discrepancies across .NET, Java, Go, and frontend client frameworks.
- **Per-Request Deterministic Seed Override (`Prefer: seed=N`, `?__seed=N`, `X-Mockctl-Seed: N`):** Allows parallel test runners (Playwright/Jest workers) to isolate and control synthetic data randomness per request without server restarts or global seed race conditions.
- **OpenAPI Callback Dynamic URL Runtime Expression Resolution (`{$request.body#/callbackUrl}`):** Evaluates OpenAPI 3.0/3.1 runtime expression templates in `callbacks:` definitions against incoming request bodies, headers, and queries to dispatch webhook events to dynamic client-supplied listener endpoints.
- **WebSocket Upgrade Rejection & Protocol Notice (`426 Upgrade Required`):** Cleanly rejects `Upgrade: websocket` requests with RFC 6455 / RFC 9110 `426 Upgrade Required` and an informational Phase 3 roadmap notice, preventing automated clients from hanging during handshake timeouts.
- **OpenAPI Security Schemes `in: cookie` API Key Validation in Strict Mode:** In `--strict` mode, validates the presence and non-empty value of cookies required by `type: apiKey, in: cookie` schemes, returning RFC 9110 `401 Unauthorized` on absence.
- **Server-Sent Events (SSE) `Last-Event-ID` Resumption & Frame ID Synthesis:** Emits sequential `id: <n>` tags on streaming `text/event-stream` chunks and observes `Last-Event-ID: <n>` upon client reconnection to resume frame numbering from `<n>+1`.
- **Automated Request Verification Gate API (`GET /__mockctl/verify`):** Provides a single-endpoint test assertion gate (`GET /__mockctl/verify?method=POST&path=/orders&times=1`) returning `200 OK` on match or RFC 9110 `412 Precondition Failed` on count mismatch for one-line CI/CD verification.
- **Plaintext Port Accidental HTTPS / TLS ClientHello Detection & Terminal DX Warning:** Intercepts incoming TLS handshake packets (`0x16`) on plaintext HTTP ports and logs an immediate, actionable yellow terminal notice (`⚠️ [HTTPS on Plaintext Port]`) instead of cryptic TLS handshake errors.
- **Static Directory Indexing Guard (CWE-548 Directory Listing Defense):** Strictly suppresses directory content browsing for `--static-dir` endpoints lacking `index.html`, returning `404 Not Found` to eliminate CWE-548 information disclosure vulnerabilities.
- **Wildcard MIME Media Type Content Negotiation (`*/*`, `application/*`, `text/*`):** Transparently accepts generic media wildcards in client `Accept` headers and OpenAPI response/request declarations, selecting appropriate fallback schemas without false 406 or 415 rejections.
- **OpenAPI 3.1 `contentSchema` Nested Payload Validation in Strict Mode:** Decodes base64 strings, deserializes embedded JSON payloads, and validates inner data against declared `contentSchema` definitions in `--strict` mode, while synthesizing conforming encoded payloads in mock responses.
- **CORS Route-Specific `Access-Control-Allow-Methods` Dynamic Reflection:** Dynamically inspects the Chi routing tree on path preflight requests (`OPTIONS /path`), returning only the exact HTTP methods registered for that endpoint rather than a static wildcard list.
- **Stateful Deep Ingestion with Nested Primary Key Auto-Generation:** Recursively traverses nested child arrays during stateful `POST`/`PUT` operations, auto-generating deterministic seed-derived UUIDs or numeric IDs for any child objects lacking explicit identifiers.
- **HTTP `Expect: 100-continue` Fast-Fail Payload Guard (RFC 9110):** Evaluates `Expect: 100-continue` headers against `--max-body-bytes`, immediately rejecting oversized uploads with `417 Expectation Failed` without sending `100 Continue` or wasting upload bandwidth.
- **Interactive TTY Route Table Display Hotkey (`t`):** Provides an interactive keyboard shortcut (`t`) in TTY raw mode that instantly prints a compact ANSI-styled route table of all mounted endpoints, methods, and summaries directly to the console.
- **Request Journal Internal Traffic Filtering (Cypress/Playwright Assertion Pollution Guard):** Automatically filters internal management calls (`/__mockctl/*`) and browser `/favicon.ico` probes from `GET /__mockctl/requests` and HAR exports by default (with `?include_internal=true` override), preventing automated test assertion failures.
- **Primary Key Loose Type Coercion in Stateful Routes (`/resource/{id}`):** Resolves stateful path parameter lookups using dual string and numeric equality (`"42"` matches `42`), eliminating false 404 Not Found errors caused by URL path parameter string conversion.
- **Schema-Aware Primary Key ID Generation (`type: integer` -> Sequential / `type: string` -> UUID):** Inspects the declared schema type of primary key fields during entity creations, emitting deterministic sequential integers for `type: integer` and RFC 4122 UUIDs for `type: string` to preserve client schema validity.
- **Dynamic Spec Serialization Format Converter (`GET /__mockctl/spec?format=json|yaml`):** Dynamically marshals and streams the active API specification in either JSON or YAML format via HTTP `Accept` header or `?format=` query parameter, facilitating seamless integration with Postman, Swagger UI, and SDK generators.
- **HTTP RFC 9112 Request Smuggling Guard (Dual `Content-Length` & `Transfer-Encoding`):** Enforces RFC 9112 Section 6.1 by stripping conflicting `Content-Length` headers when `Transfer-Encoding: chunked` is present and rejecting ambiguous dual-length requests with `400 Bad Request` in `--strict` mode.
- **Configurable CORS Preflight Cache Duration (`--cors-max-age`):** Provides `--cors-max-age <seconds>` (default: 86400) allowing automated test runners to pass `--cors-max-age 0` to bypass browser preflight caching and verify preflight handling on every invocation.
- **Request Journal Response Telemetry & Status Filtering (`status_code`, `response_headers`, `duration_ms` & `?status=200`):** Enriches `GET /__mockctl/requests` and HAR 1.2 exports with returned response status codes, headers, and handler duration, and provides query parameter filtering (`?status=200`, `?status=422`) for single-query E2E test assertions.
- **Dedicated Vendor Header Mock Overrides (`X-Mockctl-Status`, `X-Mockctl-Example`, `X-Mockctl-Delay`):** Provides direct 1:1 vendor HTTP header overrides matching RFC 7240 and query parameters, enabling clean Axios/Fetch interceptor test harnesses without URL mutation.
- **Corporate Enterprise Proxy Compliance (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY` via `http.ProxyFromEnvironment`):** Explicitly configures `http.ProxyFromEnvironment` on remote spec loaders and dynamic webhook dispatchers, ensuring seamless operation in corporate VPNs and enterprise CI runners.
- **OpenAPI Discriminator Missing Property & Unknown Variant Validation in Strict Mode:** In `--strict` mode, validates polymorphic schemas using `discriminator`, immediately rejecting missing discriminator fields or unknown subtype values with RFC 9110 `422 Unprocessable Entity`.
- **Gzip Response Compression Safeguard (Minimum Size Threshold & Pre-Compressed Media Type Bypass):** Restricts gzip compression to payloads >= 256 bytes and automatically bypasses already compressed binary media types (`image/*`, `application/zip`, `application/gzip`), avoiding gzip header inflation and CPU overhead.
- **Unmatched Route Diagnostic Suggestions ("Did You Mean?" Levenshtein / Path Suggestions):** Enhances 404 Not Found responses with intelligent fuzzy-matched route suggestions and list of registered HTTP methods when an incoming route fails to match the OpenAPI specification.
- **Enterprise Custom TLS CA Certificate & Insecure Flags (`--cacert`, `--insecure` / `-k`):** Provides `--cacert <path>` to load enterprise custom root CAs and `--insecure` (`-k`) to bypass TLS verification when downloading remote specs or dispatching webhooks in corporate networks with SSL inspection proxies.
- **RFC 9110 Unsupported Request `Content-Encoding` Rejection (`415 Unsupported Media Type`):** Rejects incoming request payloads with unsupported compression encodings (`br`, `zstd`, `compress`) with RFC 9110 `415 Unsupported Media Type` and challenge header `Accept-Encoding: gzip, deflate` in `--strict` mode.
- **Request Journal Time-Window & Incremental Checkpoint Filtering (`?since=`, `?since_id=`):** Extends `GET /__mockctl/requests` with ISO timestamp (`?since=<RFC3339>`) and checkpoint ID (`?since_id=<id>`) filters, enabling non-destructive incremental assertions across multi-step E2E test runs.
- **OpenAPI Discriminator Canonical JSON Pointer Normalization (`#/components/schemas/X`):** Sanitizes and strips JSON Pointer fragment prefixes (`#/components/schemas/`) from polymorphic `discriminator.mapping` targets, guaranteeing 100% interoperability across Swagger, Redocly, and OpenAPI Generator.
- **OpenAPI Header Parameter Schema Type, Format & Enum Validation in Strict Mode (`in: header`):** In `--strict` mode, validates incoming HTTP request headers against declared OpenAPI schema constraints (`type`, `format`, `enum`), rejecting malformed values with structured RFC 9110 `400 Bad Request`.
- **RFC 9110 Strict Body Omission for `205 Reset Content`:** Extends strict body-less response processing to status code `205 Reset Content` (alongside `204 No Content` and `304 Not Modified`), omitting body, `Content-Length`, and `Content-Type` headers.
- **Dynamic Response Template Macro: Request Header Echoing (`{{$request.header.<Header-Name>}}`):** Interpolates incoming HTTP request header values directly into mock responses and examples, enabling realistic correlation ID, tracing context, and tenant key echoing.
- **Configurable Asynchronous Webhook Dispatch Latency (`--webhook-delay`, `Prefer: callback-delay=`):** Simulates realistic event timing for asynchronous callbacks via `--webhook-delay <duration>` (default: `0s`) and per-request `Prefer: callback-delay=<ms>`, eliminating E2E test listener race conditions.
- **RFC 6902 JSON Patch `test` Operation Evaluation & Atomic Precondition Validation:** Evaluates RFC 6902 `test` operations against active records in `--strict` mode, rejecting mismatched assertions with RFC 9110 `422 Unprocessable Entity` without committing partial mutations.
- **Kubernetes & Container Readiness Drain Probing in Health Check (`GET /__mockctl/health`):** Binds health check responses to server lifecycle state, returning `200 OK {"status":"healthy", "routes":N}` during active operation and transitioning to `503 Service Unavailable {"status":"draining"}` during graceful shutdown.
- **Cross-Origin-Resource-Policy (CORP) Header for WebAssembly & Canvas Isolation:** Injects `Cross-Origin-Resource-Policy: cross-origin` when CORS is enabled, enabling WebAssembly, SharedArrayBuffer, and cross-origin isolated web applications to load mock API assets.
- **Request Journal Full-Text Substring Search (`GET /__mockctl/requests?q=` / `?search=`):** Provides fast, case-insensitive substring searching across captured URLs, headers, and request/response bodies to locate specific test payloads in large CI/CD runs.
- **Out-of-Band OpenAPI 3.1 Webhooks Manual Trigger API (`POST /__mockctl/webhooks/trigger`):** Enables automated test runners (Cypress, Playwright) to programmatically trigger server-initiated OpenAPI 3.1 webhooks on demand, dispatching synthesized payloads directly to local test receivers.
- **Schema-Aware Dynamic Synthesis for Spec-Defined Response Headers:** Automatically synthesizes conforming mock values (UUIDs, timestamps, integer counts) from `header.schema` definitions when explicit `example:` tags are omitted.
- **Verification Gate Assertion Algebra (`status` & `max_times` on `GET /__mockctl/verify`):** Extends the verification gate with HTTP status code matching (`?status=201`) and negative boundary constraints (`?max_times=0`), enabling exhaustive one-liner CI test assertions.
- **Route Discovery Tag & HTTP Method Filtering (`GET /__mockctl/routes?tag=&method=`):** Allows client tools and scripts to query registered routes by OpenAPI tag (`?tag=Billing`) and HTTP verb (`?method=POST`), returning filtered subsets with exact operation counts.
- **Multi-Format RFC 7807 Problem Details XML Serialization (`application/problem+xml`):** Serializes Problem Details error responses in standard XML format (`<problem xmlns="urn:ietf:rfc:7807">`) when negotiated via client `Accept` headers, preventing XML consumer parser failures.
- **Collection-Scoped State Snapshot Export (`GET /__mockctl/state?collection=`):** Slices in-memory database exports to a single specified collection array (`GET /__mockctl/state?collection=orders`), avoiding full-database serialization overhead during focused test assertions.
- **Dynamic Specification Hot-Reload Management API (`POST /__mockctl/reload`):** Enables headless CI/CD runners and Docker containers to trigger instant zero-downtime router reloads from updated specs without restarting processes or losing dynamic ports.
- **Recursive RFC 7396 JSON Merge Patch Deep Object Merge:** Adheres strictly to RFC 7396 Section 3 recursive deep-merge semantics for stateful `PATCH` mutations, preserving sibling attributes in complex nested JSON documents while removing explicitly `null`-ed fields.
- **RFC 7233 / RFC 9110 HTTP Range Header Collection Pagination (`Range: items=0-9`):** Implements item-range pagination headers returning `206 Partial Content` with `Content-Range: items 0-9/142`, enabling frontend clients (Supabase, PostgREST) to paginate in-memory collections natively.
- **Deterministic Server-Sent Events (SSE) Stream Controls (`Prefer: sse-count=`, `sse-interval=`):** Provides deterministic stream pacing and frame counts for `text/event-stream` endpoints via `Prefer` headers, query parameters, or CLI flags (`--sse-count`, `--sse-interval`), enabling automated testing of LLM token streaming and live feeds.
- **OpenAPI 3.x Query Parameter `style` and `explode` Deserialization Matrix (RFC 6570):** Conforms strictly to OpenAPI query serialization styles (`form`, `spaceDelimited`, `pipeDelimited`, `deepObject`) with `explode: true|false`, deserializing complex query arguments into typed Go structures without false validation failures.
- **Browser Cookie-Based Session State Partitioning (`Cookie: mockctl_session=<id>`):** Extends multi-tenant session isolation with cookie detection, allowing browser-based E2E test suites (Cypress, Playwright) to partition state across parallel browser contexts simply by setting a session cookie.
- **Automatic Base64 Decoding for Binary Media Responses:** Automatically detects Base64-encoded strings in mock examples or synthesized data when responding with binary media types (`image/*`, `application/pdf`, `application/zip`, `application/octet-stream`), decoding them into raw binary bytes so browser `<img src>` tags and PDF viewers render natively without corruption.
- **OpenAPI 3.x Discriminator Implicit Schema Component Resolution:** Adheres to the OpenAPI 3.0/3.1 specification rule where omitted `discriminator.mapping` implicitly maps property values directly to schema component names (`#/components/schemas/{value}`), preventing false 422 validation rejections.
- **Granular Kubernetes Liveness & Readiness Probes (`/__mockctl/health/live` & `/health/ready`):** Exposes distinct container health check endpoints separating process liveness (`/health/live` or `/healthz`) from traffic readiness (`/health/ready` or `/readyz`), returning 503 during startup and graceful shutdown drain.
- **OpenAPI 3.1 Multi-Type Schema Validation & Fake Synthesis (`type: ["string", "null"]`):** Safely validates multi-type union arrays in OpenAPI 3.1 / JSON Schema 2020-12 without runtime type-assertion panics, synthesizing realistic non-null mock values while respecting null-testing preferences.
- **RFC 8288 Standard `Link` Header Pagination Query Preservation:** Preserves all active client query parameters (filters, sorting, searches, sparse fieldsets) when generating RFC 8288 `first`, `prev`, `next`, and `last` pagination links, ensuring client-side navigation continuity.
- **Directory & Multi-Specification Unified Mounting (`mockctl serve ./specs/`):** Auto-discovers and mounts all OpenAPI specifications located within a directory or glob onto a single unified server instance, routing non-colliding base paths directly and prefixing colliding paths by filename.
- **Dynamic Transient Route Override & Stubbing API (`POST` & `DELETE /__mockctl/overrides`):** Enables automated E2E test suites (Cypress, Playwright, Vitest) to register scenario-specific route stubs on the fly with custom status codes, bodies, headers, and auto-expiring `times: N` counts without mutating the OpenAPI specification.
- **OpenAPI Operation-Level Vendor Extensions (`x-mock-delay`, `x-mock-status`, `x-mock-example`):** Allows contract authors to define realistic per-operation behaviors (simulating slow endpoints, default accepted statuses, or preferred examples) directly in the OpenAPI contract without requiring per-request headers.
- **Interactive TTY Live Verbose Logging Toggle Hotkey (`v` / `V`):** Adds an interactive keyboard shortcut (`v`) in TTY raw mode to toggle `--verbose` request logging on and off dynamically during runtime without restarting the server or losing in-memory state.
- **Multi-Byte UTF-8 Exact Byte Length Calculation for HTTP `Content-Length` (RFC 9110 Section 8.6):** Strictly calculates `Content-Length` header values using raw serialized UTF-8 byte buffer lengths (`len(bodyBytes)`), eliminating truncated payloads and client socket stalls on internationalized strings, emojis, and multi-byte scripts.
- **OpenAPI 3.1 Webhooks Dynamic Subscription API (`POST /__mockctl/webhooks/subscribe`):** Supports registering dynamic webhook target URLs, automatically dispatching asynchronous HTTP POST events with newly created entity payloads whenever matching stateful mutations occur.
- **Static Asset ETag & Conditional HTTP Caching (`If-None-Match` / `304 Not Modified`) on `--static-dir`:** Preserves RFC 9110 conditional caching on static asset directories, emitting `ETag` and `Last-Modified` and returning `304 Not Modified` on cache hits to support realistic SPA browser asset loading.
- **Automated Webhook HMAC SHA-256 Cryptographic Signatures:** Automatically computes HMAC SHA-256 digests of webhook payloads using configured secrets, injecting standard `X-Hub-Signature-256: sha256=<hex>` and `X-Signature-Timestamp` headers so application webhook receivers verify signatures without disabling security middleware.
- **OpenAPI Multipart Part Content-Type Validation in Strict Mode:** In `--strict` mode, validates individual file part MIME types against declared `encoding[name].contentType` whitelists, rejecting unauthorized file formats (e.g. executables, scripts) with RFC 9110 `415 Unsupported Media Type` or `422 Unprocessable Entity`.
- **Prometheus Metric Route Template Normalization & Cardinality Bounding:** Normalizes Prometheus metric path labels to spec route templates (`path="/users/{id}"`) and groups 404/unmatched routes under `path="unmatched"`, eliminating memory exhaustion and scraper crashes from high-cardinality dynamic paths.
- **Query Parameter Deep Object Nested Array Deserialization:** Recursively parses empty brackets (`?filter[tags][]=urgent`) and numeric indices (`?filter[status][0]=active`) within `style: deepObject` queries into typed Go string slices for deep relational state filtering.
- **Cross-Platform Case-Insensitive `$ref` Fallback Resolver for Linux CI & Docker:** Implements an intelligent case-insensitive file resolution fallback on Linux filesystems, resolving case mismatches created on Windows/macOS (e.g. `$ref: User.yaml` vs `user.yaml`) and preventing broken CI container builds with diagnostic warnings.
- **RFC 7234 / RFC 9111 `Vary` Header Dynamic Token Merging:** Intelligently merges and deduplicates spec-declared `Vary` header tokens (e.g. `Accept`, `X-API-Version`, `X-Tenant-ID`) with standard `Origin, Accept-Encoding` tokens, ensuring 100% cache contract fidelity across proxies and CDNs.
- **PKS-026 Nested Sub-Resource "Flat Path" Composite Key Routing (`/users/{userId}/posts/{postId}`):** Flattens nested RESTful relationships into composite collection keys (`users/{userId}/posts`), ensuring strict parent-child tenant data isolation and auto-injecting parent foreign keys on child mutations.
- **RFC 9110 / RFC 7231 Quality Factor (`q` Weight) Content Negotiation:** Parses weighted `Accept` headers (`Accept: application/xml;q=0.9, application/json;q=0.8`), dynamically resolving to the highest-weight supported media representation and rejecting explicitly forbidden formats (`q=0`) with `406 Not Acceptable`.
- **OpenAPI Polymorphic `oneOf` / `anyOf` Mock Response Variant Selector (`Prefer: variant=<name>`):** Allows API consumers to dynamically request specific polymorphic response variants via `Prefer: variant=<name>`, `Prefer: oneof-index=N`, or `?__variant=<name>`, breaking out of default 0th-index generation without spec edits.
- **OpenAPI `schema.default` Automatic Property Fallback Injection on Mutations (`POST` / `PUT`):** Automatically traverses request body schemas during stateful resource creations and injects declared `default:` property values for any omitted optional fields, preventing frontend `TypeError: Cannot read properties of undefined` crashes.
- **Single Page Application (SPA) HTML5 History Fallback for Static Directory (`--spa`):** Transparently rewrites unmatched non-API static asset requests to `./dist/index.html` with `Content-Type: text/html; charset=utf-8`, enabling seamless full-stack React Router, Vue Router, and Angular client-side routing.
- **Interactive TTY State Snapshot Export Hotkey (`d` / `D` for Instant Fixture Dump):** Adds an interactive keyboard shortcut (`d` or `D`) in TTY raw mode to immediately dump the active in-memory state store into a timestamped JSON snapshot file (`mockctl-snapshot-<timestamp>.json` or configured `--state-file`) without interrupting running servers.
- **PKS-027 / IMP-006 Admin API LAN Security & Local Authorization Token (`--admin-token`, `--admin-allow-remote`):** Per EDL-058 (PKS-027 v1.1), `/__mockctl/*` endpoints are restricted to loopback by default, rejecting **all** external calls (even with a valid token) with `403 Forbidden` when binding to `0.0.0.0`; remote admin access requires the explicit opt-in `--admin-allow-remote` plus a valid token, rejecting missing/invalid tokens with `401 Unauthorized`. Loopback read-only GET is token-free; mutating admin calls require the token.
- **PKS-027 / IMP-006 Dynamic Chaos Engineering Control API (`GET` & `PATCH /__mockctl/chaos`):** Connects directly to the existing `runtime.ChaosEvaluator` infrastructure from IMP-006, allowing automated test runners (k6, Locust, Cypress) to inspect and dynamically update error rates, latency delays, and error codes on the fly without restarting the server.
- **PKS-027 / IMP-007 Live Real-Time Server-Sent Events (SSE) Observability Stream (`GET /__mockctl/events`):** Hooks directly into the existing `internal/runtime/admin_sse.go` and `runtime.EventBroker` from IMP-007, streaming live request telemetry, state mutations, and 2-second heartbeats to browser test runners and dashboards without polling.
- **Automated Asynchronous Webhook Delivery Retries & Exponential Backoff Simulation (`--webhook-retries`):** Simulates production webhook delivery resiliency (Stripe/GitHub style) by retrying failed webhook dispatches up to 3 times with exponential backoff (500ms, 1s, 2s) and tracking delivery attempts in the request journal.
- **OpenAPI Server URL Template Variables CLI Overrides (`--server-var <key>=<val>`):** Enables contract consumers to dynamically override OpenAPI 3.x `{variable}` placeholders in `servers[0].url` (e.g. `--server-var env=staging --server-var version=v2`) directly from the CLI without editing the OpenAPI specification file.
- **Strict CORS Allowed Origins Whitelist Validation (`--cors-origins <csv>`):** Extends `internal/runtime/server.go:mockCorsMiddleware` with explicit origin whitelist checking, reflecting only approved origins and rejecting preflight `OPTIONS` requests from unauthorized origins with RFC 9110 `403 Forbidden`.
- **Docker/Alpine Built-in Fallback MIME Table for Static Assets (`.wasm`, `.mjs`, `.woff2`, `.webp`, `.svg`):** Provides a built-in fallback MIME registry for `--static-dir` asset serving, guaranteeing correct `Content-Type` headers in minimal Docker and Alpine Linux containers lacking `/etc/mime.types` and preventing browser execution blocks on WebAssembly and ES modules.
- **CI/CD Process Lifecycle Management via PID File (`--pid-file <path>`):** Writes the server's OS process ID to a designated file upon successful socket binding and automatically removes it on shutdown, enabling deterministic process supervision and clean teardown in CI/CD pipeline traps (`kill -TERM $(cat /tmp/mockctl.pid)`).
- **Explicit Custom Environment File Loading (`--env-file <path>`):** Enables contract authors and test runners to explicitly load target `.env` files (e.g. `--env-file .env.ci` or `--env-file .env.test`) before evaluating configuration precedence, eliminating the need to rename files across test stages.
- **OpenAPI Numeric Integer Strictness & Range Bounds (`format: int32` / `format: int64`) in Strict Mode:** In `--strict` mode, validates numeric inputs against declared integer types and formats, enforcing signed 32-bit and 64-bit boundaries and rejecting fractional floats (`42.5`) with RFC 9110 `422 Unprocessable Entity`.
- **Dynamic Template Macro Echoing in OpenAPI Custom Response Headers (`X-Echo: {{$request.header.Name}}`):** Extends dynamic template macro interpolation to OpenAPI spec-defined and custom response headers, enabling mock endpoints to dynamically reflect incoming request headers, query parameters, and path variables into response headers.
- **RFC 9112 HTTP Header Control Character Sanitization & Smuggling Defense (CWE-113):** Enforces strict RFC 9112 Section 5.1 header validation across all outbound and dynamic response headers, stripping illegal ASCII control characters (0x00–0x1F, 0x7F) and raw CRLF sequences to eliminate HTTP response splitting and proxy desynchronization attacks.
- **Deterministic Route Specificity Sorting & Parameter Shadowing Guard (Static > Param > Catch-All):** Sorts all OpenAPI routes prior to router mounting by exact static segments, parameterized segments, and wildcard depth, eliminating route shadowing where `/users/{id}` accidentally intercepts `/users/me` due to randomized Go map iteration.
- **ECMA-262 Regex Lookaround Compatibility with Go RE2 (`pattern: '^(?=.*[a-z]).*$'`):** Employs full ECMA-262 regex evaluation for OpenAPI string schema patterns, preventing Go standard library RE2 engine panics and unhandled 500 errors on complex password or token lookaround assertions (`(?=...)`, `(?!...)`).
- **OpenAPI Query Parameter `schema.default` Fallback in Stateful Filtering & Slicing:** Automatically inspects declared OpenAPI query parameters on incoming requests, auto-populating contract `default` values (e.g. `limit: 20`, `status: "active"`) when omitted by clients before evaluating collection filtering, sorting, or pagination slicing.
- **Boolean Query Parameter Flag-Style Presence Coercion (`?active` without `=true`):** Recognizes standard web flag-style boolean query parameters present without explicit values (`?active` or `?published`), safely coercing them to boolean `true` instead of rejecting them with `400 Bad Request` in `--strict` mode.
- **Dynamic Response Header Case-Insensitive Canonicalization & Deduplication (RFC 9110):** Normalizes all custom, spec-defined, and CLI-injected (`--header`) response headers through `http.CanonicalHeaderKey`, enforcing strict precedence hierarchy and eliminating conflicting duplicate casing lines on HTTP/1.1 and HTTP/2 wire transmissions.
- **JSON Large Integer Precision Guard (`json.Decoder.UseNumber()` for Snowflake IDs & 64-bit BIGINTs):** Configures all internal JSON decoders with `decoder.UseNumber()`, preserving 64-bit integer strings across unmarshaling and state storage and preventing IEEE 754 float64 mantissa truncation (> $2^{53}-1$) on Twitter/Discord Snowflake IDs and database BIGINTs.
- **JSON Schema `multipleOf` Floating-Point Epsilon Tolerance Guard:** Implements decimal scaling and an epsilon threshold (`1e-9`) for floating-point `multipleOf` validations, eliminating false-positive `422 Unprocessable Entity` rejections on valid decimal increments (e.g. `19.99` with `multipleOf: 0.01` or `0.3` with `multipleOf: 0.1`) caused by binary floating-point modulo inaccuracies in Go.
- **HTTP Parameter Pollution (HPP) Defense in Strict Mode (CWE-235):** In `--strict` mode, detects when client requests supply duplicate query parameter keys for properties defined as scalar primitives (`type: string`, `integer`, `boolean`), rejecting them with RFC 9110 `400 Bad Request` to safeguard downstream backend microservices against parameter pollution vulnerabilities.
- **Reverse Proxy Forwarded Header Translation for Dynamic Absolute URLs (`X-Forwarded-Proto`, `X-Forwarded-Host`, `Forwarded` - RFC 7239):** Inspects standard `Forwarded` and legacy `X-Forwarded-*` headers when running behind Ingress controllers or reverse proxies, synthesizing correct public-facing absolute URLs for `Location:` headers, RFC 8288 pagination `Link:` headers, and interactive API documentation consoles (`GET /__mockctl/docs`).
- **OpenAPI Extended String Formats (`uri-reference`, `duration`, `iri`, `iri-reference`):** Extends `--strict` mode semantic format validation to support RFC 3986 relative URIs (`format: uri-reference`), ISO 8601 duration strings (`format: duration`), and RFC 3987 internationalized resource identifiers (`format: iri` and `iri-reference`).
- **Stateful In-Memory Collection Multi-Field Compound Sorting (`?sort=field1:asc,field2:desc`):** Supports multi-column compound sort parameters across in-memory collections, evaluating primary sort keys and applying secondary tie-breaking comparisons matching relational database query behaviors.
- **Deterministic Pseudo-Random Collection Shuffling (`Prefer: shuffle` / `?__shuffle=true`):** Adds support for RFC 7240 `Prefer: shuffle` directives, applying a seed-backed Fisher-Yates shuffle to collection slices to enable frontend infinite scroll and sort resilience testing with 100% reproducible repeat runs.
- **RFC 9110 Request URI Length Bounding Guard (`414 URI Too Long` / CWE-400):** Enforces a strict 8192-byte (8KB) maximum URI length threshold in early middleware, immediately fast-failing oversized client query strings and recursive path attacks with RFC 9110 `414 URI Too Long` before engaging route matchers, regexes, or memory buffers.
- **Unix Domain Socket (UDS) Server Listener Mode (`--socket <path>` / `MOCKCTL_SOCKET`):** Binds the headless server to an IPC Unix domain socket file (`unix:///path/to/mockctl.sock`) with secure `0660` permissions and automated teardown unlinking, eliminating port conflicts on multi-tenant CI runners while delivering sub-millisecond IPC performance.
- **Dynamic Template Macro Deep Nested Path & Array Index Resolution (`{{$request.body.items[0].id}}` & JSON Pointer):** Extends request body template macro interpolation to support deep dotted property paths with array index bracket notation (`user.items[0].sku`) and standard RFC 6901 JSON Pointers (`#/user/items/0/sku`), allowing complex payloads to be echoed into mock responses.
- **RFC 9110 Content Negotiation Media Range Specificity Tie-Breaking (`type/subtype` > `type/*` > `*/*`):** Breaks quality factor (`q`) weight ties during content negotiation according to RFC 9110 Section 12.5.1 media range specificity hierarchy, ensuring specific subtypes (`application/json`) consistently take precedence over wildcard subtypes (`application/*`) and global wildcards (`*/*`).
- **OpenAPI Schema Primary Key Vendor Extension (`x-primary-key` / `x-pk`):** Honors schema-level `x-primary-key` and `x-pk` vendor extensions on resource schemas, allowing API contract designers to explicitly designate business primary keys (e.g. `sku`, `code`, `order_number`) when path parameters use generic names (`{itemId}`).
- **Schema Property-Level `default:` Precedence in Fake Response Generation:** Enhances the Tier 8 fake generator fallback by inspecting schema properties for declared `default:` values before generating random gofakeit strings, ensuring mock responses reflect contract default values (e.g. `status: "pending"`, `role: "member"`).
- **Singular-to-Array Query Parameter Auto-Wrapping (`type: array` in query):** In `--strict` mode, automatically wraps singular query parameter scalar values into single-element slices (`[]string{"urgent"}`) when the OpenAPI schema declares `type: array` with `style: form, explode: true`, eliminating false validation rejections from client single-item query serialization.
- **RFC 9110 Future Date Clock Skew Defense in `If-Modified-Since` Caching:** Adheres strictly to RFC 9110 Section 13.1.3 by ignoring `If-Modified-Since` headers carrying timestamps in the future compared to server time (with a 1s clock skew tolerance), treating requests as unconditional and serving fresh `200 OK` responses to prevent client cache desynchronization.
- **OpenAPI Operation `responses[status].headers` Synthetic Generation & Schema Validation:** Synthesizes realistic mock values conforming to declared `schema` (`type`, `format`, `enum`, bounds) or `example`/`default` definitions under `responses[status].headers`, automatically registering them into CORS `Access-Control-Expose-Headers`.
- **Stateful In-Memory Collection Bulk Delete by Arbitrary Query Filter (`DELETE /resource?status=inactive`):** Supports criteria-based bulk resource purges by applying collection filtering to `DELETE /resource?param=val`, atomically deleting all matching entities under write lock, cascading dependent child removals, and returning `200 OK {"deleted": count, "ids": [...]}`.
- **OpenAPI String `pattern` Reverse-Regex Dynamic Mock Generation:** Synthesizes realistic random strings strictly matching regular expressions declared in OpenAPI string `pattern` schemas using reverse-regex AST traversal, guaranteeing generated mock data passes client-side validation libraries (Zod, Yup, Pydantic).
- **Stateful Memory Store Bounded Collection Guard (`--max-collection-records <N>` / CWE-400 Defense):** Prevents runaway memory consumption and out-of-memory (OOM) crashes in stateful mode by capping per-collection records at `--max-collection-records` (default: 10,000), returning RFC 9110 `507 Insufficient Storage` when capacity is exceeded.
- **Stateful Relational Cross-Collection Query Embedding & Expansion (`?_embed=` & `?_expand=`):** Enables master-detail and relational entity fetching by resolving `?_embed=<childCollection>` (inlining child records where foreign key matches parent ID) and `?_expand=<parentCollection>` (inlining parent record referenced by entity foreign key) directly within stateful `GET` queries.
- **OpenAPI Schema Property `x-faker` / `x-fake` Generator Extension:** Supports industry-standard `x-faker:` and `x-fake:` vendor extensions on schema properties, dispatching directly to matching `gofakeit` provider generators (`phone.number`, `internet.avatar`, `company.name`) to synthesize authentic domain-specific mock values and prevent client UI input mask crashes.
- **RFC 9110 `501 Not Implemented` for Global Unsupported / Unknown HTTP Verbs:** Terminates requests carrying unrecognized HTTP methods (e.g. WebDAV verbs `PROPFIND`, `MKCOL`, `LOCK` or custom verbs `SEARCH`, `PURGE`) with RFC 9110 `501 Not Implemented` and a structured error payload, reserving `405 Method Not Allowed` strictly for globally recognized methods that are disallowed on the target route.
- **W3C `Server-Timing` Header Integration (`--server-timing` / `MOCKCTL_SERVER_TIMING`):** Injects standardized W3C `Server-Timing` headers detailing sub-millisecond execution breakdowns (`route`, `validate`, `db`, `synth`, `total`) into HTTP responses and CORS expose lists, enabling Chrome DevTools and automated test runners to profile mock server performance natively.
- **Stateful Preloaded Fixture Schema Validation on Boot (`--validate-fixtures`):** Validates all preloaded JSON fixture records (`--state-file`, `--seed-file`) against their matching OpenAPI schemas during server boot in `--strict` mode, failing startup with actionable diagnostic logs and Exit Code 1 on contract violations to prevent corrupted fixtures from silently polluting test runs.
- **Lenient Base Path Routing (`--lenient-base-path`):** Mounts all API routes at both the spec-declared base path prefix (`/v1/users`) and the clean root path (`/users`), eliminating 404 Route Not Found errors caused by conflicting client-side SDK `baseURL` configurations.
- **Stateful Native Soft-Delete Lifecycle & Automatic Query Filtering (`x-soft-delete` / `deletedAt`):** Manages soft-delete lifecycles by setting `deletedAt` timestamps on `DELETE /collection/{id}` rather than physical eviction, automatically excluding soft-deleted items from `GET /collection` queries unless requested via `?include_deleted=true`, and supporting restore operations via `POST /collection/{id}/restore`.
- **HTTP `Accept-Language` Content Negotiation & Multi-Locale Dynamic Mocking (`--locale` / `Accept-Language`):** Negotiates client language preferences from `Accept-Language` headers (or `--locale <lang>` / `MOCKCTL_LOCALE`), configuring the faker engine to synthesize realistic localized names, addresses, cities, and phone numbers across supported locales (`de`, `fr`, `es`, `ja`, `zh`, etc.).
- **Multipart Form Nested JSON Part Deserialization (`encoding[part].contentType: application/json`):** Automatically deserializes JSON-encoded parts inside `multipart/form-data` requests into structured Go maps/slices prior to schema validation and state store ingestion, preventing false `422 Unprocessable Entity` rejections on file upload endpoints carrying metadata.
- **Trusted Proxy CIDR Whitelisting & Anti-Spoofing Guard (`--trusted-proxies` / CWE-290 Defense):** Inspects incoming socket remote addresses against a trusted CIDR whitelist before honoring forwarded headers (`X-Forwarded-For`, `Forwarded`), stripping forged client IP headers from untrusted connections to prevent localhost authentication bypass on management endpoints.
- **Stateful Relational Foreign Key Update Policies (`onUpdate: cascade`, `onUpdate: restrict`, `onUpdate: set-null`):** Maintains referential integrity across in-memory collections during primary key mutations (`PUT` / `PATCH`), automatically propagating new keys to dependent child collections (`cascade`), blocking updates when active children exist (`restrict`), or setting child foreign keys to null.
- **RFC 9110 `304 Not Modified` Response Header Cleansing & Removal Guard:** Unconditionally strips representation metadata headers (`Content-Type`, `Content-Length`, `Content-Encoding`, `Content-Range`, `Transfer-Encoding`) from `304 Not Modified` responses per RFC 9110 Section 15.4.5, transmitting exactly 0 body bytes to eliminate client HTTP parser desync and hang bugs.
- **RFC 7240 `Prefer: return=minimal` vs `return=representation` Mutation Semantics:** Respects client return preferences on mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`), returning zero body bytes / `204 No Content` for `return=minimal` or the complete modified resource representation for `return=representation`, alongside standard `Preference-Applied: return=...` response headers.
- **RFC 6902 JSON Patch `copy` & `move` Atomic Operations Support:** Completes RFC 6902 specification coverage by implementing atomic `copy` and `move` operations on `application/json-patch+json` payloads, strictly rolling back all mutations if any source or destination pointer fails.
- **Dynamic Template Macro Relative Date & Time Offset Math (`{{$now + 7d}}`, `{{$now - 1h}}`):** Enhances response and fixture template interpolation with relative time math supporting time offset durations (`s`, `m`, `h`, `d`, `w`, `y`), guaranteeing valid future expiration and past creation timestamps for tokens, subscriptions, and trials.
- **Dynamic Template Macro Interpolation in Preloaded Fixture Files (`--state-file` & `--seed-file`):** Evaluates dynamic template macros within preloaded state and seed fixture JSON files during server boot and state reset, preventing stale hardcoded timestamps from corrupting client-side date validity assertions.
- **Transient Route Override by OpenAPI `operationId` (`POST /__mockctl/overrides`):** Allows automated E2E test suites (Playwright, Cypress) to register scenario stubs directly by `operation_id` (e.g. `getUserById`), automatically resolving the underlying HTTP method and path from the compiled specification to decouple test stubs from route refactoring.
- **OpenAPI `x-enum-varnames` & `x-enum-descriptions` Rich Enum Mapping & Coercion:** Recognizes symbolic enum names declared via `x-enum-varnames`, accepting and coercing symbolic string names (e.g. `"Pending"`) into declared integer/string codes in `--strict` mode while displaying rich descriptions in documentation consoles.
- **Stateful Collection Atomic Field Increment & Decrement Directives (`$inc` / `$dec` & `?_inc=` / `?_dec=`):** Executes atomic numerical field increments and decrements under write lock via query parameters (`?_inc=views:1`) or JSON body directives (`{"$inc": {"views": 1}}`), ensuring zero lost updates across concurrent automated test runs while respecting schema numeric bounds.
- **HTTP Security Headers Profile & HSTS Simulation (`--security-headers` / `--hsts`):** Injects a standardized suite of hardened security headers (`Strict-Transport-Security`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy`) on all mock responses, satisfying automated security scanners and frontend security assertions without manual header flags.
- **Negotiated Media-Type Scoped Example Resolution:** Scopes named example lookups (`Prefer: example=<name>`) strictly to the negotiated media type's `content[mime].examples` map, preventing XML and CSV consumers from inadvertently receiving unmarshaled JSON payloads or causing parser crashes.
- **Transparent `.json.gz` Compressed Fixture File Ingestion & Export:** Automatically detects `.json.gz` / `.gz` extensions on `--state-file` and `--seed-file`, streaming decompression on startup/reset and compression on shutdown, and supporting gzip encodings on `GET` and `POST /__mockctl/state` to reduce fixture transfer footprints by over 90%.
- **W3C `Clear-Site-Data` Header Dynamic Injection (`Prefer: clear-site-data=` / `?__clear_site_data=`):** Injects standardized W3C `Clear-Site-Data: "cache", "cookies", "storage"` response headers via `Prefer` directives or query parameters, enabling automated frontend test suites (Cypress, Playwright) to test session sign-out and browser storage purging natively.
- **OpenAPI Query Parameter `allowReserved: false` Strict Percent-Encoding Validation (RFC 3986):** In `--strict` mode, validates that query parameters with default `allowReserved: false` do not contain unencoded RFC 3986 reserved characters (`:/?#[]@!$&'()*+,;=`), rejecting raw unencoded characters with RFC 9110 `400 Bad Request` to guarantee strict URI encoding compliance.
- **RFC 9110 Multipart Byte-Range Requests (`Range: bytes=0-50, 100-150` -> `206 Partial Content` with `multipart/byteranges`):** Adheres to RFC 9110 Section 14.1.2 by handling requests for multiple disjoint byte ranges, returning `206 Partial Content` with `Content-Type: multipart/byteranges; boundary=...` and wrapping each individual range chunk with its own `Content-Range: bytes START-END/TOTAL` header to support advanced multi-chunk download managers and PDF stream readers.
- **OpenAPI 3.1 Webhooks Inbound Receiver & Verification API (`POST /__mockctl/webhooks/receive/{name}`):** Mounts an inbound webhook receiving endpoint that validates incoming client or third-party event payloads against OpenAPI 3.1 `webhooks[name].post.requestBody` schemas, verifies optional HMAC SHA-256 signatures (`X-Hub-Signature-256`), and records validated events into an inspectable journal (`GET /__mockctl/webhooks/journal`) for end-to-end event-driven architecture testing.
- **OpenAPI `readOnly` & `writeOnly` Schema Property Validation in Multipart Form Bodies:** In `--strict` mode, extends schema visibility rules to `multipart/form-data` uploads by inspecting textual form parts, rejecting client submissions of properties declared `readOnly: true` with RFC 9110 `422 Unprocessable Entity` ("Part 'x' is readOnly and cannot be supplied by client").
- **Dynamic Template Macro Math Expressions for Numerical Fields (`{{$math.add ...}}`, `{{$calc ...}}`):** Enhances response template macro interpolation with safe numerical arithmetic expressions (`{{$math.add $request.body.subtotal $request.body.tax}}`, `{{$math.sub ...}}`, `{{$math.mul ...}}`, `{{$math.div ...}}`, `{{$math.round ...}}`), enabling realistic financial, cart, discount, and balance calculation endpoint mocking without hardcoded values.
- **Stateful In-Memory Collection Full-Text Search Relevance Scoring (`?q=` with `_score` Ranking):** Enhances full-text search (`?q=` / `?search=`) across in-memory collections by calculating a weighted relevance score based on term frequency and field weights (matching in title/name scored higher than description/body), sorting matching results by `_score` descending and exposing score metadata in response envelopes.
- **POSIX Zero-Downtime Socket Handoff & Seamless Binary Restart (`SIGUSR2` / Fork & Exec Lifecycle):** Traps `SIGUSR2` on POSIX systems to execute a zero-downtime binary upgrade or restart by passing active listener file descriptors (`exec.Command` with `ExtraFiles`) to a newly spawned Mockctl child process, performing an atomic socket handoff and exiting the parent process without dropping active client TCP connections.
- **RFC 9110 `If-Range` Conditional Byte-Range Validation (`If-Range: <etag> | <HTTP-date>` -> `206 Partial Content` vs `200 OK` Fallback):** Evaluates `If-Range` headers on partial content requests: if the client's validator matches current entity state, returns `206 Partial Content` for requested byte slices; if the validator mismatches (resource modified since download start), automatically ignores `Range` and serves the complete fresh resource with `200 OK` to prevent client file corruption.
- **Server-Sent Events (SSE) Proxy Keep-Alive Heartbeat Frames (`: ping

` / `: keepalive

`):** Injects periodic SSE comment heartbeat frames (configurable via `--sse-heartbeat <duration>`, default: `15s`) during quiet intervals in streaming responses, resetting idle connection timers on intermediate reverse proxies (AWS ALB, NGINX, Cloudflare) without triggering client-side `EventSource.onmessage` handlers.
- **RFC 9110 Safe Methods Mutation Guard (Idempotency & Read-Only Enforcement for `GET`, `HEAD`, `OPTIONS`):** Strictly enforces RFC 9110 Section 9.2.1 safe method semantics across all stateful middleware: safe HTTP methods (`GET`, `HEAD`, `OPTIONS`, `TRACE`) are guaranteed read-only, ignoring state-altering directives (`?_inc=`, `?_dec=`, mutation bodies) or rejecting them in `--strict` mode to preserve caching idempotency.
- **Stateful In-Memory Collection Aggregate Metrics & Grouping API (`?_aggregate=` & `?_groupBy=`):** Computes aggregated numerical and count metrics (`sum:field`, `avg:field`, `count`, `min:field`, `max:field`) and categorical groupings (`?_groupBy=status`) under read lock on collection endpoints, returning structured metadata in response envelopes for seamless dashboard and chart UI mocking.
- **Stateful Collection Page Size Clamping & Maximum Limit Defense (`--max-page-size <N>` / CWE-400 Defense):** Prevents memory exhaustion and out-of-memory panics by capping client pagination limits (`?limit=`, `?size=`, `?page_size=`) at `--max-page-size` (default: 100), clamping excessive limits safely and injecting warning headers (`X-Mockctl-Warning`).
- **OpenAPI `style: form, explode: false` Object Parameter Deserialization (RFC 6570 Key-Value Comma Tuples):** Deserializes non-exploded object query parameters (`?filter=status,active,priority,high` or `?color=R,100,G,200,B,150`) into structured Go maps matching OpenAPI schemas, eliminating false `422 Unprocessable Entity` validation rejections in `--strict` mode.
- **HTTP/1.1 Chunked Trailer Headers Support (`Trailer: X-Checksum-SHA256, Server-Timing` / RFC 9110 Section 6.5):** Implements RFC 9110 Section 6.5 chunked response trailers by announcing `Trailer: <keys>` in initial headers and flushing dynamic trailing metadata (streaming payload integrity hashes, cryptographic signatures, or final execution metrics) via `http.TrailerPrefix` after the final data chunk.
- **OpenAPI 3.1 Dynamic JSON Schema References (`$dynamicRef` & `$dynamicAnchor` / JSON Schema 2020-12):** Implements JSON Schema 2020-12 dynamic scoping, allowing `$dynamicRef: "#node"` to resolve dynamically to the enclosing scope's `$dynamicAnchor: "node"`, eliminating false `422 Unprocessable Entity` validation rejections on complex recursive data structures, AST expression trees, and polymorphic UI components.
- **OpenAPI Spec-Driven Mock OAuth2 Token Issuer & Sandbox API (`POST /__mockctl/oauth/token` / RFC 6749):** Mounts a lightweight embedded RFC 6749 OAuth2 mock token issuer supporting `client_credentials`, `password`, and `authorization_code` grant types, issuing standardized signed/opaque Bearer tokens and automatically registering them in the active validator cache to enable zero-friction frontend login and auth SDK testing.
- **Dynamic Response Template Macro Conditional Logic & Expressions (`{{$if <cond> <then> <else>}}`):** Enhances the response template macro engine with safe ternary conditional evaluation (`{{$if <expr> <then_val> <else_val>}}`) supporting equality, numeric comparison (`gt`, `lt`), and substring (`contains`) operators, allowing mock responses to dynamically adapt their payload fields based on request parameters without custom code.
- **Stateful Relational Cross-Collection Query Filtering by Child Attributes (`?_has=<relation>&<relation>.<prop>=<val>`)**: Enables parent collections to be filtered based on the existence and properties of their child relations (`?_has=orders&orders.status=pending`), executing an in-memory sub-query join under read lock and returning only parent entities with matching relational children.
- **HTTP/1.1 `103 Early Hints` Informational Response Simulation (RFC 8297 / Preload Acceleration):** Simulates RFC 8297 `103 Early Hints` by flushing interim informational headers carrying asset preload `Link` headers before evaluating latency delays or body generation, enabling modern frontend frameworks (Next.js, Remix, Vite) and CDNs to test preload performance and client interceptor resilience.
- **OpenAPI Path Parameter `style: simple` Array & Object Deserialization (RFC 6570):** Adheres to RFC 6570 Section 3.2.2 for default path parameters, deserializing comma-separated path parameter segments into typed Go slices (e.g. `/users/1,2,3`) and alternating or key-value object pairs (e.g. `/users/role,admin,dept,eng` or `/users/role=admin,dept=eng`) for schema validation and state routing.
- **Server-Sent Events (SSE) Route Live Event Broadcast API (`POST /__mockctl/events/broadcast`):** Mounts an on-demand SSE broadcast management API enabling automated E2E test suites (Playwright, Cypress) to inject dynamic live event frames (`event: name\ndata: {...}\n\n`) directly into all active client connections subscribed to a target mock streaming route without server restarts.
- **OpenAPI Webhook Dead-Letter Queue (DLQ) & Failed Delivery Inspection (`GET /__mockctl/webhooks/dlq`):** Automatically routes permanently failed webhook deliveries (after exhausting configured `--webhook-retries`) into an inspectable Dead-Letter Queue, providing management endpoints (`GET`, `DELETE`, and `POST /__mockctl/webhooks/dlq/{id}/retry`) to verify webhook error handling and manual redelivery flows.
- **Dynamic Template Macro Auto-Incrementing Sequence Generator (`{{$seq}}` / `{{$seq <name> <start> <step>}}`):** Introduces thread-safe, atomic auto-increment sequence macros supporting global (`{{$seq}}`) and named isolated counters (`{{$seq 'inv' 1000 1}}`), generating deterministic sequential identifiers (e.g. `INV-1001`, `INV-1002`) for realistic billing, accounting, and ticket mocking.
- **RFC 9111 HTTP `Age` Header & Stale-While-Revalidate Cache Simulation (`Prefer: age=N`, `Prefer: cache-control=...`):** Simulates RFC 9111 HTTP cache freshness and stale-while-revalidate behaviors via per-request overrides (`Prefer: age=120`, `Prefer: cache-control="max-age=60, stale-while-revalidate=120"`), enabling frontend data-fetching libraries (React Query, SWR, Apollo Client) to test background cache revalidation workflows natively.
- **Stateful Multi-Collection Atomic Transaction API (`POST /__mockctl/tx` / All-or-Nothing Batch Operations):** Mounts an atomic multi-collection transaction endpoint executing batch inserts, updates, and deletes across multiple collections under a single write lock, guaranteeing complete all-or-nothing rollback on validation or constraint failure to prevent partial state corruption.
- **OpenAPI Content Negotiation with Media Type Parameters (`Accept: application/json; version=2.0`):** Matches client `Accept` headers containing media type parameters (e.g. `version=2.0`, `profile="https://..."`, vendor subtypes `application/vnd.myapi.v2+json`) against exact declared operation schemas in `responses[status].content`, preventing parameter stripping from collapsing versioned representations into generic fallbacks.
- **Stateful Collection Full-Text Search Match Highlighting & Contextual Snippets (`?_highlight=true` & `?_snippet=field:N`):** Extends stateful full-text search with highlighting and snippet extraction, wrapping matched query tokens in customizable HTML tags (`<mark>term</mark>` or `<em>term</em>`) and generating truncated contextual excerpts in the response envelope (`_highlightResult`) for realistic frontend autocomplete and search result UI testing.
- **Dynamic Template Macro Cryptographic Hashing & Base64 Encoding Utilities (`{{$hash.sha256 ...}}`, `{{$base64.encode ...}}`):** Enhances the template macro engine with cryptographic digests (`{{$hash.sha256}}`, `{{$hash.md5}}`, `{{$hash.hmac_sha256}}`) and base64 encoding/decoding (`{{$base64.encode}}`, `{{$base64.decode}}`), enabling dynamic token hashing, opaque cursor generation, and payload signatures without hardcoded static values.
- **Stateful In-Memory Collection Schema Validation On-Write in Non-Strict Mode (`--validate-mutations`):** Enforces strict OpenAPI schema validation specifically on mutating requests (`POST`, `PUT`, `PATCH`) targeting in-memory state collections while leaving read routing, query parameters, and non-stateful endpoints lenient, preventing malformed or invalid records from corrupting the in-memory database.
- **Stateful Relational Cascading Soft-Delete & Cascading Restore (`x-soft-delete` with `?cascade=true` & `POST /collection/{id}/restore?cascade=true`):** Enforces relational soft-deletion and restoration cascades: soft-deleting a parent automatically marks dependent child records with `deletedAt = now()`, and restoring a parent atomically restores all dependent child records soft-deleted in the same cascade batch.
- **OpenAPI Spec-Driven Webhook Dual-Secret Signature Rotation (`--webhook-secret-old` / Dual HMAC Signatures):** Simulates production zero-downtime webhook secret rotation by computing HMAC SHA-256 digests for both the active (`--webhook-secret`) and retiring (`--webhook-secret-old`) secrets, emitting comma-separated dual signatures in `X-Hub-Signature-256` to verify that client webhook receivers tolerate secret rotation without failing.
- **CORS Dynamic Wildcard Subdomain & Pattern Matching (`--cors-origins "*.staging.example.com"`):** Extends CORS origin validation with wildcard glob matching (`*.example.com`, `https://*-preview.vercel.app`), reflecting dynamically authorized subdomains in `Access-Control-Allow-Origin` to support multi-tenant preview deployments (Vercel, Netlify, Kubernetes ephemeral namespaces).
- **Stateful Collection Geo-Spatial Proximity & Bounding-Box Filtering (`?_near=` & `?_bbox=`):** Implements in-memory Haversine distance and bounding-box spatial filtering (`?_near=lat,lng,radius_km` and `?_bbox=min_lat,min_lng,max_lat,max_lng`), computing spatial distances, injecting `_distance_km` in item metadata, and sorting by proximity for realistic map and logistics mocking.
- **Dynamic Response Template Macro Array Generation & List Comprehension (`{{#repeat N}}` / `{{#each}}`):** Introduces array block helpers into the template macro parser (`{{#repeat <count>}}` and `{{#each <request_array>}}`), synthesizing dynamic JSON arrays and mapping request arrays with bounded iteration limits (max 100) to prevent denial of service.
- **Stateful In-Memory Collection Named Snapshot Tagging & Point-in-Time Restore API (`POST /__mockctl/snapshots`):** Mounts named snapshot checkpoint endpoints (`POST /__mockctl/snapshots?name=tag` and `POST /__mockctl/snapshots/{tag}/restore`), enabling automated E2E test suites to capture instantaneous state checkpoints and revert state in sub-millisecond time across branching test steps without disk I/O.
- **OpenAPI Spec-Driven Mock File Streaming with Dynamic Chunk Throttling & Byte Injection (`Prefer: download-speed=`):** Dynamically streams synthetic pseudo-random binary byte streams of specified sizes (`?__size=50MB` or `Prefer: download-size=10MB`) throttled to designated bandwidth limits (`Prefer: download-speed=256kbps`), allowing progress bar and stream cancellation UI testing with zero disk footprint.
- **RFC 9111 Client Cache-Control Revalidation Guard (`Cache-Control: no-cache` / `max-age=0`):** Enforces RFC 9111 Section 5.2 client revalidation semantics: when incoming client requests supply `Cache-Control: no-cache` or `Pragma: no-cache` or `max-age=0`, safely bypasses conditional `304 Not Modified` short-circuiting and serves fresh `200 OK` responses during hard-refreshes.
- **RFC 9110 `Accept-Charset` Content Negotiation & ISO-8859-1 Transcoding (`Accept-Charset: iso-8859-1`):** Adheres to RFC 9110 Section 12.5.2 charset negotiation: transcodes UTF-8 JSON payloads into ISO-8859-1 bytes when requested by legacy clients (`Content-Type: application/json; charset=iso-8859-1`), and returns RFC 9110 `406 Not Acceptable` when requested charsets are unsupported or forbidden (`q=0`).
- **OpenAPI 3.0/3.1 Server URL Template Variable Enum Validation in Strict Mode:** Validates server URL template variable substitutions against declared OpenAPI `variable.enum` lists on boot and request routing in `--strict` mode, rejecting invalid environments (`--server-var env=invalid`) with actionable diagnostics to prevent illegal route mounting.
- **Stateful In-Memory Collection Schema Migration & Field Evolution API (`POST /__mockctl/schema/migrate`):** Mounts an in-memory schema migration API executing atomic field renames, default value backfills, and deprecated property removals under write lock across active collection records, enabling test suites to evolve schemas without wiping databases.
- **HTTP Multi-Hop Redirection Chains & Loop Testing Simulation (`Prefer: redirect-hops=N` / `Prefer: redirect-loop=true`):** Simulates multi-hop redirect chains (`301`/`302`/`307`) through $N$ sequential transient hops and circular redirect loops, allowing automated test suites to assert client HTTP redirect interceptors, cookie preservation, and max-redirect bounding limits.
- **Dynamic Template Macro Math Extended Functions (`{{$math.abs}}`, `{{$math.mod}}`, `{{$math.pct}}`):** Extends the numerical macro engine with percentage calculations (`{{$math.pct $request.body.subtotal 18}}`), integer/float modulo (`{{$math.mod $request.body.id 4}}`), and absolute value deltas (`{{$math.abs $request.body.variance}}`), emitting clean unquoted JSON numbers.
- **OpenAPI Spec-Driven Webhook Delivery Verification Assertion Gate API (`GET /__mockctl/webhooks/verify`):** Mounts a synchronous outbound webhook verification gate (`GET /__mockctl/webhooks/verify?event=name&times=N&timeout=3s`) that blocks on channel notifications until background webhook deliveries register in the journal, eliminating flaky `sleep()` calls in event-driven E2E tests.
- **RFC 9110 `Accept-Encoding` Quality Weight & Forbidden Encoding Rejection (`Accept-Encoding: identity;q=0`):** Evaluates client quality weights according to RFC 9110 Section 12.5.3, selecting optimal compression and returning RFC 9110 `406 Not Acceptable` when all available encodings are forbidden (`q=0`).
- **OpenAPI 3.1 Polymorphic Discriminator Default Fallback Schema (`x-discriminator-default`):** Supports fallback schemas (`x-discriminator-default` or `mapping: {"*": "#/components/schemas/BaseEvent"}`) for unmapped discriminator variants, enabling resilient open-ended event bus mocking without validation failures.
- **Stateful Collection Secondary Indexing & Fast Query Accelerator (`x-index: true`):** Automatically builds and maintains in-memory hash indices (`map[string][]recordID`) for schema properties marked `x-index: true`, reducing collection query filter lookups from $O(N)$ linear scans to instantaneous $O(1)$ operations under read lock.
- **OpenAPI Spec-Driven Mock OAuth2 Token Introspection API (`POST /__mockctl/oauth/introspect` / RFC 7662):** Mounts an RFC 7662 compliant token introspection endpoint returning standardized active status, scopes, client ID, and expiration metadata to enable microservice resource server validation.
- **Dynamic Template Macro UUID Format & Version Extensions (`{{$uuid.v7}}`, `{{$uuid.short}}`, `{{$uuid.nil}}`):** Extends UUID generation with RFC 9562 time-ordered UUIDv7 (`{{$uuid.v7}}`), compact 22-character Base58 ShortUUIDs (`{{$uuid.short}}`), and RFC 4122 nil UUIDs (`{{$uuid.nil}}`) for realistic primary keys and URL slugs.
- **Stateful Collection Atomic Array Modification Directives (`$push`, `$unshift`, `$pull` & `?_push=`, `?_pull=`):** Provides atomic list operations for array fields on in-memory entities under write lock, appending, prepending, or removing elements without lost-update race conditions in parallel test suites.
- **In-Memory Token Bucket Rate-Limiter Engine (`--rate-limit <rps>`, `--rate-limit-burst <N>`):** Implements a high-performance in-memory token bucket rate limiter enforcing real throughput thresholds, returning RFC 9110 `429 Too Many Requests` with dynamic RFC 9264 headers (`RateLimit-Limit`, `RateLimit-Remaining: 0`, `RateLimit-Reset`) and `Retry-After` to verify client exponential backoff interceptors during load testing.
- **Dynamic Template Macro Faker Direct Invocations (`{{$faker.<namespace>.<method> [locale]}}`):** Connects Mockctl's faker engine directly into dynamic template macros, permitting expressions like `{{$faker.internet.email}}`, `{{$faker.name.fullName}}`, and localized calls `{{$faker.address.city "de"}}` in response bodies and custom stubs without static string constraints.
- **Stateful Relational Referential Integrity & Orphan Detection API (`GET /__mockctl/relations/orphans`):** Mounts a relational diagnostic endpoint inspecting all active in-memory collections and declared foreign key relationships (`x-foreign-key`) under read lock, asserting that no orphaned child records exist and returning actionable audit details for CI/CD test gates.
- **OpenAPI Spec-Driven Webhook Vendor Signature Profiles (`--webhook-format stripe|github|shopify|twilio`):** Formats outbound webhook signatures according to exact vendor specifications (Stripe `Stripe-Signature: t=...,v1=...`, Shopify Base64 HMAC, Twilio, GitHub), allowing official SaaS SDK webhook receivers to verify mock signatures without disabling security middleware.
- **Case-Insensitive Route Path Matching CLI Flag (`--case-insensitive-routes`):** Mounts a case-insensitive route radix matcher mapping mixed-cased client request paths (e.g. `/api/v1/Users`) seamlessly to declared OpenAPI specification routes (`/api/v1/users`), bridging casing conventions across Windows, .NET IIS, and mobile clients.
- **OpenAPI 3.1 Strict Non-Nullable Property Enforcement & Null Value Rejection:** In `--strict` mode, rejects incoming request payloads containing `null` for any schema property whose type definition does not explicitly permit `"null"` in its type union (`type: ["string", "null"]`), terminating invalid null values with RFC 9110 `422 Unprocessable Entity` to catch frontend null-safety bugs.
- **Browser Anti-Caching Headers:** Injects `Cache-Control: no-cache, no-store, must-revalidate`, `Pragma: no-cache`, and `Expires: 0` by default, eliminating stale browser cache headaches in Chrome, Safari, React Query, and SWR.
- **RFC 8594 API Deprecation Headers:** Automatically injects `Deprecation: @true` and displays a yellow `⚠️ [Deprecated]` terminal log badge for endpoints marked `deprecated: true` in the spec.
- **RFC 9110 Server-Wide `OPTIONS *` Support:** Accurately handles server-wide capability checks (`OPTIONS *`) from reverse proxies and security tools with `204 No Content` and `Allow` headers.
- **Browser JavaScript Header Exposure & Inverted CORS Flag:** Exposes `Access-Control-Expose-Headers` so browser test runners (Playwright, Cypress, Fetch API) can programmatically assert `X-Mockctl-Latency` and custom headers. Supports `--no-cors` for strict origin testing.
- **OpenAPI Spec-Defined Response Headers Mocking:** Generates and injects headers explicitly defined in the OpenAPI spec (e.g. `X-Total-Count`, `X-Rate-Limit-Remaining`, `ETag`) into mock responses.
- **OpenAPI Security Schemes & Strict Auth (401):** Validates OpenAPI security requirements (`bearerAuth`, `apiKeyAuth`) in `--strict` mode, returning `401 Unauthorized` when credentials are missing or malformed.
- **URL Query Overrides for Browser Testing:** Supports `?__code=404` and `?__example=<name>` query parameters alongside RFC 7240 headers, enabling zero-friction error testing in browser address bars, webhooks, and `<img>` tags.
- **Form Data & Bulk Array Ingestion in Stateful Store:** Automatically parses `multipart/form-data` and batch JSON arrays (`[...]`) during `POST`/`PUT` state mutations, allowing complex frontend apps to populate in-memory collections seamlessly.
- **Concurrent Stateful Store Thread-Safety (`-race` Clean):** In-memory collections are strictly protected by `sync.RWMutex` to guarantee zero data races and 100% stability under high-concurrency Cypress/Playwright suites.
- **OpenAPI 'default' Response Schema Fallback:** Automatically falls back to the operation's `default` response schema when an unmapped HTTP status code or chaos error is returned, ensuring schema compliance even during failures.
- **Polymorphic Schema Composition (`allOf`, `oneOf`, `anyOf`):** Deeply merges `allOf` schemas and renders the first valid variant or discriminator for `oneOf`/`anyOf`.
- **OpenAPI 3.x Server Variable Substitution:** Dynamically resolves `{variable}` templates in `servers[0].url` (e.g. `https://{env}.api.com:{port}/v1`) using default values before extracting base paths.
- **Deterministic PRNG Reset Continuity:** Re-initializes the fake data PRNG with `--seed` on state resets (`POST /__mockctl/reset` or `s` hotkey) to guarantee 100% reproducible data across test runs.
- **Wildcard & Catch-All Route Translation:** Translates OpenAPI wildcard parameters (`/{proxy+}` or `/{path*}`) into Chi catch-all routing (`/*`) for seamless proxy and file-download mocking.
- **RFC 9110 & RFC 7240 Protocol Completeness:** Native `HEAD` support for all `GET` routes, strict body-less `204 No Content` handling, RFC 7240 `Prefer: code=XXX` dynamic per-request overrides, and `405 Method Not Allowed` with `Allow` headers.
- **Cross-Platform Signal Portability & XST Security:** Uses portable `os.Interrupt` and `syscall.SIGTERM` signal trapping across Linux/Termux, macOS, and Windows, while explicitly rejecting `TRACE` and `CONNECT` methods to prevent Cross-Site Tracing (XST) attacks.
- **Dynamic Chaos Timeout Protection:** Server write timeouts adjust dynamically to simulated delays (`opts.DelayMs + 30s`) to prevent Slowloris attacks while avoiding premature disconnection during high-latency chaos tests.
- **Multi-File `$ref` Dependency Watching & Circular Reference Safety:** Auto-reloads root specs and child schemas with infinite loop / circular reference recursion protection.
- **Dynamic Primary Key Matching:** Stateful updates/deletions match primary keys dynamically using either `id` or the exact path parameter name (e.g. `{userId}` matches `userId`).
- **Gzip Response Compression:** Supports standard `Accept-Encoding: gzip` compression (configurable via `--no-gzip`) for realistic large payload simulation.
- **Configurable Request Body Limits & Verbose Truncation:** Request payloads default to a safe 10MB limit (`--max-body-bytes`), and `--verbose` access logs truncate large bodies at 2KB to prevent terminal freezing.
- **Structured JSON Logs & Safe Background TTY:** Provides machine-readable stdout logs (`--log-format json`) for CI/CD and gracefully guards against `io.EOF` busy loops when backgrounded without a TTY.
- **Catastrophic Panic Terminal Restoration Guard:** Guaranteed panic recovery restores raw terminal mode under all crash conditions, preventing corrupted terminal shells.
- **Mobile/Termux Responsive Banner & Dynamic Rotation (`SIGWINCH`):** Dynamically listens for terminal resize signals (`SIGWINCH`), adapting seamlessly between compact portrait layout (< 70 cols) and wide landscape desktop box. Interactive hotkey `c` clears screen clutter on demand.
- **Zero Database Lock Conflicts:** The server runs in an isolated in-memory mode without conflicting with existing `system.db` database locks.
- **Deterministic Testing:** Real-world failure simulation and deterministic fake data seeding (`--seed`) are accessible directly via CLI flags for CI/CD automation.

---

## 🏗️ 2. Architectural Blueprint & Request Lifecycle

```text
┌────────────────────────────────────────────────────────┐
│                      User Terminal                     │
│    $ mockctl serve api.yaml --watch --delay 200        │
└───────────────────────────┬────────────────────────────┘
                            │
                            ▼
┌────────────────────────────────────────────────────────┐
│                   cmd/mockctl/serve.go                 │
│         (CLI Parsing & Flags via Cobra - Dumb CLI)     │
└───────────────────────────┬────────────────────────────┘
                            │ ServeOptions
                            ▼
┌────────────────────────────────────────────────────────┐
│                   internal/app/serve.go                │
│             (Composition Root & Orchestrator)          │
│  - Panic Recovery Guard (defer term.Restore on panic)  │
│  - Remote Spec Fetching (http/https with 10s timeout)  │
│  - 9-Candidate Auto-Discovery & Path Normalization     │
│  - Multi-File Dependency Graph Construction ($refs)    │
│  - Circular Reference Visited Graph Protection         │
│  - Base Path Detection & CLI Override (--base-path)    │
│  - Server URL Variable Substitution ({env}->staging)   │
│  - If DryRun == true: Print Route Table & Exit 0       │
│  - Intelligent Auto-Port Conflict Resolver (8080->8081)│
│  - Dual-Stack Binding (IPv4 127.0.0.1 + IPv6 [::1])    │
│  - LAN Network IP Discovery (Display in Startup Banner)│
│  - Dynamic Chaos Timeout Config (DelayMs + 30s)        │
│  - Deterministic Fake Data Seeding (--seed)            │
│  - MemoryStateStore Setup & Initial Collection Seeding │
│  - Wildcard / Catch-All Route Translation ({proxy+}->/*│
│  - RuntimeEngine Compilation & Gateway Registration    │
│  - Multi-File Watcher Loop & Debounced Hot-Reload      │
│  - Persistent Zero-Downtime Socket Pointer Swapping    │
│  - SIGHUP Signal Trap for Headless Daemon Hot-Reload   │
│  - Dynamic Resize Trapping (syscall.SIGWINCH)          │
│  - Cross-Platform Signal Trapping (os.Interrupt/SIGTERM│
└─────────────┬────────────────────────────┬─────────────┘
              │ Direct Root / Base Routing │ Request Handling
              ▼                            ▼
┌───────────────────────────┐ ┌──────────────────────────┐
│  internal/runtime/gateway │ │  internal/runtime/server │
│  (Direct Root Engine)     │ │  (HTTP / Chi Router)     │
│  GET /users -> Engine     │ │  Listens on Assigned Port│
│  OPTIONS * -> 204 Allow   │ │  Sanitized Access Logs   │
│  /__mockctl/* Endpoints   │ │  Structured JSON Logger  │
│  RFC 7240 & Query Prefer  │ │  Gzip, HEAD & CleanPath  │
│  Persistent TCP Socket    │ │  Anti-Caching Middleware │
└───────────────────────────┘ └──────────────────────────┘
```

### Detailed End-to-End Request Pipeline
```text
Client Request
   │
   ▼
[1. Chi Middleware: Panic Recovery, Security Headers, Connection & Method Guard]
   ├── Root Server Handler: Wrapped with h2c.NewHandler for HTTP/1.1 & Plaintext HTTP/2 Multiplexing
   ├── RFC 9112 Request Smuggling Guard: If both Content-Length & Transfer-Encoding present: in --strict mode -> 400 Bad Request; else strip Content-Length
   ├── Plaintext Port TLS Guard: Detects TLS ClientHello byte (0x16) -> Logs actionable yellow warning '⚠️ [HTTPS on Plaintext Port] Use http://...'
   ├── WebSocket Upgrade Guard: If Upgrade == 'websocket' ──> Return RFC 6455 / RFC 9110 426 Upgrade Required (Upgrade: "") with Phase 3 roadmap notice
   ├── Connection Management: If Connection == 'close' -> Set Connection: close & close socket; Else Set Keep-Alive: timeout=60, max=1000
   ├── HTTP Method Tunneling: If Method == 'POST' & (X-HTTP-Method-Override, X-Method-Override, or ?_method= in PUT/PATCH/DELETE) -> Rewrite r.Method
   ├── Set X-Content-Type-Options: nosniff (OWASP MIME-Sniffing Guard)
   ├── Set Server: Mockctl (OWASP CWE-200 Information Disclosure Guard)
   ├── Security Headers Profile & HSTS: If opts.SecurityHeaders == true OR opts.HSTS == true -> Inject Strict-Transport-Security, X-Frame-Options: DENY, Referrer-Policy: strict-origin-when-cross-origin, Permissions-Policy: camera=(), microphone=(), geolocation=() & register in Access-Control-Expose-Headers
   ├── RFC 9110 Request URI Length Guard: If len(r.RequestURI) > 8192 bytes (8KB) -> Return RFC 9110 414 URI Too Long (CWE-400 Resource Exhaustion Guard)
   ├── If Method not in [GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS, TRACE, CONNECT] ─> Return RFC 9110 501 Not Implemented (Global Method Recognition Guard)
   ├── If Method is TRACE or CONNECT ────> Immediate 405 Method Not Allowed (XST Guard)
   └── Else ─────────────────────────────> Proceed
   │
   ▼
[2. Chi Middleware: Anti-Caching Headers]
   ├── Set Cache-Control: no-cache, no-store, must-revalidate
   ├── Set Pragma: no-cache
   └── Set Expires: 0
   │
   ▼
[3. Chi Middleware: Gzip Response Compression (Accept-Encoding: gzip, if !NoGzip)]
   ├── Min-Size Threshold Guard: Response payloads < 256 bytes bypass gzip to prevent header inflation
   └── Binary Media Bypass Guard: Pre-compressed media types (image/*, application/zip, application/gzip) bypass compression
   │
   ▼
[4. Chi Middleware: Automatic HEAD Method Support (middleware.GetHead)]
   │
   ▼
[5. Chi Middleware: Trailing Slash Normalization (CleanPath: /users/ -> /users)]
   │
   ▼
[6. Chi Middleware: MaxBytesReader, Expect 100-Continue Guard & RFC 9112 Header Sanitizer]
   ├── RFC 9112 Header Control Character Sanitization Guard: Rejects request headers containing CR (\r), LF (\n), or NULL (\0) bytes with 400 Bad Request (CWE-113 Smuggling Defense)
   ├── If Header Expect == '100-continue' & Content-Length > opts.MaxBodyBytes -> Immediate 417 Expectation Failed (Fast-fail before client data upload)
   ├── Wraps r.Body with http.MaxBytesReader (Enforces limit on both Content-Length & Transfer-Encoding: chunked)
   └── If stream exceeds MaxBodyBytes -> Returns 413 Payload Too Large / terminates read
   │
   ▼
[7. Chi Middleware: Transparent Request Body Decompression & Multi-Reader Rewind Buffer]
   ├── If Content-Encoding == 'gzip' ────> Wrap r.Body with gzip.NewReader (Enforces MaxBodyBytes to prevent CWE-409 Decompression Bombs)
   ├── If Content-Encoding == 'deflate' ─> Wrap r.Body with zlib.NewReader (Bounded by MaxBodyBytes)
   ├── If Content-Encoding in ['identity', ''] ─> Pass through
   ├── Else if Strict Mode ─────────────> Return RFC 9110 415 Unsupported Media Type with 'Accept-Encoding: gzip, deflate'
   └── Buffer Read Body Bytes into Memory (bytes.Buffer) & Re-wrap r.Body with io.NopCloser(bytes.NewReader(buf))
       (Ensures verbose logger, strict schema validator & state store can all read r.Body without io.EOF exhaustion)
   │
   ▼
[8. Chi Middleware: CORS & Preflight (if !NoCORS)]
   ├── Expose Headers: Access-Control-Expose-Headers (Dynamic union of all custom headers: X-Mockctl-*, Deprecation, Sunset, Retry-After, RateLimit-*, Allow, Location, ETag, spec headers)
   ├── Allow Methods: On route preflight (OPTIONS /path), dynamically reflects actual registered methods for that path (e.g. GET, HEAD, OPTIONS)
   ├── Allow Headers: Reflects Access-Control-Request-Headers (when CORSCredentials=true) or '*'
   ├── Origin Whitelist Validation: If opts.CORSOrigins is configured & Origin NOT in whitelist -> Omit CORS headers, reject preflight OPTIONS with RFC 9110 403 Forbidden
   ├── Private Network Access (PNA): If Access-Control-Request-Private-Network == true -> Set Access-Control-Allow-Private-Network: true
   ├── If Origin == 'null' (Electron / Tauri / file:// webview) -> Set Access-Control-Allow-Origin: null
   ├── Origin Reflection & Max-Age: Sets Access-Control-Max-Age to opts.CORSMaxAge (default 86400, 0 disables caching)
   ├── Cross-Origin-Resource-Policy (CORP): Injects 'Cross-Origin-Resource-Policy: cross-origin' for WebAssembly & Canvas isolation
   └── Skip CORS headers gracefully if no Origin header (curl/Postman)
   │
   ▼
[9. Chi Middleware: Access Logger with Sensitive Header Redaction]
   ├── Mask Authorization, Proxy-Authorization, Cookie, Set-Cookie, X-Api-Key tokens
   ├── Distributed Trace Context: Extract traceparent, tracestate, X-Correlation-ID for log correlation and response propagation
   ├── Reflects OpenAPI 'operationId' and 'summary' in log entries for instant route diagnosis
   ├── If LogFormat == "json": Output Structured JSON line with operation_id & summary to stdout
   └── Else: Output ANSI-Sanitized pretty text with (operationId - "summary"), 2KB verbose body truncation & Deprecated badge
   │
   ▼
[10. ProjectGateway: Route & Management Dispatcher]
   ├── Matches OPTIONS * (Server-wide probe) ──> Return 204 No Content (Allow: GET, POST...)
   ├── Matches /__mockctl/health ─────────> If server draining shutdown -> Return 503 Service Unavailable {"status":"draining"}; Else Return 200 OK {"status":"healthy","routes":N,"uptime":"..."}
   ├── Matches /__mockctl/health/live (or /healthz) ──> Process Liveness Probe: Return 200 OK {"status":"alive"}
   ├── Matches /__mockctl/health/ready (or /readyz) ─> Traffic Readiness Probe: If draining/compiling -> Return 503 Service Unavailable; Else Return 200 OK {"status":"ready","routes":N}
   ├── Matches /__mockctl/metrics ────────> Return Prometheus text metrics with bounded cardinality (route template normalized: path="/users/{id}", unmatched requests mapped to path="unmatched")
   ├── Matches /__mockctl/coverage ───────> Return OpenAPI Spec Operation Coverage JSON (total, covered, percentage, uncalled routes)
   ├── Matches /__mockctl/verify ─────────> Evaluate method/path/status/times/min_times/max_times assertions against request journal -> Return 200 OK or 412 Precondition Failed
   ├── Matches /__mockctl/spec ───────────> Return Active Spec Payload (JSON/YAML with dynamic conversion via ?format= or Accept header)
   ├── Matches /__mockctl/routes ─────────> Return Registered Endpoints JSON List (supports ?tag=name & ?method=verb filtering)
   ├── Matches /__mockctl/collections ────> Return Lightweight Collections Metadata JSON (name, count, pk)
   ├── Matches /__mockctl/docs ───────────> Return Interactive Embedded OpenAPI Docs UI (Scalar / Swagger)
   ├── Matches /__mockctl/webhooks/trigger (POST) ─> Trigger OpenAPI 3.1 Out-of-Band Webhook Dispatch on Demand (injects HMAC SHA-256 signatures via X-Hub-Signature-256)
   ├── Matches /__mockctl/webhooks/subscribe (POST) ─> Register Dynamic Webhook Subscriber for Automated Stateful Event Dispatches (with HMAC signing)
   ├── Matches /__mockctl/overrides (POST/GET/DELETE) ─> Register, Query, or Clear Transient Route Stubs (supports operation_id resolution, times: N auto-expiration & session scoping)
   ├── Matches /__mockctl/reload (POST) ──> Zero-Downtime Spec Hot-Reload from Disk/URL (validates AST before swap, keeps port & routes on error; supports ?reset_state=) ──> 200 OK or 422
   ├── Matches /__mockctl/reset (POST) ───> If 'X-Mockctl-Session' (or Cookie 'mockctl_session' or ?__session=) present, reset only session state; else if '?collection=name', reset collection; else flush all, re-seed from opts.SeedFile (if configured) or spec examples & re-seed PRNG ──> 200 OK
   ├── Matches /__mockctl/state (GET) ────> Export In-Memory Database JSON Snapshot (supports ?collection=name slice; scoped to session if header/cookie/query present)
   ├── Matches /__mockctl/state (POST) ───> Import / Replace In-Memory State from JSON Fixture
   ├── Matches /__mockctl/requests (GET) ─> Return Request Journal JSON with response telemetry & duration_ms (supports ?status=N, ?since=<time>, ?since_id=<id>, ?q=<text> filters; excludes /__mockctl/* & /favicon.ico unless ?include_internal=true; supports ?format=har)
   ├── Matches /__mockctl/requests (DELETE) > Clear In-Memory Request Journal ────────> 200 OK
   ├── Matches /__mockctl/events (GET) ───> Real-Time SSE Observability Stream (wires to IMP-007 handleSSEEvents & EventBroker; streams live request logs, metrics, 2s heartbeats)
   ├── Matches /__mockctl/chaos (GET) ────> Inspect Active Chaos Parameters (wires to IMP-004/006 ChaosEvaluator; returns {"error_rate":N,"latency_ms":N,...})
   ├── Matches /__mockctl/chaos (PATCH) ──> Dynamically Reconfigure Chaos Parameters in Runtime Memory (wires to IMP-006 handleUpdateChaos; zero downtime)
   ├── Admin API Security Guard (EDL-058): loopback GET open; mutating admin requires valid token (401); external denied (403) unless opts.AdminAllowRemote AND valid token (401 on missing/invalid) -> Enforce PKS-027 adminSecurityMiddleware
   ├── Trusted Proxy CIDR Guard: If incoming connection has forwarded headers (X-Forwarded-For, Forwarded), verify r.RemoteAddr matches opts.TrustedProxies; If untrusted, strip forwarded headers to prevent CWE-290 localhost auth bypass
   ├── Process PID Lifecycle Management: If opts.PIDFile != "", write current os.Getpid() on server start, and register deferred cleanup to remove PID file on graceful shutdown
   ├── Explicit Custom Environment File Loading: If opts.EnvFile != "", load environment variables from specified path before CLI flag evaluation, overriding default .env lookup
   ├── Unix Domain Socket (UDS) Listener: If opts.SocketPath != "" (or MOCKCTL_SOCKET), binds net.Listen("unix", path) with 0660 permissions and registers deferred cleanup to unlink socket on shutdown
   ├── Traps POSIX SIGUSR1 OR 'd' / 'D' TTY Hotkey ───> Dump Instant State Snapshot to 'mockctl-snapshot-<timestamp>.json'
   ├── Compressed Fixture Streaming: If opts.StateFile / opts.SeedFile has '.json.gz' or '.gz' extension -> Stream through gzip.NewReader on boot/reset and gzip.NewWriter on auto-save/shutdown
   ├── If opts.SeedFile configured ───────> Pre-populate pristine state on boot (immutable template) & re-seed on /__mockctl/reset
   ├── If opts.StateFile configured ──────> Pre-populate state on boot, auto-save on graceful shutdown
   ├── Preloaded Fixture Macro Preprocessing: If opts.StateFile != "" or opts.SeedFile != "" -> Interpolate dynamic template macros ({{$uuid}}, {{$now + 30d}}, {{$randomInt}}) throughout fixture JSON before state store ingestion
   ├── Preloaded Fixture Validation: In --strict mode or if opts.ValidateFixtures == true -> Validate all preloaded state/seed JSON records against OpenAPI schemas on boot, aborting startup with Exit Code 1 on mismatch
   ├── If opts.StaticDir != "": Built-in Fallback MIME Table (Docker/Alpine compatibility): Ensures .wasm (application/wasm), .mjs (text/javascript), .woff2 (font/woff2), .webp (image/webp), and .svg (image/svg+xml) resolve correctly even on minimal containers missing /etc/mime.types; If file exists -> Serve file via http.FileServer; Else if opts.SPA == true & Method == GET -> Fall back to './dist/index.html' (HTML5 History API SPA routing); Else disallow directory indexing (CWE-548 Guard)
   ├── Deterministic Route Specificity Sorting: Sorts OpenAPI routes (static segments > param segments > wildcard segments) prior to mounting, eliminating route shadowing (e.g. /users/{id} capturing /users/me due to Go map iteration randomness)
   ├── OpenAPI Schema Primary Key Vendor Extension: Inspects x-primary-key / x-pk on resource schemas, indexing in-memory collections by declared business PK (e.g. sku, order_number) over generic path params
   ├── If opts.SpecPath is a Directory (mockctl serve ./specs/) ─> Auto-discover all OpenAPI specs, mount non-colliding base paths at root, and prefix colliding specs by filename
   ├── Lenient Base Path Routing: If opts.LenientBasePath == true -> Mount and match routes at both spec-declared base path prefix (/v1/users) and clean root (/users)
   ├── Matches /{projectName}/* ──────────> Dispatch to Named Engine
   ├── If opts.ProxyFallback != "" & Route unmatched ──> Reverse Proxy to Upstream Target via httputil.NewSingleHostReverseProxy
   └── Falls back to Default Engine ─────> Strip Base Path (Spec or CLI --base-path) ──> Dispatch
                                              │
                                              ▼
[11. Dynamic Override Evaluator: RFC 7240 & Query Parameters]
   ├── If '?__code=XXX' OR 'Prefer: code=XXX' OR 'X-Mockctl-Status: XXX' / 'X-Mockctl-Code: XXX' present ────> Override Target Status Code
   ├── If '?__example=XXX' OR 'Prefer: example=XXX' OR 'X-Mockctl-Example: XXX' ──────> Select Specific Named Example
   ├── If '?__example_index=N' OR 'Prefer: example-index=N' > Select Specific Example by Array Index
   ├── If '?__variant=NAME' OR 'Prefer: variant=NAME' OR 'Prefer: oneof-index=N' ─────> Select Polymorphic oneOf/anyOf Response Sub-Schema Variant
   ├── If '?__location=URL' OR 'Prefer: location=URL' ────> Override Target Redirection Location
   ├── If '?__body=JSON' OR 'Prefer: body=JSON' present ──> Override Raw Mock Response Payload
   ├── If '?__file=PATH' OR 'Prefer: file=PATH' present ──> Override Response with Disk Fixture File
   ├── If '?__seed=N' OR 'Prefer: seed=N' OR 'X-Mockctl-Seed: N' -> Override PRNG Seed for Current Request Generation
   ├── If '?__delay=XXX' OR 'Prefer: wait=XXX' OR 'X-Mockctl-Delay: XXX' present ───> Override Request Artificial Latency (ms or seconds)
   ├── If '?__throttle=preset' OR 'Prefer: throttle=preset' (slow-3g, fast-3g, lte, offline) -> Override Network Latency Preset
   ├── If '?__drip=N' OR 'Prefer: drip=N' present ────────> Enable Progressive Slow-Drip Chunk Latency (ms/chunk)
   ├── If '?__error=truncate' OR 'Prefer: error=truncate' ─> Trigger Mid-Stream Response Truncation Fault Injection
   ├── If '?__callback=X' OR 'Prefer: callback=X' ────────> Select Specific Named Webhook Callback Event
   ├── If '?__callback_delay=ms' OR 'Prefer: callback-delay=ms' ─> Override Asynchronous Webhook Dispatch Latency
   ├── If '?__header=K:V' OR 'Prefer: header=K:V' ────────> Inject Custom Response Header
   ├── If '?__cookie=K:V' OR 'Prefer: cookie=K:V' ────────> Inject Custom Set-Cookie Response Header
   ├── If '?__sse_count=N' OR 'Prefer: sse-count=N' ───────> Override SSE Stream Total Frame Count
   ├── If '?__sse_interval=ms' OR 'Prefer: sse-interval=ms' -> Override SSE Stream Chunk Latency Pacing
   ├── If '?__shuffle=true' OR 'Prefer: shuffle' present ─> Deterministically Shuffle Collection Slice using PRNG Seed (Fisher-Yates)
   ├── If Operation declares 'x-mock-delay' / 'x-delay' & no runtime override ─> Apply Operation Vendor Latency
   ├── If Operation declares 'x-mock-status' / 'x-status' / 'x-code' & no runtime override ─> Apply Operation Vendor Status
   ├── If Operation declares 'x-mock-example' / 'x-example' & no runtime override ─> Select Operation Vendor Example
   └── Else ──────────────────────────────────────────────> Proceed to Standard Chaos / Router
                                              │
                                              ▼
[12. Chaos Evaluator: Failure & Latency Injection with Context Cancellation Guard]
   ├── If opts.Throttle == "offline" OR 'Prefer: throttle=offline' / '?__throttle=offline' ──> Hijack raw TCP socket & close immediately (Simulate Offline)
   ├── If opts.ErrorCode == 0 OR 'Prefer: error=disconnect' / '?__error=disconnect':
   │     └── Hijack raw TCP socket via http.Hijacker & close conn.Close() immediately (Simulates true ECONNRESET)
   ├── If 'Prefer: error=truncate' / '?__error=truncate':
   │     └── Write partial 200 headers & initial 20-50 bytes payload, then immediately hijack & close TCP socket via http.Hijacker (Simulates Mid-Stream Connection Cutoff)
   ├── Resolve Effective Network Profile: Throttling Preset (opts.Throttle or Prefer: throttle=) maps to standard (DelayMs, JitterMs)
   ├── Resolve Effective Delay: Per-Request Override (Prefer: wait / ?__delay / throttle) > CLI Delay (opts.DelayMs ± JitterMs)
   ├── Injects Delay via select { case <-time.After(effectiveDelay): case <-r.Context().Done(): return }
   └── If rand() < ErrorRate:
         ├── If Error Code == 429 ──────────> Injects standard 'Retry-After: 1' & IETF RFC 9264 RateLimit-* headers
         ├── If Error Code == 503 ──────────> Injects standard 'Retry-After: 1' (RFC 7231)
         └── Return Configured Error Code (e.g. 500)
                                              │
                                              ▼
[13. RuntimeEngine Chi Mux: Strict Validation, Relations & Content Negotiation]
   ├── URL Path Parameter Extraction: Safely unescape parameters via url.PathUnescape()
   ├── Multi-Param Segment Extraction: Decompose composite segments (/files/{name}.{ext}) via compiled regex
   ├── RFC 6570 Matrix (`;id=123`) & Label (`.123`) Path Parameter Styles: Decompose and extract variables according to spec style
   ├── Parse OpenAPI Parameter Styles: pipeDelimited ('|'), spaceDelimited ('%20'), deepObject (RFC 6570 `filter[user][name]=alice` & `filter[tags][]=go`), and allowReserved: true query parameters (RFC 3986)
   ├── Case-Insensitive Query Matching: If opts.CaseInsensitiveQuery == true -> Lookup query parameters via strings.EqualFold against schema parameters
   ├── OpenAPI Query Parameter schema.default Fallback: Auto-populates operation declared query defaults (e.g. limit=20, status="active") into query context when omitted by client before filtering or slicing
   ├── Boolean Flag-Style Query Coercion: Auto-coerces valueless query parameters (?active or ?published) to boolean true for schema type: boolean
   ├── HTTP Parameter Pollution (HPP) Defense: In --strict mode, rejects duplicate query parameter keys for scalar schemas with 400 Bad Request (CWE-235)
   ├── Strict allowReserved: false Validation: In --strict mode, if query parameter schema has allowReserved == false & raw query string contains unencoded RFC 3986 reserved characters -> Return 400 Bad Request
├── Singular-to-Array Query Auto-Wrapping: If query param schema is 'type: array' and client sends single scalar (?tag=val), auto-wrap into []string{"val"} before strict validation and collection filtering
   ├── Stateful Multi-Field Compound Sorting: Evaluates comma-separated sort directives (?sort=status:asc,createdAt:desc) with primary sort and tie-breaking secondary comparisons
   ├── OpenAPI 3.1 JSON Schema $anchor & $defs: Index and resolve anchor fragment references ($ref: "#myAnchor") in components and schemas
   ├── If Wildcard Route ({proxy+}, {path*}) ──> Match via Chi '/*'
   ├── If Path exists but Method mismatched ──> Return 405 Method Not Allowed (Allow: ...)
   ├── If Strict Mode:
   │     ├── If Path Parameter schema type/format invalid (e.g. non-integer for integer param) ──> Return 400 Bad Request
   │     ├── If Schema defines 'discriminator' & discriminator property missing or maps to unknown variant ─> Return 422 Unprocessable Entity (Discriminator Guard)
   │     ├── If Schema defines OpenAPI 3.1 'if' / 'then' / 'else' & payload fails conditional branch ─> Return 422/400 Validation Error
   │     ├── If Operation declares 'security: []' ──────────────────────────> Exempt from Auth (Allow Anonymous)
   │     ├── Else if Spec requires 'security:' (bearerAuth, apiKeyAuth, oauth2, openIdConnect, httpBasic):
   │     │     ├── If Basic Auth declared: Check 'Authorization: Basic <base64>'. If missing -> 401 with WWW-Authenticate: Basic
   │     │     ├── If API Key declared (in: query) & query param missing/empty ─> Return 401 Unauthorized
   │     │     ├── If API Key declared (in: cookie) & cookie missing/empty ─────> Return 401 Unauthorized
   │     │     ├── If OAuth2/OIDC declared & Token missing/malformed ──────> Return 401 Unauthorized with WWW-Authenticate: Bearer
   │     │     ├── If OAuth2/OIDC declared & Token lacks required scopes ──> Return 403 Forbidden with WWW-Authenticate: Bearer error="insufficient_scope"
   │     │     └── Else if Credentials missing or malformed ───────────────> Return 401 Unauthorized
   │     ├── If Accept header is unmatchable by responses[status].content (respecting */* and type/* wildcards) ──> Return 406 Not Acceptable
   │     ├── If Content-Type == 'application/x-www-form-urlencoded':
   │     │     └── Parse form values, coerce types & validate against requestBody schema ─> If invalid Return 422/400
   │     ├── If requestBody.required == true & body is empty ───────────────> Return 400 Bad Request
   │     ├── If JSON Body syntax is malformed ──────────────────────────────> Return 400 Bad Request with exact byte offset
   │     ├── Normalize Content-Type via mime.ParseMediaType(ct) (strip '; charset=utf-8' before checking)
   │     ├── If Normalized Content-Type does not match requestBody.content (respecting */* and type/* wildcards) ──> Return 415 Unsupported Media Type
   │     ├── If Schema defines 'additionalProperties: false' & payload has undeclared keys ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'unevaluatedProperties: false' & payload has unevaluated keys across composition ─> Return 422/400
   │     ├── If Schema defines 'unevaluatedItems: false' & array contains unevaluated items ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'patternProperties' & key matches pattern but value fails schema ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'propertyNames' & object keys violate pattern/bounds ──> Return 422/400 Validation Error
   │     ├── If Schema defines multi-type array (type: [string, integer]) & payload type not in list ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'type: integer': Enforce whole number validation (reject fractional/float values like 42.5 in --strict mode) & validate format: int32 [-2147483648 to 2147483647] and format: int64 bounds [-9223372036854775808 to 9223372036854775807]
   │     ├── If Schema defines 'not' & payload matches forbidden condition ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'minProperties' or 'maxProperties' & payload violates bounds ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'minItems' or 'maxItems' & request array violates bounds ────> Return 422/400 Validation Error
   │     ├── If Schema defines 'uniqueItems: true' & request array contains duplicates ─────> Return 422/400 Validation Error
   │     ├── If Schema defines 'prefixItems' & positional tuple item types mismatched ────> Return 422/400 Validation Error
   │     ├── If Schema defines 'contains' (and optionally 'minContains' / 'maxContains') & matching items count violates bounds ─> Return 422/400 Validation Error
   │     ├── If Schema defines non-discriminator 'oneOf' & matches count != 1 ────────────> Return 422/400 Validation Error
   │     ├── If Schema defines 'dependentRequired' & parent property present but dependent missing ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'dependentSchemas' & parent property present but dependent schema fails ─> Return 422/400 Validation Error
   │     ├── If Schema defines 'contentEncoding: base64' & string is invalid Base64 ─────────> Return 422/400 Validation Error
   │     ├── If Schema defines 'contentMediaType: application/json' & string is invalid JSON ──> Return 422/400 Validation Error
   │     ├── If Schema defines 'contentSchema' & decoded/deserialized payload fails schema ──> Return 422 Unprocessable Entity
   │     ├── If Query parameter has empty value & 'allowEmptyValue: false' ─────────────────> Return 400 Bad Request
   │     ├── If Schema defines 'const' & payload does not match exact const value ─> Return 422/400 Validation Error
   │     ├── If Schema declares 'discriminator' ────────────────────────────> Validate payload against mapped variant (normalizing canonical JSON pointers '#/components/schemas/' & implicit model names)
   │     ├── If Value does not match declared schema/param 'enum' ──────────> Return 422/400 Validation Error
   │     ├── If Content-Type is multipart/form-data & required binary file part is missing ─> Return 400 Bad Request
   │     ├── If Content-Type is multipart/form-data & part violates declared 'encoding[name].contentType' whitelist ─> Return 415/422 Unsupported Media Type
   │     ├── If Content-Type is multipart/form-data & part has 'contentType: application/json' ─> Deserialize part body bytes into JSON map/slice before schema validation & state ingestion
   │     ├── If Missing Required Header (in: header) ───────────────────────> Return 400 Bad Request
   │     ├── If Header Parameter (in: header) violates declared schema type, format, or enum ─> Return 400 Bad Request
   │     ├── If Missing Required Cookie (in: cookie) ───────────────────────> Return 400 Bad Request
   │     ├── If String format invalid (email, uuid, uri, uri-reference, duration, iri, iri-reference, ipv4, ipv6, hostname, date-time, date, time, byte) ──> Return 422/400 Validation Error
   │     ├── If Numeric bounds violated (minimum, maximum, multipleOf, and OpenAPI 3.0/3.1 exclusiveMinimum/exclusiveMaximum) ──> Return 422/400
   │     ├── MultipleOf Float Epsilon Tolerance Guard: Applies epsilon threshold (1e-9) and decimal scaling to floating-point multipleOf checks, preventing Go binary float modulo false-positives on decimal increments (e.g. 19.99 with 0.01)
   │     ├── If Constraints fail (pattern regex, minLength, maxLength) ─────> Return 422/400
   │     ├── ECMA-262 Regex Compatibility & Lookaround Guard: Evaluates pattern regex with ECMA-262 engine; if Go RE2 unsupported lookaround (?=, ?!) encountered, logs DX warning and safely falls back rather than crashing with 500 error
   │     ├── JSON Large Integer Precision Guard: Uses json.Decoder.UseNumber() for all payload deserialization, preserving exact 64-bit integer strings without IEEE 754 float64 truncation on Snowflake IDs
   │     ├── If Schema declares 'nullable: true' & value is null ───────────> Accept (Valid)
   │     ├── If Request body includes 'readOnly: true' properties ──────────> Return 422 Unprocessable Entity (readOnly violation)
   │     └── If Body Schema Validation Fails ───────────────────────────────> Return 422 if defined in spec, else 400
   ├── Auto-apply schema 'default:' values for any omitted query parameters and request headers
   ├── If Binary Content-Type (image/pdf/audio/video):
   │     ├── If 'Range' header present (RFC 9110) ──────────────────────────> Return 206 Partial Content (Content-Range: bytes START-END/TOTAL)
   │     └── Else ──────────────────────────────────────────────────────────> Return Full Valid Placeholder Binary Payload (Accept-Ranges: bytes)
   ├── If Conditional Request (If-None-Match matches ETag via RFC 9110 weak comparison or comma-separated list) ──> Return 304 Not Modified (Zero Body)
   ├── If Conditional Request (If-Modified-Since >= entity Last-Modified & If-Modified-Since <= now + 1s clock skew) ──> Formulate 304 Not Modified: Execute RFC 9110 representation header cleansing (unconditionally strip Content-Type, Content-Length, Content-Encoding, Transfer-Encoding; preserve ETag, Last-Modified, Cache-Control, Expires, Vary) & Return 304 (Zero Body); Else if future timestamp (> now + 1s) ──> Treat as unconditional request (serve 200 OK)
   ├── If Mutating Request (PUT/PATCH/DELETE) with 'If-Match: <etags>':
   │     └── If stored entity ETag does not match incoming strong ETag list ─> Return 412 Precondition Failed
   ├── If Mutating Request (PUT/PATCH/DELETE) with 'If-Unmodified-Since: <date>':
   │     └── If stored entity Last-Modified > incoming If-Unmodified-Since ─> Return 412 Precondition Failed
   ├── If POST & 'Idempotency-Key' / 'X-Idempotency-Key' present:
   │     └── Cache Evaluation with 1-Hour Sliding TTL & 10,000 Keys Ring Buffer: If key previously cached -> Replay cached response with 'X-Mockctl-Idempotent-Replay: true'; Else store on completion
   ├── If Sub-Resource Route (/parents/{parentId}/children/{childId}):
   │     └── If child exists but child[parentKey] != parentId ───────────────> Return 404 Not Found (Parent Scoping Guard)
   ├── If Sub-Resource Route (/parents/{parentId}/children):
   │     ├── Scopes GET queries by parent ID foreign key filter
   │     └── Injects parent ID on child POST creations
   ├── If GET with '?cursor=XYZ' OR '?after=ID' OR '?before=ID' ───> Slices collection via cursor & Injects 'X-Next-Cursor' header
   ├── If GET with 'Range: items=x-y' (RFC 7233/9110 Collection Slicing) ─> Slice in-memory collection items, Return 206 Partial Content with 'Content-Range: items x-y/total' & 'Accept-Ranges: items' (or 416 Range Not Satisfiable if out-of-range)
   ├── If GET with '?q=' or '?search=' ───> Multi-word tokenized full-text search (AND-matched whitespace tokens across fields) & quoted phrase matching
   ├── If GET ────────────────────────────> Parse Array/Bracket Query Params, Comparison (_gt, _gte...), Set Membership (_in, [in]), Soft-Delete & Array Operators (_null, _not_null, _exists, _contains), Negative Field Projection & Property Omission (?_omit=field1,field2 / ?fields=-field1), Multi-Field Composite Sorting (?sort=priority:desc,createdAt:asc), Nested Dot Paths (profile.role=admin), Framework Aliases (size, page_size), Slicing & Pagination with Out-of-Range Clamping (e.g. ?page=9999 safely clamped to [])
   │     ├── If 200 Response Schema defines Object Envelope ({ data: [...], total: N }) -> Wrap sliced items & populate count
   │     └── If Paginated: Auto-inject 'X-Total-Count: <totalCount>' response header
   ├── Primary Key Loose Type Coercion: Resolves /resource/{id} matching both exact string and parsed numeric equality ("42" == 42)
├── Stateful Relational Embedding & Expansion: If '?_embed=children' present -> Query child collection where foreign key matches ID and inline as array; If '?_expand=parent' present -> Query parent collection by entity foreign key and inline parent object
   ├── If POST with JSON Array ([...]) ───> Bulk Ingest items into Thread-Safe MemoryStateStore
   ├── If POST ───────────────────────────> Check Duplicate Primary Key: If ID exists in store -> Return 409 Conflict
   ├── If POST/PUT ───────────────────────> Check Non-PK Uniqueness: If field has 'x-unique: true' & value exists -> Return 409 Conflict
   ├── If POST (Missing ID) ──────────────> Schema-Aware PK Auto-Generation: Sequential integer if PK schema is integer, RFC 4122 UUID if string
   ├── Stateful Deep Ingestion: Auto-generate deterministic IDs for child objects in nested arrays lacking IDs
   ├── If POST ───────────────────────────> Auto-Inject current RFC 3339 UTC 'createdAt' & 'updatedAt' if declared in schema
   ├── If POST/PUT ───────────────────────> Auto-Inject schema 'default:' values for omitted optional fields
   ├── If PUT with JSON Array ([...]) ────> Bulk Upsert items into Thread-Safe MemoryStateStore (replace existing by PK, insert new)
   ├── If PUT /resource/{id} (RFC 9110 Create-or-Replace Semantics):
   │     ├── If Primary Key Mutated: Check Relational FK Policies -> If 'onUpdate: restrict' & children exist -> Return 409 Conflict; Else if 'onUpdate: cascade' -> Propagate new PK to child foreign keys; Else if 'onUpdate: set-null' -> Set child foreign keys to null
   │     ├── If ID does NOT exist in store ─────────────────────────────────> Create new record with ID & Return 201 Created (Location: <id>)
   │     └── Else ──────────────────────────────────────────────────────────> Fully replace record, refresh 'updatedAt' & Return 200 OK
   ├── If PATCH with JSON Array ([...]) ───> Atomically apply partial updates across matching records by primary key
   ├── If PATCH ──────────────────────────> Auto-Refresh RFC 3339 UTC 'updatedAt' timestamp if declared in schema
   ├── If PATCH & Content-Type == 'application/json-patch+json' ────────────> Apply RFC 6902 sequential atomic patch operations (add, replace, remove, copy, move; in --strict mode: evaluates 'test' operation precondition returning 422 on mismatch, commits 0 mutations, rejects unknown ops)
   ├── If PATCH & Content-Type == 'application/merge-patch+json' (or json) ─> Apply RFC 7396 Recursive JSON Merge Patch (recursively merges nested JSON objects, preserves sibling keys, deletes explicitly null-ed properties, replaces arrays/primitives atomically)
├── If PATCH with '?_inc=field:N' OR body {"$inc": {...}, "$dec": {...}} ─> Under write lock, atomically increment/decrement numeric fields within schema bounds and return updated entity
   ├── If DELETE with '?ids=1,2,3' OR JSON Array body ([...]) ──────────────> Batch delete matching records from state store
├── If DELETE with query filter (?status=inactive) ───────────────────────> Filter collection, batch delete matching records atomically under write lock, cascade child deletions, and return 200 OK {"deleted": N, "ids": [...]}
   ├── If DELETE & schema has 'x-soft-delete: true' (or 'deletedAt' property) & !force ─> Set record.deletedAt = now & Return 204 No Content (Soft-Delete)
   ├── If DELETE /parents/{id} ───────────> Check FK Constraints: If 'onDelete: restrict' -> Return 409 Conflict; Else if 'onDelete: set-null' -> Update child foreign keys to null; Else cascade delete dependent child records
   ├── If DELETE ─────────────────────────> Delete record in Thread-Safe MemoryStateStore
   ├── Deep-Clone Isolation: MemoryStateStore clones all input/output records on both read and write boundaries
   └── Route Not Found ───────────────────> If opts.ProxyFallback != "": Reverse proxy to fallback; Else Return 404 Route Not Found with intelligent 'suggestion': "Did you mean '...'?" and list of registered HTTP methods
                                              │
                                              ▼
[14. Response Injector Middleware & Content Negotiation Serialization]
   ├── Content Negotiation & Locale Resolution: Parse Accept header for representations; Parse Accept-Language / opts.Locale to configure request-scoped faker locale (de, fr, es, ja, zh, etc.) for localized mock data synthesis
   ├── If Content-Type == 'application/xml' OR 'text/xml' ─> Serialize mock response adhering to OpenAPI xml: metadata (xml.name, xml.attribute, xml.wrapped)
   ├── If Binary Content-Type (image/*, pdf, zip, octet-stream) & Payload is Base64 String ─> Auto-decode Base64 to Raw Binary Bytes before transmission (prevents browser <img> tag & PDF decoder corruption)
   ├── If Binary Content-Type (pdf/csv/zip/octet-stream) ─> Inject RFC 6266 Content-Disposition: attachment; filename="<resource>.<ext>" (or inline if Prefer: disposition=inline)
   ├── If Content-Type == 'text/event-stream' (SSE) ──> Stream simulated event chunks via http.Flusher with client disconnect detection, synthesizing incremental 'id: <n>' frames (resuming from <n>+1 if 'Last-Event-ID' header supplied), pacing interval via opts.SSEInterval / Prefer: sse-interval=, bounding total frames via opts.SSECount / Prefer: sse-count=
   ├── Example Selection: (1) Prefer: body / ?__body raw override, (2) Prefer: file / ?__file fixture stream, (3) Prefer: example / Prefer: example-index (Scoped strictly to content[negotiatedMime].examples), (4) ExampleObject.externalValue URI file stream, (5) first key in spec 'examples' map for media type, (6) OpenAPI 3.1 plural schema.examples[0], (7) spec singular 'example', (8) fake generator with schema property-level 'default:' priority (Inject X-Mockctl-Warning on fallback)
├── W3C Clear-Site-Data Dynamic Header Injection: If 'Prefer: clear-site-data=...' or '?__clear_site_data=...' present -> Inject RFC/W3C compliant Clear-Site-Data header & register in Access-Control-Expose-Headers
   ├── Dynamic Mock Response Template Macros: Interpolate {{$uuid}}, {{$isoTimestamp}}, {{$timestamp}}, {{$now + 7d}}, {{$now - 1h}}, {{$randomInt}}, {{$request.body.<deep.path[0]>}}, {{$request.query.param}}, {{$request.path.param}}, {{$request.header.name}} using relative time math, recursive dotted paths, array brackets, and RFC 6901 JSON Pointers into string values across generated responses
├── RFC 7240 Return Preference & Applied Header: If 'Prefer: return=minimal' on mutating request -> Suppress response body & Inject 'Preference-Applied: return=minimal'; Else if 'Prefer: return=representation' -> Emit complete entity body & Inject 'Preference-Applied: return=representation'
   ├── Request-Aware Dynamic Field Echoing: Merge matching request payload/param values into response schema fields
   ├── Dynamic Fake Array Synthesis: Respects schema 'minItems', 'maxItems', and 'uniqueItems' boundaries
   ├── Synthesize valid Base64 for 'contentEncoding' and valid JSON string for 'contentMediaType'
   ├── Sparse Fieldset Projection: If '?fields=id,name' OR '?_select=id,name' present -> Project requested fields; If '?_omit=field1,field2' OR '?fields=-field1' present -> Omit requested fields
   ├── Distributed Tracing: Propagate incoming traceparent, tracestate, X-Correlation-ID, X-Request-ID into response headers
├── W3C Server-Timing Injection: If opts.ServerTiming == true -> Inject 'Server-Timing: route;desc="Route Resolution";dur=..., validate;desc="Schema Validation";dur=..., db;desc="State Mutex";dur=..., synth;desc="Mock Synthesis";dur=..., total;dur=...' and expose in CORS
   ├── Inject 'Vary' Caching Header: Merges spec-declared response Vary tokens with standard Origin and Accept-Encoding (RFC 7234 / RFC 9111 Compliance)
   ├── Inject 'X-Content-Type-Options: nosniff' (OWASP MIME-Sniffing Defense)
   ├── Ensure Empty Collections serialize as '[]' (never 'null')
   ├── Restrict recursive schema generation to Max Recursion Depth (depth = 3)
   ├── Format all 'date-time' fields in RFC 3339 UTC ('...Z') and 'date' in 'YYYY-MM-DD'
   ├── Set Last-Modified HTTP-date header for stateful entities
   ├── Inject user-defined custom global headers (--header "Key: Val")
   ├── Inject Per-Request Custom Response Header Overrides (Prefer: header="Key: Val" or ?__header=Key:Val)
   ├── Inject Dynamic Response Cookies (Prefer: cookie="Key=Val" or ?__cookie=Key:Val) as Set-Cookie headers
   ├── Reverse Proxy Forwarded Header Translation (RFC 7239 & X-Forwarded-*): Resolves public scheme, host, and port from Forwarded, X-Forwarded-Proto, and X-Forwarded-Host when synthesizing absolute Location and RFC 8288 Link headers
   ├── If Status == 201 Created ──────────> Set RFC 9110 'Location: <basePath>/<resource>/<newId>' (or absolute URL if reverse-proxied)
   ├── If Status in [301, 302, 303, 307, 308] ─> Set RFC 9110 'Location: <targetUrl>' (from Prefer: location / spec header / default) & minimal redirect payload
   ├── Deeply recursively strip all 'writeOnly: true' properties from nested response objects & arrays (password/secrets guard)
   ├── If Operation OR Used Parameter has 'deprecated: true' ─> Set Deprecation: @true & If 'x-sunset' present -> Set Sunset: <HTTP-date> (RFC 8594)
   ├── If Request payload or parameters use deprecated schema properties ─> Inject 'X-Mockctl-Deprecated-Properties: prop1, prop2' warning header
   ├── Resolve Schema Polymorphism (allOf deep merge, oneOf/anyOf variant selection via Prefer: variant=<name> / oneof-index=N or discriminator; if discriminator.mapping omitted, implicitly maps to #/components/schemas/{value})
   ├── OpenAPI 3.1 Multi-Type Schemas: Accepts and matches union type arrays (type: ["string", "null"]) without type-assertion panics
   ├── RFC 8288 Link Pagination Header: Synthesizes first, prev, next, last links preserving active query filters (status, sort, search)
   ├── If Target Status Code has explicit Response Schema ──> Use defined schema & examples
   ├── Else if OpenAPI 'default' Response Block exists ─────> Fall back to 'default' schema
   ├── Else if Spec defines 'application/problem+json' or Accept negotiates XML ('application/problem+xml') ─> Serialize in RFC 7807 Problem Details structure (JSON or XML)
   ├── Else ────────────────────────────────────────────────> Fall back to generic mock error JSON
   ├── Inject Spec-Defined Response Headers (dynamically evaluating template macros such as {{$request.header.Name}}, {{$uuid}}, {{$isoTimestamp}} in header values & synthesizing fake values from schema when explicit example is omitted)
   ├── Response Header Canonicalization & Deduplication (RFC 9110): Normalizes all response headers through http.CanonicalHeaderKey, resolving precedence (Prefer: > CLI --header > Spec > Defaults) and preventing duplicate casing lines on wire
   ├── If Operation declares 'links:' ────> Evaluate runtime expressions and inject standard RFC 8288 'Link: </path>; rel="name"' response headers
   ├── Content-Length Calculation (RFC 9110 Section 8.6): Explicitly calculates byte count from raw serialized UTF-8 bytes (len(bodyBytes)) to prevent truncated framing on multi-byte internationalized strings & emojis
   ├── If Status in [204, 205, 304] (RFC 9110 Strict Zero-Body) ───> Omit Body, Content-Type & Content-Length Headers
   ├── Else ──────────────────────────────> Set Content-Type (e.g. application/json; charset=utf-8)
   ├── Set X-Mockctl: true
   ├── Set X-Mockctl-Latency: <latency_ms>
   ├── Operation Coverage Tracking: Mark matched operationId / 'METHOD path' as invoked in thread-safe CoverageTracker (for GET /__mockctl/coverage & --coverage-file)
   ├── Request Journaling: Record request & response snapshot into in-memory circular journal buffer (for GET /__mockctl/requests)
   ├── Asynchronous Webhooks & Callbacks: If operation declares 'callbacks:' -> Resolve runtime expressions in callback URL (e.g. {$request.body#/callbackUrl}) & dispatch selected (Prefer: callback=) event POST to target URL after configured delay (opts.WebhookDelay or Prefer: callback-delay=) with automatic retries (up to opts.WebhookRetries times with exponential backoff: 500ms, 1s, 2s) and HMAC SHA-256 signatures (X-Hub-Signature-256)
   └── Write Status Code & Payload to Client (or Stream via Slow-Drip Flusher if requested)
```

---

## 📐 3. Concrete Type Signatures & Interface Contracts

### 3.1 `ServeOptions` Configuration Contract ([`internal/app/serve.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app))
```go
package app

// ServeOptions encapsulates all configuration flags for the headless mock server.
type ServeOptions struct {
	SpecPath        string // Local file path OR remote HTTP/HTTPS URL
	Port            int    // Port to bind (default: 8080, 0 = ephemeral)
	StrictPort      bool   // If true, fail instead of auto-switching port
	PortFile        string // File path to write bound port number to on startup (for CI/CD scripts)
	Host            string // Bind host (default: "127.0.0.1", Docker: "0.0.0.0")
	Watch           bool   // Auto-reload on spec or child schema file modifications
	BasePath        string // Custom prefix (e.g. "/api/v1"), overrides spec
	ServerIndex     int    // Index of server in spec.Servers list (0 = default, auto-prioritizes localhost)
	DryRun          bool   // Validate spec, print routes, and exit without starting server
	NoCORS          bool   // Disable permissive CORS headers (default: false -> CORS enabled)
	CORSCredentials bool   // Allow credentials by reflecting request Origin
	DelayMs         int    // Artificial latency in milliseconds
	JitterMs        int    // Artificial jitter in milliseconds (±range)
	Throttle        string // Standardized network throttling preset ("slow-3g", "fast-3g", "lte", "offline")
	ErrorRate       int    // Error simulation percentage (0-100)
	ErrorCode       int    // HTTP status code returned on error simulation
	Seed            int64  // Deterministic fake data seed (0 = random)
	Strict          bool   // Strict schema, header, format, auth & param validation
	StaticMode      bool   // Purely static responses; bypasses state writes
	EmptyStore      bool   // Start collections with 0 records (skip pre-seeding)
	StateFile       string // Path to state JSON file to preload on boot & auto-save on shutdown
	SeedFile        string // Path to pristine immutable seed JSON fixture (reloaded on reset)
	MaxBodyBytes    int64    // Maximum request body size (default: 10MB)
	NoGzip          bool     // Disable automatic gzip compression
	CustomHeaders   []string // Global static headers to inject (e.g. "Key: Value")
	Verbose         bool     // Print request headers, body, and all routes
	LogFormat       string // "pretty" or "json"
	Quiet           bool   // Suppress startup banner
	ProxyFallback   string // Upstream target URL for reverse proxying unmatched routes (e.g. "http://staging:8080")
	WebhookTarget   string        // Default target URL to dispatch simulated OpenAPI callbacks/webhooks
	WebhookDelay    time.Duration // Delay duration before dispatching simulated callbacks/webhooks (default: 0s)
	Docs            bool   // Enable embedded interactive OpenAPI documentation UI (at /__mockctl/docs)
	StaticDir       string // Directory path to serve static assets from (e.g. "./public")
	MaxDuration     time.Duration // Maximum execution duration before auto-shutdown (0 = infinite, for CI)
	CoverageFile    string        // File path to output OpenAPI operation test coverage report JSON on shutdown
	MinCoverage     float64       // Minimum required spec coverage percentage (e.g. 80.0); fails with exit code 1 if not met
	ResetOnReload   bool          // Reset and re-seed in-memory state store upon spec hot-reload
	CaseInsensitiveQuery bool     // Match query parameters against OpenAPI schema case-insensitively
	CORSMaxAge           int      // Access-Control-Max-Age preflight cache duration in seconds (default: 86400, 0 disables caching)
	CACertPath           string   // Path to custom enterprise root CA certificate bundle file (for remote spec & webhooks)
	InsecureTLS          bool     // Bypass TLS certificate verification for remote specs & webhooks (-k / --insecure)
	SSEInterval          time.Duration // Default interval between simulated SSE stream chunks (default: 50ms)
	SSECount             int           // Default number of chunks to emit in simulated SSE streams (default: 5)
	MaxCollectionRecords int           // Maximum records permitted per in-memory collection (default: 10000, 0 = unlimited, CWE-400 defense)
	ServerTiming         bool          // Inject W3C Server-Timing headers detailing execution phase durations
	ValidateFixtures     bool          // Validate preloaded --state-file / --seed-file records against schemas on boot
	LenientBasePath      bool          // Mount routes at both spec base path prefix and root path (/v1/users and /users)
	Locale               string        // Default locale for localized fake data generation (e.g. "de", "fr", "es", "en")
	TrustedProxies       []string      // CIDR blocks of trusted upstream proxies authorized to set X-Forwarded-For (CWE-290 defense)
	SecurityHeaders      bool          // Inject standard web security headers (X-Frame-Options, Referrer-Policy, Permissions-Policy)
	HSTS                 bool          // Inject Strict-Transport-Security header (max-age=63072000; includeSubDomains; preload)
}

func (o *ServeOptions) Validate() error
```

### 3.2 `HeadlessServer` Lifecycle Container ([`internal/app/serve.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app))
```go
// HeadlessServer manages the runtime lifecycle of a standalone mock instance.
type HeadlessServer struct {
	opts            ServeOptions
	listener        net.Listener
	assignedPort    int
	server          *http.Server
	gateway         *runtime.ProjectGateway
	stateStore      shared.StateStore
	watcher         *SpecWatcher
	coverageTracker *CoverageTracker
	stopCh          chan struct{}
}

func NewHeadlessServer(opts ServeOptions) (*HeadlessServer, error)
func (s *HeadlessServer) Start(ctx context.Context) error
func (s *HeadlessServer) Shutdown(ctx context.Context) error
func (s *HeadlessServer) AssignedPort() int
func (s *HeadlessServer) Endpoints() []project.EndpointHandler

// CoverageTracker tracks invoked OpenAPI operations for CI contract testing metrics.
type CoverageTracker struct {
	mu         sync.RWMutex
	totalOps   map[string]struct{}
	invokedOps map[string]int
}

func NewCoverageTracker(totalOps []string) *CoverageTracker
func (c *CoverageTracker) RecordHit(operationKey string)
func (c *CoverageTracker) Report() CoverageReport

type CoverageReport struct {
	TotalOperations    int      `json:"totalOperations"`
	CoveredOperations  int      `json:"coveredOperations"`
	CoveragePercentage float64  `json:"coveragePercentage"`
	Covered            []string `json:"covered"`
	Uncovered          []string `json:"uncovered"`
}
```

### 3.3 `SpecWatcher` Polling Engine ([`internal/app/watcher.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app))
```go
package app

// SpecWatcher monitors a root spec and all referenced dependency files for changes.
type SpecWatcher struct {
	canonicalPath  string
	dependencies   []string // Child $ref schema files
	fileTimestamps map[string]time.Time
	debounce       time.Duration
	onChange       func()
	stopCh         chan struct{}
	mu             sync.Mutex
}

func NewSpecWatcher(canonicalPath string, deps []string, debounce time.Duration, onChange func()) *SpecWatcher
func (w *SpecWatcher) UpdateDependencies(deps []string)
func (w *SpecWatcher) Start(ctx context.Context)
func (w *SpecWatcher) Stop()
```

### 3.4 `ProjectGateway` Extension Interface ([`internal/runtime/gateway.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/runtime/gateway.go))
```go
// Direct Root Routing & Management APIs added to ProjectGateway
func (g *ProjectGateway) SetDefaultEngine(projectName string, engine *RuntimeEngine, basePath string)
func (g *ProjectGateway) DefaultEngine() *RuntimeEngine
func (g *ProjectGateway) BasePath() string
func (g *ProjectGateway) SetManagementHandler(handler http.Handler)
```

---

## ⚡ 4. TOCTOU-Safe Port Allocation & Dual-Stack Resolution

### 4.1 The Concurrency Vulnerability (Time-Of-Check to Time-Of-Use)
In naive implementations:
```text
net.Listen() -> Check port free -> listener.Close() ──[Race Window]──> http.ListenAndServe()
                                                             ▲
                                                 Port stolen by another process!
```

Mock:ctl eliminates the race window completely:
1. `net.Listen("tcp", addr)` binds the socket and secures the kernel-level port lock.
2. If binding succeeds: The active `net.Listener` is held open.
3. If binding fails (`EADDRINUSE`):
   - If `--strict-port` is true: Return immediate error and exit with code `4`.
   - If `--strict-port` is false:
     - Log warning: `⚠️  Port <port> is in use by another process.`
     - Sequentially evaluate `port + 1 ... port + 100`.
     - First free port binds a live `net.Listener`.
     - Log confirmation: `✨ Automatically switched to available port: http://<host>:<new_port>`
4. The verified `net.Listener` is passed directly to `http.Server.Serve(listener)`. **The listener is never closed between check and serve.**

### 4.2 Dual-Stack `localhost` IPv4 / IPv6 Resolution
- In Node.js 18+, Next.js, and Vite, `localhost` resolves to IPv6 `[::1]` first.
- If Mock:ctl only binds IPv4 `127.0.0.1`, frontend calls fail with `ECONNREFUSED`.
- **Solution:** When binding to `localhost` or `127.0.0.1`, Mock:ctl uses dual-stack listening or logs both addresses:
  ```text
  Address: http://127.0.0.1:8081  (or http://localhost:8081)
  ```

### 4.3 Dynamic Chaos Server Timeouts
To guard against Slowloris socket exhaustion while preventing premature disconnection during high-delay chaos testing:
- `ReadHeaderTimeout: 5 * time.Second`
- `IdleTimeout: 120 * time.Second`
- `WriteTimeout: time.Duration(opts.DelayMs)*time.Millisecond + 30*time.Second` (dynamically accommodates user-specified delays).

### 4.4 Graceful Connection Drain Timeout on Shutdown (`5s`)
When server receives shutdown signals (`os.Interrupt`, `syscall.SIGTERM`, keyboard `q`):
- `server.Shutdown(ctx)` is invoked with `ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)`.
- Rejects new incoming TCP connections immediately while allowing in-flight requests to complete without `ECONNRESET` or broken pipe errors in automated test runners.

### 4.5 Ephemeral Port File Writing (`--port-file <path>`)
In automated CI/CD pipelines (e.g. GitHub Actions matrix, Docker test harnesses, shell scripts):
- When running with ephemeral port allocation (`-p 0`) or auto-port switching:
- As soon as `net.Listen` successfully acquires the port, Mockctl retrieves the assigned port via `listener.Addr().(*net.TCPAddr).Port`.
- If `opts.PortFile != ""`:
  - Mockctl creates or truncates the specified file.
  - Atomically writes the allocated port integer as plaintext ASCII (e.g. `54321\n`).
  - Upon server shutdown, Mockctl removes the port file to ensure clean filesystem hygiene.
- CI test runners can poll or wait for the port file to exist and immediately read the exact port number without parsing stdout logs.

### 4.5 POSIX `SIGHUP` Signal for Zero-Downtime Daemon Hot-Reload
In containerized environments (Docker, Kubernetes) and background UNIX daemon workflows, standard input (`os.Stdin`) is detached, preventing developers or test runners from using the interactive `r` keyboard hotkey:
- Mock:ctl traps `syscall.SIGHUP` on supported POSIX platforms (Linux, macOS).
- When `kill -HUP <pid>` is issued:
  1. The server logs notice: `🔄 [SIGHUP received] Triggering zero-downtime spec reload...`
  2. Reloads root spec and all child schemas from disk.
  3. Recompiles `RuntimeEngine` and atomically swaps the gateway pointer without closing or rebinding the TCP socket listener.
- Active HTTP connections and keep-alive sockets remain 100% open without interruption.

### 4.6 Cross-Platform Signal Compilation & Windows Build Tag Decoupling
Operating systems differ in signal support:
- `syscall.SIGHUP` and `syscall.SIGWINCH` are standard on POSIX platforms (Linux, Termux, macOS) but do not exist in Go's `syscall` package on Windows (`GOOS=windows`), causing compiler errors if referenced directly.
- **Architectural Decoupling:**
  - Mock:ctl isolates POSIX-specific signal traps (`SIGHUP`, `SIGWINCH`, `SIGUSR1`) into a dedicated helper with build constraint `//go:build !windows`.
  - On Windows, a complementary file with `//go:build windows` listens exclusively to standard portable signals (`os.Interrupt`, `os.Kill`).
  - Guarantees 100% clean compilation on Windows while preserving advanced daemon reloads, terminal resize adaptations, and snapshot dumps on Linux/macOS.

### 4.7 POSIX `SIGUSR1` Signal for Instant Headless State Snapshot Dump
In automated CI/CD pipelines (GitHub Actions, GitLab CI, Jenkins) and background daemon containers where standard input is non-interactive:
- When integration tests fail or unexpected state mutations occur, developers need to inspect the exact database state at failure time.
- Mock:ctl listens for `syscall.SIGUSR1` on POSIX platforms:
  - When `kill -USR1 <pid>` is sent:
    1. Acquires a read lock on the in-memory state store.
    2. Deep-clones all collections and serializes them to JSON.
    3. Writes the snapshot directly to `mockctl-snapshot-<timestamp>.json` in the current working directory.
    4. Logs confirmation: `📸 [SIGUSR1 received] In-memory database snapshot dumped to: mockctl-snapshot-20261103-120000.json`.
- The server continues serving HTTP requests without restarting, re-seeding, or interrupting live connections.

---

## 📋 5. CLI Flags & 12-Factor Environment Variables Matrix

| CLI Flag | Short | Environment Variable | Default | Description |
|---|---|---|---|---|
| `--port` | `-p` | `MOCKCTL_PORT` | `8080` | Port to bind (0 = random ephemeral port). If busy, auto-switches. |
| `--strict-port` | | `MOCKCTL_STRICT_PORT` | `false` | Fail with code 4 if requested port is busy. |
| `--port-file` | | `MOCKCTL_PORT_FILE` | `""` | File path to write bound port number to on startup. |
| `--pid-file` | | `MOCKCTL_PID_FILE` | `""` | File path to write process ID (PID) to on startup; auto-deleted on shutdown. |
| `--host` | `-H` | `MOCKCTL_HOST` | `"127.0.0.1"` | Host address (`"0.0.0.0"` if inside Docker/Container). |
| `--socket` | | `MOCKCTL_SOCKET` | `""` | Unix domain socket path to bind listener to (e.g. `/tmp/mockctl.sock`). |
| `--watch` | `-w` | `MOCKCTL_WATCH` | `false` | Auto-reload on spec or child schema file modifications. |
| `--base-path` | `-b` | `MOCKCTL_BASE_PATH` | `""` | Custom route prefix (e.g. `/api/v1`). Overrides spec. |
| `--server-index` | | `MOCKCTL_SERVER_INDEX` | `0` | Index of server in spec.servers list (0 = default, auto-prioritizes localhost). |
| `--server-var` | | `MOCKCTL_SERVER_VARS` | `[]` | OpenAPI 3.x `servers[].variables` substitution override ("key=val", repeatable). |
| `--dry-run` | | `MOCKCTL_DRY_RUN` | `false` | Validate spec, print route table, and exit with 0 without starting server. |
| `--no-cors` | | `MOCKCTL_NO_CORS` | `false` | Disable permissive CORS headers (CORS is enabled by default). |
| `--cors-credentials` | | `MOCKCTL_CORS_CREDENTIALS` | `true` | Reflect request `Origin` header for credentials. |
| `--delay` | `-d` | `MOCKCTL_DELAY` | `0` | Simulated latency in milliseconds. |
| `--jitter` | `-j` | `MOCKCTL_JITTER` | `0` | Latency jitter in milliseconds (±variance). |
| `--throttle` | | `MOCKCTL_THROTTLE` | `""` | Standardized network throttling preset (`slow-3g`, `fast-3g`, `lte`, `offline`). |
| `--error-rate` | `-e` | `MOCKCTL_ERROR_RATE` | `0` | Error simulation percentage (0–100). |
| `--error-code` | | `MOCKCTL_ERROR_CODE` | `500` | HTTP status code returned on error simulation. |
| `--seed` | | `MOCKCTL_SEED` | `0` | Seed for deterministic fake data (0 = random). |
| `--strict` | | `MOCKCTL_STRICT` | `false` | Strict OpenAPI schema, format, auth & param validation. |
| `--static` | | `MOCKCTL_STATIC` | `false` | Disable stateful mutations; idempotent mode. |
| `--empty` | | `MOCKCTL_EMPTY` | `false` | Start collections with 0 records (skip initial 3–5 items). |
| `--state-file` | `-s` | `MOCKCTL_STATE_FILE` | `""` | Path to JSON fixture file to preload on boot and auto-save on shutdown. |
| `--seed-file` | | `MOCKCTL_SEED_FILE` | `""` | Path to pristine immutable seed JSON fixture (preloaded on boot, reloaded on reset). |
| `--env-file` | | `MOCKCTL_ENV_FILE` | `""` | Path to custom `.env` file to load (overrides default `.env` discovery). |
| `--max-body-bytes` | | `MOCKCTL_MAX_BODY_BYTES` | `10485760` | Max request body size in bytes (default: 10MB). |
| `--no-gzip` | | `MOCKCTL_NO_GZIP` | `false` | Disable automatic Gzip response compression. |
| `--header` | | `MOCKCTL_HEADERS` | `[]` | Custom response header to inject ("Key: Value", repeatable). |
| `--verbose` | `-v` | `MOCKCTL_VERBOSE` | `false` | Print detailed request headers and body payloads (2KB limit). |
| `--log-format` | | `MOCKCTL_LOG_FORMAT` | `"pretty"` | `"pretty"` (color terminal) or `"json"` (machine logs). |
| `--quiet` | `-q` | `MOCKCTL_QUIET` | `false` | Suppress startup banner (logs requests only). |
| `--proxy-fallback` | | `MOCKCTL_PROXY_FALLBACK` | `""` | Upstream URL to reverse proxy unmatched requests instead of returning 404. |
| `--webhook-target` | | `MOCKCTL_WEBHOOK_TARGET` | `""` | Default target URL to dispatch simulated OpenAPI callbacks/webhooks. |
| `--webhook-delay` | | `MOCKCTL_WEBHOOK_DELAY` | `0s` | Delay duration before dispatching simulated callbacks/webhooks (e.g. `500ms`, `1s`). |
| `--webhook-retries` | | `MOCKCTL_WEBHOOK_RETRIES` | `3` | Maximum retry attempts with exponential backoff for failed asynchronous webhook dispatches. |
| `--docs` | | `MOCKCTL_DOCS` | `false` | Enable embedded interactive OpenAPI documentation UI at `/__mockctl/docs`. |
| `--static-dir` | | `MOCKCTL_STATIC_DIR` | `""` | Directory path to serve static assets from (e.g. `./public`). |
| `--spa` | | `MOCKCTL_SPA` | `false` | Single Page Application HTML5 history fallback: rewrite unmatched static GET requests to index.html. |
| `--max-duration` | | `MOCKCTL_MAX_DURATION` | `0` | Max server run duration before auto-shutdown (e.g. `10m`, 0 = infinite). |
| `--coverage-file` | | `MOCKCTL_COVERAGE_FILE` | `""` | File path to write OpenAPI operation coverage report JSON on shutdown. |
| `--min-coverage` | | `MOCKCTL_MIN_COVERAGE` | `0.0` | Minimum required spec coverage percentage (0.0 to 100.0); exits with code 1 if not met. |
| `--reset-on-reload` | | `MOCKCTL_RESET_ON_RELOAD` | `false` | Automatically reset and re-seed in-memory state store upon spec hot-reload. |
| `--case-insensitive-query` | | `MOCKCTL_CASE_INSENSITIVE_QUERY` | `false` | Match URL query parameters case-insensitively against OpenAPI parameter schemas. |
| `--cors-max-age` | | `MOCKCTL_CORS_MAX_AGE` | `86400` | Access-Control-Max-Age preflight cache duration in seconds (0 disables caching). |
| `--cors-origins` | | `MOCKCTL_CORS_ORIGINS` | `""` | Comma-separated whitelist of allowed CORS origins; rejects unauthorized origins with 403. |
| `--cacert` | | `MOCKCTL_CACERT` | `""` | Path to custom enterprise root CA certificate bundle file for remote specs & webhooks. |
| `--insecure` | `-k` | `MOCKCTL_INSECURE` | `false` | Bypass TLS certificate verification for remote specs and webhook targets. |
| `--admin-token` | | `MOCKCTL_ADMIN_TOKEN` | `""` | Local authorization token for mutating `/__mockctl/*` endpoints and (with `--admin-allow-remote`) remote admin access (PKS-027, EDL-058). When neither flag nor env is set, the serve server reuses `~/.mockctl/admin.token` if present (generating it 0600 on startup if missing, mirroring daemon bootstrap); precedence: flag > env > file. |
| `--admin-allow-remote` | | `MOCKCTL_ADMIN_ALLOW_REMOTE` | `false` | Explicit opt-in allowing non-loopback admin access (still requires a valid `--admin-token`); default `false` denies all external admin calls with 403 (PKS-027 §5.1, EDL-058). |
| `--sse-interval` | | `MOCKCTL_SSE_INTERVAL` | `50ms` | Interval between simulated SSE stream chunks (e.g. `20ms`, `100ms`). |
| `--sse-count` | | `MOCKCTL_SSE_COUNT` | `5` | Number of chunks to emit in simulated SSE streams before `[DONE]`. |
| `--max-collection-records` | | `MOCKCTL_MAX_COLLECTION_RECORDS` | `10000` | Maximum entities per in-memory collection before returning 507 Insufficient Storage (0 = unlimited). |
| `--server-timing` | | `MOCKCTL_SERVER_TIMING` | `false` | Inject W3C Server-Timing headers with execution breakdown (route, validate, db, synth, total). |
| `--validate-fixtures` | | `MOCKCTL_VALIDATE_FIXTURES` | `false` | Validate preloaded state/seed JSON fixtures against OpenAPI schemas on boot, exiting on error. |
| `--lenient-base-path` | | `MOCKCTL_LENIENT_BASE_PATH` | `false` | Mount API routes at both spec base path prefix and clean root path (/v1/users and /users). |
| `--locale` | | `MOCKCTL_LOCALE` | `"en"` | Default locale for localized fake data synthesis (e.g. `de`, `fr`, `es`, `ja`, `zh`). |
| `--trusted-proxies` | | `MOCKCTL_TRUSTED_PROXIES` | `[]` | Comma-separated CIDR blocks of trusted reverse proxies authorized to forward client IPs (repeatable). |
| `--security-headers` | | `MOCKCTL_SECURITY_HEADERS` | `false` | Inject standard web security headers (X-Frame-Options, Referrer-Policy, Permissions-Policy). |
| `--hsts` | | `MOCKCTL_HSTS` | `false` | Inject Strict-Transport-Security header (max-age=63072000; includeSubDomains; preload). |
| `--allowed-hosts` | | `MOCKCTL_ALLOWED_HOSTS` | `""` | Comma-separated allowed HTTP Host / :authority domain patterns (e.g. `localhost,127.0.0.1,*.local`). |
| `--suppress-headers` | | `MOCKCTL_SUPPRESS_HEADERS` | `""` | Comma-separated list of response headers to strip from outbound responses (e.g. `Server,X-Powered-By`). |
| `--reject-deprecated-properties` | | `MOCKCTL_REJECT_DEPRECATED_PROPERTIES` | `false` | In --strict mode, reject requests supplying schema properties marked deprecated: true with 422. |

### Configuration Precedence & Local `.env` Loading
Configuration parameters resolve according to strict 12-factor application hierarchy:
```text
CLI Flags  >  Shell Environment Variables  >  Custom .env File (--env-file)  >  Local .env File  >  Built-in Defaults
```
When starting up, Mockctl automatically inspects the path passed to `--env-file` (or `MOCKCTL_ENV_FILE`). If omitted, it automatically inspects the current working directory for a default `.env` file. Loaded key-value pairs populate configuration without overriding existing shell environment variables or command-line flags.

---

## 🌐 6. HTTP Protocol Semantics & RFC Compliance

### 6.1 Trailing Slash Normalization (`/users` vs `/users/`)
Frontend clients, Axios, and browser URL builders frequently add or omit trailing slashes. Mock:ctl mounts `middleware.CleanPath` so requests to `GET /users/` and `GET /users` match the exact same route without returning 404.

### 6.2 Dynamic Status & Example Overrides: RFC 7240 & URL Query Parameters
Frontend test suites and browser manual tests require simulating specific errors without global configuration:
- **RFC 7240 `Prefer` Header:**
  - `Prefer: code=404` -> Forces the endpoint to return its defined 404 response.
  - `Prefer: example=<name>` -> Returns a specific named example defined in the OpenAPI spec.
- **URL Query Overrides (Zero-Ceremony Browser Testing):**
  - `GET /api/v1/users?__code=404` -> Dynamically triggers 404 in browser address bars or `<img>` tags.
  - `GET /api/v1/users?__example=unauthorized` -> Dynamically selects named example from spec.

### 6.3 RFC 9110 Method Mismatch (`405 Method Not Allowed`) & Automatic `HEAD` Support
- **Automatic `HEAD` Support:** Every endpoint supporting `GET` automatically handles `HEAD` requests (via `middleware.GetHead`), returning matching headers with an empty body.
- **Method Mismatch (`405`):** When a client requests an existing path with an unsupported method:
  - **HTTP Status:** `405 Method Not Allowed`
  - **Mandatory Response Header:** `Allow: GET, POST, OPTIONS, HEAD`
  - **JSON Body:**
    ```json
    {
      "success": false,
      "error": {
        "code": "METHOD_NOT_ALLOWED",
        "message": "Method 'DELETE' is not allowed on '/api/v1/users'. Supported methods: GET, POST, HEAD",
        "allowed_methods": ["GET", "POST", "HEAD"]
      }
    }
    ```

### 6.4 Content Negotiation & Binary Media Types
- If an endpoint defines `image/png`, `image/jpeg`, `application/pdf`, or `application/octet-stream`:
  - Mock:ctl returns a valid minimal placeholder binary payload with the matching `Content-Type` header instead of serializing text JSON.
- If JSON is requested: serialized with `Content-Type: application/json; charset=utf-8`.

### 6.5 CORS Preflight Caching, Browser Header Exposure & W3C Private Network Access (PNA)
- If `--no-cors` is false (default):
  - Preflight `OPTIONS` requests receive `204 No Content` with `Access-Control-Max-Age: 86400` and `Access-Control-Allow-Methods: GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS`.
  - **Browser JavaScript Dynamic Header Exposure:** Dynamically aggregates all outgoing custom headers into `Access-Control-Expose-Headers` (including `X-Mockctl-*`, `X-Total-Count`, `X-Next-Cursor`, `X-Mockctl-Warning`, `X-Mockctl-Deprecated-Properties`, `X-Mockctl-Idempotent-Replay`, `Deprecation`, `Sunset`, `Retry-After`, `RateLimit-*`, `Location`, `ETag`, `Allow`, and all spec-defined custom headers) so client JavaScript (`response.headers.get("X-Total-Count")`, `response.headers.get("X-Mockctl-Warning")`) can inspect headers without CORS lockdown.
  - **W3C Private Network Access (PNA) Compliance:** When requests originate from public cloud web applications (e.g. Vercel, Netlify previews, Codespaces) to localhost:
    - If incoming request has `Access-Control-Request-Private-Network: true`, server automatically injects `Access-Control-Allow-Private-Network: true`.
    - Eliminates Google Chrome 104+ `ERR_FAILED` (Private Network Access blocked) preflight errors.
  - If client sends an `Origin` header and `--cors-credentials=true`:
    - `Access-Control-Allow-Credentials: true`
    - `Access-Control-Allow-Origin: <incoming-origin>`
  - If client sends **no `Origin` header** (`curl`, Postman, server-to-server):
    - Do NOT send empty `Access-Control-Allow-Origin: ""`. Omit CORS headers gracefully.
  - **Cross-Origin-Resource-Policy (CORP) Header:** Injects `Cross-Origin-Resource-Policy: cross-origin` on all responses, allowing WebAssembly (Wasm) runtimes, SharedArrayBuffer contexts, and canvas/WebGL web applications to load mock API assets without browser security boundary blocks.

### 6.6 Custom Observability Headers
Every mock response automatically injects:
- `X-Mockctl: true` (confirms response was simulated by Mock:ctl)
- `X-Mockctl-Latency: <duration>` (e.g. `X-Mockctl-Latency: 204ms`)
- `X-Mockctl-State: stateful` or `X-Mockctl-State: static`

### 6.7 RFC 9110 Strict `204 No Content` & `205 Reset Content` Body Omission
When an endpoint responds with status `204 No Content` (e.g. successful `DELETE`) or `205 Reset Content` (e.g. form refresh directive):
- In strict adherence to RFC 9110 Sections 15.3.5 and 15.3.6, the server writes **zero body bytes**.
- `Content-Type` and `Content-Length` headers are omitted to prevent browser `fetch().json()` syntax errors and decompression stalls.

### 6.8 Gzip Response Compression
- Mounts `middleware.Compress(5)` by default (can be disabled via `--no-gzip`).
- If request includes `Accept-Encoding: gzip`, payloads are dynamically compressed, matching production CDN behavior.

### 6.9 OpenAPI Spec-Defined Response Headers Mocking
When an OpenAPI operation definition includes response headers in its contract (e.g. `X-Total-Count`, `X-Rate-Limit-Remaining`, `ETag`, `Link`):
```yaml
responses:
  '200':
    headers:
      X-Total-Count:
        schema: { type: integer, example: 42 }
      X-Rate-Limit-Remaining:
        schema: { type: integer, example: 99 }
```
Mock:ctl extracts these defined headers and sets their realistic mock values in the HTTP response headers before transmitting to the client:
- If the header definition contains an explicit `example:`, that value is serialized.
- If `example:` is omitted, Mock:ctl inspects the declared `header.schema` and dynamically synthesizes a conforming synthetic value (e.g. authentic RFC 4122 UUID for `format: uuid`, integer counter for `type: integer`, ISO timestamp for `format: date-time`).
- Eliminates client assertion failures when OpenAPI specs define header contracts without hardcoded examples.

### 6.10 Wildcard & Catch-All Route Translation (`/{proxy+}` / `/{path*}`)
In OpenAPI specifications, proxy routes, static asset catch-alls, or multi-segment parameters use patterns such as `/files/{filepath*}` or `/gateway/{proxy+}`. Mock:ctl translates these path patterns to Chi's `/*` wildcard handler, ensuring multi-segment URL paths resolve correctly instead of failing with 404.

### 6.11 OpenAPI Security Schemes, Anonymous Overrides (`security: []`) & Strict Authentication (`401 Unauthorized`)
In OpenAPI specs, endpoints can declare `security:` requirements (e.g. `bearerAuth`, `apiKeyAuth`, `oauth2`, `openIdConnect`, or `httpBasic`):
- **Default Mode:** Lenient (allows requests without tokens, assuming sandbox testing).
- **Strict Mode (`--strict`):**
  - **Anonymous Access Override (`security: []`):** If a specific operation explicitly defines `security: []` (an empty array), it overrides any root-level global security requirement. In `--strict` mode, requests to this endpoint (e.g. `/api/v1/login`, `/api/v1/register`, `/health`) are granted anonymous access without demanding credentials.
  - If `bearerAuth` is declared: Incoming request MUST have an `Authorization` header starting with `Bearer <token>`.
  - If `apiKeyAuth` is declared: Incoming request MUST supply the specified header, cookie, or query parameter (e.g. `in: query` with `name: api_key`). If missing or empty, returns `401 Unauthorized` detailing the missing credential location.
  - If `oauth2` or `openIdConnect` is declared: In accordance with standard RFC 6750 OAuth bearer token profile, incoming request MUST supply an `Authorization` header starting with `Bearer <token>`.
  - **RFC 6750 Scope Enforcement:** If the operation specifies required scopes (e.g. `security: [oauth2: ["admin", "write:users"]]`):
    - Mockctl parses scopes from the bearer token (JWT payload claims `scope` / `scp`, or `X-Mockctl-Scope: <scopes>` header override).
    - If any required scope is missing, Mockctl rejects the request with **`403 Forbidden`** and injects the RFC 6750 challenge header:
      ```http
      WWW-Authenticate: Bearer error="insufficient_scope", scope="admin"
      ```
  - If `type: http, scheme: basic` is declared: In accordance with RFC 7617, incoming request MUST supply `Authorization: Basic <base64(user:pass)>`. If missing or invalid, returns `401 Unauthorized` with standard challenge header: `WWW-Authenticate: Basic realm="Mockctl"`.
  - If credential is missing or malformed: Returns `401 Unauthorized` with:
    ```json
    {
      "success": false,
      "error": {
        "code": "UNAUTHORIZED",
        "message": "Missing or invalid authentication credential for declared security scheme"
      }
    }
    ```

### 6.12 OpenAPI `default` Response Schema Fallback
When an unmapped status code or chaos error occurs:
1. Mock:ctl checks if the operation defines an explicit response schema for that exact status code.
2. If absent, Mock:ctl checks if the operation specifies a `default` response block:
   ```yaml
   responses:
     default:
       description: Unexpected error
       content:
         application/json:
           schema: { $ref: '#/components/schemas/ErrorResponse' }
   ```
3. If `default` exists, Mock:ctl returns mock data generated from that schema rather than arbitrary generic JSON.

### 6.13 Cross-Site Tracing (XST) Guard (`TRACE` / `CONNECT`)
To prevent Cross-Site Tracing vulnerabilities:
- Chi router explicitly rejects HTTP `TRACE` and `CONNECT` requests with `405 Method Not Allowed`.

### 6.14 Schema Composition & Polymorphism (`allOf`, `oneOf`, `anyOf`)
In modern OpenAPI 3.0/3.1 specs, complex models use polymorphism:
- **`allOf` (Inheritance / Composition):** Recursively deep-merges properties from all child schemas into a unified object schema before generating fake data.
- **`oneOf` / `anyOf` (Unions / Polymorphism):**
  - If `discriminator` is defined in the spec:
    - **Mock Generation:** Mock:ctl generates payload conforming to the discriminator mapping.
    - **Request Validation in `--strict` Mode:** When client submits a payload for a polymorphic schema, Mock:ctl extracts `payload[discriminator.propertyName]`, resolves the target schema from `discriminator.mapping`, and validates the payload strictly against that variant. If the discriminator value is missing or unmapped, returns `422/400 Validation Error`.
  - If a specific variant is requested via `Prefer: example=<name>`: Mock:ctl selects that variant.
  - Fallback: Selects the first valid sub-schema (`oneOf[0]`) to ensure predictable, crash-free mock output.

### 6.15 Browser Anti-Caching Headers (Preventing Stale Localhost Responses)
Modern browsers (Chrome, Safari, Edge) aggressively cache `GET` responses without expiration headers. To prevent frontend developers from observing stale state:
- Every simulated response automatically sets:
  ```http
  Cache-Control: no-cache, no-store, must-revalidate
  Pragma: no-cache
  Expires: 0
  ```
- If an OpenAPI operation explicitly declares its own `Cache-Control` header in `responses.<status>.headers`, the spec-defined value takes precedence.

### 6.16 RFC 8594 API Deprecation Headers (`Deprecation: @true`)
When an OpenAPI operation is annotated with `deprecated: true`:
- Mock:ctl injects the standard RFC 8594 header: `Deprecation: @true`.
- Live access logs render a prominent yellow badge: `⚠️ [Deprecated]`, alerting frontend developers during migrations.

### 6.17 RFC 9110 Server-Wide Capability Probing (`OPTIONS *`)
When reverse proxies or diagnostic tools probe server capabilities via `OPTIONS * HTTP/1.1`:
- `ProjectGateway` intercepts requests where `r.RequestURI == "*"`.
- Responds immediately with `204 No Content` and `Allow: GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS`.

### 6.18 RFC 9110 `Location` Header on Resource Creation (`201 Created`)
When a stateful `POST /resource` creates a new entity with identifier `newId`:
- Automatically computes and sets the standard RFC 9110 header:
  `Location: /api/v1/resource/newId`
- Allows frontend navigation hooks (Redux Toolkit Query, React Router) to inspect the response and transition routes.

### 6.19 OpenAPI `readOnly` and Deep Recursive `writeOnly` Schema Safety
- **Deep Recursive `writeOnly: true` Stripping (e.g. `password`, `client_secret`, `user.credentials.token`, `items[].cvv`):** Fields marked `writeOnly` are recursively stripped from simulated response payloads across root objects, nested sub-structures, and array items. Guarantees that sensitive secrets are never leaked in mock responses regardless of nesting depth.
- **`readOnly: true` (e.g. `id`, `createdAt`, `updatedAt`, `systemGeneratedHash`):** In `--strict` mode, client attempts to pass properties marked `readOnly: true` in `POST`, `PUT`, or `PATCH` request payloads are rejected with RFC 9110 **`422 Unprocessable Entity`** (`"Property 'id' is readOnly and cannot be supplied by client"`). In standard mode, the server cleanly ignores and overwrites them with server-generated state values.

### 6.20 RFC 9110 `415 Unsupported Media Type` in `--strict` Mode
When `--strict` mode is enabled:
- The server validates incoming `Content-Type` headers against the operation's defined `requestBody.content` MIME types.
- If client sends an unaccepted media type (e.g. `text/plain` when spec requires `application/json`):
  - Returns `415 Unsupported Media Type` with:
    ```json
    {
      "success": false,
      "error": {
        "code": "UNSUPPORTED_MEDIA_TYPE",
        "message": "Content-Type 'text/plain' is not supported. Expected: application/json"
      }
    }
    ```

### 6.21 Conditional Requests & ETag Caching (`304 Not Modified`)
- Every response injects or generates an `ETag` header (e.g. `"33a64df5"` or weak `W/"33a64df5"`).
- When an incoming `GET` or `HEAD` request provides `If-None-Match: <etags>`:
  - Supports comma-separated lists of tags: `If-None-Match: "v1", "v2", W/"33a64df5"`.
  - **RFC 9110 Weak Comparison:** In accordance with RFC 9110 Section 13.1.1, `If-None-Match` evaluates weak equivalence (`W/"xyz"` matches `"xyz"` and `W/"xyz"`).
  - If any tag in the list matches the active resource ETag (or if `*` is supplied and resource exists):
    - Responds immediately with `304 Not Modified`.
    - Body and `Content-Type` headers are omitted per RFC 9110 Section 15.4.5.

### 6.22 OpenAPI 3.0 / 3.1 Nullability Handling in `--strict` Mode
- When an OpenAPI 3.0 schema property declares `nullable: true`, or an OpenAPI 3.1 schema declares `type: ["string", "null"]`:
- Incoming payloads containing `null` for that field are accepted as completely valid in `--strict` mode without raising type mismatch validation errors.

### 6.23 Transparent Request Body Decompression (`Content-Encoding: gzip / deflate`)
When clients (mobile apps, IoT devices, or `curl --data-binary @payload.json.gz -H "Content-Encoding: gzip"`) send compressed request payloads:
- Mock:ctl inspects the incoming `Content-Encoding` header:
  - If `gzip`: Wraps `r.Body` with `gzip.NewReader(r.Body)`.
  - If `deflate`: Wraps `r.Body` with `zlib.NewReader(r.Body)`.
  - If `identity` or omitted: Reads `r.Body` directly.
  - If unsupported compression format (e.g. `br`, `zstd`, `compress`):
    - In `--strict` mode: Immediately rejects the request with RFC 9110 **`415 Unsupported Media Type`** and challenge response header `Accept-Encoding: gzip, deflate`, preventing garbled byte streams from corrupting parsers.
    - In standard mode: Attempts standard read, returning structured 400 Bad Request on parse failure.
- Decompression occurs **before** request body size limiting (`http.MaxBytesReader`), schema validation, and stateful ingestion.
- Prevents false `400 Bad Request: invalid JSON` parse failures on compressed uploads while maintaining streaming efficiency.

### 6.24 RFC 9110 Content Negotiation (`Accept` Header & `406 Not Acceptable`)
When OpenAPI operations define multiple media types under `responses[status].content` (e.g. `application/json`, `application/xml`, `text/plain`):
1. **Best Match Selection:** Mock:ctl inspects the client's `Accept` header and returns mock data serialized according to the client's preferred matching media type.
2. **Wildcard & Default Fallback:** If `Accept` is absent, contains `*/*`, or matches multiple schemas equally, Mock:ctl defaults to `application/json` (or the operation's first declared media type).
3. **Strict Rejection (`406 Not Acceptable`):** In `--strict` mode, if the client sends an explicit `Accept` header (e.g. `Accept: application/xml`) and the operation only declares `application/json` with no wildcard:
   - Responds with `406 Not Acceptable`:
     ```json
     {
       "success": false,
       "error": {
         "code": "NOT_ACCEPTABLE",
         "message": "Cannot satisfy Accept header 'application/xml'. Supported media types: application/json"
       }
     }
     ```

### 6.25 OpenAPI Parameter Location `in: cookie` Validation in `--strict` Mode
In OpenAPI 3.0/3.1 specifications, operations may define session tokens or CSRF guards using `in: cookie`:
- Mock:ctl extracts cookies using `r.Cookie(param.Name)`.
- In `--strict` mode:
  - If a cookie parameter is marked `required: true` and the request lacks a matching `Cookie` header or named value:
    - Returns `400 Bad Request`:
      ```json
      {
        "success": false,
        "error": {
          "code": "MISSING_REQUIRED_COOKIE",
          "message": "Missing required cookie parameter: 'sessionId'"
        }
      }
      ```
  - If present, validates cookie value against the schema's declared type and format constraints.

### 6.26 Dynamic `422 Unprocessable Entity` vs `400 Bad Request`
In modern frameworks (FastAPI, Rails, Laravel) and OpenAPI 3.x specifications, request payload validation errors (e.g. schema violations where JSON syntax is valid but semantic constraints fail) frequently declare an HTTP `422` response contract:
- When payload or parameter validation fails in `--strict` mode:
  1. Mock:ctl inspects the operation's defined responses: if a `'422'` response schema is declared, Mock:ctl returns **`422 Unprocessable Entity`**.
  2. If the operation does not define a `422` response, Mock:ctl defaults to **`400 Bad Request`**.
- Response payload provides structured field-level error details:
  ```json
  {
    "success": false,
    "error": {
      "code": "VALIDATION_ERROR",
      "message": "Request payload failed schema validation",
      "details": [
        { "field": "age", "issue": "must be greater than or equal to 18" },
        { "field": "email", "issue": "invalid email format" }
      ]
    }
  }
  ```

### 6.27 OpenAPI Numeric, String & Array Constraint Enforcement
OpenAPI schemas declare domain constraints that Mockctl strictly validates and respects:
1. **Numeric Constraints & OpenAPI 3.0 vs 3.1 Dual Compatibility:**
   - Supports `minimum`, `maximum`, and `multipleOf`.
   - **OpenAPI 3.0 Semantics:** `exclusiveMinimum: true` and `exclusiveMaximum: true` (boolean flags modifying `minimum`/`maximum`).
   - **OpenAPI 3.1 Semantics:** `exclusiveMinimum: <number>` and `exclusiveMaximum: <number>` (independent numeric limits).
   - Mockctl dynamically inspects the value type (boolean vs float64) to support both specifications without type-assertion runtime panics.
2. **String Constraints & Standard RFC Formats:**
   - Validates `minLength`, `maxLength`, and regular expression `pattern`.
   - In `--strict` mode, validates standard formats: `email`, `uuid`, `uri`, `ipv4`, `ipv6`, `hostname`, `date-time`, `date`, `time`, and `byte`.
3. **Array Constraints:** `minItems`, `maxItems`, `uniqueItems`, and `contains` (`minContains` / `maxContains`).
- **Validation in `--strict` Mode:** Payloads violating any declared boundary trigger a structured validation error (`422` or `400`).
- **Dynamic Fake Generation:** When synthesizing mock data, values strictly stay within the declared bounds (e.g. generating an integer strictly inside `minimum` and `maximum`, or text conforming to `pattern`).

### 6.28 Universal Query Parameter Array & Bracket Notation Parsing
Frontend HTTP clients (Axios, `qs`, React Query, Angular HttpClient) serialize query parameters using various standard representations:
1. **Comma-Delimited:** `?tags=admin,user` (`style: form, explode: false`).
2. **Exploded / Repeated:** `?tags=admin&tags=user` (`style: form, explode: true`).
3. **Bracket Notation:** `?tags[]=admin&tags[]=user` (default format for Axios and PHP/Rails backends).
4. **DeepObject Filtering:** `?filter[status]=active&filter[role]=admin` (`style: deepObject`).
Mock:ctl's query parser transparently parses all four representations into typed arrays and nested maps, ensuring stateful collection queries and schema validations work seamlessly across all frontend libraries.

### 6.29 Strict RFC 3339 / ISO 8601 UTC Timestamp Serialization
When synthesizing mock responses for `format: date-time` and `format: date`:
- **`date-time`:** Output strictly formats in ISO 8601 / RFC 3339 UTC notation: `2026-10-26T10:00:00Z`.
- **`date`:** Output strictly formats as `YYYY-MM-DD` (e.g. `2026-10-26`).
- Eliminates browser timezone parsing discrepancies across client-side date libraries (`date-fns`, `dayjs`, `Luxon`).

### 6.30 Custom Global Response Headers via CLI (`--header`)
Developers frequently require injecting environment or tenancy headers across all mock responses:
- CLI supports repeatable `--header` flag (e.g. `mockctl serve api.yaml --header "X-Tenant-ID: staging-corp" --header "X-Environment: local"`).
- Injected in response middleware after spec-defined headers, allowing developers to set global corporate headers or override defaults for testing.

### 6.31 OpenAPI `enum` Constraint Validation & Fake Data Generation
When an OpenAPI parameter or schema property defines an `enum` list (e.g. `status: { type: string, enum: ["pending", "active", "suspended"] }`):
1. **Dynamic Fake Generation:** When synthesizing mock responses or initial pre-seeded records, Mock:ctl strictly chooses values exclusively from the declared `enum` array (selecting deterministically via PRNG seed).
2. **Payload & Query Validation in `--strict` Mode:** When client passes an enum property in a request body or query parameter:
   - If the value is NOT one of the declared enum options (e.g. `"status": "deleted"`):
   - Returns validation error (`422 Unprocessable Entity` or `400 Bad Request`):
     ```json
     {
       "success": false,
       "error": {
         "code": "VALIDATION_ERROR",
         "message": "Field 'status' value 'deleted' is not allowed. Supported values: [\"pending\", \"active\", \"suspended\"]"
       }
     }
     ```

### 6.32 OpenAPI `requestBody.required: true` Enforcement in `--strict` Mode
In OpenAPI 3.0/3.1 specs, operations can mark the entire request body as mandatory (`requestBody: { required: true, content: ... }`):
- When `--strict` mode is active:
  - If client issues a `POST`, `PUT`, or `PATCH` request with an empty body (0 bytes or `{}` when required properties exist) without providing the required payload:
  - Returns `400 Bad Request`:
    ```json
    {
      "success": false,
      "error": {
        "code": "MISSING_REQUIRED_BODY",
        "message": "Request body is mandatory for this operation but none was provided"
      }
    }
    ```

### 6.33 RFC 3986 URL-Encoded Path Parameter Decoding (`url.PathUnescape`)
Frontend frameworks, mobile SDKs, and browsers encode special characters within URL path segments (e.g. `GET /users/john%2Bdoe%40example.com` or `GET /files/documents%2Freport.pdf`):
- After Chi extracts raw URL path parameters (e.g. `chi.URLParam(r, "id")`):
- Mock:ctl passes the parameter through standard Go `url.PathUnescape()`.
- Unescaped values are used for:
  1. Stateful in-memory primary key record lookups (`item[pk] == "john+doe@example.com"`).
  2. `--strict` mode format validations (validating clean email regex without `%2B` or `%40` escaping artifacts).
  3. Relational parent-child key linking.

### 6.34 OpenAPI `additionalProperties: false` Strict Schema Validation
In OpenAPI 3.0/3.1 specs, object schemas can disallow unrecognized properties by setting `additionalProperties: false`:
- **Lenient Mode (Default):** Unrecognized fields sent by the client are tolerated and stored.
- **Strict Mode (`--strict`):**
  - If incoming JSON payload contains any property key that is not explicitly declared under the schema's `properties` block:
  - Rejects request with validation error (`422 Unprocessable Entity` or `400 Bad Request`):
    ```json
    {
      "success": false,
      "error": {
        "code": "VALIDATION_ERROR",
        "message": "Property 'unknownField' is not allowed by schema definition"
      }
    }
    ```
- When `additionalProperties: true` or a sub-schema (e.g. `{ type: string }`), dynamic keys are accepted and validated against that sub-schema.

### 6.35 RFC 7231 `Retry-After` Header on Simulated 429 & 503 Chaos Errors
When developers configure chaos testing using `--error-code 429` (Too Many Requests) or `--error-code 503` (Service Unavailable):
- Modern client libraries (Axios-retry, TanStack Query, React Query, Flutter Dio, Apollo Client) inspect the standard RFC 7231 `Retry-After` header to compute exponential backoff:
  - If `Retry-After` is missing, client retry interceptors may abort or spin without waiting.
- Mock:ctl automatically injects:
  ```http
  Retry-After: 1
  ```
  (or the equivalent integer seconds matching the configured `--delay` / `--jitter` duration).
- Exposes `Retry-After` in `Access-Control-Expose-Headers` so browser JavaScript test suites can assert and test resilience logic cleanly.

### 6.36 Media Type Parameter Normalization via `mime.ParseMediaType`
HTTP clients frequently append optional media type parameters to `Content-Type` headers (e.g. `Content-Type: application/json; charset=utf-8` or `boundary=...`):
- Exact string comparisons (`r.Header.Get("Content-Type") == "application/json"`) falsely reject legitimate payloads with `415 Unsupported Media Type`.
- Mock:ctl parses incoming `Content-Type` using Go's standard `mime.ParseMediaType(ct)`:
  - Extracts the clean base MIME type (e.g. `application/json`).
  - Matches against the operation's declared `requestBody.content` MIME types.
- Supports structured vendor types (`application/problem+json`, `application/vnd.api+json`, `application/merge-patch+json`) without false negative validation failures.

### 6.37 Deterministic 5-Tier Named Example Resolution Hierarchy & Plural `schema.examples`
In OpenAPI 3.0 and 3.1, responses can declare singular `example`, a map of named `examples`, and plural schema `examples` (JSON Schema 2020-12):
```yaml
responses:
  '200':
    content:
      application/json:
        examples:
          activeUser: { value: { id: 1, status: "active" } }
        schema:
          type: object
          examples:
            - { id: 10, role: "admin" }
            - { id: 20, role: "editor" }
```
When synthesizing a response, Mockctl resolves data using a 5-tier deterministic precedence hierarchy:
1. **Tier 1 (Explicit Request Override):** Client `Prefer: example=<name>`, `Prefer: example-index=N`, or query params `?__example=<name>` / `?__example_index=N`.
2. **Tier 2 (Spec-Defined Named Examples Map):** The first declared key in the operation's `examples` map (or resolved `externalValue` URI).
3. **Tier 3 (OpenAPI 3.1 Plural Schema Examples Array):** If `schema.examples` is defined, uses the element at requested index (or `schema.examples[0]` by default).
4. **Tier 4 (Spec-Defined Singular Example):** The operation or schema's singular `example` attribute.
5. **Tier 5 (Dynamic Synthetic Generator):** Synthesizes mock values from the schema definition via `data.FakeValueProvider`.

### 6.38 Raw Socket Severing & TCP Reset Chaos Simulation via `http.Hijacker`
Testing mobile applications (React Native, Flutter, Swift, Kotlin) and offline-first client engines requires verifying behavior during abrupt network drops (`ECONNRESET` / severed TCP connections) where no HTTP response is ever received:
- Triggered when `--error-code 0` is configured in chaos settings, or when client sends `Prefer: error=disconnect` or `?__error=disconnect`.
- Mock:ctl asserts the `http.ResponseWriter` implements `http.Hijacker`.
- Hijacks the underlying raw `net.Conn` TCP socket and calls `conn.Close()` immediately without writing HTTP status lines or headers.
- Simulates true connection termination, allowing frontend error boundaries and retry logic to be tested against authentic socket hang-ups.

### 6.39 Optimistic Concurrency Control: RFC 9110 `If-Match` & `412 Precondition Failed`
In concurrent environments and distributed web applications, clients use optimistic concurrency control to prevent "lost updates" when mutating resources:
- When a client issues `PUT`, `PATCH`, or `DELETE` with an `If-Match: "<etags>"` header:
  1. Mock:ctl resolves the target resource from the state store and computes/reads its current active `ETag`.
  2. Supports comma-separated tag lists (`If-Match: "v1", "v2"`).
  3. **RFC 9110 Strong Comparison Requirement:** Unlike `If-None-Match`, `If-Match` strictly requires **strong comparison** (RFC 9110 Section 13.1.2). Weak ETags (prefixed with `W/`) are rejected and never match for state-modifying requests.
  4. If the entity's strong ETag does NOT match any incoming strong `If-Match` value (or if wildcard `*` was provided and resource does not exist):
     - Server aborts mutation immediately and returns RFC 9110 **`412 Precondition Failed`**:
       ```json
       {
         "success": false,
         "error": {
           "code": "PRECONDITION_FAILED",
           "message": "Resource ETag does not match If-Match precondition header"
         }
       }
       ```
  5. If the strong ETag matches, the mutation proceeds and a fresh `ETag` is computed for the updated entity.

### 6.40 HTTP Caching & Proxy Compliance: Mandatory `Vary: Origin, Accept-Encoding` Header
When HTTP responses dynamically vary based on client request headers:
- If CORS is enabled (default) or dynamic Origin reflection is active, responses vary based on incoming `Origin`.
- If Gzip compression is active (default), responses vary based on `Accept-Encoding`.
- According to RFC 9110 Section 12.5.5, omitting the `Vary` header causes intermediate proxy servers, CDNs, and browser caches to serve cached CORS headers or compressed bytes to incompatible clients.
- Mock:ctl automatically injects:
  ```http
  Vary: Origin, Accept-Encoding
  ```
  ensuring 100% compliance with web caching specifications and preventing cross-origin cache poisoning.

### 6.41 Path Parameter Schema Type & Format Validation in `--strict` Mode (`400 Bad Request`)
When OpenAPI operation specifications define schema constraints on URL path parameters (e.g. `/users/{userId}` where `userId: { type: integer }` or `/orders/{orderId}` where `orderId: { type: string, format: uuid }`):
- **Lenient Mode (Default):** Values are extracted and looked up directly as strings against the in-memory state store.
- **Strict Mode (`--strict`):**
  - Before performing state lookup, Mock:ctl validates the path parameter against the declared schema:
    - If `type: integer` and URL value is `abc`: rejects immediately with `400 Bad Request`.
    - If `format: uuid` and URL value is invalid: rejects immediately with `400 Bad Request`.
  - Structured response payload:
    ```json
    {
      "success": false,
      "error": {
        "code": "INVALID_PATH_PARAMETER",
        "message": "Path parameter 'userId' value 'abc' is not a valid integer"
      }
    }
    ```
  - Eliminates misleading `404 Not Found` responses when clients provide malformed path parameters.

### 6.42 Structured Malformed JSON Syntax Errors (`400 Bad Request` with Character Byte Offset)
When clients (or automated test fixtures) submit syntactically malformed JSON payloads in `POST`, `PUT`, or `PATCH` requests (e.g. trailing commas, missing closing brackets, unquoted property names):
- Standard Go `json.Unmarshal` returns `*json.SyntaxError`.
- Rather than returning an opaque internal error or generic text message, Mock:ctl extracts the exact `Offset` and returns a structured `400 Bad Request`:
  ```json
  {
    "success": false,
    "error": {
      "code": "MALFORMED_JSON",
      "message": "Malformed JSON syntax at byte offset 28: invalid character ',' looking for beginning of value"
    }
  }
  ```
- Dramatically accelerates frontend developer debugging during manual and automated API testing.

### 6.43 OpenAPI `default` Query & Header Parameter Value Fallback
In OpenAPI 3.0/3.1 specifications, query parameters and headers can declare default values (e.g. `status: { type: string, default: "active" }` or `X-Client-Version: { type: string, default: "1.0" }`):
- When a client omits the parameter from the request:
  - Mock:ctl automatically resolves the schema `default:` value.
  - Injects the default value into stateful collection query filters and mock generation contexts as if explicitly passed by the client.
  - Guarantees seamless alignment between client expectations and contract-specified defaults.

### 6.44 Response Envelope Wrapping for Collection Schemas (`{ data: [...], total: N }`)
In real-world OpenAPI specifications, collection endpoints frequently specify an Object Envelope response schema rather than a naked JSON array:
```yaml
responses:
  '200':
    content:
      application/json:
        schema:
          type: object
          properties:
            data: { type: array, items: { $ref: '#/components/schemas/User' } }
            total: { type: integer }
            page: { type: integer }
```
- **Envelope Detection:** When handling `GET /collection`, Mock:ctl inspects the operation's 200 response schema:
  - If the schema is `type: array`, returns the sliced records directly as `[...]`.
  - If the schema is `type: object` containing an array property (e.g. `data`, `items`, `results`, `records`, or the collection's plural name):
    - Wraps the sliced collection records under that property key.
    - Automatically populates declared metadata properties (`total`, `count`, `page`, `limit`).
- Eliminates frontend crashes where client code expects an object envelope (e.g. `response.data.items.map(...)`).

### 6.45 Fintech & Payment Idempotency Key Replay Simulation (`Idempotency-Key` / `X-Idempotency-Key`)
In payment gateways, billing platforms, and mission-critical SaaS APIs (Stripe, Adyen, Shopify, Square), clients send an `Idempotency-Key` or `X-Idempotency-Key` header with mutating `POST` requests to safely retry network timeouts:
- When an incoming `POST` request includes an idempotency key:
  1. Mock:ctl checks an in-memory idempotency cache keyed by `method:path:key`.
  2. **Cache Hit (Replay):** Returns the exact cached response (status code, body, and headers) with added header:
     `X-Mockctl-Idempotent-Replay: true`
     Bypasses state mutation and secondary insertions, preventing duplicate records.
  3. **Cache Miss (First Execution):** Executes the stateful mutation, captures the response, and records it in the idempotency cache for subsequent re-submissions.
- Allows frontend teams to thoroughly test network retry interceptors, double-click prevention, and offline replay logic.

### 6.46 RFC 7807 Problem Details for HTTP APIs (`application/problem+json` & `application/problem+xml`)
Modern enterprise frameworks (Spring Boot 3+, ASP.NET Core 8+, FastAPI) standardize error responses using RFC 7807 (Problem Details for HTTP APIs):
- When an operation defines `application/problem+json` in its error responses, or when server error responses are generated:
- **JSON Serialization (Default):**
  ```json
  {
    "type": "https://mockctl.dev/errors/validation-error",
    "title": "Unprocessable Entity",
    "status": 422,
    "detail": "Field 'email' failed format validation",
    "instance": "/api/v1/users"
  }
  ```
- **XML Content Negotiation (RFC 7807 Section 4):**
  - When the incoming request negotiates XML (`Accept: application/xml` or `Accept: application/problem+xml`):
  - Mock:ctl serializes Problem Details using standard XML representation with `Content-Type: application/problem+xml`:
    ```xml
    <problem xmlns="urn:ietf:rfc:7807">
      <type>https://mockctl.dev/errors/validation-error</type>
      <title>Unprocessable Entity</title>
      <status>422</status>
      <detail>Field 'email' failed format validation</detail>
      <instance>/api/v1/users</instance>
    </problem>
    ```
- Ensures client applications expecting standard JSON or XML problem details parse error payloads without decoder errors.

### 6.47 Desktop Webview & Local File CORS Support (`Origin: null` for Electron / Tauri / `file://`)
When testing frontend code inside desktop containers (Electron, Tauri) or opening HTML test pages directly via `file:///index.html`:
- Modern browsers set `Origin: null` on HTTP requests.
- When `--no-cors` is false and credentials are enabled (`opts.CORSCredentials == true`):
  - Mock:ctl sets `Access-Control-Allow-Origin: null`.
- Prevents desktop hybrid apps and local HTML file fixtures from failing CORS preflight checks.

### 6.48 Streaming Chunked Request Body Size Limiting (`Transfer-Encoding: chunked` DoS Guard)
When clients transmit streamed payloads using chunked transfer encoding (`Transfer-Encoding: chunked`), `Content-Length` is omitted (`-1`):
- Relying exclusively on `r.ContentLength` allows infinite chunked byte streams to bypass body limits and exhaust memory.
- Mock:ctl wraps `r.Body` with `http.MaxBytesReader(w, r.Body, opts.MaxBodyBytes)`.
- If a chunked stream delivers cumulative bytes exceeding `opts.MaxBodyBytes` (default 10MB):
  - Reading terminates immediately with an error.
  - Server returns RFC 9110 **`413 Payload Too Large`** and closes the connection.

### 6.49 RFC 6902 JSON Patch Stateful Mutations (`application/json-patch+json`)
In addition to RFC 7396 JSON Merge Patch, enterprise REST APIs and Kubernetes controllers use RFC 6902 JSON Patch:
- When a client sends `PATCH /resource/{id}` with `Content-Type: application/json-patch+json`:
- Expects a JSON array of patch operation objects:
  ```json
  [
    { "op": "replace", "path": "/status", "value": "active" },
    { "op": "add", "path": "/tags/-", "value": "vip" },
    { "op": "remove", "path": "/notes" }
  ]
  ```
- Mock:ctl sequentially evaluates pointer operations (`add`, `replace`, `remove`, `copy`, `move`, `test`) against the target in-memory record:
  - **RFC 6902 `test` Precondition Evaluation:** When an operation defines `{"op": "test", "path": "/...", "value": ...}`, evaluates equality against the target JSON pointer. In `--strict` mode, if the value mismatches or the path does not exist, the patch document terminates immediately with RFC 9110 **`422 Unprocessable Entity`** (or `409 Conflict`), and **zero patch operations are applied** to maintain atomic transaction integrity.
  - **Unknown Op Rejection:** In `--strict` mode, invalid or unrecognized `op` values return `422 Unprocessable Entity`.
  - Primary key immutability is strictly enforced. Returns `200 OK` with the updated record.

### 6.50 Strict Object Schema Bounds: `minProperties` & `maxProperties` Validation
In OpenAPI 3.0/3.1 specs, dictionary or object schemas declare size bounds via `minProperties` and `maxProperties`:
- When `--strict` mode is enabled:
  - If client submits a JSON object payload with fewer keys than `minProperties`:
    - Returns `422/400 Validation Error` ("Object must have at least N properties").
  - If client submits a JSON object payload with more keys than `maxProperties`:
    - Returns `422/400 Validation Error` ("Object must have at most N properties").
- Complements existing array (`minItems`/`maxItems`) and string (`minLength`/`maxLength`) boundary guards.

### 6.51 OpenAPI 3.1 `const` Keyword Validation & Deterministic Generation
In OpenAPI 3.1 (JSON Schema 2020-12), the `const` keyword specifies an exact immutable value, superseding single-item `enum` definitions:
- **Mock Synthesis:** When generating mock response bodies or default values, Mock:ctl strictly outputs the exact declared `const` value.
- **Strict Mode (`--strict`):**
  - When validating incoming client request payloads, any property declaring a `const` constraint is checked for strict JSON equality against the incoming value.
  - If the incoming value differs (e.g. `type: "card"` is required, but client submits `type: "bank"`):
    - Rejects request with `422 Unprocessable Entity` (or `400 Bad Request`):
      ```json
      {
        "success": false,
        "error": {
          "code": "SCHEMA_VALIDATION_FAILED",
          "message": "Field 'type' value 'bank' does not match required constant 'card'"
        }
      }
      ```

### 6.52 HTTP `206 Partial Content` & `Range` Header Support for Media/Binary Mocks (RFC 9110)
Modern browsers (particularly Safari on iOS and macOS), video players (Video.js), and media stream players use HTTP Range requests (`Range: bytes=START-END` or `Range: bytes=START-`) when streaming audio and video tags (`<audio>`, `<video>`):
- In naive mock servers, returning `200 OK` with the full payload causes Safari HTML5 media elements to fail playback entirely.
- Mock:ctl parses incoming `Range` headers for endpoints serving binary content types (`image/*`, `audio/*`, `video/*`, `application/pdf`, `application/octet-stream`):
  1. Extracts requested byte offsets `[start, end]`.
  2. Slices the placeholder binary bytes to the requested range.
  3. Responds with RFC 9110 **`206 Partial Content`**.
  4. Sets standard response headers:
     - `Content-Range: bytes <start>-<end>/<total>`
     - `Accept-Ranges: bytes`
     - `Content-Length: <chunk_size>`
     - `Content-Type: <binary_media_type>`
- Guarantees seamless media player scrubbing and Safari iOS playback during frontend integration testing.

### 6.53 Multipart Form Binary File Part Validation in `--strict` Mode (`format: binary`)
When OpenAPI operations declare file uploads via `multipart/form-data` with schema properties having `type: string, format: binary`:
- **Strict Mode (`--strict`):**
  - The server parses incoming multipart form parts (`r.ParseMultipartForm(opts.MaxBodyBytes)`).
  - Verifies that all required file properties are present in the form as uploaded file parts (`r.MultipartForm.File[fieldName]`).
  - Validates that the uploaded file part has a non-empty filename and valid stream within `opts.MaxBodyBytes`.
  - If a required file part is missing or provided as a plain text string instead of a file part:
    - Returns RFC 9110 `400 Bad Request`:
      ```json
      {
        "success": false,
        "error": {
          "code": "INVALID_MULTIPART_FILE",
          "message": "Multipart part 'avatar' must be an uploaded binary file"
        }
      }
      ```
- Prevents frontend file uploader bugs where developers mistakenly submit file paths or JSON strings instead of `FormData` `Blob`/`File` instances.

### 6.54 RFC 7240 `Prefer: wait=N` & URL Query Parameter Per-Request Latency Chaos (`?__delay=N`)
Developers testing frontend loading states, skeleton screens, and timeout guards need to simulate network latency on isolated components without making their entire end-to-end test run slow:
- **RFC 7240 Header:** Client sends `Prefer: wait=2` (wait 2 seconds) or `Prefer: wait=2500ms`.
- **URL Query Parameter:** Client calls `GET /api/v1/orders?__delay=2500`.
- Mock:ctl overrides `opts.DelayMs` exclusively for that single request. All other requests execute with standard latency.

### 6.55 RFC 9110 Section 9.3.4 `PUT` Create-or-Replace Semantics (`201 Created` vs `200 OK`)
Standard HTTP specification defines `PUT` as create-or-replace:
- If the target resource ID does not exist in the state store:
  - Mock:ctl creates the resource with the specified ID.
  - Responds with RFC 9110 **`201 Created`** and sets `Location: <resource>/<id>`.
- If the target resource ID already exists in the state store:
  - Mock:ctl fully replaces the record.
  - Responds with RFC 9110 **`200 OK`**.
- Eliminates false `404 Not Found` errors in frontend code that relies on idempotent resource creation via `PUT`.

### 6.56 RFC 9110 HTTP Date Conditional Caching (`Last-Modified`, `If-Modified-Since`, `If-Unmodified-Since`)
In addition to entity tags (`ETag`), browsers, `curl -z`, and native mobile clients rely on HTTP-date conditional revalidation:
- Every stateful response computes a `Last-Modified` header formatted in RFC 1123 / IMF-fixdate (e.g. `Sun, 01 Nov 2026 12:00:00 GMT`).
- **Conditional Read (`If-Modified-Since`):** On `GET`/`HEAD`, if `If-Modified-Since` is greater than or equal to the entity's `Last-Modified` timestamp:
  - Responds immediately with **`304 Not Modified`** with zero body bytes.
- **Optimistic Concurrency Precondition (`If-Unmodified-Since`):** On mutating `PUT`, `PATCH`, `DELETE`, if the entity's `Last-Modified` timestamp is newer than `If-Unmodified-Since`:
  - Aborts mutation and returns RFC 9110 **`412 Precondition Failed`**.

### 6.57 OpenAPI Parameter-Level Deprecation Headers & Warnings (RFC 8594)
When an individual query parameter or request header is marked `deprecated: true` in the OpenAPI specification (even if the parent operation remains active):
- When a client sends the deprecated parameter in a request:
  - Mock:ctl injects the RFC 8594 `Deprecation: @true` response header.
  - Emits an ANSI yellow warning badge in console access logs:
    `⚠️ [Deprecated Param 'legacy_filter' used]`
  - In `--log-format json`, tags the log entry with `"deprecated_params": ["legacy_filter"]`.

### 6.58 OpenAPI Array Boundary & Uniqueness Enforcement (`minItems`, `maxItems`, `uniqueItems`)
OpenAPI specifications define array constraints via `minItems`, `maxItems`, and `uniqueItems`:
- **Strict Request Validation (`--strict`):**
  - If a client submits a request payload array with fewer items than `minItems`: rejects with `422/400 Validation Error`.
  - If a request array exceeds `maxItems`: rejects with `422/400 Validation Error`.
  - If `uniqueItems: true` is set and array contains duplicate values: rejects with `422/400 Validation Error`.
- **Deterministic Mock Generation:**
  - The synthetic fake data generator produces an array length bounded between `minItems` and `maxItems`.
  - If `uniqueItems: true`, ensures all generated array elements are strictly distinct.
  - Prevents client-side runtime validators (Zod, Yup, Pydantic) from rejecting mock payloads due to array constraint violations.

### 6.59 Plaintext HTTP/2 (`h2c`) Protocol Multiplexing (RFC 9113)
Modern HTTP/2 clients, automated test tools, and `curl --http2-prior-knowledge http://localhost:8080/users` communicate via cleartext HTTP/2 (`h2c`):
- In standard Go `http.Server`, cleartext HTTP/2 requests fail with `400 Bad Request: invalid HTTP version`.
- Mock:ctl wraps its root HTTP server handler with `golang.org/x/net/http2/h2c.NewHandler(router, &http2.Server{})`.
- Enables transparent protocol negotiation: both standard HTTP/1.1 and plaintext HTTP/2 connections are served on the exact same port without requiring self-signed TLS certificates.

### 6.60 OpenAPI 3.1 `dependentRequired` Conditional Schema Validation
In OpenAPI 3.1 (JSON Schema 2020-12), schemas can declare conditional property dependencies:
```yaml
dependentRequired:
  credit_card: [billing_address, cvv]
```
- **Strict Mode (`--strict`):**
  - When a client submits a payload containing a property declared in `dependentRequired`, Mock:ctl verifies that all dependent properties specified in the array are also present.
  - If any dependent property is missing:
    - Rejects with `422/400 Validation Error`:
      ```json
      {
        "success": false,
        "error": {
          "code": "DEPENDENT_REQUIRED_FAILED",
          "message": "Property 'billing_address' is required when 'credit_card' is present"
        }
      }
      ```

### 6.61 OpenAPI Query Parameter `allowEmptyValue: true` & Valueless Flags
OpenAPI 3.0/3.1 operations frequently define boolean flags or valueless query parameters with `allowEmptyValue: true` (e.g. `GET /export?format=csv&compress` or `GET /users?archived=`):
- In standard strict validation, query parameters with empty values trigger false `400 Bad Request: parameter cannot be empty` errors.
- Mock:ctl checks the parameter's `allowEmptyValue` specification:
  - If `allowEmptyValue: true`, accepts the query parameter as a valid empty string or true boolean flag.
  - If `allowEmptyValue: false` (default), rejects empty query values in `--strict` mode.

### 6.62 JSON Schema `contentMediaType` and `contentEncoding` Validation & Synthesis
In OpenAPI 3.1 and JSON Schema draft 2020-12, string properties can specify encoding and media constraints:
```yaml
avatar:
  type: string
  contentEncoding: base64
  contentMediaType: image/png
metadata:
  type: string
  contentMediaType: application/json
```
- **Strict Validation (`--strict`):**
  - If `contentEncoding: base64` is declared, verifies string decodes cleanly via `base64.StdEncoding.DecodeString`.
  - If `contentMediaType: application/json` is declared, verifies string parses as valid JSON (`json.Valid`).
  - Rejects invalid encodings with structured `422/400 Validation Error`.
- **Mock Generation:**
  - Synthesizes authentic base64 binary strings for `contentEncoding: base64` and JSON-stringified payloads for `contentMediaType: application/json`.

### 6.63 OWASP MIME-Sniffing Defense: Mandatory `X-Content-Type-Options: nosniff`
To adhere to OWASP security guidelines and prevent modern browsers from performing MIME-type sniffing on JSON, SVG, and binary mock responses:
- Mock:ctl automatically injects:
  ```http
  X-Content-Type-Options: nosniff
  ```
- Guarantees that browser clients and test webviews process payloads strictly according to the declared `Content-Type`.

### 6.64 RFC 6570 Multi-Parameter Path Segment Decomposition (`/files/{name}.{ext}`)
Real-world RESTful API designs frequently declare multiple variables inside a single URL path segment (e.g. `/files/{name}.{ext}` or `/coords/{lat},{lng}` or `/releases/v{version}`):
- Standard single-variable Chi path matchers treat the entire path segment as one string, failing to bind individual parameters.
- Mock:ctl compiles composite URI template segments into named regular expressions:
  - Example: `/files/{name}.{ext}` compiles to `^/files/(?P<name>[^./]+)\.(?P<ext>[^/]+)$`.
- Captures and maps all named sub-expressions into `r.Context()` URL parameters.
- Enables individual parameters to undergo schema type/format validation in `--strict` mode and matches in-memory records accurately.

### 6.65 OpenAPI 3.1 `prefixItems` Positional Tuple Validation in Strict Mode
In OpenAPI 3.1 (JSON Schema 2020-12), arrays representing fixed-length tuples declare positional element types using `prefixItems`:
```yaml
coordinates:
  type: array
  prefixItems:
    - { type: number, minimum: -90, maximum: 90 }  # latitude
    - { type: number, minimum: -180, maximum: 180 } # longitude
    - { type: string }                              # location name
```
- **Strict Mode (`--strict`):**
  - Validates that each element in the input array adheres to the schema declared at its corresponding index in `prefixItems`.
  - If a positional type or constraint is violated (e.g. index 0 is a string instead of number):
    - Rejects request with `422/400 Validation Error`:
      ```json
      {
        "success": false,
        "error": {
          "code": "TUPLE_VALIDATION_FAILED",
          "message": "Array element at index 0 violates positional prefixItems schema: expected number"
        }
      }
      ```
- In mock generation, synthesizes tuples containing values corresponding to each positional schema in `prefixItems`.

### 6.66 OpenAPI 3.1 `oneOf` Exact-Match Ambiguity Validation
In OpenAPI 3.0/3.1 specifications, operations frequently define polymorphic request bodies using `oneOf` without an explicit discriminator:
```yaml
oneOf:
  - $ref: '#/components/schemas/CreditCardPayment'
  - $ref: '#/components/schemas/BankTransferPayment'
```
- **Strict Mode (`--strict`):**
  - In accordance with JSON Schema specifications, an incoming payload must match **EXACTLY ONE** variant in the `oneOf` array.
  - If the payload matches multiple variants (ambiguity) or zero variants:
    - Rejects request with `422/400 Validation Error`:
      ```json
      {
        "success": false,
        "error": {
          "code": "ONEOF_AMBIGUOUS_MATCH",
          "message": "Payload is ambiguous: matches 2 variants in oneOf union (expected exactly 1)"
        }
      }
      ```
- Eliminates silent runtime bugs where client payloads unintentionally satisfy multiple schema definitions.

### 6.67 OWASP CWE-200 Defense: Sanitized `Server: Mockctl` Response Header
To adhere to OWASP Top 10 guidelines regarding sensitive information disclosure (CWE-200):
- Standard Go web servers and framework proxies can inadvertently reveal internal execution environments, compiler versions, and operating system platforms via default headers and stack dumps.
- Mock:ctl explicitly injects a minimal, non-disclosing server header on all HTTP responses:
  ```http
  Server: Mockctl
  ```
- Strips any host architecture details (`darwin/arm64`, `linux/amd64`), Go compiler tags, or local filesystem path disclosures, ensuring automated security scanners pass with zero informational findings.

### 6.68 IETF RFC 9264 RateLimit Response Headers on Simulated 429 Chaos
Modern API clients (such as Axios, Fetch, Go HTTP clients, and resilient SDKs) rely on standardized IETF rate limit headers rather than legacy vendor headers (`X-RateLimit-*`):
- When simulated 429 chaos is triggered (via `--chaos-rate`, per-request `?__status=429`, or `Prefer: code=429`), Mock:ctl automatically synthesizes and injects standard RFC 9264 headers:
  ```http
  HTTP/1.1 429 Too Many Requests
  Content-Type: application/json
  RateLimit-Limit: 100
  RateLimit-Remaining: 0
  RateLimit-Reset: 1
  Retry-After: 1
  ```
- Complies with IETF RFC 9264 specifications:
  - `RateLimit-Limit`: Maximum quota limit configured or simulated (default: 100).
  - `RateLimit-Remaining`: Zero remaining requests for the duration of the cooldown window.
  - `RateLimit-Reset`: Delta seconds until quota reset (aligned with `Retry-After: 1`).
- Ensures client retry policies and automated exponential backoff circuits behave accurately in headless automated tests.

### 6.69 Per-Request Custom Response Header Overrides (`Prefer: header=` / `?__header=`)
Developers often need to test how their frontend or microservice client handles specific server response headers (e.g., custom trace IDs, billing headers, or upstream caching flags) without restarting the mock server or updating the spec:
- Supports ad-hoc response header injection via RFC 7240 `Prefer` header or URL query parameter:
  - HTTP Header: `Prefer: header="X-Upstream-Trace: abc-123"` or multiple: `Prefer: header="X-Env: staging", header="X-Feature: beta"`
  - Query Parameter: `?__header=X-Upstream-Trace:abc-123`
- Evaluator strips quotes, splits on the first `:` separator, trims whitespace, and injects the header directly into the HTTP response.
- Works in tandem with global CLI `--header "Key: Val"` definitions; per-request overrides take precedence if key collisions occur.

### 6.70 OpenAPI 3.1 `if` / `then` / `else` Conditional Schema Validation
OpenAPI 3.1 fully adopts JSON Schema draft 2020-12, including conditional schema keywords `if`, `then`, and `else`:
- Example spec definition:
  ```yaml
  if:
    properties:
      country: { const: "US" }
  then:
    required: ["postalCode"]
  else:
    required: ["internationalRoutingCode"]
  ```
- In `--strict` validation mode:
  1. The validator evaluates the incoming JSON request body against the schema in `if`.
  2. If the payload matches `if`, it validates against `then`. If any assertion in `then` fails, the request is rejected with `422 Unprocessable Entity` (or `400 Bad Request` if configured), identifying the specific missing or invalid property.
  3. If the payload does not match `if`, and `else` is specified, it validates against `else`. If any assertion in `else` fails, it is rejected accordingly.
- Prevents invalid conditional payloads from mutating state or passing validation unnoticed in strict test environments.

### 6.71 RFC 6570 Matrix (`;id=123`) & Label (`.123`) Path Parameter Styles
OpenAPI parameter style specifications support RFC 6570 URI Templates, notably matrix parameters (`style: matrix`) and label parameters (`style: label`):
- **Matrix Parameters (`style: matrix`):**
  - Path definition: `/users/{id}` with `style: matrix, explode: false`
  - Incoming request URI: `/users;id=123` or composite `/users;color=red,green`
  - Mock:ctl router parses semicolon-delimited parameters within the path segment and maps them to the corresponding route variables.
- **Label Parameters (`style: label`):**
  - Path definition: `/users/{id}` with `style: label`
  - Incoming request URI: `/users.123`
  - Mock:ctl router recognizes dot-prefixed parameter values and maps them accurately into request context.
- Maintains full interoperability with enterprise clients, legacy XML/REST gateways, and standards-compliant OpenAPI 3.x generators.

### 6.72 Server-Sent Events (SSE / `text/event-stream`) Live Streaming Simulation (`http.Flusher`)
Modern web applications, real-time notification feeds, and AI chat interfaces (e.g., OpenAI / Gemini streaming completion endpoints) use Server-Sent Events (`text/event-stream`) to stream data incrementally to clients:
- **Detection:** When the matched response definition declares `content: text/event-stream` or the client requests `Accept: text/event-stream`:
  1. Mock:ctl sets mandatory SSE response headers:
     ```http
     HTTP/1.1 200 OK
     Content-Type: text/event-stream
     Cache-Control: no-cache
     Connection: keep-alive
     X-Accel-Buffering: no
     ```
  2. Asserts standard library `http.Flusher` capability on `http.ResponseWriter`:
     ```go
     flusher, ok := w.(http.Flusher)
     ```
  3. Iterates over mock array elements or chunked text tokens, writing structured frames:
     ```text
     data: {"chunk": 1, "delta": "Mock stream event 1"}

     data: {"chunk": 2, "delta": "Mock stream event 2"}

     data: [DONE]
     ```
  4. Flushes the buffer (`flusher.Flush()`) after each event frame with a configurable interval (default: 50ms per chunk).
- **Socket Disconnection Guard:** Streams in a loop observing `r.Context().Done()`: if the client disconnects or aborts the EventSource, goroutine streaming terminates immediately, preventing memory leaks.

### 6.73 OpenAPI 3.1 `unevaluatedProperties` & `unevaluatedItems` Dynamic Schema Validation
In OpenAPI 3.0, setting `additionalProperties: false` in polymorphic `allOf` schemas frequently caused false validation rejections because sibling schema properties were not recognized. OpenAPI 3.1 (JSON Schema draft 2020-12) solves this with `unevaluatedProperties` and `unevaluatedItems`:
- **Dynamic Property Tracking:**
  - In `--strict` mode, Mockctl tracks the set of properties validated across all composed branches (`allOf`, `oneOf`, `anyOf`, `if`/`then`).
  - If a schema specifies `unevaluatedProperties: false`:
    - Any payload property that was *not* evaluated by any sub-schema is flagged as an invalid undeclared attribute.
    - Rejects the request with RFC 9110 `422 Unprocessable Entity` (or `400 Bad Request`), detailing the exact unevaluated keys.
- **Dynamic Array Items (`unevaluatedItems: false`):**
  - When used with `prefixItems`, tracks tuple indices. Any item beyond the tuple length that is not evaluated by an `items` schema is rejected.
- Eliminates false validation failures on valid composed schemas while maintaining zero-trust strict payload boundaries.

### 6.74 OpenAPI 3.1 `patternProperties` Regex-Key Schema Validation & Synthesis
In dynamic dictionary schemas where map keys follow naming conventions (such as custom header metadata `^x-.*$`, language locales `^[a-z]{2}-[A-Z]{2}$`, or dates `^[0-9]{4}-[0-9]{2}-[0-9]{2}$`), OpenAPI 3.1 utilizes `patternProperties`:
- **Strict Validation Mode:**
  - Compiles all `patternProperties` regular expressions.
  - For each key in the incoming JSON request object, tests if the key matches any pattern regex.
  - If matched, validates the value strictly against the corresponding sub-schema constraints.
  - If a key matches no patterns and `additionalProperties: false` is set, rejects with `422/400 Validation Error`.
- **Dynamic Mock Synthesis:**
  - When generating mock responses for schemas defining `patternProperties`, the fake generator synthesizes conforming keys (e.g. `x-custom-attr: "value"` for `^x-.*$`), ensuring generated responses conform to client dictionary contracts.

### 6.75 Request-Aware Dynamic Field Echoing & Response Interpolation
When frontend and mobile developers test mutation forms (such as `POST /users` or `PUT /profiles`), returning generic static fake data causes UI confusion and complicates test assertions:
- **Dynamic Request Interpolation Engine:**
  - When synthesizing mock response bodies (in both static and stateful modes), Mockctl inspects the incoming request body fields, URL path parameters, and query flags.
  - Matches response schema property names against request keys:
    - If a matching key is found with compatible types, Mockctl echoes the client's submitted value into the mock response.
    - Fields not present in the request (such as auto-generated `id`, server timestamps `createdAt`, or default status `active`) are populated by schema defaults or synthetic fake generators.
- **Example:**
  - Request: `POST /users` with `{"name": "Akash", "email": "akash@example.com"}`
  - Mock Response: `201 Created` with `{"id": "usr_9981", "name": "Akash", "email": "akash@example.com", "status": "active", "createdAt": "2026-11-03T20:52:00Z"}`
- Yields natural, lifelike test responses that feel identical to a production backend.

### 6.76 Asynchronous OpenAPI Callback & Webhook Simulation (`callbacks` / `webhooks`)
Payment gateways (Stripe, Razorpay), cloud integrations (GitHub, Slack), and subscription webhooks operate asynchronously: a client submits a request, and seconds later the service dispatches an HTTP POST webhook to a callback URL:
- **OpenAPI `callbacks` Support:**
  - Mockctl inspects OpenAPI 3.0 `callbacks:` and OpenAPI 3.1 `webhooks:` on matched operations.
  - Identifies the target callback URL using runtime expression resolution:
    - Spec expression: `{$request.body#/callbackUrl}` (extracts callback URL from submitted request JSON).
    - Or fallback CLI flag: `--webhook-target http://localhost:3000/api/webhook` (or `MOCKCTL_WEBHOOK_TARGET`).
- **Asynchronous Background Goroutine Dispatch:**
  - After sending the initial HTTP response to the client (e.g. `202 Accepted` or `200 OK`), Mockctl spawns a detached background goroutine.
  - Waits for a brief simulated delay (default: 200ms).
  - Synthesizes the callback payload based on the spec-defined callback request schema.
  - Executes an HTTP POST request to the callback URL with a 5-second timeout.
  - Logs the webhook dispatch in terminal access logs: `⚡ [Webhook Callback] POST http://localhost:3000/webhook -> 200 OK (15ms)`.

### 6.77 Hybrid Reverse-Proxy Pass-Through for Unmatched Routes (`--proxy-fallback`)
Real-world API migrations and microservice adoptions are inherently incremental: a development team may mock 10 newly designed endpoints in OpenAPI while 50 existing endpoints run on a staging server (`https://staging-api.example.com`):
- **CLI Flag `--proxy-fallback <url>` (or `MOCKCTL_PROXY_FALLBACK`):**
  - Configures an upstream fallback gateway URL.
- **Execution Logic:**
  - When an incoming HTTP request matches a route defined in the OpenAPI spec, Mockctl intercepts and handles the request locally as a mock.
  - When an incoming HTTP request does *not* match any route in the spec:
    - Instead of returning `404 Route Not Found`, Mockctl transparently reverse-proxies the request to the upstream target URL via standard Go `httputil.NewSingleHostReverseProxy`.
    - Rewrites request host header and passes all query parameters, headers, and request body through to the upstream server.
    - Streams the upstream response directly back to the client.
    - Logs the proxy pass-through in access logs: `[PROXY -> staging-api] GET /legacy/catalog 200 OK (45ms)`.
- Turns Mock:ctl into a hybrid mock-and-proxy gateway, allowing seamless development across partially migrated APIs.

### 6.78 OpenAPI Parameter Serialization Styles: `pipeDelimited` & `spaceDelimited` (RFC 6570)
OpenAPI 3.0 and 3.1 parameter specifications define explicit serialization formats for query arrays (`style: pipeDelimited` and `style: spaceDelimited`):
- **Pipe-Delimited Arrays (`style: pipeDelimited`):**
  - Spec definition: Query parameter with `style: pipeDelimited, explode: false`.
  - Incoming request URI: `?roles=admin|editor|viewer`
  - Mock:ctl parses the vertical bar (`|`) delimiter and splits the query value into `[]string{"admin", "editor", "viewer"}`.
- **Space-Delimited Arrays (`style: spaceDelimited`):**
  - Spec definition: Query parameter with `style: spaceDelimited, explode: false`.
  - Incoming request URI: `?tags=urgent%20critical` or `?tags=urgent+critical`
  - Mock:ctl decodes URL spaces and splits the query parameter value by whitespace into `[]string{"urgent", "critical"}`.
- Ensures complete compatibility with automated client code generators (OpenAPI Generator, Orval, Swagger Codegen) that transmit array query parameters using non-comma delimiters.

### 6.79 Progressive Slow-Drip Latency Simulation (`Prefer: drip=N` / `?__drip=N`)
In mobile application testing, IoT firmware development, and web frontend resilience engineering, engineers must verify how clients respond to slow, throttled network connections (such as 2G networks, high-packet-delay cellular links, or progressive chunk streaming):
- Unlike total latency (`Prefer: wait=N`) which buffers the entire response and sends it all at once, progressive slow-drip breaks the serialized payload into small byte chunks (e.g. 64-byte chunks or lines) and streams them progressively:
  - Header override: `Prefer: drip=50` (wait 50ms between chunks)
  - Query parameter override: `?__drip=50`
- **Streaming Implementation:**
  - Uses standard library `http.Flusher` to flush each chunk immediately across the TCP socket.
  - Monitors `r.Context().Done()` during inter-chunk sleep intervals; if the client closes the connection or aborts the request, streaming stops immediately, preventing lingering goroutine leaks.
- Allows developers to visually test frontend animated progress loaders, streaming JSON parser implementations, and request timeout resilience.

### 6.80 Per-Request Dynamic Response Cookie Injection (`Prefer: cookie=` / `?__cookie=`)
Frontend web applications with cookie-based session authentication, HttpOnly JWT cookies, and CSRF token defenses require the mock server to return specific `Set-Cookie` response headers during login or verification flows:
- Supports ad-hoc cookie injection via RFC 7240 `Prefer` header or URL query parameter:
  - Header: `Prefer: cookie="session_token=mock_jwt_123; Path=/; HttpOnly; SameSite=Lax"`
  - Query Parameter: `?__cookie=session_token:mock_jwt_123`
- Evaluator parses the cookie string, validates cookie name and attributes, and adds a RFC 6265 compliant `Set-Cookie` header to the HTTP response.
- Multiple cookies can be set by repeating directives (e.g. `Prefer: cookie="sid=123", cookie="theme=dark"`).

### 6.81 OpenAPI 3.1 `propertyNames` Pattern & Key Length Validation in Strict Mode
In OpenAPI 3.1 / JSON Schema draft 2020-12, dictionary objects can enforce schema constraints on their keys/property names using the `propertyNames` keyword:
- Example spec definition:
  ```yaml
  type: object
  propertyNames:
    pattern: "^[a-zA-Z0-9_-]+$"
    minLength: 3
    maxLength: 32
  ```
- **Strict Validation Mode:**
  - Evaluates every key in incoming JSON object payloads against the `propertyNames` schema constraints.
  - If any key fails pattern regex, minLength, or maxLength, Mockctl rejects the request with RFC 9110 `422 Unprocessable Entity` (or `400 Bad Request`), detailing the specific invalid property name.
- Guarantees strict dictionary key compliance for multi-tenant metadata APIs, localized string catalogs, and dynamic attribute stores.

### 6.82 Static Assets & Public Directory File Serving (`--static-dir`)
Frontend mock environments frequently need to serve mock user avatars, dummy PDF invoices, SVG logos, or a SPA `dist/` directory alongside the mock REST API without running a separate web server:
- **CLI Flag `--static-dir <path>` (or `MOCKCTL_STATIC_DIR`):**
  - Mounts a standard Go `http.FileServer` serving files from the local directory.
- **Routing Precedence:**
  1. OpenAPI mock routes and management endpoints (`/__mockctl/*`) always take precedence.
  2. If an incoming request does not match an OpenAPI endpoint, Mockctl checks if the requested path corresponds to a valid static file on disk within `<path>`:
     - If found, serves the file with accurate MIME types (`image/png`, `application/pdf`, etc.) and HTTP `Last-Modified` headers.
     - Protects against path traversal using `filepath.Clean` and directory containment checks.
  3. If no static file exists, falls back to `--proxy-fallback` (if set) or returns `404 Route Not Found`.
- Enables full-stack local prototyping with a single lightweight command.

### 6.83 Multi-Tenant Parallel Test Session Isolation (`X-Mockctl-Session`)
Modern CI/CD pipelines run integration tests concurrently across multiple parallel worker threads (e.g., `playwright test --workers=8` or `cypress run --parallel`). If all workers communicate with a shared global mock database, state mutations and resets cause race conditions and flaky test failures:
- **Session Partitioning:**
  - Clients provide a session identifier via HTTP header `X-Mockctl-Session: <sessionId>` or query parameter `?__session=<sessionId>`.
  - When present, Mockctl routes state queries and mutations to an isolated in-memory session partition:
    ```go
    store := server.GetSessionStore(r.Header.Get("X-Mockctl-Session"))
    ```
  - Each worker thread maintains its own independent collection records, foreign key relationships, and request journals.
- **Session-Scoped State Resets:**
  - Calling `POST /__mockctl/reset` with `X-Mockctl-Session: worker-1` clears only Worker 1's state, leaving all other parallel worker sessions completely untouched.
- Eliminates the need to spawn dozens of separate server processes on different ports during parallel test execution.

### 6.84 Distributed Tracing & W3C Traceparent Header Propagation
Modern frontend applications and microservice frameworks integrate APM monitoring (OpenTelemetry, Datadog RUM, Sentry, AWS X-Ray) that attach distributed tracing headers to outbound HTTP requests:
- **Supported Tracing Headers:**
  - W3C Trace Context: `traceparent` and `tracestate`
  - Correlation Identifiers: `X-Correlation-ID`, `X-Request-ID`, `X-Trace-ID`
- **Transparent Response Propagation:**
  - When Mock:ctl receives any of these tracing headers in an incoming client request, it automatically echoes them into the outgoing HTTP response headers.
  - Logs the active trace ID in structured JSON access logs (`trace_id` field).
  - Preserves end-to-end trace correlation in frontend developer consoles and centralized telemetry collectors without broken trace graphs.

### 6.85 W3C HAR 1.2 Export from Request Journal (`GET /__mockctl/requests?format=har`)
While the native JSON request journal format provides programmatic assertions for test scripts, engineers investigating test failures need standard HTTP archive visualizations:
- Calling `GET /__mockctl/requests?format=har` formats the in-memory circular request buffer according to the official W3C HTTP Archive (HAR 1.2) specification.
- Generates valid HAR JSON containing `creator`, `pages`, and `entries` (including request/response headers, cookies, query strings, body text, status codes, and sub-millisecond timings).
- Allows developers and QA engineers to save the output directly as `.har` and inspect it visually in Chrome DevTools Network panel, Postman, Insomnia, or Charles Proxy.

### 6.86 OpenAPI 3.1 Multi-Type Union Schemas (`type: ["string", "integer"]`)
OpenAPI 3.1 adopts full JSON Schema 2020-12 dialect compatibility, permitting schema properties to specify an array of valid primitive types:
- Example spec definition:
  ```yaml
  properties:
    id:
      type: ["string", "integer"]
  ```
- **Strict Validation Mode:**
  - The validator checks incoming JSON values against the allowed type list. If the value matches any declared type in the list (e.g. numeric `123` or string `"usr_123"`), validation passes.
  - If the submitted value does not match any allowed type in the array, it is rejected with RFC 9110 `422 Unprocessable Entity`.
- **Mock Generation:**
  - The fake data generator deterministically picks the first non-null type in the list (or utilizes the PRNG seed) to synthesize valid conforming mock payloads.

### 6.87 OpenAPI 3.1 `not` Logical Schema Constraint Validation
JSON Schema draft 2020-12 defines the `not` keyword to declare forbidden properties, values, or schema structures:
- Example spec definition:
  ```yaml
  not:
    properties:
      role:
        const: "superadmin"
  ```
- In `--strict` mode:
  - Mockctl evaluates incoming request payloads against the schema defined inside `not`.
  - If the payload successfully validates against the forbidden sub-schema, Mockctl rejects the request with RFC 9110 `422 Unprocessable Entity` ("Payload matches forbidden 'not' schema assertion").
- Prevents prohibited role escalation or invalid field combinations from succeeding during strict API contract testing.

### 6.88 RFC 8594 `Sunset` HTTP Response Header (`x-sunset`)
When microservice APIs deprecate endpoints, clients need an explicit sunset timeline to plan deprecation migrations:
- RFC 8594 formalizes the `Sunset: <HTTP-date>` response header alongside `Deprecation: @true`.
- **Automatic Header Injection:**
  - When an OpenAPI operation defines `deprecated: true` and includes vendor extension `x-sunset: "2026-12-31T23:59:59Z"` (or ISO 8601 date):
  - Mockctl formats the timestamp into strict RFC 1123 HTTP-date notation:
    ```http
    Deprecation: @true
    Sunset: Thu, 31 Dec 2026 23:59:59 GMT
    ```
- Allows client-side automated deprecation monitors and SDK sunset warnings to be verified in test environments.

### 6.89 Per-Request Asynchronous Webhook Event Selector (`Prefer: callback=`)
OpenAPI specifications for asynchronous event providers (e.g. Stripe, Razorpay, GitHub) define multiple lifecycle callback events under the same operation (such as `payment_succeeded`, `payment_failed`, and `charge_refunded`):
- To test specific error paths and webhook receivers without changing the server configuration:
  - Header: `Prefer: callback=payment_failed`
  - Query parameter: `?__callback=payment_failed`
- **Dispatch Engine:**
  - Mockctl looks up the named event in the operation's `callbacks:` map.
  - Synthesizes the exact payload matching that specific callback event schema.
  - Dispatches the HTTP POST request to the callback URL in a background goroutine, logging the event dispatch in terminal logs: `⚡ [Webhook Callback: payment_failed] POST http://localhost:3000/webhook -> 200 OK`.

### 6.90 Example Selection Diagnostics & Strict Warning Header (`X-Mockctl-Warning`)
When developers request a specific mock response example via `Prefer: example=<name>` or `?__example=<name>`, typos can lead to silent fallbacks that invalidate testing assumptions:
- **Strict Mode (`--strict`):**
  - If the requested example name does not exist on the operation's responses, Mockctl rejects the request with `400 Bad Request`, detailing the missing example and listing all available example names in the spec.
- **Standard Mode:**
  - Falls back to the default example, but explicitly injects an observability warning header:
    ```http
    X-Mockctl-Warning: Example 'premimUser' not found on operation; fell back to 'default'. Available: [default, standardUser, premiumUser]
    ```
- Eliminates silent test misconfigurations and alerts developers immediately when an example identifier is mistyped.

### 6.91 Dynamic Mock Response Template Macros (`{{$uuid}}`, `{{$isoTimestamp}}`, `{{$randomInt}}`)
Static mock examples often result in repetitive, stale data across multiple client requests, breaking UI tests that require unique transaction IDs or fresh timestamps. Mockctl incorporates dynamic template interpolation:
- **Available Macros:**
  - `{{$uuid}}`: Injects a freshly generated, deterministic RFC 4122 v4 UUID (seeded by PRNG seed).
  - `{{$isoTimestamp}}`: Injects the current RFC 3339 UTC timestamp (e.g. `2026-11-05T01:45:00Z`).
  - `{{$timestamp}}`: Injects the current Unix epoch timestamp in seconds (integer string).
  - `{{$randomInt}}`: Injects a random integer between 1 and 1000.
  - `{{$request.body.<path>}}`: Injects matching value from the JSON request body (e.g. `{{$request.body.name}}`).
  - `{{$request.query.<param>}}`: Injects matching value from the query string (e.g. `{{$request.query.filter}}`).
  - `{{$request.path.<param>}}`: Injects matching value from the path parameters (e.g. `{{$request.path.userId}}`).
  - `{{$request.header.<header>}}`: Injects matching value from incoming HTTP request headers (e.g. `{{$request.header.X-Correlation-ID}}`).
- **Processing Scope:**
  - Evaluated on all string values in static examples and generated fake payloads before response serialization.
  - Recursively traverses JSON objects and arrays to replace macro patterns.

### 6.92 Standardized Network Throttling Presets (`--throttle slow-3g | fast-3g | lte | offline`)
Mobile and web frontend developers frequently test application resilience under varying real-world network conditions. Rather than manually configuring arbitrary millisecond delays and jitter bounds, Mockctl provides standardized industry presets matching Chrome DevTools:
- **Supported Presets:**
  - `slow-3g`: 2000ms latency, ±200ms jitter.
  - `fast-3g`: 560ms latency, ±50ms jitter.
  - `lte`: 50ms latency, ±10ms jitter.
  - `offline`: Immediate TCP socket hijacking and disconnection (`conn.Close()`), simulating zero connectivity without waiting for HTTP headers.
- **CLI & Header Configuration:**
  - Global flag: `--throttle <preset>` (or `MOCKCTL_THROTTLE=<preset>`).
  - Per-request override: `Prefer: throttle=<preset>` or `?__throttle=<preset>`.
  - Override precedence: Per-request query param > Per-request `Prefer` header > CLI `--throttle` > CLI `--delay` / `--jitter`.

### 6.93 OpenAPI 3.1 `contains`, `minContains`, and `maxContains` Array Schema Validation
OpenAPI 3.1 (aligning with JSON Schema 2020-12) permits defining criteria for items that must exist within an array:
- **Semantics:**
  - `contains: <schema>`: The array must contain at least one element that validates against the subschema.
  - `minContains: N`: The array must contain at least `N` elements matching the subschema (defaults to 1 if `contains` is specified).
  - `maxContains: M`: The array must contain at most `M` elements matching the subschema.
- **Strict Mode Enforcement (`--strict`):**
  - Evaluates request payloads containing arrays against the `contains` subschema.
  - If matching count < `minContains` or matching count > `maxContains`, rejects request with `422 Unprocessable Entity` (or `400 Bad Request`), detailing the expected count vs actual matching elements.
- **Mock Generation:**
  - When generating synthetic mock arrays, Mockctl ensures the synthesized array includes the required number of items satisfying the `contains` schema constraint.

### 6.94 OpenAPI Parameter Serialization Style: `style: deepObject` (RFC 6570)
OpenAPI allows complex object query parameters to be serialized using the `deepObject` style, standard in PHP, Express.js (`qs` library), and Go web frameworks:
- **Format:**
  - Object parameter `filter` with properties `user: { name: "alice", role: "admin" }` is serialized as:
    `?filter[user][name]=alice&filter[user][role]=admin`
  - Array properties within objects: `?filter[tags][]=go&filter[tags][]=api`
- **Parsing & Coercion:**
  - Mockctl parses nested bracket syntax into hierarchical Go `map[string]any` representations.
  - Validates nested leaf keys and values against the parameter's OpenAPI object schema in `--strict` mode.
  - Supports deep object queries seamlessly within state store filtering and slicing.

### 6.95 Fintech Idempotency Cache TTL & Circular Eviction Guard (`Idempotency-Key`)
To prevent unbounded memory consumption and stale transaction replays in high-throughput automated test environments:
- **Sliding Expiration (TTL):**
  - Cached idempotency responses (`Idempotency-Key` or `X-Idempotency-Key`) expire after a 1-hour sliding TTL window.
  - Requests received with an expired idempotency key are treated as fresh transactions, re-executing stateful logic and refreshing the stored snapshot.
- **Circular Memory Eviction:**
  - MemoryStateStore maintains a thread-safe circular ring buffer capped at 10,000 active idempotency keys per session.
  - When capacity is reached, the oldest key is evicted (FIFO) to strictly bound memory footprint.
- **Response Headers:**
  - Replayed responses continue to inject `X-Mockctl-Idempotent-Replay: true` alongside the original stored response headers and body.

### 6.96 Property-Level OpenAPI Deprecation Warning Headers (`X-Mockctl-Deprecated-Properties`)
While RFC 8594 (`Deprecation: @true`) handles operation-level and parameter-level deprecations, OpenAPI schemas frequently deprecate individual fields within request/response bodies:
- **Detection in Request Payloads:**
  - When a client sends a request payload containing properties marked with `deprecated: true` in the OpenAPI schema:
  - Mockctl detects the deprecated fields and injects a warning header in the response:
    ```http
    X-Mockctl-Deprecated-Properties: old_auth_token, legacy_id
    ```
  - Operation continues successfully (non-blocking warning) to alert client developers during migrations.
- **Terminal Diagnostics:**
  - In verbose mode (`-v`), Mockctl highlights deprecated field usage in stdout:
    `⚠️ [Deprecated Fields] Request to POST /api/v1/checkout uses deprecated schema properties: [legacy_id]`

### 6.97 Per-Request Dynamic Response Body & Fixture File Injection (`Prefer: body=` / `?__body=` and `Prefer: file=` / `?__file=`)
In automated integration testing (Cypress, Playwright, Jest, PyTest), tests frequently need to assert how client applications react to highly specific business payloads (e.g. edge-case failure codes, non-standard envelopes, or custom mock data) without manually modifying the source OpenAPI spec YAML:
- **Raw JSON Body Injection (`Prefer: body=<json>` / `?__body=<urlencoded_json>`):**
  - Completely overrides the serialized mock response payload for that individual HTTP transaction.
  - Automatically serializes with `Content-Type: application/json; charset=utf-8` and calculates accurate `Content-Length`.
  - Can be combined with `Prefer: code=XXX` (e.g. `Prefer: code=400, body={"error":"card_declined"}`).
- **Disk Fixture File Stream (`Prefer: file=<relative_path>` / `?__file=<relative_path>`):**
  - Resolves file path relative to the spec file directory (with strict path traversal guard).
  - Streams the file's raw content directly to the client, auto-detecting MIME types (e.g. `application/pdf`, `image/png`, `text/csv`) if not explicitly specified.
- **Precedence Order:** `Prefer: body` / `?__body` > `Prefer: file` / `?__file` > `Prefer: example` > `externalValue` > Spec Examples > Generator.

### 6.98 OpenAPI 3.0/3.1 `externalValue` URI Example File Resolution
The OpenAPI 3.0 and 3.1 specifications define `externalValue` on `ExampleObject` as an alternative to inlined `value`, pointing to a URI holding literal example content:
- **Format:**
  ```yaml
  responses:
    '200':
      description: Sample invoice PDF
      content:
        application/pdf:
          examples:
            sampleInvoice:
              externalValue: './fixtures/invoice.pdf'
  ```
- **Execution & Security Guard:**
  - Mockctl evaluates relative `externalValue` paths anchored to the root spec file directory (`filepath.Dir(canonicalSpecPath)`).
  - Enforces `filepath.Clean` and verifies the target path does not escape the workspace root.
  - Streams the file content directly with the declared media type without requiring base64 encoding inside the YAML spec.

### 6.99 OpenAPI Standard String `format` Schema Validation in Strict Mode
In `--strict` mode, Mockctl enforces semantic format compliance beyond primitive types (`string`, `integer`) and regex patterns:
- **Supported Standard Formats:**
  - `email`: RFC 5322 address syntax (checked via `mail.ParseAddress`).
  - `uuid`: RFC 4122 UUID v1-v5 format (`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-5][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`).
  - `uri` / `url`: RFC 3986 absolute URI validation (checked via `url.ParseRequestURI`).
  - `ipv4`: Dotted-quad IPv4 address (checked via `net.ParseIP` and 4-byte check).
  - `ipv6`: Valid IPv6 address (checked via `net.ParseIP` and 16-byte check).
  - `hostname`: RFC 1123 DNS hostname syntax.
  - `date-time`: RFC 3339 / ISO 8601 UTC timestamp format (checked via `time.RFC3339`).
  - `date`: Full-date notation `YYYY-MM-DD` (checked via `time.DateOnly`).
  - `time`: Full-time notation `HH:MM:SS` (checked via `time.TimeOnly`).
  - `byte`: Standard RFC 4648 Base64 character string (checked via `base64.StdEncoding.DecodeString`).
- **Validation Failure:** Rejects malformed string inputs with RFC 9110 `422 Unprocessable Entity` (or `400 Bad Request`), detailing the invalid format and field name.

### 6.100 OpenAPI Query Parameter `allowReserved: true` Decoding (RFC 3986)
RFC 3986 defines URI reserved characters (`:/?#[]@!$&'()*+,;=`) which normally require percent-encoding (`%2F`, `%3A`) inside query parameters:
- When an OpenAPI operation parameter defines `in: query` with `allowReserved: true`:
  - Indicates that the parameter value is allowed to contain reserved characters unencoded (e.g. `?target=https://api.example.com/v1` or `?query=tag:news+status:published`).
  - Mockctl skips standard aggressive URL percent-decoding on these parameter tokens, preserving the raw delimiter characters for schema validation and mock processing.

### 6.101 OpenAPI 3.1 `dependentSchemas` Conditional Validation in Strict Mode
While `dependentRequired` checks only for the existence of companion properties, OpenAPI 3.1 and JSON Schema 2020-12 specify `dependentSchemas` to enforce full sub-schema validation conditionally:
- **Format:**
  ```yaml
  dependentSchemas:
    creditCard:
      properties:
        billingZip: { type: string, pattern: '^[0-9]{5}$' }
        cvv: { type: string, minLength: 3, maxLength: 4 }
      required: [billingZip, cvv]
  ```
- **Execution in `--strict` Mode:**
  - When the triggering property (`creditCard`) is present in the request object, Mockctl extracts and validates the object against the mapped sub-schema.
  - If any dependent constraint or required field fails, Mockctl rejects the request with RFC 9110 `422 Unprocessable Entity` ("Dependent schema validation failed for property 'creditCard'").

### 6.102 `application/x-www-form-urlencoded` Schema Validation & Coercion in Strict Mode
OAuth2 authorization servers (`/oauth/token`), webhook callbacks, and HTML forms submit data using the `application/x-www-form-urlencoded` MIME type:
- **Parsing & Type Coercion:**
  - Mockctl decodes URL-encoded request bodies using `url.ParseQuery`.
  - Coerces string values into target OpenAPI schema types (e.g. `"42"` to integer, `"true"` to boolean, repeated keys to arrays).
- **Strict Schema Enforcement (`--strict`):**
  - Validates coerced payload against declared `requestBody.content['application/x-www-form-urlencoded'].schema`.
  - Enforces `required` fields, `enum` sets (e.g. `grant_type: authorization_code`), and string constraints.
  - Returns `422 Unprocessable Entity` with field-level issues if validation fails.

### 6.103 Automatic `Content-Disposition` Header Synthesis for Binary & File Downloads (RFC 6266)
When testing client file downloads (invoices, exports, avatars, binary archives):
- **Automatic Synthesis:**
  - If an endpoint produces binary media types (`application/pdf`, `text/csv`, `application/zip`, `application/octet-stream`, `image/*`) or schema specifies `format: binary`:
  - Mockctl automatically synthesizes the RFC 6266 header:
    ```http
    Content-Disposition: attachment; filename="<resource_name>.<ext>"
    ```
    (e.g. `GET /api/v1/invoices/10/pdf` -> `Content-Disposition: attachment; filename="invoice-10.pdf"`).
- **Inline View Override:**
  - If client requests `Prefer: disposition=inline` or `?__disposition=inline`, Mockctl sets `Content-Disposition: inline`.
  - Ensures Cypress, Playwright, and browser download triggers execute realistically in automated test suites.

### 6.104 OpenAPI 3.0/3.1 `links` to RFC 8288 `Link` Header Translation (HATEOAS Navigation)
OpenAPI defines `links:` on operation responses to describe dynamic traversals to other operations based on runtime values:
- **Specification Mapping:**
  ```yaml
  responses:
    '201':
      links:
        GetUserById:
          operationId: getUserById
          parameters:
            userId: '$response.body#/id'
  ```
- **Dynamic Header Injection:**
  - When an operation succeeds, Mockctl evaluates the JSON pointer expression (`$response.body#/id`) against the active response payload.
  - Formulates the target route path and injects standard RFC 8288 headers:
    ```http
    Link: </api/v1/users/usr_9981>; rel="getUserById"
    ```
  - Enables hypermedia API clients and automated crawler tests to navigate REST relationships dynamically.

### 6.105 OpenAPI XML Element & Attribute Serialization (`application/xml`, `text/xml`)
In banking, healthcare, and enterprise microservices, endpoints frequently serve XML payloads:
- **OpenAPI `xml:` Object Metadata Support:**
  - `xml.name`: Renames the XML tag (e.g. schema property `id` serializes as `<identifier>`).
  - `xml.attribute: true`: Serializes the property as an XML element attribute (`<user id="123">`) rather than a child element.
  - `xml.wrapped: true`: Wraps collection array items in an outer wrapper container element.
  - `xml.namespace` & `xml.prefix`: Injects declared XML namespace declarations (`xmlns:pks="..."`).
- **Negotiation:** When incoming request has `Accept: application/xml` or `text/xml`, Mockctl serializes the generated mock data or example using standard Go `encoding/xml` with strict XML entity encoding, ensuring safe, valid XML documents.

### 6.106 HTTP 3xx Redirection Semantics & Dynamic `Location` Header Injection (`301`, `302`, `303`, `307`, `308`)
OAuth 2.0 authorization flows (`/oauth/authorize`), SSO redirects, payment gateway callbacks (`POST /checkout` -> `303 See Other`), and URL shorteners rely on HTTP 3xx redirection status codes:
- **Redirection Headers & Payloads:**
  - When an operation defines a 3xx response (or client passes `Prefer: code=302` / `Prefer: code=307`):
  - Mockctl automatically resolves and sets the standard RFC 9110 `Location: <url>` header using the following precedence:
    1. Per-request override: `Prefer: location="https://example.com/callback"` or `?__location=...`
    2. Operation response `headers.Location` example or default value
    3. Root spec server base path or default fallback (`/`)
  - For `304 Not Modified`, response body is omitted per RFC 9110 Section 15.4.5.
  - For `301`, `302`, `303`, `307`, and `308`, Mockctl emits a minimal HTML/JSON redirect payload containing the target URL, allowing automated test runners (Cypress, Playwright, curl `-L`, Axios) to follow redirects smoothly.

### 6.107 OpenAPI Polymorphic `discriminator` Implicit Schema Name Resolution
The OpenAPI 3.0 and 3.1 specifications state that when an operation schema defines a `discriminator` without an explicit `mapping:` block:
- **Implicit Mapping Semantics:**
  - The discriminator property value implicitly maps directly to the schema name (e.g. property `petType: "Dog"` maps to schema definition `#/components/schemas/Dog`).
- **Validation & Mock Resolution:**
  - In `--strict` mode, Mockctl checks if the payload discriminator value matches any declared component schema name in the spec.
  - If a matching schema exists, validates the payload against that schema variant.
  - During mock response generation, synthesizes the discriminator property populated with the target schema model name.

### 6.108 HTTP/1.1 `Keep-Alive` Header Synthesis & `Connection: close` Handling
To prevent socket starvation and optimize connection pooling across high-volume automated testing frameworks:
- **Keep-Alive Optimization:**
  - For standard HTTP/1.1 persistent connections, Mockctl sets:
    ```http
    Connection: keep-alive
    Keep-Alive: timeout=60, max=1000
    ```
  - Enables client connection pools (Go `http.Transport`, Python `requests.Session`, Node `undici`) to reuse open sockets without encountering premature `ECONNRESET` or idle timeout disconnects.
- **Explicit Connection Teardown:**
  - When incoming requests include `Connection: close`, Mockctl sets `Connection: close` in the response header and closes the TCP connection cleanly after transmitting the response.

### 6.109 Stateful Collection Bulk Upsert Semantics (`PUT /resource` with Array Body)
In addition to bulk `POST` (insertion), batch `DELETE`, and batch `PATCH`, RESTful APIs frequently support bulk upsert via `PUT /resource` containing a JSON array (`[...]`):
- **Upsert Execution:**
  - When a client sends `PUT /resource` with a root JSON array:
  - Mockctl acquires a write lock on the in-memory collection.
  - Iterates through each submitted item:
    - If the item's primary key (`id` or custom PK) exists in the state store, the existing entity is completely replaced (updated).
    - If the item's primary key does NOT exist, a new record is created with that ID.
    - If an item lacks an ID, a deterministic UUID or numeric ID is generated.
  - Automatically updates `updatedAt` timestamps on replaced records and sets `createdAt` on newly inserted items.
  - Returns `200 OK` with the array of upserted entities.

### 6.110 CI/CD Self-Terminating Execution Guard (`--max-duration <duration>`)
In automated CI/CD pipelines (GitHub Actions, GitLab CI, Jenkins):
- When running headless servers in the background (e.g. `mockctl serve openapi.yaml &`), crashed test runners or hung scripts can leave the mock server running indefinitely, consuming runner capacity.
- **Flag `--max-duration <duration>` (or `MOCKCTL_MAX_DURATION=<duration>`):**
  - Accepts standard Go duration strings (e.g. `10m`, `300s`, `1h`).
  - Sets an internal timer on startup: when elapsed, Mockctl initiates a graceful shutdown (`server.Shutdown`), closes listeners, deletes any `--port-file`, and exits with code 0.

### 6.111 OpenAPI Spec Contract Coverage Tracking (`/__mockctl/coverage`, `--coverage-file`, `--min-coverage`)
In automated API integration and end-to-end testing (Cypress, Playwright, Vitest, Go test suites), developers need visibility into whether their test suites actually exercise the full OpenAPI specification or leave endpoints untested:
- **In-Memory Operation Accounting:**
  - Mockctl compiles a complete set of defined operations (`operationId` or `METHOD path`) during spec parsing.
  - Maintains a thread-safe `CoverageTracker`: every time a request matches an OpenAPI operation, increments that operation's invocation counter.
- **Telemetry Inspection API (`GET /__mockctl/coverage`):**
  - Returns a detailed JSON report:
    ```json
    {
      "totalOperations": 24,
      "coveredOperations": 20,
      "coveragePercentage": 83.33,
      "covered": ["getUserById", "listUsers", "createUser"],
      "uncovered": ["deleteUser", "exportUserData", "purgeCache", "restoreBackup"]
    }
    ```
- **CLI Artifact & Gate Flags:**
  - `--coverage-file <path>`: On server shutdown, writes the full `CoverageReport` JSON to disk.
  - `--min-coverage <percentage>` (e.g. `--min-coverage 80.0`): On shutdown, evaluates whether `coveragePercentage >= minCoverage`. If not met, logs an error (`❌ Spec contract coverage below required threshold`) and terminates with exit code 1 to fail CI/CD build pipelines.

### 6.112 HTTP Method Tunneling (`X-HTTP-Method-Override`, `X-Method-Override`, `?_method=`)
In enterprise networks, legacy client applications, HTML forms, and restrictive corporate proxies/firewalls, non-standard HTTP methods like `PUT`, `PATCH`, and `DELETE` are frequently blocked or unsupported:
- **Tunneling Precedence & Rewrite:**
  - When an incoming `POST` request is received, Mockctl inspects headers and query parameters in order:
    1. Header `X-HTTP-Method-Override` (standard REST convention)
    2. Header `X-Method-Override` (Google / Microsoft convention)
    3. URL query parameter `?_method=` (HTML form submission convention)
  - If a valid override method is supplied (`PUT`, `PATCH`, `DELETE`, or `GET`), Mockctl securely rewrites `r.Method` before entering Chi route matching and schema validation.
- **Defensive Method Whitelist:**
  - Overrides are strictly restricted to standard idempotent and mutating methods. Attempting to tunnel into `TRACE` or `CONNECT` is rejected with `405 Method Not Allowed`.

### 6.113 Stateful Reset-on-Reload Flag (`--reset-on-reload`)
During iterative local development with `--watch` enabled:
- **Default Watch Behavior:** Mockctl hot-swaps routing tables and schema definitions while preserving the current in-memory database state so developers do not lose active test data during cosmetic edits.
- **`--reset-on-reload` Flag (`MOCKCTL_RESET_ON_RELOAD=true`):**
  - When enabled, whenever the spec file or a child schema is modified on disk, Mockctl not only updates the routing registry but also automatically flushes `MemoryStateStore` and re-seeds it from the baseline seed fixtures (`--seed-file`, spec examples, or empty).
  - Eliminates stale data conflicts and orphaned foreign key references when data structures or relational schemas change during development.

### 6.114 OpenAPI 3.1 JSON Schema `$anchor` and `$defs` Scoped Resolution
OpenAPI 3.1 adopts the JSON Schema 2020-12 specification, which introduces `$defs` for reusable definitions and `$anchor: "name"` for non-path based fragment referencing:
- **Anchor Indexing:**
  - During spec and schema ingestion, `serve_loader.go` indexes schemas declaring `$anchor: "UserAnchor"` within their local `$defs` or sub-schema dictionaries.
- **Reference Resolution:**
  - When a property references `$ref: "#UserAnchor"` instead of a standard JSON pointer path (`$ref: "#/$defs/User"`), Mockctl resolves the reference via the anchor index.
  - Supports nested and chained anchor references while enforcing the depth recursion limit (depth <= 10) to guard against circular anchor loops.

### 6.115 Mid-Stream Partial Response Truncation Fault Injection (`Prefer: error=truncate` / `?__error=truncate`)
In microservice architectures and cloud environments, real network failures frequently involve mid-stream connection drops (e.g. Kubernetes pod eviction, reverse proxy timeout cutoff, client TCP half-close) rather than clean HTTP 5xx responses or instant socket resets:
- **Fault Injection Mechanism:**
  - When a request specifies `Prefer: error=truncate` or `?__error=truncate`:
    1. Mockctl writes valid HTTP 200 OK status line and headers (e.g. `Transfer-Encoding: chunked` or full `Content-Length: 1024`).
    2. Writes a partial initial slice of body bytes (e.g. the first 20–50 bytes of JSON).
    3. Flushes the buffer to the client via `http.Flusher`.
    4. Immediately hijacks the raw TCP connection using `http.Hijacker` and calls `conn.Close()` without transmitting the remaining payload, trailing chunk terminator, or TCP FIN packet.
  - Allows frontend and mobile clients to rigorously test their partial payload handling, JSON streaming error recovery, and automatic chunk retry logic.

### 6.116 Case-Insensitive Query Parameter Matching (`--case-insensitive-query`)
Cross-language development often leads to query parameter naming discrepancies between frontend apps and backend contracts (.NET PascalCase `?UserId=1`, Java/Spring camelCase `?userId=1`, Python snake_case `?user_id=1`):
- **CLI Flag:** `--case-insensitive-query` (or `MOCKCTL_CASE_INSENSITIVE_QUERY=true`).
- **Matching Behavior:**
  - When enabled, incoming query parameter keys are matched against declared OpenAPI parameter schemas using case-insensitive folding (`strings.EqualFold`).
  - For example, if the spec declares query parameter `userId`, incoming requests with `?UserId=10` or `?USERID=10` are accurately bound to `userId` for schema validation, parameter constraints, and stateful collection filtering.
  - If multiple declared parameters differ only by case, Mockctl prefers exact case match first before applying case-insensitive fallback.

### 6.117 Per-Request Deterministic Seed Override (`Prefer: seed=N`, `?__seed=N`, `X-Mockctl-Seed: N`)
In parallelized automated test execution (e.g. Playwright or Jest running with 8 workers against a shared mock server):
- **Problem:** If multiple tests need reproducible fake data but require distinct data states, restarting the server or mutating global `--seed` creates race conditions between concurrent workers.
- **Per-Request Seed Isolation:**
  - Mockctl allows test workers to specify a per-request seed override via:
    1. Header: `Prefer: seed=123`
    2. URL query parameter: `?__seed=123`
    3. Custom header: `X-Mockctl-Seed: 123`
  - When present, Mockctl instantiates an isolated, request-scoped PRNG generator seeded specifically with the provided integer `N`.
  - Guarantees 100% deterministic synthetic mock data generation for that request without altering the global server seed or affecting concurrent test executions.

### 6.118 OpenAPI Callback Dynamic URL Runtime Expression Resolution (`{$request.body#/callbackUrl}`)
In modern event-driven architectures, clients register dynamic webhook endpoints with APIs during runtime (e.g. Stripe webhook callbacks, payment confirmations, OAuth handshakes):
- **Runtime Expression Evaluation:**
  - In OpenAPI 3.0/3.1, callback URLs are frequently defined as runtime expressions:
    ```yaml
    callbacks:
      invoicingCallback:
        '{$request.body#/notificationUrl}':
          post: ...
    ```
  - When an operation with callbacks is invoked, Mockctl extracts and evaluates runtime expressions against the incoming request:
    - `{$request.body#/path/to/field}`: Evaluates JSON pointer against submitted request body.
    - `{$request.query.paramName}`: Extracts query parameter value.
    - `{$request.header.HeaderName}`: Extracts request header value.
  - If a valid HTTP/HTTPS URL is resolved from the expression, Mockctl dispatches the simulated callback POST directly to that extracted destination (falling back to `--webhook-target` if expression resolution fails).

### 6.119 WebSocket Upgrade Rejection & Protocol Notice (`426 Upgrade Required`)
While WebSocket mocking is explicitly scheduled for Phase 3 of the Mock:ctl roadmap, real-world frontend clients and client SDKs (Apollo GraphQL, Socket.io, ws, Firebase) often automatically issue WebSocket connection upgrade handshakes:
- **Immediate Standard Rejection:**
  - When a client sends `Connection: Upgrade` with `Upgrade: websocket`:
  - Rather than hanging the connection or returning an unhelpful generic 404, Mockctl adheres strictly to RFC 6455 and RFC 9110:
    - Status: `426 Upgrade Required`
    - Response Header: `Upgrade: ""`
    - Content-Type: `application/json`
    - Response Body:
      ```json
      {
        "error": "Upgrade Required",
        "status": 426,
        "message": "WebSocket connections are not supported in headless mock server. WebSockets are scheduled for Phase 3."
      }
      ```
  - Allows client-side network layers to fail fast or gracefully fall back to HTTP long-polling without socket timeouts.

### 6.120 OpenAPI Security Schemes `in: cookie` API Key Validation in Strict Mode
In addition to header and query parameters, OpenAPI 3.0 and 3.1 specifications support session-based and cookie-based authentication via `type: apiKey, in: cookie`:
- **Cookie Security Validation:**
  - In `--strict` mode, when an operation is secured by an API key scheme declaring `in: cookie` with a specified `name` (e.g. `session_token`):
  - Mockctl parses incoming `Cookie` headers via `r.Cookie(scheme.Name)`.
  - If the cookie is absent or its value is empty:
    - Returns RFC 9110 `401 Unauthorized` with Problem Details JSON:
      ```json
      {
        "error": "Unauthorized",
        "status": 401,
        "message": "Missing required authentication cookie 'session_token'"
      }
      ```
  - If the cookie is present and non-empty, access is granted.

### 6.121 Server-Sent Events (SSE) `Last-Event-ID` Resumption & Frame ID Synthesis
In Server-Sent Events streaming (`Accept: text/event-stream`), clients conforming to the WHATWG EventSource standard reconnect automatically after connection drops, transmitting their last received event sequence number via the `Last-Event-ID` header:
- **Sequential Event ID Synthesis:**
  - When Mockctl streams simulated SSE events, it prepends each message frame with an incremental sequence identifier:
    ```http
    id: 1
    event: message
    data: {"status":"streaming","step":1}

    id: 2
    event: message
    data: {"status":"streaming","step":2}
    ```
- **Reconnection Resumption:**
  - If the client reconnects with `Last-Event-ID: 5`, Mockctl detects the header, parses the integer ID, and resumes synthesized event frames starting from `id: 6`.
  - Enables frontend developers to accurately verify EventSource reconnect handlers, message deduplication, and stream gap recovery.

### 6.122 Automated Request Verification Gate API (`GET /__mockctl/verify`)
In automated CI/CD pipelines, bash deployment scripts, and curl-based test validations, teams frequently need a fast assertion check to verify that an endpoint was invoked during a test scenario without downloading and parsing the full request journal:
- **Endpoint:** `GET /__mockctl/verify`
- **Query Parameters:**
  - `method`: HTTP verb to match (e.g. `POST`, `PUT`, `DELETE`).
  - `path`: URL path or pattern to match (e.g. `/api/v1/orders`).
  - `status`: Optional HTTP status code to match (e.g. `status=201`, `status=400`).
  - `times`: Exact number of invocations required (e.g. `times=1`).
  - `min_times`: Minimum number of invocations required (e.g. `min_times=1`).
  - `max_times`: Maximum number of invocations permitted (e.g. `max_times=0` for negative assertions / verifying an endpoint was never called).
- **Assertion Evaluation:**
  - Mockctl filters the in-memory request journal against `method`, `path`, and optionally `status`.
  - If the match count satisfies the assertion criteria (`times`, `min_times`, and/or `max_times`):
    - Returns `200 OK {"verified": true, "count": N, "expected": M}`.
  - If the assertion fails:
    - Returns RFC 9110 `412 Precondition Failed {"verified": false, "count": N, "expected": M, "message": "Expected 1 request(s) but found 0"}`.
  - Allows simple one-liner bash assertions in CI: `curl -f -s "http://localhost:8080/__mockctl/verify?method=POST&path=/api/v1/orders&times=1" || exit 1`, or negative assertions: `curl -f -s "http://localhost:8080/__mockctl/verify?path=/api/v1/deleted&max_times=0" || exit 1`.

### 6.123 Plaintext Port Accidental HTTPS / TLS ClientHello Detection & Warning
A frequent developer and QA error is sending HTTPS requests (`https://localhost:8080`) to Mockctl's plaintext HTTP listener (e.g. when misconfiguring `NEXT_PUBLIC_API_URL` or curl flags):
- **Standard Go Behavior:** Emits a cryptic, unhelpful low-level TLS handshake error in stdout logs (`http: TLS handshake error: remote error: tls: unknown certificate`).
- **Mockctl Diagnostic Interception:**
  - When an incoming connection begins with byte `0x16` (standard TLS record header for ClientHello) on the plaintext HTTP port:
  - Mockctl intercepts the handshake attempt and outputs a prominent yellow terminal warning badge:
    ```text
    ⚠️  [HTTPS on Plaintext Port] Client connected using HTTPS to plaintext port 8080.
        Please update your request URL to: http://127.0.0.1:8080
    ```
  - Eliminates developer confusion and reduces debugging time during local integration setups.

### 6.124 Static Directory Indexing Guard (CWE-548 Directory Listing Defense)
When serving static files via `--static-dir <path>`:
- **OWASP CWE-548 Vulnerability:** Standard Go `http.FileServer` automatically generates and displays an HTML directory listing whenever a directory path (e.g. `GET /assets/` or `GET /docs/`) is requested.
- **Defensive Filesystem Wrapper:**
  - Mockctl wraps `http.FileSystem` with a defensive directory guard:
  - When a requested path resolves to a directory:
    - Checks whether an explicit `index.html` file exists in that directory.
    - If `index.html` exists, serves `index.html`.
    - If `index.html` is absent, explicitly returns `404 Not Found` (or `403 Forbidden`).
  - Completely suppresses automatic directory index generation, preventing directory traversal leaks and internal file enumeration.

### 6.125 Wildcard MIME Media Type Content Negotiation (`*/*`, `application/*`, `text/*`)
In real-world OpenAPI specifications, generic and multi-purpose endpoints frequently declare wildcard media types:
- **Spec Declarations:**
  - Operations defining `requestBody.content['*/*']` or `responses['200'].content['*/*']` (or type wildcards like `application/*`, `image/*`).
- **Client Requests:**
  - Standard HTTP clients (curl, browsers, test frameworks) frequently transmit wildcard `Accept: */*` or `Accept: application/*` headers.
- **Negotiation Semantics:**
  - In content negotiation and media type normalization (`mime.ParseMediaType`):
    1. If operation defines `*/*`: Accepts any incoming `Content-Type` on request payloads, and matches any incoming client `Accept` header.
    2. If client sends `Accept: */*`: Selects the first declared response media type (defaulting to `application/json` if available).
    3. If client sends `Accept: application/*`: Matches any declared schema under `application/` (`application/json`, `application/problem+json`, `application/pdf`).
  - Completely prevents false `406 Not Acceptable` and false `415 Unsupported Media Type` rejections on generic endpoints.

### 6.126 OpenAPI 3.1 `contentSchema` Nested Payload Validation in Strict Mode
OpenAPI 3.1 and JSON Schema 2020-12 enable deep validation of string-encoded media structures:
- **Specification Pattern:**
  ```yaml
  properties:
    jwtPayload:
      type: string
      contentEncoding: base64
      contentMediaType: application/json
      contentSchema:
        type: object
        required: [sub, exp]
        properties:
          sub: { type: string }
          exp: { type: integer }
  ```
- **Strict Validation Pipeline:**
  - In `--strict` mode, when a string property declares `contentSchema`:
    1. Decodes the base64 string bytes into raw text.
    2. Deserializes the decoded text into a structured JSON value.
    3. Validates the inner data structure against the sub-schema declared in `contentSchema`.
    4. If any inner validation constraint fails (missing required field, wrong type), rejects the request with RFC 9110 `422 Unprocessable Entity`.
- **Mock Generation:**
  - Synthesizes an inner object conforming to `contentSchema`, serializes it to JSON, base64 encodes the string, and outputs the resulting encoded string.

### 6.127 CORS Route-Specific `Access-Control-Allow-Methods` Dynamic Reflection
Preflight CORS requests (`OPTIONS /path`) require accurate reporting of supported HTTP methods:
- **Static vs Dynamic Methods:**
  - Rather than emitting a generic static string (`GET, POST, PUT, DELETE, OPTIONS`), Mockctl inspects the Chi route matching tree for the specific URL requested in `r.URL.Path`:
    - For read-only endpoints: Returns `Access-Control-Allow-Methods: GET, HEAD, OPTIONS`.
    - For mutation endpoints: Returns `Access-Control-Allow-Methods: POST, OPTIONS`.
    - For resource instances: Returns `Access-Control-Allow-Methods: GET, PUT, PATCH, DELETE, HEAD, OPTIONS`.
  - Ensures 100% compliance with strict W3C Fetch specifications and prevents browser security policy rejections.

### 6.128 Stateful Deep Ingestion: Nested Child Object Primary Key Auto-Generation
In enterprise document architectures, parent resources often contain collections of nested sub-objects (e.g. `POST /invoices` containing `lines: [...]`, or `POST /orders` containing `items: [...]`):
- **Deep Traversal on Ingestion:**
  - When stateful `POST` or `PUT` operations receive an entity containing nested arrays of JSON objects:
    1. Mockctl inspects each object inside any nested array.
    2. If the child object's schema defines a primary key attribute (`id`, `_id`, or custom PK) and the client omitted it:
    3. Auto-generates a deterministic UUID or numeric ID derived from `opts.Seed`.
    4. Injects the generated ID into the child object before storing in `MemoryStateStore`.
  - Ensures frontend applications rendering child table rows with React/Vue keys receive unique IDs on every nested item.

### 6.129 HTTP `Expect: 100-continue` Fast-Fail Payload Guard (RFC 9110 Section 10.1.1)
When clients upload large files (e.g. `curl -T file.zip -H "Expect: 100-continue"`):
- **Fast-Fail Evaluation:**
  - If the client sends `Expect: 100-continue` and supplies a `Content-Length` header exceeding `opts.MaxBodyBytes` (default: 10MB):
  - Mockctl intercepts the request before reading the body stream and immediately returns RFC 9110 `417 Expectation Failed` (or `413 Payload Too Large`) without emitting `100 Continue`.
  - The client immediately closes the upload stream, saving substantial network bandwidth and server buffer memory.

### 6.130 Interactive TTY Route Table Display Hotkey (`t`)
During iterative local testing with `--watch` or complex `--base-path` configurations:
- **Instant Console Inspection:**
  - Pressing `t` (or `T`) in interactive TTY raw mode immediately queries the internal route registry and prints a formatted ANSI table:
    ```text
    ┌──────────────────────── Registered Routes ────────────────────────┐
    │ METHOD   PATH                           OPERATION ID                  │
    │ GET      /api/v1/users                  listUsers                     │
    │ POST     /api/v1/users                  createUser                    │
    │ GET      /api/v1/users/{userId}         getUserById                   │
    │ PUT      /api/v1/users/{userId}         replaceUser                   │
    │ DELETE   /api/v1/users/{userId}         deleteUser                    │
    │ GET      /__mockctl/health              healthCheck                   │
    └────────────────────────────────────────────────────────────────────┘
    ```
  - Enables developers to verify mounted routes directly in the console without opening a secondary shell or browser.

### 6.131 Request Journal Internal Traffic Filtering (Cypress/Playwright Assertion Pollution Guard)
In automated integration testing (Cypress, Playwright, Jest, Vitest), test suites make frequent assertion calls against the request journal (`GET /__mockctl/requests`):
- **Assertion Pollution Problem:**
  - Automated tests that assert `expect(requests).toHaveLength(1)` fail if the journal captures background health checks (`/__mockctl/health`), state resets (`/__mockctl/reset`), verification calls (`/__mockctl/verify`), or browser favicon queries (`/favicon.ico`).
- **Defensive Default Filtering:**
  - Mockctl automatically filters out all internal routes prefixed with `/__mockctl/` and `/favicon.ico` from `GET /__mockctl/requests` and HAR exports by default.
  - Test suites receive clean, accurate request logs containing only true application traffic.
  - If a developer or infrastructure test explicitly wishes to inspect internal management traffic, passing `?include_internal=true` returns the unfiltered, complete request journal.

### 6.132 Primary Key Loose Type Coercion in Stateful Routes (`/resource/{id}`)
HTTP URI path parameter segments are parsed and extracted strictly as string tokens (e.g. `GET /users/42` extracts `id = "42"`):
- **Type Mismatch Pitfall:**
  - In-memory database records pre-seeded from fixtures often store primary keys as native numbers (`{"id": 42}`). A naive strict equality comparison (`"42" === 42`) fails to match, resulting in false `404 Not Found` responses.
- **Dual Matching Evaluation:**
  - During stateful entity lookups (`GET`, `PUT`, `PATCH`, `DELETE /resource/{id}`):
    1. First attempts exact string equality (`fmt.Sprint(entity[pk]) == pathVal`).
    2. If numeric parsing succeeds (`numVal, err := strconv.ParseFloat(pathVal, 64)`), attempts numeric equality comparison against entity attributes stored as `float64`, `int`, or `int64`.
  - Guarantees seamless, zero-friction record retrieval regardless of whether IDs are defined as strings or numbers.

### 6.133 Schema-Aware Primary Key ID Generation (`type: integer` -> Sequential / `type: string` -> UUID)
When clients create resources via `POST /resource` without providing an explicit primary key ID:
- **Schema Conformity:**
  - Mockctl inspects the declared OpenAPI schema for the entity's primary key property:
    - **`type: integer`:** Derives a sequential, deterministic positive integer (`1`, `2`, `3`...) initialized from `opts.Seed`.
    - **`type: string`:** Derives a standard RFC 4122 v4 UUID string (e.g. `"f47ac10b-58cc-4372-a567-0e02b2c3d479"`).
  - Guarantees that auto-generated records strictly conform to their schema contracts, preventing TypeScript runtime validation errors (Zod, ArkType, Pydantic) on the client.

### 6.134 Dynamic Spec Serialization Format Converter (`GET /__mockctl/spec?format=json|yaml`)
Different developer tools and automated processes require OpenAPI contracts in different serialization formats:
- **Dynamic On-the-Fly Conversion:**
  - The `GET /__mockctl/spec` management route inspects client preferences:
    - Query parameter: `?format=json` or `?format=yaml`.
    - Content negotiation: `Accept: application/json` vs `Accept: application/yaml` (or `text/yaml`).
  - If the source spec is YAML and JSON is requested, Mockctl marshals the in-memory AST directly into valid JSON.
  - If the source spec is JSON and YAML is requested, Mockctl formats it into clean, readable YAML.
  - Simplifies direct import into Postman collections, Swagger UI instances, and client SDK code generators.

### 6.135 HTTP RFC 9112 Request Smuggling Guard (Dual `Content-Length` & `Transfer-Encoding`)
RFC 9112 Section 6.1 specifies handling of requests containing both `Content-Length` and chunked `Transfer-Encoding`:
- **Security Smuggling Defense:**
  - Attackers use conflicting length headers to desynchronize reverse proxies and backend HTTP parsers.
  - When Mockctl receives a request with both `Content-Length` and `Transfer-Encoding: chunked`:
    - In standard mode: Strips the `Content-Length` header completely and prioritizes chunked stream parsing per RFC 9112 rules.
    - In `--strict` mode: Immediately rejects the ambiguous request with RFC 9112 `400 Bad Request` and descriptive error:
      ```json
      {
        "error": "Bad Request",
        "status": 400,
        "message": "RFC 9112 violation: Conflicting Content-Length and Transfer-Encoding headers."
      }
      ```

### 6.136 Configurable CORS Preflight Cache Duration (`--cors-max-age`)
Browser engines cache CORS preflight responses according to the `Access-Control-Max-Age` header:
- **CLI Flag:** `--cors-max-age <seconds>` (or `MOCKCTL_CORS_MAX_AGE=<seconds>`, default: `86400`).
- **Flexible Test Optimization:**
  - Default: `86400` (24 hours) minimizes network round-trips for rapid frontend UI development.
  - Testing Mode: Passing `--cors-max-age 0` forces browsers and webviews to disable preflight caching, re-issuing `OPTIONS` preflight checks on every single HTTP invocation to verify CORS policies exhaustively in Cypress and Playwright suites.

### 6.137 Request Journal Response Telemetry & HTTP Status Filtering (`GET /__mockctl/requests?status=`)
In automated E2E contract testing (Cypress, Playwright, Jest, Vitest), test assertions require verifying both the client's transmitted payload and Mockctl's emitted response:
- **Full-Fidelity Telemetry Capture:**
  Each journal entry records the completed HTTP response along with execution timing:
  ```json
  {
    "id": "req-1",
    "timestamp": "2026-11-10T12:00:00Z",
    "duration_ms": 14,
    "method": "POST",
    "path": "/api/v1/users",
    "query": {},
    "headers": {
      "Content-Type": "application/json"
    },
    "body": "{\"name\":\"Alice\"}",
    "response": {
      "status": 201,
      "headers": {
        "Content-Type": "application/json",
        "Location": "/api/v1/users/1"
      },
      "body": "{\"id\":1,\"name\":\"Alice\"}"
    }
  }
  ```
- **HTTP Status Code Query Filtering:**
  - `GET /__mockctl/requests?status=201`: Returns only requests where Mockctl responded with 201 Created.
  - `GET /__mockctl/requests?status=400`: Returns only requests resulting in client validation errors.
  - Enables one-line test assertions (e.g. `expect(res.data.count).toBe(0)` for zero 500 errors).

### 6.138 Dedicated Vendor Header Mock Overrides (`X-Mockctl-Status`, `X-Mockctl-Example`, `X-Mockctl-Delay`)
While RFC 7240 `Prefer:` headers and URL query parameters (`?__code=`) provide powerful override capabilities, modern frontend SDKs and Axios/Fetch request interceptors often favor dedicated 1:1 vendor HTTP headers:
- **Vendor Header Mapping:**
  - `X-Mockctl-Status: <statusCode>` (or `X-Mockctl-Code: <statusCode>`): Forces target response status code (e.g. `404`, `500`).
  - `X-Mockctl-Example: <exampleName>`: Directs mock generation to a specific named example in the OpenAPI spec.
  - `X-Mockctl-Delay: <milliseconds>`: Overrides request artificial latency in milliseconds (e.g. `1500` for 1.5s delay).
- **Precedence Hierarchy:**
  ```text
  URL Query Parameters (?__code=, ?__example=, ?__delay=)
    > Vendor Headers (X-Mockctl-Status, X-Mockctl-Example, X-Mockctl-Delay)
      > RFC 7240 Prefer Headers (Prefer: code=, Prefer: example=, Prefer: wait=)
        > CLI Global Flags (--delay, --error-code)
  ```
- Provides a clean, ergonomic testing harness without mutating API query strings or encoding complex `Prefer` syntax.

### 6.139 Corporate Enterprise Proxy Compliance (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`)
In enterprise networks, banking institutions, and CI/CD pipelines behind corporate proxy firewalls (Squid, Zscaler, BlueCoat):
- **Transport Proxy Wiring:**
  - Standard Go `http.Client` instances constructed with a bare `&http.Transport{}` ignore environment variables.
  - Mock:ctl explicitly wires `Proxy: http.ProxyFromEnvironment` on:
    1. Remote specification HTTP/HTTPS loader (`mockctl serve https://...`).
    2. Dynamic asynchronous webhook callback dispatchers (`{$request.body#/callbackUrl}`).
    3. Upstream fallback reverse proxies (`--proxy-fallback`).
- **Environment Support:** Honors `HTTP_PROXY`, `HTTPS_PROXY`, `http_proxy`, `https_proxy`, and `NO_PROXY` / `no_proxy` comma-separated bypass domains, ensuring seamless out-of-the-box operation within enterprise firewalls and container networks.

### 6.140 OpenAPI Discriminator Missing Property & Unknown Variant Validation in Strict Mode
In OpenAPI 3.0 and 3.1 polymorphic schemas (`oneOf`, `anyOf`) declaring a `discriminator`:
- **Strict Discriminator Enforcement:**
  - When `--strict` mode is enabled:
    1. **Missing Discriminator Property:** If the client submits a payload omitting the declared `discriminator.propertyName` (e.g. `petType` absent):
       - Rejects request with RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "success": false,
           "error": {
             "code": "MISSING_DISCRIMINATOR",
             "message": "Missing required discriminator property 'petType'",
             "field": "petType"
           }
         }
         ```
    2. **Unknown Variant Value:** If the discriminator property contains a value not present in `mapping` or component schemas (e.g. `petType: "dragon"` when only `Dog` and `Cat` exist):
       - Rejects request with RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "success": false,
           "error": {
             "code": "INVALID_DISCRIMINATOR_VARIANT",
             "message": "Discriminator property 'petType' value 'dragon' does not map to any declared schema variant",
             "field": "petType",
             "supported_variants": ["Dog", "Cat"]
           }
         }
         ```
  - Eliminates silent schema evaluation failures and confusing generic union validation errors.

### 6.141 Gzip Response Compression Safeguards (Minimum Size Threshold & Binary Bypass)
While Gzip compression reduces payload size for text resources, naive compression across all responses degrades performance and corrupts pre-compressed media:
- **Threshold & Media Type Safeguards:**
  1. **Minimum Size Threshold (256 Bytes):** HTTP response bodies smaller than 256 bytes bypass gzip compression, preventing the ~20-byte gzip header/footer overhead from inflating small JSON responses (`{"success":true}`).
  2. **Pre-Compressed Binary Media Bypass:** Media types that are intrinsically compressed bypass gzip encoding automatically:
     - `image/png`, `image/jpeg`, `image/webp`, `image/gif`, `image/avif`
     - `application/zip`, `application/gzip`, `application/x-tar`, `application/x-bzip2`
     - `video/*`, `audio/*`
  3. **Vary Header Preservation:** Emits `Vary: Accept-Encoding` consistently to comply with RFC 9110 proxy caching requirements.
- Eliminates CPU overhead, prevents double-compression artifacts, and mirrors modern production CDN behavior (Cloudflare, Fastly, AWS CloudFront).

### 6.142 Unmatched Route Diagnostic Suggestions & Levenshtein Guidance ("Did You Mean?")
When a client requests a path that does not match any registered endpoint in the OpenAPI specification (and `--proxy-fallback` is empty):
- Rather than returning a cold, uninformative 404 response, Mock:ctl performs fuzzy path analysis using Levenshtein distance and path segment matching:
- **Intelligent 404 Response Payload:**
  ```json
  {
    "success": false,
    "error": {
      "code": "ROUTE_NOT_FOUND",
      "message": "Route 'GET /user' not found in OpenAPI specification",
      "suggestion": "Did you mean 'GET /users'?",
      "available_methods": ["GET", "POST"]
    }
  }
  ```
- **Terminal Log Diagnostic:**
  Outputs a clear diagnostic warning to the server console:
  `⚠️ [404 Not Found] GET /user -> Suggested matching route: /users [GET, POST]`
- Dramatically accelerates debugging for frontend developers when encountering singular vs plural mismatches, path segment typos, or version prefix discrepancies.

### 6.143 Enterprise Custom TLS CA Certificate & Insecure Flags (`--cacert`, `--insecure` / `-k`)
Enterprise development environments frequently enforce corporate SSL inspection proxies (e.g. Zscaler, BlueCoat) or utilize internal private Public Key Infrastructure (PKI):
- **CLI Flags:**
  - `--cacert <file-path>` (or `MOCKCTL_CACERT=<file-path>`): Loads a custom root CA certificate bundle file (PEM format) into the `http.Client` TLS configuration (`tls.Config.RootCAs`).
  - `--insecure` / `-k` (or `MOCKCTL_INSECURE=true`): Disables TLS certificate hostname and chain verification (`tls.Config.InsecureSkipVerify = true`) for rapid offline and local sandbox testing.
- **Coverage Scope:**
  - Applied automatically to remote specification HTTP/HTTPS loaders (`mockctl serve https://...`), dynamic webhook callback dispatchers (`{$request.body#/callbackUrl}`), and upstream reverse proxy fallbacks (`--proxy-fallback`).
- Eliminates `x509: certificate signed by unknown authority` errors across corporate enterprise networks.

### 6.144 RFC 9110 Unsupported Request `Content-Encoding` Rejection (`415 Unsupported Media Type`)
Under RFC 9110 Section 8.4, when a server receives a request with a `Content-Encoding` it cannot decompress:
- **Strict Protocol Enforcement:**
  - If incoming request specifies an unsupported compression encoding (such as Brotli `br`, Zstandard `zstd`, or `compress`):
  - In `--strict` mode, Mock:ctl immediately rejects the request with **`415 Unsupported Media Type`**:
    ```json
    {
      "error": "Unsupported Media Type",
      "status": 415,
      "message": "Unsupported Content-Encoding 'br'. Supported decompressors: gzip, deflate"
    }
    ```
  - Attaches standard response challenge header: `Accept-Encoding: gzip, deflate`.
- Prevents uncompressed byte parsers from receiving opaque compressed binaries and generating confusing JSON syntax parse errors.

### 6.145 Request Journal Time-Window & Incremental Checkpoint Filtering (`?since=`, `?since_id=`)
In automated multi-step testing suites (Cypress, Playwright, Vitest), test cases execute sequential workflows where clearing the entire journal buffer (`DELETE /__mockctl/requests`) destroys debugging history for preceding steps:
- **Incremental Filtering Query Parameters:**
  - `GET /__mockctl/requests?since=2026-11-10T14:00:00Z`: Returns only requests received at or after the specified RFC 3339 UTC timestamp.
  - `GET /__mockctl/requests?since_id=req-42`: Returns only requests captured strictly after the checkpoint request identifier `req-42`.
- **E2E Test Workflow:**
  ```javascript
  const checkpoint = (await axios.get('/__mockctl/requests')).data.requests.at(-1)?.id;
  await userSubmitsCheckoutForm();
  const stepRequests = (await axios.get(`/__mockctl/requests?since_id=${checkpoint}`)).data.requests;
  expect(stepRequests).toHaveLength(1);
  ```
- Enables non-destructive, step-isolated test assertions while preserving full session request history for audit and post-mortem analysis.

### 6.146 OpenAPI Discriminator Canonical JSON Pointer Normalization (`#/components/schemas/X`)
OpenAPI 3.0 and 3.1 specifications generated across different authoring tools (SwaggerHub, Redocly, FastAPI, OpenAPI Generator) define `discriminator.mapping` targets with varying naming conventions:
- **Heterogeneous Generator Formats:**
  ```yaml
  discriminator:
    propertyName: petType
    mapping:
      dog: Dog                                # Short schema model name
      cat: '#/components/schemas/Cat'          # Full canonical JSON Pointer
      lizard: './models/lizard.yaml'          # Relative file reference
  ```
- **Automated Normalization:**
  - Mock:ctl automatically sanitizes mapping values by stripping JSON Pointer prefixes (`#/components/schemas/`, `#/definitions/`) and file paths, isolating the canonical component model name (`Cat`).
  - Resolves both short model names and full JSON Pointers identically during polymorphic schema selection and strict payload validation.
- Prevents schema lookup failures across mixed-tooling development teams.

### 6.147 OpenAPI Header Parameter Schema Type, Format & Enum Validation in Strict Mode (`in: header`)
While query and path parameters enforce schema validation, HTTP request headers in `--strict` mode must adhere to declared OpenAPI schema constraints:
- **Strict Parameter Validation:**
  - When an operation declares parameters with `in: header`:
    - Validates schema `type`: parses integer strings (`X-Count: 42`), boolean strings (`X-Flag: true`), and rejects non-numeric or malformed types (`X-Count: abc`).
    - Validates schema `format`: asserts `format: uuid` against RFC 4122 regular expressions and `format: date-time` against RFC 3339.
    - Validates schema `enum`: asserts header value belongs to declared enum array (e.g. `X-Tenant-Tier: [free, pro, enterprise]`).
  - If validation fails, rejects request with RFC 9110 **`400 Bad Request`**:
    ```json
    {
      "success": false,
      "error": {
        "code": "INVALID_HEADER_PARAMETER",
        "message": "Header parameter 'X-Count' must be of type integer, received 'abc'",
        "parameter": "X-Count"
      }
    }
    ```
- Catches frontend client bugs where numeric headers are improperly serialized or required tenant flags contain invalid enumerations.

### 6.148 RFC 9110 Strict Body Omission for `205 Reset Content`
In accordance with RFC 9110 Section 15.3.6:
- The `205 Reset Content` status code indicates that the server has fulfilled the request and desires that the user agent reset the "document view" (such as clearing an HTML form).
- RFC 9110 explicitly mandates: *"A 205 response MUST NOT include a payload; if a payload is received, it MUST be ignored."*
- **Mock:ctl Implementation:**
  - When responding with status `205 Reset Content`, the server writes exactly zero bytes.
  - Strips `Content-Type` and `Content-Length` headers identically to `204 No Content` and `304 Not Modified`.
- Guarantees 100% protocol fidelity across standard browser fetch implementations and automated HTTP clients.

### 6.149 Dynamic Response Template Macro: Request Header Echoing (`{{$request.header.<Header-Name>}}`)
In distributed microservice architectures, API clients send correlation IDs, tenant keys, and tracing headers that must be reflected back in responses:
- **Macro Syntax:** `{{$request.header.<Header-Name>}}` (case-insensitive header lookup).
- **Example Usage in OpenAPI Response Example:**
  ```json
  {
    "status": "success",
    "correlation_id": "{{$request.header.X-Correlation-ID}}",
    "tenant_code": "{{$request.header.X-Tenant-ID}}",
    "client_version": "{{$request.header.X-App-Version}}"
  }
  ```
- **Evaluation Semantics:**
  - If the incoming request contains the specified header, its value replaces the macro placeholder.
  - If the header is absent, defaults to empty string `""` (or a fallback example default if defined).
- Enables end-to-end trace correlation and tenant-scoped response verification without requiring mock server reconfiguration.

### 6.150 Configurable Asynchronous Webhook Dispatch Latency (`--webhook-delay`, `Prefer: callback-delay=`)
In event-driven web applications (e.g. payment confirmations, background job webhooks), dispatches arrive with a natural delay:
- **CLI Flag:** `--webhook-delay <duration>` (or `MOCKCTL_WEBHOOK_DELAY`, default: `0s`).
- **Per-Request Override:**
  - `Prefer: callback-delay=<ms>` (e.g. `Prefer: callback-delay=500` for 500ms).
  - URL Query: `?__callback_delay=<ms>`.
- **Concurrency & Cancellation Safety:**
  - Dispatches are scheduled in non-blocking background goroutines using `time.AfterFunc` or context-aware `select`.
  - Aborts immediately if the server enters shutdown drain, preventing leaked background goroutines.
- Prevents race conditions in Cypress and Playwright tests where immediate 0ms webhook dispatch occurs before test listeners are active.

### 6.151 RFC 6902 JSON Patch `test` Operation Evaluation & Atomic Precondition Safety
The RFC 6902 JSON Patch specification mandates strict precondition checking via the `test` operation:
- **Atomic Precondition Semantics:**
  - When an incoming `application/json-patch+json` request contains `{"op": "test", "path": "/status", "value": "pending"}`:
  - Mock:ctl compares the target field's current value in `MemoryStateStore` against the specified `value`.
  - In `--strict` mode:
    1. If the value matches, evaluation proceeds to subsequent patch operations.
    2. If the value does not match (or the path does not exist):
       - Rejects request with RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "error": "Unprocessable Entity",
           "status": 422,
           "message": "RFC 6902 test operation failed at path '/status': expected 'pending', found 'active'"
         }
         ```
       - Guarantees **zero mutations are applied** across the entire document (atomic rollback).
  - Rejects unknown operations (`op` not in `[add, remove, replace, move, copy, test]`) with `422 Unprocessable Entity`.

### 6.152 Kubernetes & Container Readiness Drain Probing in Health Check (`GET /__mockctl/health`)
To ensure zero dropped connections during container redeployments, CI runner scale-downs, and Kubernetes pod terminations:
- **Lifecycle-Bound Health Status:**
  - **Operational State (Normal):**
    - Returns **`200 OK`**:
      ```json
      {
        "status": "healthy",
        "uptime": "2h15m",
        "routes": 42,
        "collections": 6
      }
      ```
  - **Shutdown Drain State (During 5s Graceful Drain):**
    - Returns **`503 Service Unavailable`**:
      ```json
      {
        "status": "draining",
        "message": "Server is draining in-flight connections for graceful shutdown"
      }
      ```
- Informs Kubernetes Ingress controllers, AWS ALBs, and Docker compose healthchecks to immediately stop routing new traffic to the terminating instance.

### 6.153 Cross-Origin-Resource-Policy (CORP) Header for WebAssembly & Canvas Isolation
Modern web applications leveraging WebAssembly (Wasm), `SharedArrayBuffer`, or isolated worker contexts enforce W3C Cross-Origin Isolation:
- **CORP Header Injection:**
  - When permissive CORS is enabled (default, `--no-cors=false`):
  - Mock:ctl injects:
    ```http
    Cross-Origin-Resource-Policy: cross-origin
    ```
- Prevents Chrome 92+ and Safari WebKit from blocking API mock responses when web applications operate under `Cross-Origin-Opener-Policy: same-origin` and `Cross-Origin-Embedder-Policy: require-corp`.

### 6.154 Request Journal Full-Text Substring Search (`GET /__mockctl/requests?q=` / `?search=`)
In high-volume automated E2E test runs capturing hundreds of requests, locating specific transactions by inspection is time-consuming:
- **Query Filter:** `GET /__mockctl/requests?q=<term>` (or `?search=<term>`).
- **Inspection Scope:**
  - Performs case-insensitive substring search across:
    1. Request URL path and raw query string.
    2. Incoming request headers (names and values).
    3. Serialized request body.
    4. Serialized response body.
- Returns only matching journal entries with accurate `count`, eliminating manual JSON log filtering in Cypress and Playwright test assertions.

### 6.155 Out-of-Band OpenAPI 3.1 Webhooks Manual Trigger API (`POST /__mockctl/webhooks/trigger`)
OpenAPI 3.1 introduces root-level `webhooks:` declarations representing asynchronous, out-of-band events pushed by the server to client-registered URLs (e.g. `order.completed`, `payment.failed`, `deployment.status`):
- **Automated Testing Challenge:** In mock environments, external webhook delivery services do not exist, preventing E2E suites from testing webhook ingestion handlers.
- **Manual Trigger Management Endpoint:**
  - **Endpoint:** `POST /__mockctl/webhooks/trigger`
  - **Request Body (JSON):**
    ```json
    {
      "name": "orderCompleted",
      "target_url": "http://localhost:3000/api/webhooks/orders",
      "headers": {
        "X-Webhook-Secret": "test-secret"
      },
      "payload": {
        "order_id": "ord_987654",
        "status": "paid"
      }
    }
    ```
  - **Payload Synthesis Fallback:** If `payload` is omitted, Mockctl validates the declared OpenAPI 3.1 `webhooks[name].post.requestBody` schema and synthesizes a realistic fake payload using the schema generator.
  - **HTTP Delivery Execution:** Mockctl dispatches an asynchronous HTTP request (with a configurable 5s timeout) to `target_url`, logs the dispatch in stdout, and returns:
    ```json
    {
      "triggered": true,
      "webhook": "orderCompleted",
      "target_url": "http://localhost:3000/api/webhooks/orders",
      "status_code": 200,
      "delivered_at": "2026-11-11T09:30:00Z"
    }
    ```
- **Error Handling:** If `name` does not exist in the spec's `webhooks` map, returns `404 Not Found {"error": "Webhook 'foo' not declared in OpenAPI 3.1 specification"}`. If `target_url` cannot be reached, returns `502 Bad Gateway {"error": "Webhook delivery failed: connection refused"}`.

### 6.156 Schema-Aware Dynamic Fake Value Generation for Response Headers
OpenAPI specs frequently declare structured response headers without providing static `example` values:
```yaml
responses:
  '201':
    headers:
      X-Correlation-ID:
        description: Distributed tracing trace identifier
        schema:
          type: string
          format: uuid
      X-RateLimit-Remaining:
        description: Remaining quota points
        schema:
          type: integer
          minimum: 0
          maximum: 100
```
- **Standard Tooling Defect:** Most mock servers omit headers completely or emit raw zero-values (`""` or `0`) when `example:` is missing.
- **Mockctl Schema Synthesis Engine:**
  - Mockctl checks whether `header.Example` is defined.
  - If absent, Mockctl inspects `header.Schema`:
    - Generates dynamic fake values adhering to format and constraints (e.g. valid UUIDs for `format: uuid`, realistic integers within `[minimum, maximum]`, ISO 8601 timestamps for `format: date-time`).
  - Ensures strict contract fidelity for client libraries asserting the presence of standardized tracing and pagination headers.

### 6.157 Verification Gate Assertion Algebra (`status` & `max_times` on `GET /__mockctl/verify`)
Extends Section 6.122 to provide complete relational assertion algebra for automated E2E test gates:
- **Status Filter (`?status=<http-status>`):**
  - Allows asserting exact HTTP response status codes recorded in the journal:
    `GET /__mockctl/verify?method=POST&path=/api/v1/checkout&status=201&times=1`
  - Validates that the endpoint not only received the request but produced the exact expected outcome.
- **Max Times Filter (`?max_times=<limit>`):**
  - Enables negative assertions and rate-limiting bounds checks:
    - Negative Assertion (never called): `GET /__mockctl/verify?path=/api/v1/admin/purge&max_times=0`
    - Upper Bound Assertion: `GET /__mockctl/verify?method=POST&path=/api/v1/retry&max_times=3`
- If both `min_times` and `max_times` are provided, validates that `min_times <= count <= max_times`. Returns `412 Precondition Failed` if count falls outside the bounds.

### 6.158 Route Discovery Tag & HTTP Method Filtering (`GET /__mockctl/routes?tag=&method=`)
Large enterprise OpenAPI specifications often contain hundreds of routes. Test harnesses initializing per-suite fixtures or service monitors require targeted route reflection:
- **Filtering Parameters:**
  - `GET /__mockctl/routes?tag=Billing`: Returns only endpoints tagged with `Billing`.
  - `GET /__mockctl/routes?method=POST`: Returns only `POST` mutation routes.
  - `GET /__mockctl/routes?tag=Auth&method=POST`: Combines both filters with logical AND.
- **Response Format:**
  ```json
  {
    "count": 2,
    "filter": { "tag": "Auth", "method": "POST" },
    "routes": [
      { "method": "POST", "path": "/api/v1/auth/login", "operationId": "login", "tags": ["Auth"] },
      { "method": "POST", "path": "/api/v1/auth/refresh", "operationId": "refreshToken", "tags": ["Auth"] }
    ]
  }
  ```
- Accelerates targeted test setup and contract smoke testing in monolithic API specs.

### 6.159 Multi-Format RFC 7807 Problem Details XML Content Negotiation (`application/problem+xml`)
Extends Section 6.46 to provide full content negotiation parity for enterprise SOAP/XML clients:
- **MIME Type Support:** When client sends `Accept: application/problem+xml` or `Accept: application/xml, text/xml`:
- **RFC 7807 XML Schema Compliance:**
  - Emits root `<problem xmlns="urn:ietf:rfc:7807">`:
    ```xml
    <?xml version="1.0" encoding="UTF-8"?>
    <problem xmlns="urn:ietf:rfc:7807">
      <type>https://mockctl.dev/errors/validation-failed</type>
      <title>Unprocessable Content</title>
      <status>422</status>
      <detail>Field 'email' must be a valid email address</detail>
      <instance>/api/v1/users</instance>
      <errors>
        <error>
          <field>email</field>
          <message>must be a valid email address</message>
        </error>
      </errors>
    </problem>
    ```
- Prevents XML parser crashes in legacy systems and enterprise integration clients when validating mock error flows.

### 6.160 Collection-Scoped In-Memory State Snapshot Export (`GET /__mockctl/state?collection=`)
Extends Section 6.115 and Section 9.2 to isolate state snapshots in multi-tenant or multi-domain microservice mock architectures:
- **Targeted Collection Filter:** `GET /__mockctl/state?collection=orders`
- **Output:** Returns JSON snapshot containing solely the entities, auto-increment sequences, and schema definitions associated with the requested collection:
  ```json
  {
    "collection": "orders",
    "entities": [
      { "id": "1", "customer_id": "cust_100", "total": 49.99, "status": "pending" },
      { "id": "2", "customer_id": "cust_101", "total": 12.50, "status": "shipped" }
    ],
    "count": 2,
    "sequence": 2
  }
  ```
- **Error Handling:** If the collection does not exist in memory, returns `404 Not Found {"error": "Collection 'orders' does not exist in state store"}`.
- Allows test runners to export and verify state slices independently without parsing monolithic multi-megabyte state dumps.

### 6.161 Dynamic Specification Hot-Reload Management API (`POST /__mockctl/reload`)
In headless CI/CD runners, Docker containers, and Kubernetes pods running without an interactive TTY (where keyboard `r` is unavailable) or across container volume bind mounts where filesystem inotify events are unreliable, test runners require a programmatic mechanism to reload OpenAPI specifications on demand:
- **Endpoint:** `POST /__mockctl/reload`
- **Request Body (JSON, Optional):**
  ```json
  {
    "spec_path": "./api/v2/openapi.yaml",
    "reset_state": false
  }
  ```
  - If `spec_path` is omitted, reloads the current active specification file or remote URL.
  - If `reset_state` is `true` (or query param `?reset_state=true`), purges and re-seeds in-memory state collections; defaults to `false` to preserve active test data across reload cycles.
- **Execution & Atomic Swap:**
  - Mockctl re-reads and parses the specification, resolves remote `$ref`s, compiles routes, and atomically updates the Chi router pointer with zero downtime.
  - Active HTTP client connections are never dropped.
- **Error Handling:**
  - If the new specification contains YAML/JSON syntax or schema errors, Mockctl keeps the previous valid router running and returns RFC 9110 `422 Unprocessable Entity`:
    ```json
    {
      "reloaded": false,
      "error": "YAML parse error: mapping values are not allowed in this context at line 48",
      "status": 422
    }
    ```
  - On success, returns `200 OK {"reloaded": true, "routes": N, "spec": "<path-or-url>"}`.

### 6.162 Recursive RFC 7396 JSON Merge Patch Deep Object Merge Semantics
Extends Section 6.70 and Section 8.3 to eliminate object corruption on partial updates in deeply nested data structures:
- **The Nested Document Problem:**
  - Real-world REST entities contain multi-level nested objects (e.g. `user.profile.settings.notifications.email = false`).
  - Standard shallow merge (`target[key] = patch[key]`) wipes out all other fields under `profile` or `settings` when a client patches a single leaf attribute.
- **RFC 7396 Section 3 Recursive Merge Algorithm:**
  1. If `patch` is not a JSON object: the target is completely replaced by `patch`.
  2. If `target` is not a JSON object: `target` is initialized to `{}`.
  3. For each key `name` and value `val` in `patch`:
     - If `val` is explicitly `null`: delete `target[name]` (unset the property).
     - Else if `val` is a JSON object and `target[name]` is a JSON object: recursively call `MergePatch(target[name], val)`.
     - Else: set `target[name] = val` (atomic replacement for primitives, booleans, and JSON arrays).
- **Result:** Sibling properties in nested objects are 100% preserved, while explicit `null` deletes only the targeted nested key.

### 6.163 RFC 7233 / RFC 9110 HTTP Range Header Collection Item Pagination (`Range: items=`)
Enterprise database-backed REST frameworks (Supabase, PostgREST, CouchDB, Salesforce REST API) use HTTP Range headers for collection pagination rather than query parameters:
- **Client Request Header:**
  - `Range: items=0-9` (requests the first 10 records, zero-indexed).
  - Also recognizes `Range-Unit: items` with `Range: 0-9`.
- **Server Pagination Slicing & Response:**
  - Mockctl evaluates in-memory collection slices matching requested range `[start, end]`.
  - Injects `Accept-Ranges: items` across all collection `GET` responses.
  - Returns RFC 9110 `206 Partial Content`:
    ```http
    HTTP/1.1 206 Partial Content
    Content-Type: application/json; charset=utf-8
    Content-Range: items 0-9/142
    Accept-Ranges: items

    [ { "id": 1, ... }, ... ]
    ```
- **Out-of-Bounds Evaluation:**
  - If requested range begins beyond the collection count (e.g. `Range: items=200-250` when total records = 50):
  - Returns RFC 9110 `416 Range Not Satisfiable` with `Content-Range: items */50` and empty body.

### 6.164 Deterministic Server-Sent Events (SSE) Stream Controls (`Prefer: sse-count=`, `sse-interval=`)
Extends Section 6.72 to give automated testing suites (Cypress, Playwright) and AI client SDKs deterministic control over streaming responses:
- **Control Parameters:**
  - Total frame count: `Prefer: sse-count=<N>` / `?__sse_count=<N>` / CLI `--sse-count <N>` (default: 5 frames).
  - Chunk latency pacing: `Prefer: sse-interval=<duration>` / `?__sse_interval=<duration>` / CLI `--sse-interval <duration>` (default: 50ms).
- **Simulated LLM & Event Pacing:**
  - Emits sequential structured SSE data frames:
    ```text
    id: 1
    event: message
    data: {"chunk": 1, "delta": "Mock token 1", "done": false}

    id: 2
    event: message
    data: {"chunk": 2, "delta": "Mock token 2", "done": false}

    id: 3
    event: message
    data: [DONE]
    ```
  - Flushes each frame immediately with `http.Flusher`.
  - Aborts stream loop immediately if client disconnects (`r.Context().Done()`).

### 6.165 OpenAPI 3.x Query Parameter `style` and `explode` Deserialization Matrix (RFC 6570)
OpenAPI 3.0 and 3.1 define standard serialization algorithms for array and object query parameters:
- **Encoding Styles Supported:**
  1. `style: form, explode: true` (default): `?status=active&status=pending` -> parsed as `[]string{"active", "pending"}`.
  2. `style: form, explode: false`: `?status=active,pending` -> split on comma into slice.
  3. `style: spaceDelimited, explode: false`: `?status=active%20pending` -> split on space into slice.
  4. `style: pipeDelimited, explode: false`: `?status=active|pending` -> split on pipe `|` into slice.
  5. `style: deepObject, explode: true`: `?filter[name]=Alice&filter[role]=admin` -> parsed into nested map `{"name": "Alice", "role": "admin"}`.
- **Strict Validation & State Filtering:**
  - In `--strict` mode, parameters serialized counter to their declared `style`/`explode` rules are rejected with RFC 9110 `400 Bad Request`.
  - Parsed values feed directly into `MemoryStateStore` query filters, ensuring frontend frameworks utilizing qs, axios, or Angular HttpParams query serializers match in-memory entities correctly.

### 6.166 Browser Cookie-Based Multi-Tenant Session State Partitioning (`Cookie: mockctl_session=`)
Extends Section 6.83 to support web application browser testing (Cypress, Playwright, Selenium, Puppeteer) where custom request headers cannot be attached to page navigations or third-party redirect callbacks:
- **Triage Resolution Order:**
  Mockctl extracts the session identifier using the following priority order:
  1. `X-Mockctl-Session: <id>` request header (API test clients, curl).
  2. `mockctl_session=<id>` HTTP Cookie header (browser E2E automation).
  3. `?__session=<id>` URL query parameter (OAuth callbacks, webhooks, links).
- **Browser Automation Workflow:**
  - In Playwright: `context.addCookies([{ name: 'mockctl_session', value: 'worker-3', url: 'http://localhost:8080' }])`.
  - All subsequent browser navigations, asset loads, and `fetch()` calls operate within worker 3's isolated state database partition.
  - Resetting worker state: `POST /__mockctl/reset` with `Cookie: mockctl_session=worker-3` flushes only that worker's partition.

### 6.167 Automatic Base64 Decoding for Binary Media Responses (`image/*`, `application/pdf`)
In OpenAPI specifications (YAML or JSON), binary payload examples (such as PNG images, PDF documents, ZIP archives, or raw audio/video files) cannot be embedded as raw binary bytes. API authors declare examples as Base64-encoded strings:
```yaml
responses:
  '200':
    description: User avatar
    content:
      image/png:
        schema:
          type: string
          format: binary
        example: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
```
- **The Binary Asset Corruption Problem:**
  If a mock server writes the literal ASCII Base64 string to `http.ResponseWriter` with `Content-Type: image/png`, client `<img src="...">` tags, PDF viewers, and binary decoders fail to render the asset, displaying broken image placeholders or parsing errors.
- **Dynamic Binary Auto-Decoding Engine:**
  - Mockctl checks whether the negotiated response `Content-Type` is a binary MIME type:
    - Matches prefixes: `image/`, `audio/`, `video/`, `application/pdf`, `application/zip`, `application/gzip`, `application/octet-stream`.
  - If the resolved response payload or example is a string:
    1. Tests whether the string conforms to valid Base64 via `base64.StdEncoding.DecodeString(payload)`.
    2. If valid Base64, decodes it into raw binary `[]byte` and writes the decoded bytes directly to the response stream.
    3. If not valid Base64, emits raw bytes as-is without corrupting text or fallback content.
  - Ensures images, PDFs, and binary file downloads render natively in browser E2E test runs (Playwright, Cypress) without requiring specialized client-side decoding.

### 6.168 OpenAPI 3.x Discriminator Implicit Schema Component Mapping Resolution
In OpenAPI 3.0 and 3.1 specifications defining polymorphic models (`oneOf` / `anyOf`), the `discriminator` object frequently omits the explicit `mapping:` dictionary:
```yaml
components:
  schemas:
    Vehicle:
      type: object
      discriminator:
        propertyName: vehicleType
      oneOf:
        - $ref: '#/components/schemas/Sedan'
        - $ref: '#/components/schemas/Truck'
```
- **The OpenAPI Specification Standard:**
  RFC/OpenAPI standardizes that when `discriminator.mapping` is not defined, the discriminator property value is implicitly treated as the schema component name:
  `vehicleType: "Sedan"` implicitly resolves to `#/components/schemas/Sedan`.
- **Mockctl Implicit Resolution Engine:**
  - In `--strict` validation mode, when validating an incoming polymorphic payload against a schema declaring `discriminator`:
    1. Extracts the discriminator property value from the payload (e.g. `"Sedan"`).
    2. If `discriminator.mapping` is defined and contains the value, uses the mapped schema reference.
    3. Else, checks if `#/components/schemas/{value}` exists in the spec's `components.schemas` map.
    4. If found, automatically validates the payload against that component schema variant.
    5. If absent from both `mapping` and `components.schemas`, rejects with RFC 9110 `422 Unprocessable Entity` ("UNKNOWN_DISCRIMINATOR_VARIANT: No schema found for discriminator value 'Sedan'").
  - Eliminates false validation failures on fully conformant OpenAPI contracts.

### 6.169 Granular Kubernetes Liveness & Readiness Probes (`GET /__mockctl/health/live` & `/health/ready`)
In enterprise cloud environments (Kubernetes Pods, AWS ECS, GCP Cloud Run), container orchestrators require distinct probe endpoints to manage container restarts versus traffic routing:
- **Liveness Probe (`GET /__mockctl/health/live` / `/healthz`):**
  - **Purpose:** Verifies that the Mockctl process is alive, the HTTP listener is accepting connections, and goroutines are not deadlocked.
  - **Contract:** Always returns `200 OK {"status": "alive", "uptime": "..."}` as long as the server is running.
  - Never triggers container restarts during intentional shutdown draining or hot-reload compilation.
- **Readiness Probe (`GET /__mockctl/health/ready` / `/readyz`):**
  - **Purpose:** Informs the container ingress/load-balancer whether Mockctl is ready to receive incoming API traffic.
  - **Contract:**
    - Normal Operation: Returns `200 OK {"status": "ready", "routes": N, "uptime": "..."}`.
    - Graceful Shutdown Drain (5s window): Returns `503 Service Unavailable {"status": "draining"}`, causing ingress controllers to cease routing new connections.
    - Active Spec Hot-Reload: Returns `503 Service Unavailable {"status": "compiling"}` if router recompilation is in progress.
- **Legacy Umbrella Route (`GET /__mockctl/health`):**
  - Preserved for backward compatibility, reflecting readiness status.

### 6.170 OpenAPI 3.1 Multi-Type Schema Validation & Fake Synthesis (`type: ["string", "null"]`)
In OpenAPI 3.1 (which fully aligns with JSON Schema draft 2020-12), the OpenAPI 3.0 `nullable: true` modifier is deprecated and replaced by multi-type union arrays:
```yaml
schema:
  type: ["string", "null"]
# or union of primitive scalar types:
schema:
  type: ["integer", "string"]
```
- **Type-Assertion Panic Defense:**
  - Many Go schema validators expect `schema.Type` to be a string scalar, causing runtime panics when unmarshaling JSON array types (`[]interface{}`).
  - Mockctl normalizes `schema.Type` representation into a typed slice `[]string`.
- **Strict Payload Validation:**
  - In `--strict` mode, validates that client-submitted property values conform to *at least one* of the declared types in the array (e.g. accepts both `"active"` and `null` for `["string", "null"]`, or `123` and `"123"` for `["integer", "string"]`).
- **Dynamic Fake Generation:**
  - When synthesizing mock response bodies, Mockctl selects the primary non-null type from the array to generate realistic data, while respecting `Prefer: nullable=true` or test-specific null-testing overrides.

### 6.171 RFC 8288 Standard `Link` Header Pagination Query Parameter Preservation
When querying paginated collections in REST APIs following RFC 8288 (e.g. GitHub REST API, GitLab API, Shopify API), servers emit web linking headers detailing pagination navigation:
```http
Link: </api/v1/orders?status=shipped&sort=date:desc&page=2&limit=10>; rel="next",
      </api/v1/orders?status=shipped&sort=date:desc&page=5&limit=10>; rel="last",
      </api/v1/orders?status=shipped&sort=date:desc&page=1&limit=10>; rel="first"
```
- **The Query Loss Defect:**
  Naively generated pagination links often emit only `page` and `limit`, stripping out active client filters (`status=shipped`), sort directives (`sort=date:desc`), search tokens (`q=term`), and sparse field projections (`_select=id,name`). When client SDKs (e.g. Octokit) follow the `next` link, active filters are dropped and the client UI displays corrupted datasets.
- **Mockctl Query Preservation Engine:**
  - Mockctl extracts all active incoming query parameters from `r.URL.Query()`.
  - When calculating target URLs for `rel="first"`, `rel="prev"`, `rel="next"`, and `rel="last"`:
    1. Clones the existing query parameters.
    2. Overwrites only the pagination attributes (`page`, `offset`, `limit`).
    3. Re-encodes the URL query string, guaranteeing 100% preservation of all filter and sorting context.
  - Automatically exposed in `Access-Control-Expose-Headers` for browser JavaScript consumption.

### 6.172 Directory & Multi-Specification Unified Mounting (`mockctl serve ./specs/`)
In modern microservice architectures, teams maintain decentralized OpenAPI specifications for each individual service:
```text
./specs/
├── auth-service.yaml      (servers: [{ url: "/auth/v1" }])
├── billing-service.yaml   (servers: [{ url: "/billing/v1" }])
└── orders-service.yaml    (servers: [{ url: "/orders/v1" }])
```
- **The Developer Experience Challenge:**
  Previously, mocking 3 microservices required starting 3 separate Mockctl instances across 3 distinct ports, complicating frontend client configuration and requiring custom proxy orchestration.
- **Unified Directory Mounting (`mockctl serve <dir>`):**
  - When `opts.SpecPath` points to a directory or glob:
    1. Mockctl recursively scans the directory, discovering all `.yaml`, `.yml`, and `.json` files conforming to OpenAPI 2.0 / 3.x specifications.
    2. Parses each specification into its own AST.
    3. **Route Base Path Resolution & Collision Defense:**
       - If specs define distinct base paths (e.g. `/auth/v1`, `/billing/v1`), Mockctl mounts all routes into a single Chi router on a single port.
       - If base paths collide or are set to root `/`, Mockctl prefixes each specification's routes with its sanitized filename (e.g. `/auth-service/*`, `/billing-service/*`).
    4. **Unified Management Endpoints:**
       - `GET /__mockctl/routes`: Aggregates routes across all mounted microservices with an added `"service"` field.
       - `GET /__mockctl/coverage`: Computes combined and per-service contract test coverage telemetry.
       - `GET /__mockctl/spec?service=auth-service`: Allows fetching specifications individually or as an aggregated document.

### 6.173 Dynamic Transient Route Override & Stubbing API (`POST` & `DELETE /__mockctl/overrides`)
In automated E2E and component testing suites (Cypress, Playwright, Jest, Vitest), test cases frequently need to simulate one-off fault injection or edge-case payloads on a specific endpoint (e.g. testing bank gateway timeout on `POST /api/v1/checkout`) without permanently mutating the OpenAPI specification file:
- **Endpoint:** `POST /__mockctl/overrides`
- **Request Body (JSON):**
  ```json
  {
    "method": "POST",
    "path": "/api/v1/checkout",
    "status": 500,
    "headers": {
      "X-Error-Reason": "Gateway Timeout"
    },
    "body": {
      "code": "GATEWAY_TIMEOUT",
      "message": "Downstream banking provider timed out"
    },
    "times": 1
  }
  ```
- **Execution & Auto-Expiration:**
  - Mockctl mounts a high-priority in-memory interceptor for matching requests (`method` and exact `path`).
  - When invoked, responds with the configured `status`, `headers`, and `body`.
  - Decrements the `times` counter: if `times` reaches 0 (e.g. `times: 1` single-use stub), Mockctl automatically purges the override from memory, allowing subsequent requests to fall back to the standard OpenAPI mock engine.
- **Inspection & Cleanup:**
  - `GET /__mockctl/overrides`: Lists all active transient stubs.
  - `DELETE /__mockctl/overrides`: Clears all active overrides between test suites.
  - Multi-tenant isolation: If `X-Mockctl-Session: <id>` or session cookie is provided, overrides apply exclusively to that worker's partition.

### 6.174 OpenAPI Operation-Level Latency & Status Vendor Extensions (`x-mock-delay`, `x-mock-status`, `x-mock-example`)
In contract-first development, distinct operations inherently have different performance and outcome characteristics (e.g. `GET /users/me` is fast 30ms, while `POST /reports/export` takes 2000ms and returns `202 Accepted`):
- **Vendor Extensions Supported:**
  - `x-mock-delay` (or `x-delay`): Injects operation-specific latency (e.g. `1500ms` or integer `1500`).
  - `x-mock-status` (or `x-status` / `x-code`): Selects default response status code (e.g. `202`).
  - `x-mock-example` (or `x-example`): Selects default named example from the response block.
- **Precedence Hierarchy:**
  ```text
  Per-Request Directives (Prefer: wait=, ?__delay=) > Operation Vendor Extensions (x-mock-*) > Global CLI Flags (--delay, --error-code)
  ```
- Eliminates hardcoded mock headers from client production code while providing realistic, contract-specified operational latency across different endpoints.

### 6.175 Interactive TTY Live Verbose Logging Toggle Hotkey (`v` / `V`)
During local frontend and backend integration testing, developers often run Mockctl in concise single-line logging mode to maintain terminal readability. When an endpoint returns unexpected data or validation errors:
- Pressing `v` (or `V`) in interactive TTY raw mode dynamically toggles `opts.Verbose` on and off during runtime:
  - When toggled **ON**: Access logs immediately expand to output incoming request headers, query parameters, request body (truncated safely at 2KB), and matched schema diagnostics.
  - When toggled **OFF**: Access logs cleanly revert to concise single-line HTTP summaries.
  - Displays a transient status badge in the terminal: `🔍 [Verbose Mode: ON]` / `🔍 [Verbose Mode: OFF]`.
- Eliminates the need to kill the process and restart with `--verbose`, preserving ephemeral port allocations (`-p 0`) and in-memory state store records.

### 6.176 Multi-Byte UTF-8 Exact Byte Length Calculation for HTTP `Content-Length` (RFC 9110 Section 8.6)
RFC 9110 Section 8.6 explicitly mandates that the `Content-Length` header field must represent the decimal number of octets (8-bit bytes) of the message content:
- **The Multi-Byte Framing Trap:**
  - Naive implementations calculating length via rune or character length (`len([]rune)`) emit a count smaller than the actual UTF-8 byte stream whenever responses contain international characters (e.g. `€` = 3 bytes, emojis `🚀` = 4 bytes, Hindi `नमस्ते` = 18 bytes for 6 characters).
  - Clients (curl, Axios, fetch, Postman) receive fewer bytes than declared or stall waiting for missing bytes, causing connection resets (`unexpected EOF`).
- **Exact Octet Calculation:**
  - Mockctl strictly computes `Content-Length` from the serialized raw UTF-8 byte buffer:
    ```go
    w.Header().Set("Content-Length", strconv.Itoa(len(bodyBytes)))
    ```
  - Guarantees 100% framing integrity across all human languages, internationalized schemas, and emoji-laden payloads.

### 6.177 OpenAPI 3.1 Webhooks Dynamic Subscription & Stateful Event Dispatch (`POST /__mockctl/webhooks/subscribe`)
Extends Section 6.155 to provide automated, event-driven webhook dispatching during stateful CRUD mutations:
- **Dynamic Subscriber Registration Endpoint:**
  - **Endpoint:** `POST /__mockctl/webhooks/subscribe`
  - **Request Body (JSON):**
    ```json
    {
      "webhook": "orderCreated",
      "target_url": "http://localhost:3000/api/webhooks/orders",
      "secret": "whsec_test123"
    }
    ```
- **Automated Lifecycle Dispatch Engine:**
  - When a client issues a stateful mutation (`POST /api/v1/orders`), Mockctl persists the new entity to `MemoryStateStore`.
  - Mockctl checks if the specification defines an OpenAPI 3.1 root-level webhook whose event name or tag corresponds to the created resource (`orderCreated`).
  - If a matching subscriber is registered, Mockctl automatically dispatches an asynchronous HTTP POST event in a background goroutine carrying the newly created entity payload and configured signature headers (`X-Webhook-Secret`).
  - Enables full automated testing of event-driven architectures and webhook ingestion pipelines without requiring external orchestration scripts.

### 6.178 Static Asset ETag & Conditional HTTP Caching (`If-None-Match` / `304 Not Modified`) on `--static-dir`
When serving single-page application (SPA) build artifacts, documentation, or static assets via `--static-dir <path>`:
- While API mock endpoints default to anti-caching headers (`no-cache, no-store`), static files must honor standard RFC 9110 / RFC 7232 conditional caching to simulate production browser caching behavior:
- **ETag & Modification Computation:**
  - Mockctl computes an RFC 7232 entity tag derived from file size and modification time: `W/"<size>-<mtime>"`.
  - Injects `ETag` and `Last-Modified` headers on all static file responses.
- **Conditional Evaluation:**
  - If incoming request includes `If-None-Match` matching the file's current ETag, or `If-Modified-Since` >= file modification timestamp:
  - Immediately responds with RFC 9110 `304 Not Modified` and zero body bytes.
  - Allows frontend SPAs (React, Vue, Vite, Next.js) to test client-side asset revalidation and service worker caching accurately.

### 6.179 Automated Webhook HMAC SHA-256 Cryptographic Signature Generation (`X-Hub-Signature-256`)
Modern webhook consumer frameworks (GitHub Webhook receivers, Stripe webhook SDKs, Shopify/Slack handlers in Next.js, Django, Rails, Spring Boot) cryptographically verify an HMAC SHA-256 signature against a shared secret before processing incoming webhook events:
- **The Signature Verification Trap:**
  When mock servers dispatch webhooks without cryptographic signatures, application security middleware rejects the webhook with `401 Unauthorized` or `400 Bad Request` ("Invalid Webhook Signature"), forcing developers to disable production authentication checks in their test suites.
- **Mockctl HMAC Signature Engine:**
  - When dispatching any webhook (manual via `POST /__mockctl/webhooks/trigger` or automated via dynamic subscriptions):
    1. If `secret` is provided (or configured via `--webhook-secret` / `MOCKCTL_WEBHOOK_SECRET`):
    2. Computes the raw HMAC-SHA256 message authentication code over the exact serialized JSON payload bytes:
       ```go
       mac := hmac.New(sha256.New, []byte(secret))
       mac.Write(payloadBytes)
       signatureHex := hex.EncodeToString(mac.Sum(nil))
       ```
    3. Injects standard enterprise signature headers on the outbound POST request:
       - `X-Hub-Signature-256: sha256=<hex_digest>` (GitHub / Standard Webhooks convention)
       - `X-Signature-Timestamp: <current_unix_timestamp>` (Replay attack defense)
       - `X-Mockctl-Signature: sha256=<hex_digest>` (Vendor-neutral header)
- Enables 100% realistic end-to-end testing of webhook ingestion handlers with active cryptographic signature verification.

### 6.180 OpenAPI Multipart Part Content-Type Validation in Strict Mode (`encoding[part].contentType`)
In OpenAPI 3.0 and 3.1 specifications, operations accepting `multipart/form-data` request bodies declare granular encoding metadata constraining allowed MIME types for each individual multipart part:
```yaml
requestBody:
  content:
    multipart/form-data:
      schema:
        type: object
        properties:
          avatar:
            type: string
            format: binary
          metadata:
            type: string
      encoding:
        avatar:
          contentType: image/png, image/jpeg
```
- **The File Upload Vulnerability Test Defect:**
  Standard multipart parsers accept any uploaded MIME type, allowing dangerous file uploads (e.g. `application/x-msdownload`, `text/html`) to pass undetected in mock test suites.
- **Mockctl Strict Part MIME Validation Engine:**
  - In `--strict` mode, when processing `multipart/form-data` requests:
    1. Iterates over each uploaded MIME part from `r.MultipartForm`.
    2. Inspects the spec's `requestBody.content['multipart/form-data'].encoding[partName].contentType` declaration.
    3. If `contentType` is defined (e.g. comma-separated `image/png, image/jpeg` or wildcard `image/*`):
       - Extracts the part's declared `Content-Type` header from its MIME headers.
       - Validates that the part MIME type matches at least one allowed pattern in the whitelist.
    4. If the part MIME type is disallowed, immediately rejects the request with RFC 9110 `415 Unsupported Media Type` (or `422 Unprocessable Entity`):
       ```json
       {
         "error": "Unsupported Media Type",
         "status": 415,
         "message": "Multipart part 'avatar' has unsupported Content-Type 'text/html'; expected 'image/png, image/jpeg'"
       }
       ```
- Ensures client file upload validation handlers and anti-malware filters can be thoroughly tested against non-conforming file uploads.

### 6.181 Prometheus Metrics Route Template Normalization & Cardinality Protection (`/__mockctl/metrics`)
In high-volume automated E2E test runs and fuzzing suites capturing thousands of distinct requests, passing raw concrete URL paths (e.g. `/users/1`, `/users/2`, `/users/99999`) into Prometheus metric labels causes **Metric Cardinality Explosion**, leading to unbounded heap memory growth and Prometheus scraper buffer overruns:
- **Route Template Normalization:**
  - Mockctl normalizes metric path labels to the spec's parameterized route template:
    ```text
    http_requests_total{method="GET", path="/users/{id}", status="200"} 452
    http_request_duration_seconds_bucket{method="POST", path="/orders", status="201", le="0.05"} 120
    ```
- **Unmatched Route Bounding:**
  - Requests that do not match any registered OpenAPI route (returning 404 Not Found) are safely mapped to a static label: `path="unmatched"`.
  - Management requests are categorized under `path="/__mockctl/*"`.
- Guarantees strictly bounded label cardinality (`O(num_spec_routes)`), allowing Mockctl to run stably under infinite continuous load testing without memory leaks.

### 6.182 Query Parameter Deep Object Nested Array & Bracket Deserialization (`?filter[tags][]=`)
Modern web application frameworks (Ruby on Rails, PHP, Express `qs`, Django REST framework) serialize complex nested array filters into URL query parameters using nested bracket notation:
- **Serialization Patterns Supported:**
  1. Empty bracket arrays: `?filter[tags][]=urgent&filter[tags][]=bug` -> parsed as `filter: { tags: ["urgent", "bug"] }`.
  2. Indexed bracket arrays: `?filter[status][0]=active&filter[status][1]=pending` -> parsed as `filter: { status: ["active", "pending"] }`.
  3. Mixed nested filters: `?filter[author][name]=Alice&filter[tags][]=tech` -> parsed into structured nested Go maps and string slices.
- **MemoryStateStore Integration:**
  - When clients query stateful collections with nested bracket queries, Mockctl parses and deserializes these structures into typed Go slices and maps.
  - Feeds directly into `MemoryStateStore` set membership (`_in`) and nested path filters (`profile.role`), allowing complex UI filtering tables to query in-memory collections natively.

### 6.183 Cross-Platform Case-Insensitive `$ref` Fallback Resolver for Linux CI & Docker
OpenAPI specifications authored on case-insensitive operating systems (macOS and Windows) frequently contain subtle case mismatches in relative schema references:
- **The Cross-Platform Failure Trap:**
  - A developer on macOS writes `$ref: './schemas/User.yaml'`, but the actual file on disk is named `user.yaml`.
  - On macOS and Windows, the OS filesystem resolves this transparently.
  - When committed and pushed to a Linux CI/CD runner (GitHub Actions, GitLab CI) or Docker container, the case-sensitive Linux filesystem fails with `no such file or directory`, halting automated pipeline runs unexpectedly.
- **Mockctl Case-Insensitive Fallback Engine:**
  - When resolving a relative `$ref` file path on Linux:
    1. First attempts standard exact case resolution (`os.Stat`).
    2. If exact file does not exist:
       - Reads the parent directory via `os.ReadDir()`.
       - Performs a case-folded comparison (`strings.EqualFold`) matching the requested filename.
       - If a case-insensitive match is found (e.g. `user.yaml` for `User.yaml`):
         - Successfully loads and resolves the child schema.
         - Emits a diagnostic warning badge:
           ```text
           ⚠️  [Case Mismatch] Referenced '$ref: ./schemas/User.yaml' but file on disk is 'user.yaml'.
               Resolved case-insensitively for Linux compatibility. Please normalize file casing.
           ```
- Prevents cross-platform file system mismatches from breaking Linux CI/CD pipelines while alerting developers to normalize file casing.

### 6.184 RFC 7234 / RFC 9111 `Vary` Header Dynamic Token Merging & Cache Deduplication
HTTP caching proxies (Varnish, Cloudflare, NGINX) and browser HTTP caches evaluate the `Vary` header to determine whether a cached response can be reused for subsequent requests:
- **The Spec Variance Conflict:**
  - Mockctl Section 6.40 injects baseline `Vary: Origin, Accept-Encoding` headers when CORS and Gzip are enabled.
  - However, enterprise OpenAPI specifications frequently declare custom caching variance tokens in their response headers (e.g. `Vary: Accept, X-API-Version, X-Tenant-ID`).
  - Hardcoded overwrites drop spec-declared headers, breaking client-side caching tests.
- **Dynamic Token Merging Engine:**
  - Mockctl extracts spec-declared `Vary` tokens from `responses[status].headers.Vary`.
  - Merges them with baseline tokens (`Origin`, `Accept-Encoding`).
  - Splits tokens by comma, trims whitespace, and deduplicates them case-insensitively.
  - Emits the aggregated, normalized header:
    ```http
    Vary: Origin, Accept-Encoding, Accept, X-API-Version, X-Tenant-ID
    ```
- Guarantees 100% RFC 7234 and RFC 9111 proxy caching compliance.

### 6.185 RFC 9110 / RFC 7231 Content Negotiation Quality Factor (q-weight) Media Type Resolution
When client applications negotiate representations via the HTTP `Accept` header:
- **Weighted Quality Factors (`q` values):**
  - Clients send complex prioritized lists:
    ```http
    Accept: text/html, application/xhtml+xml, application/xml;q=0.9, application/json;q=0.8, */*;q=0.1
    ```
  - Standard RFC 9110 Section 12.5.1 dictates that each media range can declare an optional parameter `;q=` with a floating-point preference value from `0.000` to `1.000` (default: `1.0`).
- **Mockctl Priority Resolver:**
  - When an OpenAPI operation declares multiple supported response content types (e.g. `application/xml` and `application/json`):
  - Mockctl parses all `Accept` ranges and their corresponding `q` weights.
  - Sorts candidates in descending order of quality factor weight.
  - Resolves to the highest-weight representation supported by the operation contract (e.g. `application/xml` with `q=0.9` wins over `application/json` with `q=0.8`).
- **Explicit Media Exclusion (`q=0`):**
  - If a client explicitly specifies `q=0` for a media type (e.g. `Accept: application/json;q=0`), that format is explicitly forbidden.
  - If no other acceptable representation matches the operation's responses, Mockctl immediately rejects the request with RFC 9110 `406 Not Acceptable`.

### 6.186 OpenAPI Polymorphic `oneOf` / `anyOf` Mock Response Variant Selection (`Prefer: variant=` & `Prefer: oneof-index=`)
When OpenAPI operations define polymorphic response payloads using `oneOf` or `anyOf`:
```yaml
responses:
  '200':
    content:
      application/json:
        schema:
          oneOf:
            - $ref: '#/components/schemas/CreditCard'
            - $ref: '#/components/schemas/PayPal'
            - $ref: '#/components/schemas/BankTransfer'
```
- **The Polymorphic Generation Problem:**
  - By default, schema synthesizers generate the first branch (`index 0`, `CreditCard`) to maintain deterministic stability.
  - Frontend developers and QA automation suites testing alternative payment UI flows (e.g. `PayPal` or `BankTransfer`) are unable to receive the alternate schemas without mutating the OpenAPI contract.
- **Dynamic Variant Selector:**
  - Mockctl introduces explicit variant selectors:
    1. `Prefer: variant=PayPal` (or query parameter `?__variant=PayPal`)
    2. `Prefer: oneof-index=1` (or query parameter `?__oneof_index=1`)
    3. `Prefer: schema=PayPal`
  - When present, the response synthesizer selects the matching sub-schema in the `oneOf`/`anyOf` array, evaluates all inner properties, and auto-populates the `discriminator.propertyName` (if declared) with the selected subtype name.
  - If the requested variant does not exist in the polymorphic union, returns RFC 9110 `422 Unprocessable Entity {"error": "unknown polymorphic variant"}`.

### 6.187 OpenAPI `schema.default` Automatic Property Fallback Injection on Stateful Mutations
In real backend systems and ORMs (ActiveRecord, Django, Hibernate, Prisma):
- **The Missing Property Problem:**
  - An OpenAPI request body schema declares optional properties with default values:
    ```yaml
    properties:
      name: { type: string }
      status: { type: string, default: "active" }
      role: { type: string, default: "member" }
      notifications: { type: boolean, default: true }
    ```
  - When frontend developers call `POST /users` with minimal input `{"name": "Alice"}`, a real backend stores the entity with defaults populated.
  - If a mock server stores only the raw submitted JSON fields, subsequent calls to `GET /users/{id}` or `GET /users` return objects missing `status` and `role`.
  - Frontend components attempting to evaluate `user.status.toUpperCase()` will throw client-side runtime errors (`TypeError: Cannot read properties of undefined`).
- **Automatic Default Value Injection:**
  - During stateful `POST` and `PUT` resource creation:
  - Mockctl traverses the operation's request body schema.
  - For any declared property where the incoming payload omits the field but the schema specifies a non-nil `default:` value, Mockctl automatically injects the default value into the stored entity.
  - Guarantees 100% ORM behavioral fidelity and eliminates frontend undefined crashes.

### 6.188 Single Page Application (SPA) HTML5 History Routing Fallback (`--spa`)
When developers test web applications by hosting frontend production builds (React Router, Vue Router, SvelteKit, Angular) alongside mock APIs via `--static-dir ./dist`:
- **HTML5 History API Routing:**
  - Client-side routers use virtual browser URLs (e.g. `/dashboard`, `/settings/profile`, `/users/42`).
  - When a user refreshes the page on `/dashboard`, the browser issues a standard HTTP `GET /dashboard`.
  - Standard file servers return `404 Not Found` because no file named `dashboard` exists in `./dist/`.
- **The `--spa` Fallback Engine:**
  - When `--spa` (or `MOCKCTL_SPA=true`) is configured:
  - Any incoming `GET` request that:
    1. Does NOT match an OpenAPI route or internal `/__mockctl/*` endpoint,
    2. Does NOT match a physical static file on disk,
    3. Does NOT contain a file extension indicating an asset (e.g. `.js`, `.css`, `.png`),
    4. Accepts `text/html`,
  - Is transparently rewritten to serve `./dist/index.html` with `Content-Type: text/html; charset=utf-8` and `200 OK`.
  - Enables zero-friction full-stack frontend testing without needing a separate Vite or NGINX development server.

### 6.189 Interactive TTY In-Memory State Snapshot Dump Hotkey (`d` / `D`)
When developers perform exploratory UI testing against a live mock server:
- **Interactive State Snapshotting:**
  - Frontend developers interactively populate the in-memory database by submitting forms, creating complex records, and placing test orders.
  - To save this carefully crafted state as a reproducible test fixture without running a separate `curl` command or killing the process:
  - Developers can simply press `d` (or `D`) in the interactive TTY terminal.
- **Atomic Dump Pipeline:**
  - Acquires a read-lock on `MemoryStateStore`.
  - Serializes all active collections into formatted JSON.
  - Atomically writes to `mockctl-snapshot-<timestamp>.json` (or syncs to the configured `--state-file`).
  - Displays a clean visual confirmation in the terminal status line:
    `📸 [12:34:56] In-memory state snapshot dumped to 'mockctl-snapshot-20261112-123456.json' (4 collections, 28 records)`
  - Normal HTTP request processing continues uninterrupted.

### 6.190 PKS-027 / IMP-006 Admin API LAN Security & Local Authorization Token Enforcement
In accordance with [PKS-027 API Design Guidelines Section 5.1 & 5.2](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/027-API-Design-Guidelines.md#L30-L50) and [IMP-006 Phase 3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/implementation_plans/006-CLI-Wiring-And-Admin-API.md):
- **LAN Security Boundary:**
  - When running `mockctl serve` with `--host 0.0.0.0` (for testing mobile devices over WiFi or Docker container bridge networking), the `/__mockctl/*` administrative endpoints are exposed to the local network.
  - Rogue network clients could trigger state wipes (`POST /__mockctl/reset`), steal logged authorization tokens (`GET /__mockctl/requests`), or corrupt specs (`POST /__mockctl/reload`).
- **Middleware Reuse & Token Verification:**
  - Mockctl hooks into the existing `internal/runtime/admin_middleware.go:adminSecurityMiddleware`:
    1. **Loopback split (EDL-058):** loopback (`127.0.0.1`/`::1`) read-only GET admin requests are permitted without a token for local development convenience; mutating admin requests (POST/PUT/PATCH/DELETE) MUST provide a valid token, otherwise `401 Unauthorized`.
    2. **External default-deny (EDL-058):** requests from external IPs are rejected with `403 Forbidden` **even with a valid token**, unless remote access is explicitly opted in via `--admin-allow-remote` (`MOCKCTL_ADMIN_ALLOW_REMOTE`) AND a token is configured. Under that opt-in, external requests MUST provide `Authorization: Bearer <admin-token>`; missing/invalid tokens are rejected with `401 Unauthorized`, valid tokens are allowed. With no token configured, external access fails closed (`403`).
    3. Token comparison is performed using constant-time cryptographic equality (`crypto/subtle.ConstantTimeCompare`) to prevent timing side-channel attacks.
    4. `GET /__mockctl/health` is an unauthenticated carve-out returning exactly `{"status":"ok"}` (PKS-027 §6.1 v1.1).

### 6.191 PKS-027 / IMP-006 Dynamic Chaos Engineering Control API (`GET` & `PATCH /__mockctl/chaos`)
In accordance with [PKS-027 API Design Guidelines Section 6.3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/027-API-Design-Guidelines.md#L65-L75) and [IMP-006 Phase 3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/implementation_plans/006-CLI-Wiring-And-Admin-API.md):
- **The Phased Resilience Problem:**
  - Automated integration test harnesses (k6, Locust, Artillery, Cypress) execute phased resilience tests:
    - *Phase 1:* Normal baseline traffic (0% errors, 0ms latency).
    - *Phase 2:* Simulated transient outage (25% errors, 503 status).
    - *Phase 3:* Network degradation spike (1,500ms latency).
    - *Phase 4:* System recovery verification (0% errors).
  - Without dynamic runtime reconfiguration, changing chaos behavior requires restarting the mock server, disrupting ongoing HTTP client connections.
- **Headless Runtime Chaos Endpoints:**
  - Mockctl maps root-level chaos management endpoints directly to the existing `runtime.ChaosEvaluator`:
    - `GET /__mockctl/chaos`: Returns active chaos configuration JSON:
      ```json
      {
        "success": true,
        "data": {
          "error_rate": 0,
          "error_code": 500,
          "latency_ms": 0,
          "jitter_ms": 0
        }
      }
      ```
    - `PATCH /__mockctl/chaos`: Accepts JSON payload `{"error_rate": 25, "latency_ms": 1500, "error_code": 503}` and atomically updates the evaluator state under mutex protection with zero dropped connections or restarts.

### 6.192 PKS-027 / IMP-007 Live Real-Time Server-Sent Events Telemetry Stream (`GET /__mockctl/events`)
In accordance with [PKS-027 API Design Guidelines Section 6.4](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/027-API-Design-Guidelines.md#L76-L85) and [IMP-007 Real-Time SSE Events](file:///data/data/com.termux/files/home/chatgpt/Mockctl/implementation_plans/007-Real-Time-SSE-Events.md):
- **Push vs Poll Observability:**
  - End-to-end test runners (Playwright, Cypress) and terminal dashboards observing API activity traditionally poll `GET /__mockctl/requests` in tight loops, introducing CPU churn and assertion timing races.
- **Existing SSE Pipeline Reuse:**
  - `mockctl serve` maps `GET /__mockctl/events` directly to the production-tested `internal/runtime/admin_sse.go:handleSSEEvents` backed by `internal/runtime/broker.go`:
    1. Returns standard streaming headers: `Content-Type: text/event-stream`, `Cache-Control: no-cache, no-transform`, `X-Accel-Buffering: no`.
    2. Streams real-time event blocks formatted as `event: <EventType>\ndata: <JSON>\n\n`.
    3. Emits 2-second periodic heartbeats (`event: heartbeat\ndata: {}\n\n`) to prevent proxy timeout closures.
    4. Enforces a strict connection semaphore (max 5 concurrent SSE listeners) and drains channels on client disconnects with zero goroutine leaks (`goleak` verified).

### 6.193 Automated Asynchronous Webhook Delivery Retries & Exponential Backoff Simulation
When Mockctl dispatches simulated webhooks (from OpenAPI `callbacks:` or `POST /__mockctl/webhooks/subscribe`):
- **Consumer Startup Glitches:**
  - In CI/CD pipelines, webhook receiver containers often experience cold-start latency, returning temporary `502 Bad Gateway`, `503 Service Unavailable`, or connection timeouts during the first few seconds of testing.
  - Standard mock servers drop events immediately on first failure, causing false-negative test failures.
- **Resilient Retry Loop:**
  - Configurable via `--webhook-retries <count>` (default: `3`) or `MOCKCTL_WEBHOOK_RETRIES`.
  - If a webhook POST receives a network timeout, connection refused, or HTTP 5xx response:
    1. Schedules retry attempt 1 after 500ms.
    2. Schedules retry attempt 2 after 1,000ms.
    3. Schedules retry attempt 3 after 2,000ms.
  - Successful deliveries terminate the retry loop immediately.
  - Every attempt (with timestamp, target URL, response status, and duration) is journaled in `GET /__mockctl/requests`, allowing test suites to verify consumer retry handling and idempotency keys.

### 6.194 OpenAPI Server URL Template Variables CLI Overrides (`--server-var`)
OpenAPI 3.x specifications frequently declare parameterized server URLs:
```yaml
servers:
  - url: https://{tenant}.api.example.com:{port}/api/{version}
    variables:
      tenant:
        default: demo
        enum: [demo, staging, sandbox]
      port:
        default: "443"
      version:
        default: v1
```
- **The CLI Override Need:**
  - By default, Mockctl substitutes the spec's `default` value (yielding `/api/v1`).
  - When frontend developers want to test against the `sandbox` tenant or `v2` API version, modifying the OpenAPI contract file is anti-pattern and risks accidental git commits.
- **Dynamic Parameter Substitution:**
  - Mockctl accepts repeatable CLI flags: `--server-var <key>=<value>` (e.g. `--server-var tenant=sandbox --server-var version=v2`).
  - `internal/app/serve_loader.go` resolves server variables with strict precedence:
    `CLI --server-var` > `MOCKCTL_SERVER_VARS` > `server.Variables[key].Default`.
  - Validates that user-supplied values conform to declared `enum:` arrays if present, logging a helpful warning on mismatches.

### 6.195 Strict CORS Allowed Origins Whitelist Validation (`--cors-origins`)
In enterprise security architectures and production SPAs:
- **The Permissive CORS Limitation:**
  - Mockctl's default CORS middleware dynamically echoes the request `Origin` header (`Access-Control-Allow-Origin: <origin>`).
  - While ideal for frictionless local prototyping, security engineers and frontend QA suites cannot verify whether their application correctly blocks requests from unauthorized cross-origin sites (e.g. `https://malicious-site.com`).
- **Whitelist Enforcement Engine:**
  - Configurable via `--cors-origins <csv>` (e.g. `--cors-origins "http://localhost:3000,https://app.example.com"`).
  - When configured, `mockCorsMiddleware` strictly validates incoming `Origin` against the parsed whitelist:
    1. If `Origin` matches a whitelisted entry: Sets `Access-Control-Allow-Origin: <origin>` and `Access-Control-Allow-Credentials: true`.
    2. If `Origin` is NOT whitelisted:
       - For standard requests: Omits all `Access-Control-Allow-*` response headers.
       - For preflight `OPTIONS` requests: Immediately rejects the request with RFC 9110 `403 Forbidden` (`{"error": "Origin not allowed by CORS policy"}`), validating browser security policies.

### 6.196 Docker/Alpine Built-in Fallback MIME Table for Static Assets (`.wasm`, `.mjs`, `.woff2`, `.webp`, `.svg`)
In minimal Docker containers (e.g. `alpine:latest`, `distroless`, or scratch):
- **The Missing `/etc/mime.types` Problem:**
  - Standard Go `http.FileServer` relies on the host operating system MIME database (typically `/etc/mime.types` or system mailcap files) via `mime.TypeByExtension`.
  - Minimal container images intentionally omit these system packages to keep images lightweight (<10MB).
  - Consequently, modern web assets like WebAssembly (`.wasm`), ECMAScript modules (`.mjs`), modern fonts (`.woff2`), modern images (`.webp`), and vector graphics (`.svg`) fall back to `application/octet-stream`.
  - Modern web browsers refuse to execute `.wasm` or import `.mjs` modules when served as `application/octet-stream` due to strict MIME type checking (`TypeError: Failed to execute 'compile' on 'WebAssembly': Incorrect response MIME type`).
- **Built-in Fallback MIME Registry:**
  - Mockctl registers an embedded fallback map inside static asset handlers before serving:
    - `.wasm` -> `application/wasm`
    - `.mjs` -> `text/javascript; charset=utf-8`
    - `.js` -> `text/javascript; charset=utf-8`
    - `.woff2` -> `font/woff2`
    - `.woff` -> `font/woff`
    - `.webp` -> `image/webp`
    - `.svg` -> `image/svg+xml`
    - `.json` -> `application/json`
  - Guarantees seamless local and containerized SPA execution without requiring external OS packages.

### 6.197 CI/CD Process Lifecycle Management via PID File (`--pid-file`)
In CI/CD automation pipelines (GitHub Actions, GitLab CI, Jenkins):
- **The Process Cleanup Challenge:**
  - Background daemonized servers (`mockctl serve &`) require deterministic process identification to avoid orphan processes or port collisions in subsequent build steps.
  - Relying on `pgrep mockctl` or `lsof -i :<port>` is fragile when multiple jobs or containers run on shared runners.
- **Atomic PID File Management:**
  - Mockctl accepts `--pid-file <path>` (e.g. `--pid-file /tmp/mockctl.pid` or `MOCKCTL_PID_FILE`).
  - On startup, after successfully binding ports, Mockctl atomically writes the current process ID (`os.Getpid()`) to the specified file path.
  - Registers a deferred cleanup hook on graceful shutdown (SIGINT, SIGTERM, or `--max-duration`) to remove the PID file.
  - Enables CI scripts to reliably execute `kill -TERM $(cat /tmp/mockctl.pid)` in cleanup traps.

### 6.198 Explicit Custom Environment File Loading (`--env-file`)
In multi-stage testing and local developer workflows:
- **Environment Isolation Challenge:**
  - Different test profiles (e.g., `.env.test`, `.env.staging`, `.env.ci`) often require distinct configuration parameters (custom ports, proxy targets, admin tokens, seed fixtures).
  - While Mockctl automatically loads `.env` from the current working directory, developers cannot easily switch environments without renaming files or prefixing every CLI command.
- **Explicit File Loading Hierarchy:**
  - Mockctl supports `--env-file <path>` (or `MOCKCTL_ENV_FILE`).
  - When specified, Mockctl bypasses default `.env` discovery and loads key-value pairs directly from the target path.
  - Maintains strict 12-factor precedence:
    `CLI Flags` > `Shell Environment Variables` > `Custom .env File (--env-file)` > `Default .env File` > `Built-in Defaults`.
  - Missing custom `.env` files trigger an immediate descriptive error on startup (Exit Code 2).

### 6.199 OpenAPI Numeric Integer Strictness & Range Bounds (`format: int32` / `int64`) in Strict Mode
In backend and API contract testing:
- **Loose Type Coercion Gap:**
  - JSON does not distinguish integers from floating-point numbers (both are IEEE 754 double precision floats).
  - Many mock servers accept `42.5` or `1e6` for an OpenAPI schema property defined as `type: integer`.
  - Furthermore, OpenAPI specifies standard integer formats: `int32` (signed 32-bit integer: $-2^{31}$ to $2^{31}-1$) and `int64` (signed 64-bit integer: $-2^{63}$ to $2^{63}-1$).
  - When frontend applications send fractional floats or integer overflows to real compiled backends (Go, Java, Rust), the backend rejects them with unmarshaling errors.
- **Strict Integer Validation Engine:**
  - When `--strict` mode is enabled:
    1. **Fractional Number Rejection:** If `type: integer`, payload values with fractional parts (e.g. `42.5`) are immediately rejected with RFC 9110 `422 Unprocessable Entity` / `400 Bad Request`.
    2. **`format: int32` Bounds Checking:** Validates that integer values fit within $[-2,147,483,648 \text{ to } 2,147,483,647]$.
    3. **`format: int64` Bounds Checking:** Validates that integer values fit within $[-9,223,372,036,854,775,808 \text{ to } 9,223,372,036,854,775,807]$.

### 6.200 Dynamic Template Macro Interpolation in OpenAPI Custom Response Headers
In complex API mocking scenarios:
- **Static vs Dynamic Header Limitations:**
  - OpenAPI specifications frequently define custom response headers (e.g., `X-Correlation-ID`, `X-Request-ID`, `ETag`, `X-Timestamp`, `X-Trace-User`).
  - Standard mock engines only return static values or schema defaults for response headers.
- **Dynamic Response Header Interpolation:**
  - Mockctl extends its dynamic template macro engine (`{{$uuid}}`, `{{$isoTimestamp}}`, `{{$timestamp}}`, `{{$randomInt}}`, `{{$request.header.<name>}}`, `{{$request.query.<name>}}`, `{{$request.path.<name>}}`) to all spec-defined and custom response headers.
  - Example: A spec response header defined as `X-Correlation-ID: {{$request.header.X-Request-ID}}` will dynamically mirror the incoming client request ID, or generate a fresh UUID via `{{$uuid}}` if omitted.

### 6.201 RFC 9112 HTTP Header Control Character Sanitization & Smuggling Defense (CWE-113)
In modern web infrastructure and microservices:
- **HTTP Response Splitting & Request Smuggling Vulnerability:**
  - Malicious or malformed HTTP requests containing Carriage Return (`\r`), Line Feed (`\n`), or NULL (`\0`) bytes in header names or header values can trick reverse proxies, edge caches, and CDNs into misinterpreting message boundaries (CWE-113).
  - RFC 9112 Section 5.1 explicitly forbids control characters in field lines and field values.
- **Strict Header Sanitization Guard:**
  - Mockctl's gateway and early middleware inspect all incoming HTTP request headers.
  - If any header name or value contains `\r`, `\n`, or `\0`, Mockctl immediately terminates the request with RFC 9110 `400 Bad Request` (`{"error": "RFC 9112 Violation: Header contains illegal control characters"}`).
  - Protects internal mock runtime and any chained downstream reverse proxies (`--proxy-fallback`) against request smuggling and cache poisoning.

### 6.202 Deterministic Route Specificity Sorting & Parameter Shadowing Guard (Static > Param > Catch-All)
In REST API specifications and microservice routers:
- **The Route Shadowing & Map Randomness Problem:**
  - OpenAPI specifications frequently define overlapping routes at the same hierarchical depth, such as static routes alongside parameterized sibling routes (e.g. `GET /users/me` and `GET /users/{id}`, or `/files/config.json` and `/files/{path*}`).
  - In Go, iterating over map keys (`for path, item := range spec.Paths`) produces a non-deterministic, deliberately randomized iteration order on every process boot.
  - If routes are mounted to Chi or the internal dispatcher in arbitrary map order, `/users/{id}` may be registered before `/users/me` on certain runs, causing the parameterized handler to swallow `/users/me` (extracting `id="me"`), resulting in broken test suites and inconsistent local behavior.
- **Deterministic Route Specificity Sorter:**
  - Before registering any route handler into Chi or `ProjectGateway`, Mockctl extracts and sorts all OpenAPI paths according to a strict specificity hierarchy:
    1. **Static Segment Count (Descending):** Paths with more exact literal segments take highest precedence (`/users/me` precedes `/users/{id}`).
    2. **Parameterized Segment Count (Ascending):** Paths with fewer variable substitutions precede paths with more variables (`/orgs/{orgId}/users/admin` precedes `/orgs/{orgId}/users/{userId}`).
    3. **Wildcard / Catch-All Count (Ascending):** Catch-all routes (`/{proxy+}` or `/*`) are relegated to lowest matching priority.
    4. **Lexicographical Tie-Breaking:** Identical specificity scores break ties via deterministic alphabetical sorting.
  - Guarantees 100% reproducible route registration and eliminates route shadowing bugs across all OS platforms and CI/CD runs.

### 6.203 ECMA-262 Regex Lookaround Compatibility & Go RE2 Graceful Fallback Guard
In enterprise OpenAPI specifications:
- **The Engine Dialect Disconnect:**
  - The OpenAPI 3.0 and 3.1 specifications require string `pattern` definitions to conform to ECMA-262 (JavaScript) regular expressions.
  - Development teams frequently write complex validation patterns utilizing positive/negative lookaheads or lookbehinds (e.g. `^(?=.*[a-z])(?=.*[A-Z])(?=.*\d)[a-zA-Z\d]{8,}$` for password complexity).
  - Go's standard library `regexp` package is built on Google's RE2 engine, which intentionally rejects all lookaround assertions with a compilation error: `error parsing regexp: invalid or unsupported Perl syntax: (?=`.
  - When mock servers compile schema patterns using Go's standard `regexp`, they panic, return `500 Internal Server Error`, or reject 100% of incoming valid requests.
- **ECMA-262 Regex Engine & Resilient Fallback:**
  - Mockctl evaluates string `pattern` assertions using the ECMA-262 compatible regex engine (`github.com/dlclark/regexp2`).
  - If a schema pattern triggers an unsupported syntax condition under standard RE2:
    1. Mockctl logs a clear DX warning: `⚠️ [Regex Warning] Schema pattern '%s' uses ECMA-262 lookaround unsupported by standard RE2. Evaluated via ECMA-262 engine.`
    2. Enforces string constraints (`minLength`, `maxLength`, `format`) and payload validation without throwing internal server panics.
    3. In mock response data generation, safely synthesizes valid alphanumeric strings fulfilling length requirements.

### 6.204 OpenAPI Query Parameter `schema.default` Fallback in Stateful Filtering & Slicing
In REST collection endpoints:
- **Omitted Parameter Defaulting Gap:**
  - OpenAPI specifications routinely declare default values for operation query parameters (e.g. `limit` default `20`, `page` default `1`, `status` default `"active"`).
  - When client applications or test runners issue simple collection queries like `GET /users` without query parameters:
  - If a mock server only inspects explicit URL query tokens, it fails to apply the author's specified defaults, returning all records (ignoring pagination limits) or returning unfiltered inactive records.
- **Query Parameter Default Fallback Evaluator:**
  - Prior to stateful collection querying, sorting, and pagination slicing:
  - Mockctl iterates over all declared `in: query` parameters for the matched operation.
  - If a declared parameter is absent from the incoming `r.URL.Query()`, but its OpenAPI schema specifies a `default:` value:
    1. Mockctl automatically injects the default value into the query evaluation context.
    2. Slices in-memory collections according to the contract's default pagination limit (e.g. `limit: 20`).
    3. Filters records by default field values (e.g. `status: "active"`).
  - Ensures client applications omitting optional parameters receive the exact contract-specified default view.

### 6.205 Boolean Query Parameter Flag-Style Presence Coercion (`?active` without `=true`)
In web applications, CLI clients, and curl commands:
- **The Empty Value Query Flag Problem:**
  - Developers and client libraries frequently append boolean query flags without an explicit assignment (e.g. `GET /users?active` or `GET /posts?published&archived=false`).
  - In Go's `net/http`, `r.URL.Query().Get("active")` returns an empty string (`""`), even though `r.URL.Query().Has("active")` returns `true`.
  - When `--strict` mode or query filtering attempts `strconv.ParseBool("")`, it fails with a syntax error, causing the mock server to reject valid requests with an unnecessary `400 Bad Request`.
- **Flag-Style Presence Coercion Engine:**
  - When validating or deserializing query parameters where the OpenAPI schema specifies `type: boolean`:
    1. If the parameter key exists in the query string and its value is empty (`?active` or `?active=`), Mockctl coerces the value to boolean `true`.
    2. If the value is explicitly `"true"`, `"1"`, `"yes"`, or `"on"`, it resolves to `true`.
    3. If the value is explicitly `"false"`, `"0"`, `"no"`, or `"off"`, it resolves to `false`.
  - Eliminates false-positive validation errors for standard URL flag conventions.

### 6.206 Dynamic Response Header Case-Insensitive Canonicalization & Deduplication (RFC 9110)
In HTTP/1.1 and HTTP/2 wire protocol handling:
- **Case Sensitivity Desynchronization:**
  - RFC 9110 Section 5.3 explicitly dictates that HTTP field names are case-insensitive (`x-request-id` equals `X-Request-Id`).
  - In complex mocking setups, response headers originate from multiple layers: OpenAPI response specifications (`X-Request-Id`), CLI flags (`--header "x-request-id: abc"`), and runtime middlewares (`traceparent`, `ETag`, `Vary`).
  - If headers are injected using raw map keys with differing casing, HTTP/1.1 serializers emit duplicate conflicting header lines over the socket (`x-request-id: abc` alongside `X-Request-Id: def`), causing downstream proxies and SDKs to malfunction.
- **Canonicalization & Precedence Hierarchy:**
  - Before writing headers to the client response, Mockctl normalizes all header keys using `http.CanonicalHeaderKey()`.
  - When colliding keys exist, Mockctl enforces strict precedence:
    `Per-Request Overrides (Prefer: header=)` > `CLI Flags (--header)` > `Spec-Declared Response Headers` > `Internal Middleware Defaults`.
  - Special multi-token headers (such as `Vary`) are merged and deduplicated, guaranteeing single, clean, RFC 9110-compliant header lines.

### 6.207 JSON Large Integer Precision Guard (`json.Decoder.UseNumber()` for Snowflake IDs & 64-bit BIGINTs)
In distributed microservices and modern database architectures:
- **IEEE 754 Float64 Truncation Vulnerability:**
  - Standard JSON does not distinguish between integer and floating-point types.
  - When Go's standard `encoding/json` decodes arbitrary JSON payloads into `map[string]any`, it unmarshals all numeric values as `float64` by default.
  - IEEE 754 64-bit floats possess only 53 bits of significand precision. Consequently, integers exceeding $2^{53} - 1$ ($9,007,199,254,740,991$) — such as Twitter/Discord Snowflake IDs, 64-bit database BIGINTs (`1234567890123456789`), and nanosecond epoch timestamps — silently lose precision (e.g. `9007199254740993` is corrupted to `9007199254740992`).
  - This causes primary key lookups, entity updates, and test assertions in stateful mock databases to fail mysteriously.
- **Lossless Precision Engine (`json.Number`):**
  - All JSON decoders across Mockctl's request ingestion pipeline, state store persistence, and request journaling explicitly invoke `decoder.UseNumber()`.
  - Numbers are retained as raw `json.Number` string representations until explicitly converted.
  - 64-bit integers in stateful records and request bodies remain 100% bit-accurate across serialization boundaries, guaranteeing full compatibility with Snowflake IDs and enterprise databases.

### 6.208 JSON Schema `multipleOf` Floating-Point Epsilon Tolerance Guard
In financial, e-commerce, and measurement schemas:
- **The Binary Floating-Point Modulo Bug:**
  - OpenAPI schemas routinely define decimal step constraints on numeric fields (e.g. `price: { type: number, multipleOf: 0.01 }` for currency, or `rating: { type: number, multipleOf: 0.1 }`).
  - Standard IEEE 754 floating-point arithmetic cannot represent decimal fractions like `0.1` or `0.01` with exact binary precision.
  - In Go, calling `math.Mod(0.3, 0.1)` does NOT return `0.0`; it returns `0.09999999999999998`. Similarly, `math.Mod(19.99, 0.01)` produces `0.00999999999999801`.
  - When naive mock server validators test `math.Mod(val, step) == 0`, valid client payloads (e.g. `{"price": 19.99}`) are falsely rejected with RFC 9110 `422 Unprocessable Entity` ("19.99 is not a multiple of 0.01").
- **Epsilon Tolerance & Decimal Scaling Evaluator:**
  - For non-integer `multipleOf` checks in `--strict` mode, Mockctl applies floating-point tolerance arithmetic:
    1. Computes the raw division quotient: `quotient = val / step`.
    2. Rounds to nearest integer: `rounded = math.Round(quotient)`.
    3. Evaluates error delta: `diff = math.Abs(val - (rounded * step))`.
    4. Accepts if `diff < 1e-9 || math.Abs(diff - step) < 1e-9`.
  - Eliminates false-positive validation crashes on decimal prices, ratings, and quantities without compromising constraint integrity.

### 6.209 HTTP Parameter Pollution (HPP) Defense in Strict Mode (CWE-235)
In enterprise application security and API contract validation:
- **The Multiple-Value Query Injection Vulnerability:**
  - Client requests may supply duplicate query parameter keys (e.g. `GET /users?id=100&id=200` or `?role=user&role=admin`).
  - Standard Go `net/http` silently reads the first occurrence (`"100"`), masking the pollution from the developer.
  - However, in production microservices and downstream frameworks (Node.js/Express, Ruby on Rails, PHP), repeated keys are parsed into arrays (`["100", "200"]`), causing unexpected type unmarshaling crashes or security filter bypasses (CWE-235).
- **Strict Parameter Pollution Guard:**
  - In `--strict` mode, Mockctl inspects the raw query values map `r.URL.Query()`:
  - If an operation parameter schema declares a scalar primitive (`type: string`, `type: integer`, `type: number`, `type: boolean`) and does NOT declare `type: array`:
    - If `len(r.URL.Query()[paramName]) > 1`:
    - Mockctl immediately terminates the request with RFC 9110 `400 Bad Request` (`{"error": "Parameter Pollution: Non-array parameter '" + paramName + "' received multiple values"}`).
  - Alerts frontend engineers and QA test runners to accidental query string duplication bugs prior to staging deployment.

### 6.210 Reverse Proxy Forwarded Header Translation for Dynamic Absolute URLs (RFC 7239 & `X-Forwarded-*`)
In containerized cloud platforms, Kubernetes ingresses, and API gateways:
- **The Internal Container Socket Address Leak:**
  - Mockctl frequently runs within Docker or Kubernetes behind reverse proxies (Nginx, Traefik, AWS ALB, ngrok) terminating TLS at `https://api.dev.company.com/`, forwarding traffic internally to `http://10.244.0.15:8080/`.
  - When Mockctl synthesizes absolute URLs:
    1. Redirection / Creation `Location: https://api.dev.company.com/users/42`
    2. RFC 8288 pagination `Link: <https://api.dev.company.com/users?page=2>; rel="next"`
    3. Interactive OpenAPI documentation console base URL (`GET /__mockctl/docs`)
  - If Mockctl inspects only the local socket (`r.Host`), it emits internal un-routable container addresses (`http://10.244.0.15:8080/users/42`), breaking external browsers and E2E automation suites.
- **RFC 7239 & Forwarded Translation Engine:**
  - Mockctl dynamically resolves client-facing scheme, host, and port:
    1. First checks RFC 7239 standard `Forwarded` header (`Forwarded: proto=https;host=api.dev.company.com`).
    2. Falls back to legacy de-facto headers: `X-Forwarded-Proto` (or `X-Forwarded-Scheme`) and `X-Forwarded-Host` (with optional `X-Forwarded-Port`).
    3. If headers are absent, falls back to `r.Host` and local server scheme.
  - Guarantees 100% accurate, routable absolute URLs across cloud and ingress boundaries.

### 6.211 OpenAPI Extended String Formats (`uri-reference`, `duration`, `iri`, `iri-reference`)
In modern OpenAPI 3.1 and JSON Schema specifications:
- **Extended Format Semantic Disconnect:**
  - Standard JSON Schema defines semantic string formats beyond basic `uri` and `date-time`:
    - `format: uri-reference` (RFC 3986): Allows relative URI references (e.g. `/api/v1/users/42`, `../avatar.png`, `?page=2`). If validated as strict `uri`, relative paths are erroneously rejected because they lack a URI scheme (`http://`).
    - `format: duration` (ISO 8601 Duration): Validates standard duration expressions (e.g. `P3Y6M4DT12H30M5S`, `PT15M`, `P1D`), critical for subscription billing, rate limiting, and cache TTL contract testing.
    - `format: iri` and `format: iri-reference` (RFC 3987): Validates Internationalized Resource Identifiers containing Unicode multilingual characters (e.g. `https://उदाहरण.परीक/रूट`).
- **Extended Format Validator Matrix:**
  - In `--strict` mode, Mockctl extends its semantic format engine:
    1. `uri-reference`: Validates via `url.Parse(val)` without enforcing `u.Scheme != ""`.
    2. `duration`: Validates against ISO 8601 duration regex `^P(?:\d+Y)?(?:\d+M)?(?:\d+D)?(?:T(?:\d+H)?(?:\d+M)?(?:\d+(?:\.\d+)?S)?)?$`.
    3. `iri` & `iri-reference`: Validates RFC 3987 Internationalized Resource Identifier syntax.
  - Ensures complete semantic validation parity across all OpenAPI 3.1 contract formats.

### 6.212 Stateful In-Memory Collection Multi-Field Compound Sorting (`?sort=field1:asc,field2:desc`)
In data-intensive enterprise web applications (React DataGrid, TanStack Table, AG Grid):
- **Single-Field Sort Limitation:**
  - Mockctl's default query engine supports singular sorting (`?sort=status&order=asc`).
  - Real-world reporting and data tables allow sorting across multiple columns simultaneously (e.g. primary sort by `status:asc`, secondary tie-breaking sort by `createdAt:desc`).
  - When automated UI test suites verify multi-column sorting stability, single-field engines fail to resolve secondary ordering, resulting in mismatched test assertions.
- **Compound Multi-Key Sort Engine:**
  - Mockctl supports comma-delimited compound sort parameters:
    - Syntax: `?sort=status:asc,createdAt:desc` (or unary sign notation: `?sort=+status,-createdAt`).
  - When ordering in-memory collections, Mockctl evaluates records sequentially across each sort directive:
    1. Compares primary field (`status`). If values differ, returns sorted order.
    2. If primary field values are equal (tie), evaluates secondary field (`createdAt`).
    3. Continues across all declared directives before falling back to entity primary key (`id`).
  - Delivers relational database sorting fidelity directly in ephemeral memory.

### 6.213 Deterministic Pseudo-Random Collection Shuffling (`Prefer: shuffle` / `?__shuffle=true`)
In frontend integration and UI component testing:
- **Testing Shuffled & Unordered Response Resilience:**
  - Frontend developers testing infinite scroll lists, pagination boundary edge cases, and client-side table sorting need to verify that their application gracefully handles varying record orders without mutating baseline fixtures or re-seeding the database.
- **Deterministic Fisher-Yates Shuffler:**
  - Supports RFC 7240 header `Prefer: shuffle` or URL query parameter `?__shuffle=true`.
  - When present on stateful `GET /collection` requests:
    1. Fetches the filtered collection slice.
    2. Applies an in-place Fisher-Yates shuffle algorithm initialized from Mockctl's active PRNG (`opts.Seed`).
    3. Returns the shuffled slice to the client.
  - **Deterministic Reproducibility:** Because the shuffle utilizes the deterministic PRNG, test runs executed with identical `--seed` values receive identical shuffled orders, enabling reproducible automated bug reproduction.

### 6.214 RFC 9110 Request URI Length Bounding Guard (`414 URI Too Long` & CWE-400)
In web infrastructure and REST API security:
- **The Unbounded Request URI Vulnerability:**
  - Malicious clients, misconfigured scripts, or crawler bots can emit massively oversized query strings or recursive path traversal attempts (e.g. 20KB–50KB URIs).
  - Processing unbounded URIs triggers severe CPU spikes in router regular expression evaluators, causes excessive heap allocation in access loggers, and can lead to denial-of-service (CWE-400 Resource Exhaustion).
- **Fast-Fail 8KB Bounding Engine:**
  - In early Chi middleware before path routing or request body processing:
  - Mockctl checks `len(r.RequestURI)` against a standard safe limit of 8192 bytes (8KB).
  - If `len(r.RequestURI) > 8192`:
    - Mockctl immediately halts request processing and returns RFC 9110 `414 URI Too Long` (`{"error": "Request URI exceeds maximum allowed length of 8192 bytes"}`).
  - Protects internal memory buffers, tracing engines, and downstream reverse proxies against URI memory exhaustion attacks.

### 6.215 Unix Domain Socket (UDS) Server Listener Mode (`--socket` & `MOCKCTL_SOCKET`)
In high-density CI/CD environments (GitHub Actions, GitLab CI, Jenkins) and containerized sidecars:
- **TCP Port Collision & Firewall Restrictions:**
  - Running parallel headless mock servers on shared CI runners frequently causes TCP port conflicts and socket exhaustion, while Docker network bridge firewalls can block loopback ports.
- **IPC Unix Domain Socket Engine:**
  - Configurable via `--socket <path>` (e.g. `--socket /tmp/mockctl.sock` or `MOCKCTL_SOCKET=/tmp/mockctl.sock`).
  - When configured:
    1. Binds an IPC Unix domain socket listener (`net.Listen("unix", socketPath)`).
    2. Enforces safe Unix file permissions (`0660` or `0600`).
    3. Guarantees sub-millisecond IPC communication with zero network stack overhead.
    4. Registers a deferred cleanup hook to unlink and remove the socket file upon graceful shutdown (SIGINT, SIGTERM, or `--max-duration`).
  - Native support across `curl --unix-socket /tmp/mockctl.sock http://localhost/users`, Node.js (`http.request({ socketPath: ... })`), and Python test harnesses.

### 6.216 Dynamic Template Macro Deep Nested Path & Array Index Resolution (`{{$request.body.items[0].id}}` & JSON Pointer)
In complex enterprise API mocking and event simulation:
- **Flat Macro Limitation on Hierarchical Payloads:**
  - Real-world REST APIs frequently ingest nested JSON objects and arrays of items (e.g. `{"order": {"items": [{"id": "item-99", "sku": "WIDGET-1"}]}}`).
  - Standard flat key lookups (`m["order.items[0].id"]`) fail on structured JSON trees, returning empty strings and breaking mock responses that need to echo submitted item identifiers.
- **Deep Dotted Path & RFC 6901 JSON Pointer Evaluator:**
  - Mockctl extends request body template macros (`{{$request.body.<path>}}`):
    1. **Dotted Array Bracket Notation:** Supports paths like `{{$request.body.order.items[0].id}}` and `{{$request.body.user.profile.name}}`.
    2. **RFC 6901 JSON Pointer Syntax:** Supports pointer paths like `{{$request.body#/order/items/0/id}}`.
  - Recursively traverses parsed JSON objects and slices, dynamically extracting and stringifying matching primitive values into the mock response.

### 6.217 RFC 9110 Content Negotiation Media Range Specificity Tie-Breaking (`type/subtype` > `type/*` > `*/*`)
In HTTP content negotiation and browser representation selection:
- **The Equal Quality Weight Ambiguity:**
  - Standard browser `Accept` headers frequently list media ranges sharing identical `q` factor weights (e.g. `Accept: text/*, text/plain` with default `q=1.0`, or `Accept: application/json;q=0.9, */*;q=0.9`).
  - Sorting solely by `q` weight leaves tie-breaking non-deterministic, risking wildcard matches (`*/*`) overshadowing specific formats.
- **Media Range Specificity Score (RFC 9110 Section 12.5.1):**
  - When candidate representations share equal quality factor weights, Mockctl calculates a Media Range Specificity Score:
    1. **Exact Type and Subtype with Parameters:** `application/json;charset=utf-8` (Score: 3)
    2. **Exact Type and Subtype:** `application/json` (Score: 2)
    3. **Subtype Wildcard:** `application/*` (Score: 1)
    4. **Global Wildcard:** `*/*` (Score: 0)
  - Higher specificity scores break quality factor ties, guaranteeing that explicit requested formats (`application/json`) take precedence over generic wildcards.

### 6.218 OpenAPI Schema Primary Key Vendor Extension (`x-primary-key` & `x-pk`)
In stateful CRUD simulation and schema design:
- **Generic Path Parameter Ambiguity:**
  - REST route paths frequently use generic parameter identifiers (e.g. `GET /inventory/{itemId}` or `PUT /catalog/{resourceId}`).
  - However, the underlying resource schema's true unique business key may be `sku`, `code`, or `order_number`.
  - Relying solely on path parameter names forces developers to rename REST routes or corrupts in-memory record indexing.
- **Explicit Primary Key Vendor Extensions:**
  - Mockctl inspects OpenAPI schema definitions for `x-primary-key` or `x-pk` (e.g. `x-primary-key: "sku"`).
  - When present on a resource schema:
    1. Overrides path parameter name deduction and designates the specified field as the primary key.
    2. Indexes in-memory state collections using the declared business key.
    3. Uses the declared key for auto-generation, filtering, and cascading referential integrity lookups.

### 6.219 Schema Property-Level `default:` Precedence in Fake Response Generation
In contract-first API mocking and schema synthesis:
- **Random Fake Generation vs Contract Intent:**
  - When mock endpoints fall back to Tier 8 (fake generator fallback) because no explicit response example is defined:
  - If a schema property specifies a declared `default:` value (e.g. `role: { type: string, default: "member" }` or `tier: { type: string, default: "free" }`), standard fake generators synthesize random words (e.g. generating `"Astronaut"` instead of `"member"`).
  - Frontend test suites expecting valid initial default roles or statuses break unnecessarily.
- **Property-Level Default Priority Engine:**
  - In the fake generator fallback pipeline:
    1. For each schema property, Mockctl checks for a declared `default:` attribute before invoking random generators.
    2. If `default:` is present, Mockctl emits the contract default value directly.
    3. If `enum:` is present without `default:`, Mockctl deterministically selects the 0th enum value.
    4. Only when both `default:` and `enum:` are absent does Mockctl fall back to dynamic fake generation (`gofakeit`).
  - Produces deterministic, contract-accurate mock responses aligning with the API author's architectural design.

### 6.220 Singular-to-Array Query Parameter Auto-Wrapping in Strict Schema Validation
In OpenAPI 3.0 and 3.1 specifications, collection filtering endpoints frequently declare array query parameters with the default form style (e.g. `tags: { type: array, items: { type: string } }` with `style: form, explode: true`):
- **Web Client Ergonomics Issue:**
  - Modern HTTP clients (Axios, Fetch, cURL, Angular HttpClient) emit repeated keys when multiple values are passed (`?tags=urgent&tags=bug`), which Go's `net/http` parses into `r.URL.Query()["tags"] = []string{"urgent", "bug"}`.
  - However, when a client filters by a single value, serializes from UI form state, or passes a single item, it frequently emits a singular query parameter: `?tags=urgent`.
  - In `--strict` schema validation mode, naive parsers treat `tags` as a scalar string `"urgent"` rather than an array. Strict schema validation engines expecting an array type reject the request with `422 Unprocessable Entity` or `400 Bad Request` (`"Field 'tags': expected array, got string"`), causing widespread developer friction and false-positive test failures.
- **Architectural Auto-Wrapping Pipeline:**
  - When evaluating incoming request query parameters against the OpenAPI operation schema in `--strict` mode:
    1. Mockctl inspects the declared parameter definition: if `in: query`, `schema.type == "array"`, and serialization style is `form` with `explode: true`:
    2. Mockctl checks the incoming query map value. If the client provided a single scalar string (e.g. `"urgent"` or a single element slice):
    3. Mockctl automatically normalizes and wraps the scalar value into a typed Go slice `[]any{"urgent"}` before executing JSON schema validation.
    4. Collection filtering engines (`MemoryStateStore.FindAll`) receive the wrapped slice and correctly execute array inclusion filters (`WHERE tags CONTAINS "urgent"`).
  - Eliminates false validation crashes on single-item array query filters while strictly maintaining schema boundary validation for invalid element types.

### 6.221 RFC 9110 Future Date Clock Skew Defense in `If-Modified-Since` Cache Revalidation
RFC 9110 Section 13.1.3 ("If-Modified-Since") standardizes HTTP-date conditional cache revalidation semantics between clients, caches, and origin servers:
- **The Future-Date Caching Desync Vulnerability:**
  - RFC 9110 Section 13.1.3 explicitly mandates:
    > *"A recipient MUST ignore the If-Modified-Since header field if the received field-value is not a valid HTTP-date, or if the specified date is in the future."*
  - In multi-host developer setups, CI runners, and virtualized container environments, client system clocks frequently drift ahead of server clocks by seconds or minutes.
  - If a client issues `GET /resource` with an `If-Modified-Since` timestamp that is in the future compared to Mockctl's server clock, a naive revalidation check (`since >= entity.LastModified`) evaluates to `true` and returns RFC 9110 `304 Not Modified`.
  - This causes client-side HTTP caches (browsers, Apollo Client, React Query) to consider stale cached data as valid indefinitely, leading to persistent cache desynchronization bugs in E2E test suites.
- **Clock Skew Tolerant Revalidation Guard:**
  - When evaluating `If-Modified-Since` conditional headers on `GET` and `HEAD` requests:
    1. Mockctl parses the HTTP-date header strictly using RFC 1123, RFC 850, and ANSI C formats (`time.RFC1123`, `time.RFC850`, `time.ANSIC`).
    2. Evaluates the client date against Mockctl's server clock with a 1-second clock skew tolerance window: `futureLimit = time.Now().UTC().Add(1 * time.Second)`.
    3. If `clientDate.After(futureLimit)`: Mockctl logs a debug trace (`[Cache] If-Modified-Since date is in the future; ignoring header per RFC 9110 Section 13.1.3`), completely ignores the conditional header, and processes the request as an unconditional `GET`.
    4. Serves a fresh RFC 9110 `200 OK` response with the complete entity payload and refreshed `Last-Modified` timestamp, preventing cache poisoning.

### 6.222 OpenAPI Operation `responses[status].headers` Synthetic Header Generation & Schema Enforcement
OpenAPI 3.0 and 3.1 specifications enable API designers to define metadata response headers under `responses[<code/default>].headers[<name>]`:
- **The Spec-Defined Response Header Gap:**
  - Real-world REST APIs communicate critical architectural state via custom response headers, such as:
    ```yaml
    responses:
      '200':
        description: OK
        headers:
          X-RateLimit-Limit:
            schema: { type: integer, minimum: 100, maximum: 1000 }
          X-Cursor-Next:
            schema: { type: string, format: uuid }
          X-Release-Stage:
            schema: { type: string, enum: [canary, beta, stable] }
    ```
  - Standard mock servers only serialize the response body, omitting declared response headers entirely or emitting static dummy strings. Frontend SDKs, Axios interceptors, and automated test runners expecting spec-defined headers fail assertions or throw runtime exceptions.
- **Dynamic Response Header Synthesis Engine:**
  - When formulating the HTTP response for a matched OpenAPI operation and status code:
    1. Mockctl retrieves the operation's `responses[status].headers` map (falling back to `responses.default.headers` if the status code has no explicit definition).
    2. For each declared header:
       - **Explicit Examples / Defaults:** If the header definition contains an `example:`, `default:`, or `examples:` map, Mockctl injects that exact value.
       - **Schema Synthesis:** If only a `schema:` is provided, Mockctl runs the header schema through the schema fake generator, synthesizing valid typed strings conforming to `type`, `format` (`uuid`, `date-time`), `minimum`/`maximum` bounds, and `enum` sets.
    3. **Canonical Header Formatting:** Canonicalizes the header name (`http.CanonicalHeaderKey`) and sets the header on the HTTP response.
    4. **CORS Exposure:** Automatically appends the synthesized header name into `Access-Control-Expose-Headers`, allowing browser JavaScript (`response.headers.get("X-Cursor-Next")`) to access the header in cross-origin environments without CORS security blocks.

### 6.223 Stateful In-Memory Collection Bulk Delete by Arbitrary Query Filter
In stateful mode (`mockctl serve --stateful`), Mockctl maintains in-memory entity collections supporting relational CRUD operations:
- **Criteria-Based Resource Purging Requirements:**
  - While Section 8.18 provides batch deletion via explicit ID list (`DELETE /resource?ids=1,2,3`) or array request bodies (`[1, 2, 3]`), real-world applications and automated E2E test teardown routines frequently require purging entities based on field criteria rather than IDs.
  - Examples include:
    - Purging stale records: `DELETE /notifications?read=true`
    - Cleaning test fixtures: `DELETE /orders?status=cancelled&tenant=sandbox`
    - Admin garbage collection: `DELETE /audit_logs?level=debug`
- **Atomic Filtered Deletion Engine:**
  - When a `DELETE` request is received on a collection root path (`DELETE /collection?...` without a path parameter primary key):
    1. Mockctl acquires a write lock (`Lock()`) on `MemoryStateStore`.
    2. Evaluates the URL query parameters against collection items using the collection filtering engine (supporting scalar matches, comparisons `_gt`/`_lte`, and set membership `_in`).
    3. If matching entities are found:
       - Checks foreign key constraints (`onDelete: restrict`); if any matching entity has child records protected by restrict rules, aborts the bulk deletion and returns RFC 9110 `409 Conflict`.
       - Cascades deletions to dependent child collections for entities where `onDelete: cascade` is configured.
       - Atomically removes all matching entities from the in-memory collection map and updates index keys.
    4. Returns RFC 9110 `200 OK` with a structured deletion summary:
       ```json
       {
         "success": true,
         "deleted": 4,
         "ids": ["ord_101", "ord_104", "ord_109", "ord_112"]
       }
       ```
    5. If no entities match the query criteria, cleanly returns `200 OK {"success": true, "deleted": 0, "ids": []}`.

### 6.224 OpenAPI String `pattern` Reverse-Regex Dynamic Mock Generation
In contract-first OpenAPI 3.0 and 3.1 specifications, string schemas frequently specify exact regular expressions using the `pattern` keyword to enforce domain validation rules (e.g. `pattern: '^[0-9]{3}-[0-9]{2}-[0-9]{4}$'` for Social Security Numbers, `pattern: '^[A-Z]{3}-[0-9]{4}$'` for License Plates, or `pattern: '^CUST-[0-9]{6}$'` for Customer IDs):
- **Client-Side Validation Failure with Naive Generators:**
  - When generating synthetic mock responses in Tier 8 fallback mode (when no explicit `example:` is present in the spec):
  - Naive fake data generators output generic text (e.g. `"Lorem ipsum dolor sit amet"` or `"string"`).
  - Modern frontend applications utilizing client-side schema validators (Zod, Yup, Pydantic, Angular Reactive Forms) parse the received mock payload and immediately crash with regex validation errors (`"Validation Error: value does not match regex pattern '^[A-Z]{3}-[0-9]{4}$'"`).
  - This forces developers to manually mock endpoints or disable client-side validation during development.
- **Reverse-Regex Dynamic Synthesis Engine:**
  - In Mockctl's fake data generation engine (`internal/data` / `internal/generator`):
    1. When generating a string property where `schema.Pattern != ""`:
    2. Mockctl parses the regular expression AST using Go's regex parser or regex synthesis provider (`gofakeit.Regex`).
    3. Handles standard character classes (`\d`, `\w`, `\s`, `[a-z]`, `[A-Z0-9]`), quantifiers (`{n}`, `{min,max}`, `+`, `*`), and literal prefixes/suffixes (`CUST-`, `INV-`).
    4. Generates a realistic pseudo-random string that strictly satisfies the declared regular expression.
    5. Caches compiled regex AST generators in memory (`sync.Map`) to eliminate regex parsing overhead across repeated mock requests.
  - Guarantees 100% interoperability with frontend schema validation libraries without requiring manual example authoring.

### 6.225 Stateful Memory Store Bounded Collection Guard (`--max-collection-records`) & CWE-400 Defense
In stateful headless mock mode (`mockctl serve --stateful`), Mockctl maintains in-memory collections populated via initial fixtures, pre-seeding, and client mutating requests (`POST`, `PUT`):
- **The Memory Exhaustion Denial of Service Risk (CWE-400):**
  - When running headless mock servers in shared CI/CD pipelines, long-lived dev environments, or automated stress-testing test suites:
  - Malicious clients, runaway test scripts, or crawler loops can issue hundreds of thousands of `POST /resource` mutations.
  - Because standard in-memory storage maps allocate slices in process memory without bounds, the mock server process memory footprint expands uncontrollably, eventually triggering the operating system Out-Of-Memory (OOM) killer. This crashes the mock server, burning CI runner resources and halting test pipelines.
- **Bounded Collection Guard Architecture:**
  - Mockctl introduces `--max-collection-records <N>` (environment variable `MOCKCTL_MAX_COLLECTION_RECORDS`, default `10000`, `0` = unlimited).
  - On every mutating request attempting to insert new records into an in-memory collection (`POST /collection`, `POST /collection` bulk array, or `PUT /collection/{id}` create-or-replace):
    1. Mockctl reads the current record count of the target collection under mutex lock.
    2. If `currentCount + newItemsCount > opts.MaxCollectionRecords`:
    3. Mockctl aborts the insertion, commits zero mutations to state, and immediately returns RFC 9110 **`507 Insufficient Storage`** (or `429 Too Many Requests`):
       ```json
       {
         "error": "INSUFFICIENT_STORAGE",
         "message": "Collection 'orders' has reached maximum capacity of 10000 records. Configure --max-collection-records or clear state via POST /__mockctl/reset",
         "collection": "orders",
         "current_records": 10000,
         "max_records": 10000
       }
       ```
    4. Logs a prominent warning badge: `⚠️ [Memory Guard] Collection 'orders' capped at 10000 records. Rejected POST mutation (CWE-400 Defense).`
  - Completely shields CI/CD runners and developer workstations from runaway memory exhaustion while providing clear actionable remediation guidance.

### 6.226 Stateful Relational Cross-Collection Query Embedding & Expansion (`?_embed=` & `?_expand=`)
In modern RESTful APIs and frontend client architectures (e.g. JSON-Server, Supabase, Strapi, PostgREST), user interfaces routinely display master-detail relationships without issuing multiple sequential HTTP requests:
- **Master-Detail Query Conventions:**
  1. **Embedding Child Collections (`?_embed=`):**
     - When fetching a parent record (e.g. `GET /posts/1?_embed=comments` or `GET /authors/42?_embed=books`), clients expect the parent response to include an inlined array of matching child entities:
       ```json
       {
         "id": 1,
         "title": "Mastering Go",
         "comments": [
           { "id": 101, "postId": 1, "body": "Great article!" },
           { "id": 102, "postId": 1, "body": "Very insightful." }
         ]
       }
       ```
  2. **Expanding Parent Entities (`?_expand=`):**
     - When fetching a child record (e.g. `GET /comments/101?_expand=post`), clients expect the foreign key reference (`postId`) to be hydrated into the full parent entity:
       ```json
       {
         "id": 101,
         "postId": 1,
         "body": "Great article!",
         "post": {
           "id": 1,
           "title": "Mastering Go"
         }
       }
       ```
- **Relational Embedding Engine Architecture:**
  - When a `GET` request is processed on an in-memory stateful resource:
    1. **Parsing Embedding Parameters:** Mockctl inspects query parameters for `_embed` and `_expand` (supporting comma-separated values for multiple joins: `?_embed=comments,tags&_expand=author`).
    2. **Child Embedding (`_embed`):**
       - Identifies the target child collection (e.g. `comments`).
       - Derives the expected foreign key: `singular(parentCollection) + "Id"` (e.g. `postId`) or checks relational foreign key definitions from the OpenAPI schema.
       - Under reader lock (`RLock()`), filters the child collection for records where `child[foreignKey] == parent.id`.
       - Inlines the resulting slice under `parent[childCollection] = [...]`.
    3. **Parent Expansion (`_expand`):**
       - Identifies the target parent collection (e.g. `post` -> collection `posts`).
       - Extracts the foreign key value from the child record (e.g. `child["postId"]`).
       - Looks up the parent entity by primary key in the parent collection.
       - Inlines the parent object under `child[singular(parentCollection)] = {...}`.
    4. **Circular Reference & Depth Guard:** Embedding recursion is strictly bounded to depth 1, preventing runaway memory expansion on bi-directional relationships.
  - Delivers complete master-detail mocking fidelity for frontend teams building complex nested UI views.

### 6.227 OpenAPI Schema Property `x-faker` / `x-fake` Generator Extension
In contract-first API development, OpenAPI schemas define property types, but often lack explicit `format:` or `enum:` descriptors for specialized business domain fields:
- **The Domain-Specific Mocking Problem:**
  - Common domain fields such as phone numbers, avatar images, company names, IBANs, and credit card numbers are often typed simply as `type: string`:
    ```yaml
    properties:
      contactNumber:
        type: string
      userAvatar:
        type: string
      companyName:
        type: string
    ```
  - Standard mock servers synthesize generic Latin words (e.g. `"Lorem ipsum"` or `"dolor"`). When frontend UI forms apply strict input masks or regex validation (e.g. international phone number formatting, credit card Luhn checks), receiving `"Lorem ipsum"` causes immediate client-side UI crashes and test assertion failures.
- **`x-faker` Vendor Extension Dispatcher:**
  - Mockctl supports the de-facto industry standard `x-faker` (and `x-fake`) vendor extension on OpenAPI schema properties:
    ```yaml
    properties:
      contactNumber:
        type: string
        x-faker: "phone.number"
      userAvatar:
        type: string
        x-faker: "internet.avatar"
      companyName:
        type: string
        x-faker: "company.name"
    ```
  - **Synthesis Pipeline:**
    1. When generating fake data for a schema property in Tier 8 fallback, Mockctl checks if `x-faker` (or `x-fake`) is declared.
    2. Maps the specified dot-notation token (e.g. `phone.number`, `internet.email`, `finance.creditCardNumber`, `address.country`) to the corresponding `gofakeit` provider method.
    3. Synthesizes an authentic, domain-appropriate value adhering to standard localization and formatting rules.
    4. If the token is unrecognized, Mockctl logs a non-fatal warning badge (`⚠️ [Faker Warning] Unknown x-faker method 'foo'; falling back to string generator`) and safely falls back to standard schema type generation without panic.
  - Ensures seamless compatibility with contracts authored using Stoplight Prism, MSW, and OpenAPI-mock.

### 6.228 RFC 9110 `501 Not Implemented` for Global Unsupported / Unknown HTTP Verbs
RFC 9110 Section 15.6.2 ("501 Not Implemented") formally defines the boundary between method-level resource permissions and server-level protocol capabilities:
- **The RFC Protocol Specification:**
  - RFC 9110 Section 15.6.2 explicitly mandates:
    > *"The 501 (Not Implemented) status code indicates that the server does not support the functionality required to fulfill the request. This is the appropriate response when the server does not recognize the request method and is not capable of supporting it for any resource."*
  - Conversely, RFC 9110 Section 15.5.6 clarifies that **`405 Method Not Allowed`** MUST only be returned when the request method is recognized and understood by the server, but is not supported on the target resource.
  - In standard web servers, clients sending non-standard methods (e.g. WebDAV verbs `PROPFIND`, `PROPPATCH`, `MKCOL`, `COPY`, `MOVE`, `LOCK`, `UNLOCK`, or custom HTTP verbs `SEARCH`, `PURGE`, `VIEW`) inadvertently receive `405 Method Not Allowed` or `404 Not Found`. This violates RFC 9110 compliance and causes API scanning tools (OWASP ZAP, Postman) to report protocol defects.
- **Global Method Recognition Architecture:**
  - Mockctl introduces an early protocol gate evaluating all incoming HTTP requests before router dispatch:
    1. Compares `r.Method` against Mockctl's recognized HTTP verbs: `GET`, `HEAD`, `POST`, `PUT`, `PATCH`, `DELETE`, `OPTIONS`, `TRACE`, `CONNECT`.
    2. If `r.Method` is NOT in the recognized set:
       - Mockctl immediately terminates the request with RFC 9110 **`501 Not Implemented`**.
       - Emits a structured RFC 7807 problem details JSON payload:
         ```json
         {
           "type": "https://mockctl.dev/errors/not-implemented",
           "title": "Not Implemented",
           "status": 501,
           "detail": "HTTP method 'PROPFIND' is not implemented or supported by this server",
           "supported_methods": ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "TRACE", "CONNECT"]
         }
         ```
    3. If `r.Method` is `TRACE` or `CONNECT`, it is rejected with `405 Method Not Allowed` per Section 6.13 (XST security guard).
  - Guarantees 100% adherence to RFC 9110 HTTP method taxonomy.

### 6.229 W3C `Server-Timing` Header Integration (`--server-timing` / `MOCKCTL_SERVER_TIMING`)
In web performance profiling and automated test execution, frontend developers and CI runners need granular visibility into where execution time is spent:
- **The Profiling Visibility Problem:**
  - While Mockctl injects `X-Mockctl-Latency` detailing total artificial delay, real-world frontend profiling requires inspecting the sub-millisecond execution lifecycle:
    - How long did OpenAPI route matching take?
    - How much time was spent on request payload JSON schema validation?
    - What was the mutex wait and execution time inside `MemoryStateStore`?
    - How long did mock template synthesis and fake data generation take?
- **W3C `Server-Timing` Specification Compliance:**
  - Mockctl introduces `--server-timing` (environment variable `MOCKCTL_SERVER_TIMING=true`).
  - When enabled, Mockctl captures high-resolution timestamps (`time.Now()`) across internal middleware checkpoints:
    1. `route`: Time taken to match incoming path and normalize parameters.
    2. `validate`: Time spent executing schema validation in `--strict` mode.
    3. `db`: In-memory state store mutex lock acquisition, query filtering, or mutation.
    4. `synth`: Mock payload generation, template macro interpolation, and content negotiation.
    5. `total`: Total server-side execution duration.
  - **Wire Format:** Formats durations into the standardized W3C `Server-Timing` header:
    ```http
    Server-Timing: route;desc="Route Resolution";dur=0.18, validate;desc="Schema Validation";dur=0.42, db;desc="State Mutex";dur=0.29, synth;desc="Mock Synthesis";dur=0.91, total;dur=1.80
    ```
  - **CORS Exposure:** Automatically registers `Server-Timing` in `Access-Control-Expose-Headers`, enabling browser JavaScript (`performance.getEntriesByType("resource")[0].serverTiming`) and Chrome DevTools Network Tab ("Timing" breakdown) to visualize performance phases natively without extensions.

### 6.230 Stateful Preloaded Fixture Schema Validation on Boot (`--validate-fixtures` / Strict Ingestion)
When initializing stateful mock servers, teams frequently preload baseline test data using `--state-file <path>` or `--seed-file <path>`:
- **The Corrupted Fixture Drift Risk:**
  - As OpenAPI contracts evolve across git branches (e.g. adding a mandatory `email` field, renaming an enum value from `ACTIVE` to `active`, or changing an identifier from integer to UUID), pre-existing JSON fixture files easily drift out of sync.
  - Standard mock servers blindly ingest preloaded JSON fixtures into memory without validating them against the contract.
  - As a result, when client frontend applications query the mock server, they receive invalid records that violate the active OpenAPI contract. Frontend client-side validation libraries crash, causing confusing, time-consuming debugging sessions to trace whether the bug is in the frontend code or the stale mock fixture.
- **Startup Fixture Validation Architecture:**
  - Mockctl introduces `--validate-fixtures` (and enforces it automatically when `--strict` is enabled alongside `--state-file` or `--seed-file`):
  - During server bootstrap, immediately after loading the OpenAPI specification and decoding the JSON fixture file:
    1. For each collection declared in the fixture (e.g. `users`, `orders`, `products`):
    2. Mockctl looks up the corresponding schema component (e.g. `#/components/schemas/User`).
    3. Runs each preloaded entity record through the schema validation engine.
    4. If any record violates schema constraints:
       - In `--strict` mode: Aborts startup immediately, logs an actionable diagnostic report pointing to the exact collection, record index, and violated property, and terminates with standard UNIX **Exit Code 1**:
         ```text
         ❌ [Fixture Validation Error] Corrupted initial fixture file 'fixtures.json':
            Collection 'users' [Index 2]: Field 'email' is required but missing
            Collection 'users' [Index 2]: Field 'role' value 'SUPER_USER' violates enum ['admin', 'member', 'guest']
         Aborting startup. Fix fixtures or start without --strict.
         ```
       - In non-strict mode: Logs prominent warning badges for invalid records and continues startup.
  - Completely eliminates silent test data corruption and guarantees that stateful fixtures strictly adhere to active API contracts.

### 6.231 Lenient Base Path Routing (`--lenient-base-path` / Dual Root-and-Prefix Route Mounting)
In OpenAPI 3.0 and 3.1 specifications, `servers[0].url` frequently contains versioned or nested base paths (e.g. `https://api.example.com/v1`, `/api/v1`, or `/v2`):
- **The Conflicting Client Configuration Dilemma:**
  - In real-world multi-team workflows, frontend applications, mobile clients, and E2E test suites configure their HTTP clients differently:
    - **Team A:** Configures their Axios `baseURL` to `http://localhost:8080/v1`, and issues requests to `/users`.
    - **Team B:** Configures their Axios `baseURL` to `http://localhost:8080`, and issues requests to `/v1/users`.
  - When both teams connect to the same mock server, one team's requests will inevitably trigger `404 Route Not Found` because the server is mounted exclusively at either `/v1/users` or `/users`.
  - Forcing teams to coordinate or modify their client base URLs causes friction, git conflicts in `.env` files, and CI runner test failures.
- **Lenient Dual-Route Mounting Engine:**
  - Mockctl introduces `--lenient-base-path` (environment variable `MOCKCTL_LENIENT_BASE_PATH=true`):
  - When enabled:
    1. Mockctl extracts the base path from `servers[0].url` (or `--base-path`), e.g. `/v1`.
    2. For every operation path declared in the specification (e.g. `/users`):
       - Mounts the route at the prefixed path: `/v1/users`.
       - Concurrently mounts an identical route at the clean root path: `/users`.
    3. Both routes point to the same handler, share identical middleware chains, and mutate the exact same in-memory `MemoryStateStore` collection.
    4. Automatically adapts OpenAPI documentation consoles (`/__mockctl/docs`) and management endpoints to operate across both path styles.
  - Completely eliminates 404 routing mismatches across heterogeneous frontend client setups without altering contract files.

### 6.232 Stateful Native Soft-Delete Lifecycle & Automatic Query Filtering (`x-soft-delete` / `deletedAt`)
In enterprise database architectures (Prisma, TypeORM, GORM, Django, Laravel), soft deletion is the default deletion pattern: entities are not purged from memory upon deletion, but marked with an inactivation timestamp to maintain relational audit trails and enable recovery:
- **The Soft-Delete Mocking Gap:**
  - Standard mock servers perform destructive memory evictions on `DELETE /collection/{id}`.
  - When frontend developers build applications supporting trash views, archive restoration, or soft-delete audit trails, the mock server permanently loses the record.
  - Furthermore, frontend developers cannot verify that soft-deleted entities are correctly excluded from active collection queries without manually crafting custom state stubs.
- **Native Soft-Delete Lifecycle Architecture:**
  - Mockctl recognizes soft-deletion when a schema declares `x-soft-delete: true` or when the entity schema defines a property named `deletedAt` with format `date-time`:
    1. **Soft Deletion (`DELETE /collection/{id}`):**
       - Rather than removing the entity from `MemoryStateStore`, Mockctl sets `record["deletedAt"] = time.Now().UTC().Format(time.RFC3339)`.
       - Returns RFC 9110 `204 No Content` (or `200 OK` with updated entity if specified).
    2. **Automatic Active Query Filtering (`GET /collection`):**
       - By default, all collection queries automatically append a filter predicate excluding soft-deleted records: `WHERE deletedAt IS NULL`.
       - Direct resource lookups (`GET /collection/{id}`) on soft-deleted entities return RFC 9110 `404 Not Found`.
    3. **Trash Inspection Query Overrides:**
       - `GET /collection?include_deleted=true` (or `?with_trashed=true`): Ingests both active and soft-deleted records.
       - `GET /collection?only_deleted=true`: Filters strictly for soft-deleted entities (`WHERE deletedAt IS NOT NULL`).
    4. **Entity Restoration API (`POST /collection/{id}/restore`):**
       - Clears the soft-deletion timestamp (`record["deletedAt"] = nil`), returning the restored entity with `200 OK`.
    5. **Forced Hard Deletion:**
       - Passing `DELETE /collection/{id}?force=true` (or `?purge=true`) bypasses soft-deletion and executes immediate physical eviction from memory.
  - Delivers complete end-to-end fidelity for testing modern soft-deletion and recycle-bin frontend workflows.

### 6.233 HTTP `Accept-Language` Content Negotiation & Multi-Locale Dynamic Mocking (`--locale` / `Accept-Language`)
When developing multi-lingual applications (e.g. international e-commerce, banking, travel apps), frontend and mobile clients communicate localized language preferences via standard HTTP headers:
- **The Monolingual Mocking Defect:**
  - Standard mock servers generate exclusively US English mock data (e.g. US street names, US telephone numbers, English lorem ipsum).
  - When frontend QA teams run automated visual regression tests (Playwright, Cypress) across international locales (e.g. German, French, Spanish, Japanese):
    - German text with long compound words (causing button truncation or layout overflow) cannot be tested.
    - Localized address formats, postal codes, and country-specific telephone masks fail client-side form validation.
- **Dynamic Multi-Locale Synthesis Architecture:**
  - Mockctl introduces `--locale <lang>` (environment variable `MOCKCTL_LOCALE`, default `"en"`) and dynamic per-request `Accept-Language` content negotiation:
    1. **Language Preference Resolution:**
       - On every incoming HTTP request, Mockctl parses the `Accept-Language` header (e.g. `fr-FR, fr;q=0.9, en;q=0.8`).
       - If `Accept-Language` is omitted, Mockctl falls back to the globally configured `--locale`.
       - Extracts the primary requested language code (e.g. `de`, `fr`, `es`, `it`, `pt`, `ja`, `zh`, `en`).
    2. **Request-Scoped Faker Locale Context:**
       - Rather than mutating global process state, Mockctl binds the negotiated locale to the request context.
       - The schema generator dispatches localized data generation via `gofakeit.NewWithLocale(locale)` (or localized dataset maps).
    3. **Synthesized Localized Attributes:**
       - First and last names reflect authentic cultural names of the target locale.
       - Addresses, cities, states/provinces, and postal codes strictly adhere to the target country's postal format.
       - Phone numbers are generated conforming to the country's national dialing plan.
    4. **Graceful Fallback:** If an unsupported locale tag is received (e.g. `xx-YY`), Mockctl safely falls back to base English without error.
  - Empowers international engineering teams to thoroughly test globalized user interfaces with zero mock data authoring.

### 6.234 Multipart Form Nested JSON Part Deserialization (`encoding[part].contentType: application/json`)
In modern enterprise REST APIs (e.g. document management, digital asset management, KYC verification), file uploads frequently bundle complex structured metadata alongside binary files in a single atomic request:
- **The Multipart JSON Deserialization Gap:**
  - An OpenAPI operation specifies:
    ```yaml
    requestBody:
      content:
        multipart/form-data:
          schema:
            type: object
            required: [document, metadata]
            properties:
              document: { type: string, format: binary }
              metadata:
                type: object
                required: [title, classification]
                properties:
                  title: { type: string }
                  classification: { type: string, enum: [public, internal, confidential] }
          encoding:
            metadata:
              contentType: application/json
    ```
  - When clients (Axios, Fetch, cURL) upload this multipart payload, the `metadata` part contains a stringified JSON payload:
    `Content-Disposition: form-data; name="metadata"\r\nContent-Type: application/json\r\n\r\n{"title":"Annual Report","classification":"confidential"}`
  - In Go's standard `http.Request.ParseMultipartForm`, the `metadata` part is stored in `r.MultipartForm.Value["metadata"]` as a raw string `[]string{"{...}"}`.
  - When Mockctl runs schema validation in `--strict` mode, the validator encounters `schema.properties.metadata` (which is `type: object`), observes a Go string, and crashes validation with:
    `422 Unprocessable Entity: Field 'metadata': expected object, got string`.
- **Nested JSON Part Deserialization Engine:**
  - When processing incoming `multipart/form-data` requests:
    1. Mockctl inspects the OpenAPI operation's `requestBody.content['multipart/form-data'].encoding` map.
    2. For each declared part where `encoding[partName].contentType == "application/json"`:
       - Extracts the part's raw text/bytes from `r.MultipartForm.Value[partName]`.
       - Deserializes the bytes into a structured Go map (`json.Unmarshal(bytes, &parsedMap)`).
       - Replaces the raw string in the parameter evaluation context with the unmarshaled object structure.
    3. Runs the structured object through schema validation, enforcing required fields, nested types, and enum boundaries.
    4. In stateful mode, persists the unmarshaled metadata object directly into the collection record rather than an unparsed string.
  - Eliminates false validation failures on complex file upload endpoints carrying rich JSON metadata.

### 6.235 Trusted Proxy CIDR Whitelisting & Anti-Spoofing Guard (`--trusted-proxies` / CWE-290 Defense)
Headless mock servers deployed in staging environments, cloud clusters, or CI/CD test harnesses often operate behind reverse proxies, API gateways, or Kubernetes ingress controllers:
- **The Forwarded Header IP Spoofing Vulnerability (CWE-290):**
  - Section 9.15 specifies that management endpoints under `/__mockctl/*` are denied to non-localhost callers by default (403) and require the `--admin-allow-remote` opt-in plus a valid token otherwise (EDL-058).
  - In naive mock implementations, servers read `X-Forwarded-For` or `Forwarded` headers directly to determine client IP identity.
  - An untrusted remote attacker connecting from a public network can simply forge the header:
    `X-Forwarded-For: 127.0.0.1`
  - Without trusted proxy verification, the server naively trusts the forged header, treats the request as originating from `localhost`, and grants unauthenticated access to state inspection, state reset, and chaos reconfiguration endpoints (CWE-290: Authentication Bypass by Spoofing).
- **Trusted Proxy CIDR Verification Architecture:**
  - Mockctl introduces `--trusted-proxies <CIDRs>` (environment variable `MOCKCTL_TRUSTED_PROXIES`, repeatable, default: empty):
  - On every incoming connection:
    1. Mockctl inspects the immediate physical network socket address: `r.RemoteAddr`.
    2. Parses the IP from `r.RemoteAddr` and checks if it falls within any whitelisted CIDR range declared in `--trusted-proxies` (e.g. `127.0.0.1/32`, `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`):
       - **If RemoteAddr IS in Trusted Proxies:** Mockctl safely trusts `X-Forwarded-For`, extracting the leftmost client IP for rate limiting, logging, and security evaluation.
       - **If RemoteAddr is NOT in Trusted Proxies:** Mockctl treats the socket `RemoteAddr` as the true client IP. Any client-supplied `X-Forwarded-For` or `Forwarded` headers are stripped from the request context to prevent IP spoofing, and a security warning badge is logged:
         `⚠️ [Security Warning] Untrusted socket '%s' attempted to set X-Forwarded-For; headers stripped (CWE-290 Defense).`
  - Guarantees airtight administrative LAN security in proxied environments.

### 6.236 Stateful Relational Foreign Key Update Policies (`onUpdate: cascade`, `onUpdate: restrict`, `onUpdate: set-null`)
While Section 8.15, 8.24, and 8.25 establish relational referential integrity rules for deletions, relational databases (SQL ANSI-92) mandate identical referential integrity guarantees when parent primary keys are updated (`ON UPDATE`):
- **The Orphaned Child Record Dilemma:**
  - In stateful REST APIs, primary keys or natural business identifiers can be updated via `PUT /parents/{id}` or `PATCH /parents/{id}` (e.g. changing an organization slug from `/orgs/acme-corp` to `/orgs/acme-global`, or updating a username from `user_1` to `user_prime`).
  - Standard in-memory mock stores simply update the parent entity record.
  - As a result, all dependent child entities in related collections (`orders`, `projects`, `members`) continue holding the obsolete foreign key (`acme-corp`). Subsequent queries on child sub-resources (`GET /orgs/acme-global/projects`) return empty lists `[]`, permanently breaking relational navigation in test suites.
- **Relational OnUpdate Enforcement Engine:**
  - Mockctl supports OpenAPI relational schema extensions `onUpdate: cascade`, `onUpdate: restrict`, and `onUpdate: set-null` on foreign key attributes:
  - When a mutating `PUT` or `PATCH` request modifies the primary key of an existing entity in `MemoryStateStore`:
    1. Mockctl acquires a write lock (`Lock()`) on `MemoryStateStore`.
    2. Identifies all registered child collections referencing the target parent collection by foreign key.
    3. Scans for child entities where `child[foreignKey] == oldParentKey`:
       - **`onUpdate: restrict` (Default):** If any dependent child record exists, the primary key mutation is aborted. Mockctl returns RFC 9110 **`409 Conflict`**:
         ```json
         {
           "error": "FOREIGN_KEY_VIOLATION",
           "message": "Cannot update primary key of record 'acme-corp' in collection 'organizations': 12 dependent child records exist in 'projects' with onUpdate: restrict",
           "parent_collection": "organizations",
           "dependent_collection": "projects",
           "dependent_count": 12
         }
         ```
       - **`onUpdate: cascade`:** Mockctl automatically locates all matching child records and atomically updates their foreign key fields to the new primary key (`child[foreignKey] = newParentKey`), preserving sub-resource navigation.
       - **`onUpdate: set-null`:** Mockctl updates all matching child foreign keys to `nil`/`null`.
  - Guarantees 100% relational integrity during primary key mutations without data corruption.

### 6.237 RFC 9110 `304 Not Modified` Response Header Cleansing & Removal Guard (RFC 9110 Section 15.4.5)
RFC 9110 Section 15.4.5 ("304 Not Modified") strictly formalizes the wire contract for conditional cache revalidation responses:
- **The HTTP Client Hang / EOF Defect:**
  - RFC 9110 Section 15.4.5 explicitly mandates:
    > *"A sender MUST NOT generate representation metadata (Content-Type, Content-Length, Content-Encoding, Transfer-Encoding) in a 304 response unless the metadata consists of parts of a multipart/byteranges payload."*
    > *"A 304 response cannot contain a message body; it is always terminated by the first empty line after the header fields."*
  - In standard mock servers and custom middleware pipelines, when conditional caching evaluates to `304 Not Modified`:
    - Response middleware pipelines configured upstream (e.g. JSON formatters, gzip compressors) often inject `Content-Type: application/json` or leave a calculated `Content-Length: 1420` header in the response while sending 0 body bytes.
    - Standard HTTP client networking libraries (Node.js Fetch, Axios, Python `requests`, Go `http.Client`, OkHttp) inspect `Content-Length: 1420`, expect 1420 bytes to follow on the socket, and hang indefinitely until timeout or crash with unexpected EOF socket errors.
- **RFC 9110 Header Cleansing Engine:**
  - When Mockctl evaluates a conditional revalidation match (`If-None-Match` or `If-Modified-Since`) resulting in a `304 Not Modified` status:
    1. **Representation Metadata Cleansing:** Mockctl unconditionally deletes the following headers from the response header map:
       - `Content-Type`
       - `Content-Length`
       - `Content-Encoding`
       - `Content-Range`
       - `Transfer-Encoding`
    2. **Validator & Caching Header Preservation:** Retains only headers required or permitted by RFC 9110 Section 15.4.5:
       - `ETag`
       - `Last-Modified`
       - `Cache-Control`
       - `Expires`
       - `Vary`
       - `Date`
    3. **Zero Body Enforcement:** Sets response body to `nil`, flushing exactly 0 body bytes to the HTTP network stream.
  - Eliminates client socket hangs and guarantees complete compliance with RFC 9110 wire protocol specifications.

### 6.238 RFC 7240 `Prefer: return=minimal` vs `return=representation` Mutation Semantics
In modern RESTful APIs and cloud services (e.g. PostgREST, Supabase, Azure REST, Microsoft Graph), clients managing network performance and battery life on mobile devices dictate response payload sizes using RFC 7240 return preferences:
- **Client Return Preferences:**
  1. **Minimal Payload Directive (`Prefer: return=minimal`):**
     - When issuing a mutating operation (`POST`, `PUT`, `PATCH`, `DELETE`), the client requests that the server omit the representation body (saving data transfer).
     - Response contract: The server returns status `204 No Content` (or `200`/`201` with exactly 0 body bytes and `Location:` header), accompanied by the mandatory RFC 7240 response header:
       `Preference-Applied: return=minimal`
  2. **Full Representation Directive (`Prefer: return=representation`):**
     - When issuing a mutation, the client requests the complete, updated resource representation in the response body (avoiding a secondary `GET` request).
     - Response contract: The server returns status `200 OK` (or `201 Created`) with the full hydrated JSON entity body and response header:
       `Preference-Applied: return=representation`
- **Mockctl Return Preference Engine:**
  - On all mutating routes:
    1. Mockctl inspects the incoming `Prefer` header for `return=minimal` or `return=representation`.
    2. If `return=minimal` is supplied:
       - Suppresses response body synthesis.
       - Returns a body-less response (`Content-Length: 0`) with `Preference-Applied: return=minimal`.
    3. If `return=representation` is supplied:
       - Ensures the full stateful entity representation is serialized into the body.
       - Sets `Preference-Applied: return=representation`.
    4. Automatically registers `Preference-Applied` into CORS `Access-Control-Expose-Headers`.
  - Ensures complete compliance with RFC 7240 and parity with cloud REST platforms.

### 6.239 RFC 6902 JSON Patch `copy` & `move` Atomic Operations Support
The RFC 6902 JSON Patch specification formalizes five core state mutation operations: `add`, `remove`, `replace`, `move`, and `copy`:
- **The Missing Patch Operations Gap:**
  - While Section 6.49 and 6.151 implement `add`, `replace`, `remove`, and `test`, enterprise state machines, Kubernetes controllers, and GitOps workflows routinely emit `copy` and `move` operations:
    - **`copy`:** Copies a value from one JSON pointer path to another: `{"op": "copy", "from": "/billing/address", "path": "/shipping/address"}`.
    - **`move`:** Moves a value from one path to another (equivalent to a copy followed by a remove): `{"op": "move", "from": "/tempName", "path": "/name"}`.
  - When standard mock servers fail to support `copy` or `move`, client patch requests crash with unhandled operation errors or partial corrupted mutations.
- **Atomic Patch Execution Pipeline:**
  - When applying an `application/json-patch+json` document:
    1. **Precondition Check:** Mockctl parses each operation sequentially.
    2. **`copy` Implementation:**
       - Resolves the source RFC 6901 JSON pointer (`from`). If `from` does not exist, aborts the entire patch transaction with RFC 9110 `422 Unprocessable Entity` (`"RFC 6902 copy failed: source path '...' does not exist"`).
       - Deep-clones the value at `from` and adds it to the target pointer (`path`).
    3. **`move` Implementation:**
       - Resolves the source pointer (`from`). If `from` does not exist, aborts immediately with 422.
       - Extracts the value, removes the key/index at `from`, and adds the value at `path`.
    4. **Atomic Rollback Guarantee:** All operations run against an isolated cloned snapshot of the entity. If any operation fails, zero mutations are committed to `MemoryStateStore`.
  - Guarantees 100% complete RFC 6902 compliance.

### 6.240 Dynamic Template Macro Relative Date & Time Offset Math (`{{$now + 7d}}`, `{{$now - 1h}}`)
When designing and mocking APIs with temporal business logic (such as session timeouts, trial periods, subscription billing, and OAuth tokens), hardcoded timestamps fail client-side assertions:
- **The Temporal Assertions Failure Problem:**
  - Client applications evaluate temporal contracts (e.g. `jwt.exp > Date.now()`, `trial.daysLeft > 0`, `invoice.dueDate >= today`).
  - Emitting the current timestamp (`{{$isoTimestamp}}`) causes tests asserting future expiration to fail immediately.
- **Relative Temporal Math Engine:**
  - Mockctl introduces relative temporal offset expressions within template macros:
    - Syntax: `{{$now + <duration>}}` and `{{$now - <duration>}}` (or `{{$timestamp.now + <duration>}}`).
    - Supported duration units:
      - `s` (seconds): `{{$now + 30s}}`
      - `m` (minutes): `{{$now + 15m}}`
      - `h` (hours): `{{$now + 2h}}`
      - `d` (days): `{{$now + 7d}}` / `{{$now + 30d}}`
      - `w` (weeks): `{{$now + 2w}}`
      - `y` (years): `{{$now + 1y}}`
    - Formats output automatically in standard RFC 3339 / ISO 8601 UTC notation:
      `"2026-11-24T05:33:34Z"`
    - If epoch format is required, `{{$timestamp.now + 1h}}` outputs Unix epoch seconds (e.g. `1795502014`).
  - Enables effortless testing of token expiration, license validation, and calendar events.

### 6.241 Dynamic Template Macro Interpolation in Preloaded Fixture Files (`--state-file` & `--seed-file`)
Development teams rely on preloaded JSON fixtures (`--state-file fixtures.json` or `--seed-file seed.json`) to seed test databases with rich relational data:
- **The Stale Hardcoded Fixture Problem:**
  - Fixture files containing static date strings (e.g. `"expiresAt": "2024-01-01T00:00:00Z"`) rapidly become stale.
  - When test suites run months later, client application assertions evaluating expiration dates fail because the preloaded mock database contains expired records.
  - Teams are forced to repeatedly rewrite fixture JSON files to bump hardcoded dates.
- **Boot-Time Fixture Macro Pre-Processing:**
  - When loading initial fixtures from `--state-file` or `--seed-file` on boot (and during `POST /__mockctl/reset`):
    1. Mockctl reads and parses the JSON fixture file into an abstract syntax tree.
    2. Recursively traverses all string values across all collection entities.
    3. Evaluates all dynamic template macros:
       - `{{$now + 30d}}` -> Dynamic future RFC 3339 timestamp.
       - `{{$now - 1d}}` -> Dynamic past creation timestamp.
       - `{{$uuid}}` -> Fresh RFC 4122 UUID.
       - `{{$randomInt(10, 50)}}` -> Random integer in range.
    4. Ingests the dynamically refreshed records into `MemoryStateStore`.
  - Ensures initial mock databases always boot with fresh, non-expired dates and unique identifiers without manual maintenance.

### 6.242 Transient Route Override by OpenAPI `operationId` (`POST /__mockctl/overrides`)
In Section 6.111 and 9.11, Mockctl provides a transient route override API (`POST /__mockctl/overrides`) allowing E2E test suites to mount temporary stubs:
- **The Path Coupling Fragility Problem:**
  - Modern frontend test suites (Playwright, Cypress, Vitest) generated with OpenAPI client generators (Orval, RTK Query, Hey API, Fern) interact with endpoints using their semantic `operationId` (e.g. `api.getUserById()`, `api.createOrder()`).
  - Previously, `POST /__mockctl/overrides` required passing raw HTTP methods and parameterized URL path strings (`{"method": "GET", "path": "/api/v1/users/{id}"}`).
  - When API routes are refactored or versioned (e.g. `/api/v1/users/{id}` -> `/api/v2/users/{id}`), automated test stubs fail because the hardcoded path string no longer matches.
- **`operationId` Targeting Architecture:**
  - `POST /__mockctl/overrides` accepts an optional `"operation_id"` property:
    ```json
    {
      "operation_id": "getUserById",
      "status": 200,
      "body": { "id": "123", "name": "Overridden User" },
      "times": 1
    }
    ```
  - **Resolution Pipeline:**
    1. When an override payload specifies `operation_id` (without `method` or `path`):
    2. Mockctl looks up the target operation in the compiled OpenAPI specification's `operationId` index.
    3. If found: extracts the declared HTTP method and URL path template, binding the transient stub to the exact route.
    4. If `operation_id` does not exist in the spec: returns RFC 9110 `404 Not Found` with detail `"Operation ID 'getUserById' not found in OpenAPI specification"`.
  - Decouples test automation stubs from URL path refactoring.

### 6.243 OpenAPI `x-enum-varnames` & `x-enum-descriptions` Rich Enum Mapping & Coercion
In enterprise OpenAPI specifications generated from strongly-typed languages (C#, TypeScript, Java, Go via tools like NSwag, Swashbuckle, or OpenAPI Generator), enums frequently declare symbolic variable names alongside primitive codes:
- **The Enum Symbol Mismatch Problem:**
  - An OpenAPI schema specifies:
    ```yaml
    OrderStatus:
      type: integer
      enum: [0, 1, 2]
      x-enum-varnames: [Pending, Approved, Rejected]
      x-enum-descriptions: [Order is awaiting review, Order has been approved, Order was rejected]
    ```
  - Frontend TypeScript clients often emit the symbolic string `"Pending"` rather than the integer code `0`.
  - In `--strict` validation mode, standard validators observe a string, expect an integer, and reject the request with `422/400 Validation Error: expected integer, got string`.
- **Rich Enum Coercion & Synthesis Engine:**
  - Mockctl inspects `x-enum-varnames` and `x-enum-descriptions` on enum schemas:
    1. **Strict Request Validation Coercion:**
       - If a client submits a symbolic string (e.g. `"Pending"`) matching an entry in `x-enum-varnames`:
       - Mockctl looks up the corresponding index in `enum` (index 0 -> `0`).
       - Transparently coerces the value to the declared enum primitive type (`0`) before schema validation and state store persistence.
       - If an unknown string is passed, returns `422 Unprocessable Entity` detailing the allowed symbolic names and enum codes.
    2. **Documentation UI Integration:**
       - Embedded OpenAPI documentation consoles (`/__mockctl/docs`) render both the primitive value and symbolic description side-by-side (`0 (Pending): Order is awaiting review`).
  - Ensures seamless interoperability across strongly-typed enterprise API clients.

### 6.244 Stateful Collection Atomic Field Increment & Decrement Directives (`$inc` / `$dec` & `?_inc=` / `?_dec=`)
In modern web applications (social engagement, inventory counters, cart items, account balances, retry counts), clients frequently perform atomic increments and decrements:
- **The Concurrency Lost-Update Problem:**
  - Standard REST mock servers force clients to perform read-modify-write cycles (`GET /posts/1`, increment count in memory, then `PATCH /posts/1`).
  - In automated E2E test runs executing parallel tests across multiple workers (Playwright, Cypress), concurrent read-modify-write cycles clobber each other's updates, leading to non-deterministic test flakiness.
- **Atomic Numeric Mutation Directives:**
  - Mockctl introduces native atomic increment and decrement operations on stateful `PATCH /collection/{id}` endpoints:
    1. **Query Directives:** `PATCH /posts/1?_inc=views:1&_dec=inventory:2`
    2. **JSON Body Directives (MongoDB / JSON-Server style):**
       ```json
       {
         "$inc": { "views": 1, "likes": 5 },
         "$dec": { "availableSeats": 1 }
       }
       ```
    3. **Field-Level Directives:**
       ```json
       {
         "views": { "$inc": 1 },
         "availableSeats": { "$dec": 1 }
       }
       ```
  - **Execution Engine:**
    - Under mutex write lock (`Lock()`), Mockctl applies the numerical adjustment atomically.
    - Validates against schema bounds: if incrementing/decrementing breaches schema `minimum` or `maximum`, Mockctl clamps the value or returns RFC 9110 `422 Unprocessable Entity` ("Numeric field 'availableSeats' cannot be less than minimum 0").
    - Updates entity `updatedAt` timestamp and returns the updated representation with `200 OK`.
  - Guarantees race-free concurrent counter updates across parallel test workers.

### 6.245 HTTP Security Headers Profile & HSTS Simulation (`--security-headers` / `--hsts`)
Modern web applications, electron wrappers, and browser clients operate under strict security policies (OWASP Top 10, PCI-DSS compliance audits, Lighthouse audits):
- **The Missing Security Headers Gap:**
  - Automated security scanners (OWASP ZAP, Burp Suite, Cypress security linters) assert the presence of hardened security headers on all API responses.
  - While Mockctl injects `X-Content-Type-Options: nosniff`, passing individual flags for HSTS, framing protection, and referrer policies is tedious and error-prone.
- **Security Headers Profile Architecture:**
  - Mockctl introduces `--security-headers` (and `--hsts` / `MOCKCTL_SECURITY_HEADERS=true`):
  - When enabled, Mockctl automatically injects standard enterprise security headers into all mock responses:
    1. **HSTS:** `Strict-Transport-Security: max-age=63072000; includeSubDomains; preload`
    2. **Framing Defense:** `X-Frame-Options: DENY`
    3. **Referrer Policy:** `Referrer-Policy: strict-origin-when-cross-origin`
    4. **Permissions Policy:** `Permissions-Policy: camera=(), microphone=(), geolocation=(), payment=()`
    5. **MIME Sniffing Defense:** `X-Content-Type-Options: nosniff`
  - Automatically registers all injected security headers into `Access-Control-Expose-Headers`, ensuring browser test runners can assert compliance without CORS blocks.

### 6.246 Negotiated Media-Type Scoped Example Resolution (`content[mediaType].examples` vs Global Examples)
In OpenAPI 3.0 and 3.1 specifications, operations frequently define multi-representation responses under a single status code (e.g. `200 OK` supporting both `application/json` and `application/xml` or `text/csv`):
- **The Media-Type Format Corruption Bug:**
  - An OpenAPI operation declares:
    ```yaml
    responses:
      '200':
        content:
          application/json:
            examples:
              standard:
                value: { "id": 100, "status": "active" }
          application/xml:
            examples:
              standard:
                value: "<order><id>100</id><status>active</status></order>"
    ```
  - When an XML client requests `Accept: application/xml` and specifies `Prefer: example=standard` (or `?__example=standard`):
  - In naive mock implementations, the example name lookup searches globally across the response and grabs the first entry matching `standard` (the JSON object), attempting to format JSON into an XML response or crashing with serialization errors.
- **Scoped Example Resolution Engine:**
  - Mockctl binds named example resolution strictly to the *negotiated media type representation*:
    1. During content negotiation, Mockctl resolves the target representation MIME type (e.g. `application/xml`).
    2. Inspects `responses[status].content[negotiatedMime].examples[exampleName]`.
    3. If found, returns the exact example payload authored specifically for that MIME representation.
    4. If not found, checks the media type's `schema.example`.
  - Guarantees 100% representation fidelity across multi-format APIs without cross-MIME payload corruption.

### 6.247 Transparent `.json.gz` Compressed Fixture File Ingestion & Export (`--state-file fixtures.json.gz`)
In large enterprise integration test suites, initial mock databases often contain tens of thousands of records (e.g. international catalogs, zip code matrices, financial transaction histories):
- **The Bloated State Fixture Problem:**
  - Uncompressed JSON fixture files easily reach 50MB to 100MB+, consuming excessive git repository storage, slowing down CI runner checkout steps, and exhausting disk space.
- **Gzip Streaming Fixture Architecture:**
  - Mockctl inspects the file path extension of `--state-file` and `--seed-file`:
    1. If the path ends in `.json.gz` or `.gz`:
       - **Startup Decompression:** Streams the file through `gzip.NewReader`, validating gzip magic bytes (`0x1F, 0x8B`) and parsing JSON records into `MemoryStateStore` with bounded memory buffering.
       - **Shutdown Auto-Save:** On graceful server termination, streams the active memory state dump through `gzip.NewWriter`, automatically writing compressed gzip bytes to disk.
    2. **Management API Support:**
       - `GET /__mockctl/state` supports `Accept-Encoding: gzip`, streaming compressed state dumps directly.
       - `POST /__mockctl/state` supports `Content-Encoding: gzip`, ingesting compressed fixtures on the fly.
  - Reduces fixture disk footprints and CI transfer bandwidth by up to 90%+.

### 6.248 W3C `Clear-Site-Data` Header Dynamic Injection (`Prefer: clear-site-data=` / `?__clear_site_data=`)
In modern frontend applications, authentication logout flows (`POST /auth/logout`) and privacy compliance features require the server to instruct browser clients to clear client-side storage:
- **The Logout Testing Defect:**
  - Modern web browsers (Chrome, Edge, Firefox) implement the W3C `Clear-Site-Data` specification. Upon receiving this header, the browser automatically purges cookies, storage (localStorage, sessionStorage, indexedDB), and HTTP cache.
  - When testing user sign-out in Cypress or Playwright, test suites cannot verify that client storage was instructed to clear without the server returning the `Clear-Site-Data` header.
- **Dynamic Clear-Site-Data Injection Engine:**
  - Mockctl supports dynamic `Clear-Site-Data` injection on mock endpoints:
    1. **Via `Prefer` Header:**
       - `Prefer: clear-site-data="cache, cookies, storage"`
       - Or shorthand: `Prefer: clear-site-data=all` (translates to `"*"`)
    2. **Via Query Parameter:**
       - `?__clear_site_data=all`
       - `?__clear_site_data=cookies,storage`
    3. **Sanitization:** Validates directive tokens against the W3C specification (`"cache"`, `"cookies"`, `"storage"`, `"executionContexts"`, `"*"`), escaping illegal characters to prevent header injection.
    4. **CORS Exposure:** Adds `Clear-Site-Data` to `Access-Control-Expose-Headers`.
  - Enables seamless, zero-friction testing of user logout and data-clearing flows.

### 6.249 OpenAPI Query Parameter `allowReserved: false` Strict Percent-Encoding Validation (RFC 3986)
In OpenAPI 3.0 and 3.1 specifications, query parameters specify `allowReserved: false` by default:
- **The RFC 3986 Encoding Gap:**
  - Under RFC 3986 and OpenAPI standards, query parameters with `allowReserved: false` MUST percent-encode reserved characters (`:/?#[]@!$&'()*+,;=`).
  - While Section 6.100 permits unencoded reserved characters when `allowReserved: true` is explicitly enabled, standard mock servers in `--strict` mode fail to enforce the default `allowReserved: false` boundary: when a client sends `?url=https://example.com/callback` without percent-encoding, naive servers silently accept it.
  - In production backends (behind AWS API Gateway, NGINX, or Cloudflare), unencoded reserved characters cause URL parsing errors, path truncation, or request smuggling vulnerabilities.
- **Strict Percent-Encoding Validation Guard:**
  - In `--strict` mode, when an OpenAPI query parameter defines `allowReserved: false` (or omits it):
    1. Mockctl inspects the raw, unescaped URL query string (`r.URL.RawQuery`).
    2. Scans the parameter value for unencoded RFC 3986 reserved characters.
    3. If raw unencoded reserved characters are present (e.g. `?redirect_url=https://api.com`), Mockctl terminates the request immediately with RFC 9110 **`400 Bad Request`**:
       ```json
       {
         "error": "RESERVED_CHARACTERS_NOT_ALLOWED",
         "message": "Query parameter 'redirect_url' contains unencoded RFC 3986 reserved characters (allowReserved is false). Expected percent-encoding.",
         "parameter": "redirect_url"
       }
       ```
  - Enforces strict URI contract compliance and prepares frontend clients for production gateway behavior.

### 6.250 RFC 9110 Multipart Byte-Range Requests (`Range: bytes=0-50, 100-150` -> `206 Partial Content` with `multipart/byteranges`)
While Section 6.53 handles single-range requests (`Range: bytes=0-15`), modern HTTP clients, PDF viewers, and download managers frequently issue multi-range requests:
- **The Multi-Range RFC Specification:**
  - RFC 9110 Section 14.1.2 mandates that when a client requests multiple disjoint byte ranges (e.g. `Range: bytes=0-49, 100-149`), the server MUST respond with **`206 Partial Content`** and a media type of **`multipart/byteranges; boundary=<boundary>`**.
  - Naive servers either reject multi-range requests with `416 Range Not Satisfiable` or fall back to returning the complete `200 OK` body, wasting network bandwidth and breaking client range parsing.
- **Multipart Range Assembly Pipeline:**
  1. **Range Parsing & Bounds Checking:** Parses comma-separated ranges, checking each against resource length $L$. If all ranges are out-of-bounds, returns RFC 9110 `416 Range Not Satisfiable` with `Content-Range: bytes */L`.
  2. **MIME Boundary Synthesis:** Generates a deterministic or pseudo-random multipart boundary string (e.g. `mockctl-range-boundary-<hash>`).
  3. **Multi-Part Body Construction:**
     ```http
     HTTP/1.1 206 Partial Content
     Content-Type: multipart/byteranges; boundary=mockctl-range-boundary-42
     Content-Length: <total-multipart-bytes>

     --mockctl-range-boundary-42
     Content-Type: application/pdf
     Content-Range: bytes 0-49/1000

     <binary bytes 0-49>
     --mockctl-range-boundary-42
     Content-Type: application/pdf
     Content-Range: bytes 100-149/1000

     <binary bytes 100-149>
     --mockctl-range-boundary-42--
     ```
  - Guarantees 100% RFC 9110 compliance for advanced media streaming and fragmented download testing.

### 6.251 OpenAPI 3.1 Webhooks Inbound Receiver & Verification API (`POST /__mockctl/webhooks/receive/{name}`)
While Section 6.76 and 6.155 dispatch outbound webhooks to external targets, modern event-driven architectures require testing inbound webhook flows:
- **The Inbound Webhook Testing Gap:**
  - Microservices and third-party SaaS platforms (Stripe, GitHub, Twilio, Shopify) push webhook events into consumer applications.
  - Test suites need a local mock server capable of receiving inbound webhook deliveries, validating their payloads against the OpenAPI 3.1 `webhooks:` contract, checking cryptographic HMAC signatures, and recording them for test assertions.
- **Receiver & Verification Architecture:**
  1. **Inbound Receiver Route (`POST /__mockctl/webhooks/receive/{name}`):**
     - Matches `{name}` against declared OpenAPI 3.1 `webhooks:` keys (e.g. `orderCreated`, `paymentSucceeded`).
     - In `--strict` mode, validates the request payload against the declared `webhooks[name].post.requestBody.content['application/json'].schema`. Invalid payloads return RFC 9110 `422 Unprocessable Entity` with contract violations.
     - If `--webhook-secret` is configured, verifies `X-Hub-Signature-256: sha256=<hex>` against the payload bytes. Missing or invalid signatures return `401 Unauthorized`.
     - On successful validation, returns RFC 9110 `200 OK {"status": "received", "name": "{name}", "delivery_id": "<uuid>"}`.
  2. **Webhook Journal Inspection API (`GET /__mockctl/webhooks/journal`):**
     - Exposes received webhook deliveries with timestamps, headers, payload bodies, and signature verification outcomes.
     - Supports query filtering: `?name={name}`, `?limit=N`, and non-destructive inspection or purge via `DELETE /__mockctl/webhooks/journal`.
  - Enables comprehensive, closed-loop E2E verification of event-driven webhook producer pipelines.

### 6.252 OpenAPI `readOnly` & `writeOnly` Schema Property Validation in Multipart Form Bodies
While Section 6.19 and 6.103 enforce `readOnly` and `writeOnly` property rules in JSON bodies, file upload forms often carry accompanying metadata:
- **The Multipart Schema Blindspot:**
  - Endpoints accepting `multipart/form-data` frequently combine file attachments with textual metadata parts (e.g. `userId`, `fileId`, `uploadedAt`, `description`).
  - In OpenAPI schemas, attributes like `fileId` and `uploadedAt` are marked `readOnly: true` (assigned by the server upon storage).
  - Standard multipart parsers deserialize form fields into raw string maps, bypassing schema validation and allowing client test suites to send server-managed fields without detection.
- **Strict Multipart Property Enforcement Guard:**
  - In `--strict` mode, during `multipart/form-data` request ingestion:
    1. Reads form value fields via `r.MultipartForm.Value`.
    2. Compares each submitted field key against the operation's `requestBody.content["multipart/form-data"].schema.properties`.
    3. If any client-submitted field is marked `readOnly: true`, Mockctl terminates the request immediately with RFC 9110 **`422 Unprocessable Entity`**:
       ```json
       {
         "error": "READ_ONLY_FIELD_IN_MULTIPART",
         "message": "Multipart form field 'fileId' is declared readOnly in schema and cannot be supplied by client.",
         "field": "fileId"
       }
       ```
    4. Conversely, during synthetic mock response generation for multipart endpoints, any property marked `writeOnly: true` is strictly omitted.
  - Ensures schema access control parity across JSON and multipart content types.

### 6.253 Dynamic Template Macro Math Expressions for Numerical Fields (`{{$math.add ...}}`, `{{$calc ...}}`)
Mockctl provides template macros for strings and dates, but arithmetic calculations in mock responses have historically been constrained:
- **The Calculation Fidelity Gap:**
  - Financial, e-commerce, and billing endpoints (e.g. `POST /orders/calculate`, `POST /tax/estimate`, `POST /wallet/debit`) return numeric totals derived from incoming request quantities, prices, taxes, and discounts.
  - Without arithmetic macros, mock responses return hardcoded static totals that fail client assertions (e.g. `assert response.total == subtotal + tax - discount`).
- **Safe Numerical Math Engine:**
  - Introduces prefix and functional arithmetic expressions into the template macro parser:
    - `{{$math.add <a> <b>}}`: Evaluates $a + b$
    - `{{$math.sub <a> <b>}}`: Evaluates $a - b$
    - `{{$math.mul <a> <b>}}`: Evaluates $a 	imes b$
    - `{{$math.div <a> <b>}}`: Evaluates $a / b$ (safe division with zero guard returning 0 and log warning)
    - `{{$math.round <a> <precision>}}`: Rounds float value $a$ to specified decimal precision.
  - **Dynamic Input Resolution & JSON Unquoting:**
    - Arguments can reference request fields: `{{$math.add $request.body.subtotal $request.body.tax}}`.
    - Arguments can nest: `{{$math.round {{$math.mul $request.body.amount 0.18}} 2}}`.
    - When substituted into a JSON numeric schema property, the value is emitted directly as an unquoted JSON number (`123.45` rather than `"123.45"`).
  - Delivers mathematically authentic financial and cart calculation mocking out of the box.

### 6.254 Stateful In-Memory Collection Full-Text Search Relevance Scoring (`?q=` with `_score` Ranking)
Section 8.13 and 6.150 provide multi-token full-text search filtering across in-memory collections, but without ranking:
- **The Search Ranking Problem:**
  - Boolean substring filtering returns all matching entities in arbitrary storage order (usually chronological insertion order).
  - Modern frontend search components (comboboxes, auto-complete inputs, and search result tables) expect search results ranked by relevance score (`_score`), where an exact match in an entity's `name` or `title` ranks far higher than a match buried in a 1,000-word `body` or `notes` field.
- **In-Memory BM25-Lite Relevance Scorer:**
  - In stateful mode, when an endpoint is queried with `?q=query` or `?search=query`:
    1. Splits search string into lowercase term tokens.
    2. Evaluates each candidate record across all string fields, assigning weighted relevance points:
       - **Title / Name Match:** Weight multiplier **$3.0	imes$** (`name`, `title`, `header`, `subject`).
       - **Exact Prefix Match:** Additional **$+2.0$** bonus points.
       - **Exact Full Phrase Match:** Additional **$+5.0$** bonus points.
       - **General Text Match:** Weight multiplier **$1.0	imes$** (`description`, `content`, `notes`).
    3. If $S > 0$, the entity is retained and annotated with `_score: S`.
    4. Matching records are sorted primarily by `_score DESC` (unless explicitly overridden by `?sort=`).
    5. Exposes `_score` attribute in collection envelope metadata and headers (`X-Search-Max-Score`).
  - Emulates production search engine ranking behaviors (Elasticsearch / Algolia) with zero external binaries.

### 6.255 POSIX Zero-Downtime Socket Handoff & Seamless Binary Restart (`SIGUSR2` / Fork & Exec Lifecycle)
While Section 4.5 implements `SIGHUP` for spec hot-reload, upgrading the Mockctl binary or configuration in long-running CI/CD environments required process restarts:
- **The Connection Interruption Dilemma:**
  - Terminating the server process via `SIGTERM` and starting a new binary drops active HTTP connections and closes the listening TCP socket.
  - Automated test suites running concurrent background requests experience sudden `ECONNREFUSED` or connection reset errors during the restart window.
- **POSIX `SIGUSR2` Seamless Socket Handoff:**
  - Traps `syscall.SIGUSR2` on POSIX systems (Linux, macOS, Termux):
    1. **Listener Descriptor Extraction:** Retrieves the active listener file descriptor (`fd`) from `net.Listener` via `File()`.
    2. **Inheritance Flagging:** Clears `FD_CLOEXEC` on the socket file descriptor and sets environment variable `MOCKCTL_FD=3`.
    3. **Child Process Fork & Exec:** Spawns a new Mockctl process (`exec.Command(os.Args[0], os.Args[1:]...)`) with `cmd.ExtraFiles = []*os.File{listenerFile}`.
    4. **Child Socket Adoption:** The child process detects `MOCKCTL_FD`, adopts the inherited socket via `net.FileListener(os.NewFile(3, "inherited-listener"))`, and immediately begins accepting incoming HTTP connections on the existing port.
    5. **Graceful Parent Drain:** The parent process stops accepting new connections and initiates a 5-second graceful connection drain for all in-flight HTTP requests, exiting cleanly with Code 0 when complete.
  - Guarantees zero dropped TCP connections and zero downtime during binary upgrades and process restarts.

### 6.256 RFC 9110 `If-Range` Conditional Byte-Range Validation (`If-Range: <etag> | <HTTP-date>` -> `206 Partial Content` vs `200 OK` Fallback)
While Section 6.53 and 6.250 handle byte-range requests (`Range: bytes=...`), resuming paused or interrupted downloads requires conditional validation:
- **The Download Corruption Dilemma:**
  - Modern download managers (Chrome, Safari, Firefox, curl, iOS media streaming) send `If-Range: "<etag>"` or `If-Range: <HTTP-date>` alongside `Range: bytes=START-` when resuming an interrupted download.
  - If the resource has been modified on the server since the client began downloading, serving a `206 Partial Content` slice from the *new* file corrupts the client's file on disk (combining the head of the old version with the tail of the new version).
  - RFC 9110 Section 13.1.5 strictly mandates: if the `If-Range` validator does NOT match the current entity validator, the server MUST ignore the `Range` header and return the entire new representation with **`200 OK`**.
- **`If-Range` Evaluation Pipeline:**
  1. Check for incoming `If-Range` header on requests bearing a `Range` header.
  2. Inspect validator format:
     - If quoted string (`"..."` or `W/"..."`), evaluate against entity strong `ETag` (RFC 9110 mandates strong comparison for `If-Range`).
     - If unquoted date, parse as RFC 1123 / RFC 850 / asctime HTTP-date and compare with entity `Last-Modified`.
  3. **Evaluation Outcome:**
     - **Match:** The client possesses an unmutated baseline. Serve the requested byte range with RFC 9110 **`206 Partial Content`** and `Content-Range`.
     - **Mismatch / Stale:** The baseline is outdated. Ignore the `Range` header completely and transmit the full entity representation with RFC 9110 **`200 OK`** and complete `Content-Length`.
  - Guarantees 100% RFC 9110 download resumption fidelity without client file corruption.

### 6.257 Server-Sent Events (SSE) Proxy Keep-Alive Heartbeat Frames (`: ping

` / `: keepalive

`)
While Section 6.144 and 6.210 provide streaming SSE chunks, real-world deployments behind reverse proxies face transport timeouts:
- **The Reverse Proxy Idle Socket Timeout Problem:**
  - In cloud and microservice architectures, mock servers run behind ingress controllers, API gateways, and load balancers (AWS Application Load Balancer, NGINX, Cloudflare, Traefik).
  - These proxies enforce an idle socket timeout (commonly 60 seconds). When an SSE stream experiences quiet periods (e.g. waiting for simulated user events or slow-interval ticks), intermediate proxies terminate the connection with `504 Gateway Timeout` or socket reset (`ECONNRESET`).
- **SSE Comment Heartbeat Architecture:**
  1. **Configurable Heartbeat Timer:** Configurable via CLI flag `--sse-heartbeat <duration>` (default: `15s`, env: `MOCKCTL_SSE_HEARTBEAT`) or per-request override `Prefer: sse-heartbeat=10s` / `?__sse_heartbeat=10`.
  2. **W3C Comment Frame Emission:**
     - Whenever the active event stream is idle for the heartbeat duration, Mockctl flushes an SSE comment frame using `http.Flusher`:
       ```text
       : ping

       ```
     - Under the W3C / HTML5 EventSource specification, lines starting with a colon `:` are treated as comments and discarded by client event parsers (client `EventSource.onmessage` does not fire, preventing frontend data corruption).
     - The comment frame resets the idle connection timers on all upstream reverse proxies, keeping the persistent HTTP connection alive indefinitely.
     - Detects client disconnection immediately via `r.Context().Done()` to prevent goroutine leaks.
  - Ensures enterprise-grade SSE streaming stability across cloud ingress proxies and corporate VPNs.

### 6.258 RFC 9110 Safe Methods Mutation Guard (Idempotency & Read-Only Enforcement for `GET`, `HEAD`, `OPTIONS`)
Mockctl supports dynamic stateful queries, filters, and counter modifications, but safe HTTP methods must remain strictly idempotent:
- **The Safe Method State-Pollution Gap:**
  - RFC 9110 Section 9.2.1 explicitly defines that safe methods (`GET`, `HEAD`, `OPTIONS`, `TRACE`) MUST NOT produce state-altering side effects on the server.
  - If a buggy frontend client or automated test suite sends state mutation query parameters (e.g. `GET /posts/1?_inc=views:1` or `GET /users?deletedAt=2026-01-01`) or attaches a JSON mutation body to a `GET` or `HEAD` request, naive mock engines that blindly process query directives will execute the mutation under write lock.
  - This violates HTTP caching idempotency, corrupts proxy cache keys, and obscures client-side architectural bugs.
- **Strict Safe Method Enforcement Guard:**
  - Mockctl intercepts requests in early stateful middleware:
    1. If `r.Method` is `GET`, `HEAD`, `OPTIONS`, or `TRACE`:
       - All state-altering directives (`?_inc=`, `?_dec=`, `$inc`, `$dec`, batch deletes, mutation bodies) are unconditionally stripped from state execution.
       - In `--strict` mode, if a request explicitly supplies mutation directives on a safe method:
         Mockctl terminates the request immediately with RFC 9110 **`405 Method Not Allowed`** or **`400 Bad Request`**:
         ```json
         {
           "error": "SAFE_METHOD_MUTATION_PROHIBITED",
           "message": "HTTP GET is a safe method (RFC 9110 Section 9.2.1) and cannot execute state-altering mutations. Use POST, PUT, or PATCH.",
           "method": "GET"
         }
         ```
  - Preserves HTTP safe method contracts and guarantees clean separation between data retrieval and state mutation.

### 6.259 Stateful In-Memory Collection Aggregate Metrics & Grouping API (`?_aggregate=` & `?_groupBy=`)
Frontend applications (analytics dashboards, admin consoles, financial portals, metric KPI cards) routinely query summarized and aggregated data:
- **The Dashboard Mocking Bottleneck:**
  - RESTful APIs often provide metric summaries alongside or within collection endpoints (e.g. `totalOrderValue`, `averageRating`, `activeUserCount`).
  - Without server-side aggregation, stateful collections only return slices of raw items. Frontend developers are forced to download entire collections to compute aggregations client-side, causing test slowdowns and mismatching production API contracts.
- **In-Memory Aggregation & Grouping Engine:**
  - Extends collection `GET` endpoints with aggregation directives:
    - `?_aggregate=count,sum:amount,avg:rating,min:price,max:price`
    - `?_groupBy=category`
  - **Execution Under Read Lock:**
    1. Filters the collection using any active query filter criteria (`status=active`, etc.).
    2. Computes requested aggregation metrics across the filtered subset:
       - `count`: Total matching entities.
       - `sum:<field>`: Sum of numerical values (safely ignoring null/non-numeric properties).
       - `avg:<field>`: Arithmetic mean rounded to 2 decimal places.
       - `min:<field>` / `max:<field>`: Minimum and maximum scalar values.
    3. If `?_groupBy=<field>` is specified, bins matching entities by distinct values of the group field and calculates aggregates per group.
    4. **Response Payload Structure:**
       ```json
       {
         "data": [...],
         "aggregate": {
           "count": 142,
           "sum": { "amount": 28450.75 },
           "avg": { "rating": 4.65 },
           "min": { "price": 9.99 },
           "max": { "price": 499.00 }
         }
       }
       ```
  - Empowers frontend engineers to mock complex dashboard widgets and executive analytics out of the box.

### 6.260 Stateful Collection Page Size Clamping & Maximum Limit Defense (`--max-page-size <N>` / CWE-400 Defense)
Section 6.143 protects against out-of-range pagination offsets, but unbounded page sizes present a critical vulnerability:
- **The Unbounded Memory Allocation Vulnerability (CWE-400):**
  - In stateful and mock generation modes, clients request page limits via query parameters (`?limit=N`, `?size=N`, `?page_size=N`).
  - If a misconfigured frontend component or an automated load test sends an astronomical limit (e.g. `?limit=10000000`), the mock server attempts to allocate memory and serialize an array of 10 million entities in a single JSON payload.
  - This leads to memory exhaustion, CPU thread starvation, and catastrophic Go runtime Out-Of-Memory (`fatal error: runtime: out of memory`) panics.
- **Configurable Page Size Clamping Guard:**
  - Mockctl introduces `--max-page-size <N>` (default: `100`, env: `MOCKCTL_MAX_PAGE_SIZE`):
    1. During query parameter parsing, Mockctl inspects pagination limit parameters (`limit`, `size`, `page_size`, `page[size]`).
    2. If `requestedLimit <= 0`: Defaults to standard page size (e.g. `20`).
    3. If `requestedLimit > opts.MaxPageSize`:
       - Automatically clamps the effective limit to `opts.MaxPageSize`.
       - Injects an informational diagnostic warning header:
         `X-Mockctl-Warning: Page size limit clamped to maximum allowed (100)`.
       - In `--strict` mode (when combined with schema validation), if the OpenAPI query parameter declares `maximum: N`, enforces schema validation bounds.
  - Eliminates CWE-400 resource exhaustion vulnerabilities and ensures server stability under high-concurrency load testing.

### 6.261 OpenAPI `style: form, explode: false` Object Parameter Deserialization (RFC 6570 Key-Value Comma Tuples)
While Section 6.154 implements `explode: false` for array parameters, object parameter serialization follows distinct RFC 6570 rules:
- **The Object Form Serialization Gap:**
  - In OpenAPI 3.0 and 3.1 specifications (RFC 6570 Section 3.2.8), when an operation defines a query parameter with schema `type: object` and serialization `style: form, explode: false`, the object is serialized into the query string as alternating comma-delimited key-value tokens:
    - Spec definition: Parameter `filter` of `type: object` with properties `status` and `priority`.
    - Query string: `?filter=status,active,priority,high` (or `?color=R,100,G,200,B,150`).
  - Standard mock servers treat the parameter value as a raw string or split it into a string slice, immediately failing schema validation with `422 Unprocessable Entity` ("Expected object, got string").
- **RFC 6570 Alternating Tuple Deserialization Pipeline:**
  1. Inspects query parameter schema: checks if `type == "object"` and `style == "form"` and `explode == false`.
  2. Splits the raw query parameter value by comma (`,`).
  3. Verifies that the token count is even ($2k$ tokens). If odd in `--strict` mode, returns RFC 9110 `400 Bad Request` ("Malformed key-value tuple in query parameter").
  4. Pairs alternating tokens into map entries: `map[string]any{tokens[i]: tokens[i+1]}`.
  5. Coerces property values according to the schema's defined property types (`integer`, `boolean`, `number`, `string`).
  6. Passes the deserialized structured map into the OpenAPI request validation and stateful filtering pipeline.
  - Restores 100% parameter serialization fidelity across all OpenAPI 3.0/3.1 styles.

### 6.262 HTTP/1.1 Chunked Trailer Headers Support (`Trailer: X-Checksum-SHA256, Server-Timing` / RFC 9110 Section 6.5)
While Section 6.101 and 6.144 provide streaming chunked transfer encodings, production APIs often send trailing metadata:
- **The Streaming Trailer Gap:**
  - In RFC 9110 Section 6.5, chunked transfer encoding (`Transfer-Encoding: chunked`) allows servers to transmit metadata headers *after* the final chunk of body bytes (`0

`).
  - Common production use cases include streaming SHA-256 payload integrity checksums (`X-Checksum-SHA256`), digital signatures, and final aggregate performance metrics (`Server-Timing: total=42.5;desc="Pipeline Complete"`).
  - Clients (such as gRPC-Web test utilities, AWS S3 streaming clients, or custom file download interceptors) fail their verification suites if the server cannot emit trailer fields after the body stream.
- **Trailer Header Emission Pipeline:**
  1. **Trailer Announcement:** If an OpenAPI operation specifies trailer headers or a client request includes `TE: trailers` (or via `Prefer: trailer=<key>:<val>` override):
     - Mockctl sets the initial response header `Trailer: X-Checksum-SHA256, Server-Timing`.
  2. **Streaming Execution & Chunk Delivery:**
     - The response body chunks are written to the client stream via `http.Flusher`.
     - Simultaneously, an in-memory hashing writer (`crypto/sha256`) computes the streaming payload digest.
  3. **Trailer Flushing:**
     - Upon completion of body streaming, Mockctl sets trailer metadata on the `http.ResponseWriter` using Go's `http.TrailerPrefix` convention:
       ```go
       w.Header().Set(http.TrailerPrefix+"X-Checksum-SHA256", hex.EncodeToString(hasher.Sum(nil)))
       w.Header().Set(http.TrailerPrefix+"Server-Timing", fmt.Sprintf("total;dur=%.2f", totalMs))
       ```
     - Transmits the trailing headers directly after the zero-length terminating chunk.
  - Delivers complete RFC 9110 chunked trailer conformance for high-fidelity streaming and integrity testing.

### 6.263 OpenAPI 3.1 Dynamic JSON Schema References (`$dynamicRef` & `$dynamicAnchor` / JSON Schema 2020-12)
While Section 6.203 supports `$defs` and static `$anchor`, OpenAPI 3.1 adopts full JSON Schema 2020-12 dynamic scoping:
- **The Recursive Schema Limitation:**
  - Complex modern API contracts model recursive polymorphic data structures (e.g. Abstract Syntax Tree (AST) query builders, nested tree structures, recursive folder systems, or extensible UI component graphs).
  - In JSON Schema 2020-12 and OpenAPI 3.1, schemas use `$dynamicAnchor: "node"` and `$dynamicRef: "#node"`. When a child item extends or modifies the root schema, `$dynamicRef` dynamically evaluates against the outer enclosing dynamic scope rather than the static lexical scope.
  - Standard JSON Schema validators lacking dynamic scoping treat `$dynamicRef` as a static `$ref` or fail with unknown keyword errors, rejecting valid recursive request payloads with false `422 Unprocessable Entity` errors.
- **Dynamic Scoping Resolution Engine:**
  - Mockctl extends its schema compilation and validation pipeline:
    1. **Dynamic Anchor Registration:** Traverses schemas during startup and hot-reload, tracking all `$dynamicAnchor` identifiers across the schema AST.
    2. **Runtime Scope Tracking:** When evaluating incoming request payloads, maintains an active dynamic evaluation scope stack.
    3. **Dynamic Reference Resolution:** When encountering `$dynamicRef: "#<anchor>"`, the resolver traverses the dynamic scope stack from outermost to innermost:
       - If an outer enclosing schema declared a matching `$dynamicAnchor`, the dynamic ref resolves to that outer definition.
       - If no overriding dynamic anchor exists in the active call stack, it falls back cleanly to the local lexical anchor (behaving like a standard `$ref`).
  - Guarantees 100% OpenAPI 3.1 / JSON Schema 2020-12 compliance for complex recursive and polymorphic API contracts.

### 6.264 OpenAPI Spec-Driven Mock OAuth2 Token Issuer & Sandbox API (`POST /__mockctl/oauth/token` / RFC 6749)
While Section 6.76 and 6.187 enforce OAuth2 scopes on protected resource endpoints, frontend authentication bootstrapping has remained a testing bottleneck:
- **The Frontend Bootstrap Barrier:**
  - Modern Single Page Applications (React, Vue, Angular) and mobile apps utilize standard OAuth2 / OIDC client libraries (`oidc-client-ts`, `next-auth`, `expo-auth-session`, `react-native-app-auth`).
  - Before making any authenticated API requests to `/api/v1/orders`, the client library must first obtain an access token by issuing a request to the OAuth2 token endpoint (`POST /oauth/token` or `POST /oauth2/v2.0/token`).
  - If the mock server only mocks resource endpoints, frontend developers are forced to run heavy external mock identity providers (Keycloak, Dex, mock-oauth2-server) or disable authentication middleware in code, compromising test integrity.
- **Embedded Mock OAuth2 Token Issuer:**
  - Mockctl automatically mounts an RFC 6749 compliant token endpoint at `POST /__mockctl/oauth/token` (and mirrors any path declared as `tokenUrl` in OpenAPI `components.securitySchemes`):
    1. **Grant Type Support:** Handles `grant_type=client_credentials`, `grant_type=password`, and `grant_type=authorization_code` (with simulated authorization codes).
    2. **Scope Resolution:** Validates requested `scope` against OpenAPI declared security scopes; defaults to granting all operation scopes if omitted.
    3. **Token Synthesis:** Issues a structured JSON response conforming to RFC 6749 Section 5.1:
       ```json
       {
         "access_token": "mockctl_token_eyJhbGciOi...",
         "token_type": "Bearer",
         "expires_in": 3600,
         "refresh_token": "mockctl_refresh_...",
         "scope": "read:orders write:orders"
       }
       ```
    4. **Validator Cache Integration:** Automatically registers the generated token and its granted scopes into Mockctl's internal bearer token validator cache. Subsequent incoming resource requests bearing `Authorization: Bearer mockctl_token_...` automatically pass `--strict` security validation without errors.
  - Delivers a zero-setup, self-contained OAuth2 authentication loop for frontend and mobile development teams.

### 6.265 Dynamic Response Template Macro Conditional Logic & Expressions (`{{$if <cond> <then> <else>}}`)
Mockctl provides template macros for math, timestamps, and request field echoing, but branching response logic required static mocks:
- **The Branching Mock Limitation:**
  - Real-world APIs return divergent payload attributes based on input criteria (e.g. returning `tier: "ENTERPRISE"` when `company` is present, or injecting a discount rate `0.25` when `quantity > 100`).
  - Without conditional branching in template macros, developers must maintain multiple static mock files or write custom backend route handlers to test divergent frontend UI states.
- **Safe Conditional Macro Expression Engine:**
  - Extends the template macro parser with safe, bounded conditional expressions:
    - Syntax: `{{$if <expression> <then_value> <else_value>}}`
    - Nested & Ternary Support: Can nest expressions and reference other macros:
      `{{$if (gt $request.body.amount 100) 0.15 0.0}}`
  - **Supported Comparison Operators:**
    - `eq`: Exact equality (`{{$if (eq $request.query.role "admin") "SUPERUSER" "STANDARD"}}`)
    - `ne`: Inequality (`{{$if (ne $request.header.X-Region "US") "INTERNATIONAL" "DOMESTIC"}}`)
    - `gt`, `gte`, `lt`, `lte`: Numeric comparisons (`{{$if (gte $request.body.items 5) "BULK" "RETAIL"}}`)
    - `contains`: Substring or array inclusion (`{{$if (contains $request.body.email "test") "SANDBOX" "LIVE"}}`)
  - **Type Safety & JSON Emission:**
    - Arguments are evaluated safely under sandboxed evaluation limits to prevent infinite loops.
    - Emits unquoted JSON types (booleans, numbers) when the resulting value represents a valid JSON primitive.
  - Allows single mock endpoints to authentically respond to complex stateful user input conditions.

### 6.266 Stateful Relational Cross-Collection Query Filtering by Child Attributes (`?_has=<relation>&<relation>.<prop>=<val>`)
While Section 6.216 provides `?_embed=` and Section 6.259 provides `?_aggregate=`, querying parent collections based on child entity state was missing:
- **The Relational Query Gap:**
  - In relational databases and modern ORMs (Prisma, Django, Laravel, Rails), queries frequently filter parent entities by child relationship existence and attributes:
    - E.g. `GET /users?_has=orders&orders.status=pending` (Fetch users who have pending orders)
    - E.g. `GET /articles?_has=comments&comments.approved=false` (Fetch articles with unapproved comments)
    - E.g. `GET /projects?_has=tasks&tasks.priority=urgent` (Fetch projects containing urgent tasks)
  - Naive mock servers only evaluate top-level attributes on the target collection, returning all users and forcing frontend developers to write complex client-side join filters in their UI test suites.
- **In-Memory Sub-Query Join Filter Pipeline:**
  - When a collection endpoint receives `?_has=<childCollection>`:
    1. **Relationship Resolution:** Inspects the foreign key relationship linking parent collection $P$ to child collection $C$ (using foreign keys like `userId` or spec-declared `x-foreign-key`).
    2. **Child Filtering:** Evaluates any child property constraints passed in the query (`?<childCollection>.<field>=<value>`, including comparison operators like `_gt`, `_in`).
    3. **Sub-Query Join Execution:** Under state read lock, identifies the set of distinct parent IDs referenced by the filtered child records.
    4. **Parent Filtering:** Restricts the parent collection slice exclusively to records whose primary key exists within the matched child foreign key set.
    5. **Pagination & Slicing:** Applies standard pagination (`?page=`, `?limit=`) and sorting (`?sort=`) to the resulting joined parent slice.
  - Provides authentic relational database query semantics across mock collections without external database servers.

### 6.267 HTTP/1.1 `103 Early Hints` Informational Response Simulation (RFC 8297 / Preload Acceleration)
Modern web frameworks and CDN edge workers leverage interim informational responses to accelerate resource loading:
- **The Early Hints Frontend Testing Problem:**
  - Modern frontend rendering engines (Next.js, Remix, Nuxt, Cloudflare Workers, Fastly) utilize RFC 8297 `103 Early Hints`: while the server prepares a slow dynamic response, it immediately transmits `103 Early Hints` containing `Link: </main.css>; rel=preload; as=style` headers so browsers pre-fetch stylesheets and fonts before the main document arrives.
  - Testing whether frontend HTTP clients, Service Workers, Axios interceptors, or headless test runners (Playwright, Cypress) cleanly handle `103 Early Hints` without prematurely aborting the stream or failing connection handshakes requires mock server support.
- **RFC 8297 `103 Early Hints` Simulation Pipeline:**
  - When an endpoint operation specifies preload hints or client sends `Prefer: early-hints`:
    1. **Interim Header Construction:** Assembles standard RFC 8297 informational status:
       ```http
       HTTP/1.1 103 Early Hints
       Link: </assets/style.css>; rel=preload; as=style, </assets/bundle.js>; rel=preload; as=script

       ```
    2. **Immediate Socket Flush:** Writes the `103 Early Hints` status block directly to the client socket via `http.Flusher` prior to executing any configured latency delays (`--delay`, `Prefer: wait=N`) or database queries.
    3. **Lifecycle Continuation:** After the informational response is flushed, Mockctl proceeds through standard routing, latency delay simulation, and payload synthesis.
    4. **Final Response Delivery:** Flushes the final status line (`HTTP/1.1 200 OK`) and complete representation body to the open socket.
  - Enables web performance engineers and frontend teams to benchmark and test Next-Gen Early Hints loading optimizations with zero cloud dependencies.

### 6.268 OpenAPI Path Parameter `style: simple` Array & Object Deserialization (RFC 6570)
While Section 6.142 supports matrix (`;id=123`) and label (`.123`) path parameters, the OpenAPI specification establishes `style: simple` as the default path parameter serialization style:
- **The Simple Path Parameter Gap:**
  - Under RFC 6570 Section 3.2.2 and OpenAPI 3.0/3.1 rules, path parameters default to `style: simple`.
  - When an operation defines an array path parameter (`/users/{ids}` with `schema: {type: array}`), clients serialize it as comma-separated values (e.g. `GET /users/1,2,3`).
  - When an operation defines an object path parameter (`/users/{filter}` with `schema: {type: object}`):
    - With `explode: false` (default): Serializes as alternating comma-separated key-value tokens (e.g. `GET /users/role,admin,dept,eng`).
    - With `explode: true`: Serializes as comma-separated assignment pairs (e.g. `GET /users/role=admin,dept=eng`).
  - Standard mock servers treat path segments as raw scalar strings, causing schema validators to reject composite path parameters with false `400 Bad Request` or `422 Unprocessable Entity` errors.
- **RFC 6570 Simple Path Deserialization Pipeline:**
  - Mockctl inspects the path parameter definition in the compiled OpenAPI route tree:
    1. **Array Deserialization:** If schema is `type: array`, splits the path segment on commas (`,`), trims whitespace, coerces elements to declared item types (`integer`, `string`), and populates the route context parameter as a typed slice (`[]any{1, 2, 3}`).
    2. **Object Deserialization (`explode: false`):** Splits on commas, verifies an even number of tokens, and pairs alternating tokens into a Go map (`map[string]any{"role": "admin", "dept": "eng"}`).
    3. **Object Deserialization (`explode: true`):** Splits on commas, splits each token on `=` into key and value, and populates the map.
    4. **Type Coercion & Schema Validation:** Coerces property values to declared schema types and validates bounds (`enum`, `pattern`, `minimum`) before executing handler logic.
  - Ensures complete RFC 6570 parameter serialization compliance across all path parameter styles.

### 6.269 Server-Sent Events (SSE) Route Live Event Broadcast API (`POST /__mockctl/events/broadcast`)
While Section 6.144 provides streaming SSE chunks and Section 6.282 provides server telemetry, real-time application testing requires on-demand event injection:
- **The Interactive Real-Time Testing Bottleneck:**
  - In modern interactive applications (live trading charts, collaborative document editing, chat feeds, asynchronous task notifications), frontend UIs open persistent SSE streams to routes like `GET /api/v1/notifications/stream`.
  - During end-to-end testing (Playwright, Cypress, Selenium), test scripts need to simulate out-of-band server events (e.g. "payment_succeeded", "task_completed", "chat_message") arriving *while* the browser is actively rendering the page.
  - Without an on-demand route broadcast API, automated tests cannot trigger live push events without disconnecting the client or reloading the page.
- **SSE Route Broadcast Architecture:**
  - Mockctl mounts a dedicated broadcast management endpoint:
    - **Endpoint:** `POST /__mockctl/events/broadcast`
    - **Query Parameters:** `?route=<path>` (specifies target streaming endpoint, e.g. `/api/v1/notifications/stream`) and optional `?event=<name>` (custom SSE event type).
    - **Request Body:** Arbitrary JSON payload or raw text to broadcast:
      ```json
      {
        "event": "order_updated",
        "data": { "id": 101, "status": "shipped", "carrier": "FedEx" }
      }
      ```
  - **Broadcast Dispatch Pipeline:**
    1. Mockctl tracks all active client `http.ResponseWriter` streams grouped by route path in a concurrent thread-safe subscription registry (`sync.RWMutex`).
    2. Formats the incoming event payload into standard W3C SSE frame syntax:
       ```text
       event: order_updated
       id: <uuid>
       data: {"id":101,"status":"shipped","carrier":"FedEx"}

       ```
    3. Iterates over all active subscriber connections for the specified route and flushes the frame immediately via `http.Flusher`.
    4. Automatically prunes stale or disconnected clients whose `r.Context().Done()` has fired.
    5. Returns `200 OK {"status": "broadcasted", "subscribers": N}` detailing the count of receiving clients.
  - Delivers effortless, deterministic simulation of server-push notifications for modern real-time web testing.

### 6.270 OpenAPI Webhook Dead-Letter Queue (DLQ) & Failed Delivery Inspection (`GET /__mockctl/webhooks/dlq`)
While Section 6.183 provides automated webhook retries with exponential backoff, enterprise resilience testing requires handling terminal delivery failures:
- **The Webhook Failure Verification Gap:**
  - In production webhook architectures (Stripe, GitHub, Shopify, AWS SQS), when a destination receiver endpoint continuously fails (returning `500 Internal Server Error`, timing out, or failing TLS verification) and all retry attempts are exhausted, the webhook is moved to a **Dead-Letter Queue (DLQ)**.
  - Automated test suites (e.g. testing webhook failure alerts, receiver downtime recovery, and manual redelivery workflows) have no way to verify that a permanently failed event was properly captured in the DLQ, nor can they trigger manual redelivery without resending the triggering API request.
- **Dead-Letter Queue Management Architecture:**
  - Mockctl introduces an in-memory, circular Dead-Letter Queue buffer (default capacity: 100 failed deliveries):
    1. **DLQ Ingestion:** When a webhook dispatch fails all configured retry attempts (`--webhook-retries`, default: 3):
       - Captures delivery metadata: `id`, `event_name`, `target_url`, `payload`, `attempts` (timestamps, HTTP status codes, error messages), and `final_error`.
       - Appends the failed record to the DLQ buffer and logs an actionable warning badge: `⚠️ [Webhook DLQ] Event 'orderCreated' routed to DLQ (All retries exhausted)`.
    2. **DLQ Inspection Endpoint (`GET /__mockctl/webhooks/dlq`):**
       - Returns the list of dead-lettered events with complete audit trails. Supports query filters `?event=<name>`, `?target_url=<url>`, and `?limit=N`.
    3. **Manual Redelivery Endpoint (`POST /__mockctl/webhooks/dlq/{id}/retry`):**
       - Re-attempts delivery of the specified DLQ event immediately to its target URL.
       - On success, removes the item from the DLQ and records the recovery in the delivery journal.
    4. **DLQ Purge Endpoint (`DELETE /__mockctl/webhooks/dlq`):**
       - Clears all records from the DLQ for clean test isolation.
  - Enables comprehensive E2E testing of webhook fault tolerance, dead-letter routing, and manual recovery operations.

### 6.271 Dynamic Template Macro Auto-Incrementing Sequence Generator (`{{$seq}}` / `{{$seq <name> <start> <step>}}`)
Mockctl provides template macros for UUIDs, timestamps, and arithmetic, but sequential identifier generation has remained challenging:
- **The Sequential Numbering Limitation:**
  - Accounting, billing, invoicing, and ticketing APIs (e.g. `POST /invoices`, `POST /tickets`, `POST /orders`) require sequential, gap-free, or ordered human-readable identifiers:
    - E.g. `INV-001001`, `INV-001002`, `TICKET-1`, `TICKET-2`.
  - Using random integers (`{{$randomInt 1 1000}}`) leads to unpredictable collisions and duplicates, while hardcoded static strings cause uniqueness constraint violations on repeated mutation requests.
- **Thread-Safe Atomic Sequence Engine:**
  - Introduces dynamic sequence macros into Mockctl's template engine:
    - `{{$seq}}`: Global auto-incrementing integer sequence counter starting at `1` with step `1` (`1, 2, 3, ...`).
    - `{{$seq '<name>' <start> <step>}}`: Named, isolated sequence counter with customizable start offset and step increment:
      - `{{$seq 'invoice' 1000 1}}` -> generates `1000`, `1001`, `1002`, ...
      - `{{$seq 'batch' 10 5}}` -> generates `10`, `15`, `20`, ...
  - **Thread-Safety & Seed Reproducibility:**
    - Sequence counters are managed under atomic CPU primitives (`sync/atomic` / mutex) ensuring zero race conditions during concurrent test executions.
    - When `--seed` is specified, sequence counters re-initialize to their baseline values on state reset (`POST /__mockctl/reset` or `s` hotkey), guaranteeing 100% deterministic test reproducibility across runs.
    - Emits unquoted JSON integers when evaluated inside numerical JSON schema fields, and formats as strings when nested inside text templates (e.g. `"ORD-{{$seq 'order' 100 1}}"` -> `"ORD-100"`).
  - Delivers authentic sequential identifier mocking for billing, invoicing, and order processing workflows.

### 6.272 RFC 9111 HTTP `Age` Header & Stale-While-Revalidate Cache Simulation (`Prefer: age=N`, `Prefer: cache-control=...`)
While Section 6.1 injects anti-caching headers and Section 6.114 handles conditional `If-Modified-Since` validation, client cache testing required finer controls:
- **The Stale-While-Revalidate Testing Problem:**
  - Modern frontend data-fetching libraries (TanStack Query / React Query, SWR, Apollo Client, RTK Query) rely heavily on HTTP `Cache-Control: max-age=N, stale-while-revalidate=M` and the RFC 9111 **`Age`** response header to manage client-side cache states.
  - Testing whether frontend components properly display stale cached data while asynchronously revalidating in the background requires the mock server to simulate responses that are already partially aged or stale.
  - Without dynamic cache age simulation, mock servers always return fresh or strictly uncached responses, making it impossible to test cache hit/miss transitions, SWR indicators, and background fetch lifecycles.
- **RFC 9111 Cache Freshness Simulation Pipeline:**
  - Mockctl supports per-request cache simulation overrides via RFC 7240 `Prefer` headers and query parameters:
    1. **`Prefer: age=<seconds>` / `?__age=<seconds>`:**
       - Injects RFC 9111 standard `Age: <seconds>` response header (e.g. `Age: 45`).
       - If `Age >= max-age`, client caching libraries immediately identify the response as stale, triggering background revalidation.
    2. **`Prefer: cache-control="<directives>"` / `?__cache_control="<directives>"`:**
       - Overrides default anti-caching headers with client-specified caching directives (e.g. `Cache-Control: public, max-age=30, stale-while-revalidate=60`).
    3. **CLI Flag `--cache-simulation`:**
       - Enables automatic age progression: tracks creation timestamps of stateful collection entities and dynamically calculates the `Age: <now - entity.updatedAt>` header on `GET` requests.
  - Enables frontend engineers to verify complex client-side caching, optimistic rendering, and background revalidation with complete fidelity.

### 6.273 Stateful Multi-Collection Atomic Transaction API (`POST /__mockctl/tx` / All-or-Nothing Batch Operations)
While Section 6.107, 6.122, and 6.196 implement bulk operations within a single collection, real-world business transactions span multiple collections:
- **The Multi-Collection Integrity Dilemma:**
  - Complex enterprise workflows (e-commerce checkout, banking fund transfers, inventory reservations) require atomic mutations across multiple independent collections:
    - E.g. Insert new order in `orders`, decrement item stock in `inventory`, and append transaction audit log in `audit_logs`.
  - If a client attempts to execute these as individual HTTP requests and the second request fails (e.g. due to schema validation failure or stock boundary violation), the database is left in a corrupted, half-mutated state.
  - Test suites need a way to execute atomic multi-collection transactions with guaranteed all-or-nothing rollback semantics.
- **Atomic Transaction Endpoint Architecture:**
  - Mockctl mounts a dedicated transaction API:
    - **Endpoint:** `POST /__mockctl/tx`
    - **Request Body:** Array of atomic operation descriptors:
      ```json
      {
        "operations": [
          { "op": "insert", "collection": "orders", "data": { "id": "ord_101", "total": 99.50 } },
          { "op": "update", "collection": "inventory", "id": "item_42", "data": { "$dec": { "stock": 1 } } },
          { "op": "insert", "collection": "audit_logs", "data": { "action": "checkout", "orderId": "ord_101" } }
        ]
      }
      ```
  - **Transaction Execution Pipeline:**
    1. **Global Write Lock Acquisition:** Acquires an exclusive write lock (`sync.RWMutex`) across the entire `MemoryStateStore`.
    2. **Staged Snapshot Creation:** Clones shallow references of target collections into an isolated transaction staging context.
    3. **Sequential Execution & Validation:** Executes each operation sequentially against the staged context, validating each against its matching OpenAPI schema, unique constraints, and foreign key rules.
    4. **Commit or Rollback:**
       - **Success:** If all operations succeed without violation, the staged state commits atomically to memory, updating timestamps and triggering webhook subscriptions. Returns `200 OK {"status": "committed", "operations_count": N}`.
       - **Failure / Abort:** If *any* operation fails (schema error, constraint violation, entity not found), the entire transaction aborts immediately. Zero changes are applied to the active collections, and Mockctl returns RFC 9110 **`422 Unprocessable Entity`** detailing the exact failing operation and error cause:
         ```json
         {
           "error": "TRANSACTION_ROLLED_BACK",
           "failed_operation_index": 1,
           "message": "Operation 1 on collection 'inventory' violated minimum constraint: stock cannot be negative.",
           "collection": "inventory"
         }
         ```
  - Delivers complete ACID transaction atomicity across in-memory mock collections for mission-critical enterprise test workflows.

### 6.274 OpenAPI Content Negotiation with Media Type Parameters (`Accept: application/json; version=2.0`)
While Section 6.36 normalized media types by stripping parameters (such as `charset=utf-8`) from incoming request bodies, production APIs frequently utilize media type parameters for representation negotiation:
- **The Media Type Parameter Negotiation Gap:**
  - In modern enterprise APIs (GitHub API, Stripe API, JSON:API, Google APIs), API versioning, profiles, and representation formats are negotiated via parameters in the `Accept` header:
    - E.g. `Accept: application/vnd.myapi.v2+json` vs `Accept: application/vnd.myapi.v1+json`
    - E.g. `Accept: application/json; version=2.0` vs `Accept: application/json; version=1.0`
    - E.g. `Accept: application/json; profile="https://schema.org/Person"`
  - In OpenAPI specifications, operation responses define distinct schemas under these parameterized keys:
    ```yaml
    responses:
      "200":
        content:
          "application/json; version=1.0":
            schema: { $ref: "#/components/schemas/UserV1" }
          "application/json; version=2.0":
            schema: { $ref: "#/components/schemas/UserV2" }
    ```
  - Standard mock servers strip all parameters prior to content negotiation, collapsing `application/json; version=2.0` into generic `application/json`. As a result, the server always returns the first schema (UserV1), completely ignoring the client's requested version parameter and breaking frontend version migration tests.
- **Parameter-Aware Content Negotiation Pipeline:**
  - Mockctl extends its content negotiation engine:
    1. **Accept Header Parsing:** Parses client `Accept` headers into structured media ranges using `mime.ParseMediaType`, capturing the base media type (`type/subtype`) and the parameter dictionary (`map[string]string`).
    2. **Exact Parameter Matching (Tier 1):** Scans the operation's `responses[status].content` map for candidate keys sharing both the same base type and matching parameter key-values (e.g. `version=2.0`). If an exact parameter match exists, Mockctl synthesizes mock data using that specific schema.
    3. **Quality Factor & Specificity Hierarchy:** Evaluates client `q` weights and media range specificity (`type/subtype; params` > `type/subtype` > `type/*` > `*/*`).
    4. **Response Header Setting:** Echoes the exact negotiated media type and parameters in the response `Content-Type` header (e.g. `Content-Type: application/json; version=2.0; charset=utf-8`).
  - Restores complete API contract fidelity for versioned and parameterized enterprise APIs.

### 6.275 Stateful Collection Full-Text Search Match Highlighting & Contextual Snippets (`?_highlight=true` & `?_snippet=field:N`)
While Section 6.150 provides multi-token search and Section 6.254 provides relevance scoring (`_score`), modern frontend search components require highlighted excerpts:
- **The UI Search Highlighting Gap:**
  - Search UI libraries (Algolia InstantSearch, Meilisearch JS, combobox autocomplete widgets, data tables) render matching search terms surrounded by HTML highlight tags (e.g. `Apple <mark>MacBook</mark> Pro`).
  - In addition, long text fields (e.g. `description`, `content`, `biography`) require truncated contextual snippets (e.g. `...accessories compatible with <mark>MacBook</mark> laptops including...`) to display excerpts without dumping entire multi-paragraph strings.
  - Without server-side highlight support, frontend developers cannot test highlight rendering, DOM XSS sanitization, or excerpt truncation without writing bespoke mock interceptors.
- **In-Memory Search Highlighting & Snippet Engine:**
  - Extends stateful collection `GET` queries with highlighting directives:
    - `?_highlight=true` (or `?_highlight=name,title,description` for specific fields)
    - `?_highlight_tag=mark` (default: `mark`, supports `em`, `strong`, `b`, or custom tags)
    - `?_snippet=<field>:<length>` (e.g. `?_snippet=description:80` for 80-character excerpts)
  - **Highlight Processing Under Read Lock:**
    1. During tokenized search matching (`?q=query`), records the byte offsets of all term matches within string attributes.
    2. Constructs a parallel `_highlightResult` metadata map on each matching entity:
       ```json
       {
         "id": 42,
         "title": "Apple MacBook Pro 16",
         "description": "High performance laptop with M3 Max chip and liquid retina display.",
         "_score": 8.5,
         "_highlightResult": {
           "title": { "value": "Apple <mark>MacBook</mark> Pro 16", "matchLevel": "full" },
           "description": { "value": "...laptop with <mark>M3</mark> Max chip...", "matchLevel": "partial" }
         }
       }
       ```
    3. Truncates snippets cleanly at word boundaries with leading/trailing ellipsis (`...`) when `?_snippet=` is specified.
  - Empowers frontend engineers to test search autocompletion, highlighting, and snippet UI states natively.

### 6.276 Dynamic Template Macro Cryptographic Hashing & Base64 Encoding Utilities (`{{$hash.sha256 ...}}`, `{{$base64.encode ...}}`)
Mockctl provides template macros for timestamps, arithmetic, sequences, and conditionals, but cryptographic transformations remained unaddressed:
- **The Cryptographic Mocking Gap:**
  - When mocking authentication tokens, payment callbacks, webhooks, audit logs, or opaque pagination cursors (e.g. `POST /auth/token`, `POST /webhooks/verify`, `GET /items?cursor=...`), mock response payloads frequently require derived cryptographic hashes or base64 encodings:
    - E.g. Token fingerprint: `token_hash: "{{$hash.sha256 $request.body.token}}"`
    - E.g. Signature digest: `signature: "{{$hash.hmac_sha256 $request.body.payload 'webhook_secret'}}"`
    - E.g. Opaque cursor: `next_cursor: "{{$base64.encode $request.body.id}}"`
  - Without hashing and encoding macros, mock responses must rely on hardcoded static strings (which fail client assertions when request inputs change) or random strings.
- **Cryptographic & Encoding Macro Utilities:**
  - Mockctl introduces safe hashing and encoding functions into the template macro parser:
    - **SHA-256 Digest:** `{{$hash.sha256 <value>}}` -> emits 64-character lowercase hexadecimal hash.
    - **MD5 Digest:** `{{$hash.md5 <value>}}` -> emits 32-character lowercase hexadecimal hash.
    - **HMAC SHA-256 Digest:** `{{$hash.hmac_sha256 <value> <secret>}}` -> computes HMAC-SHA256 signature.
    - **Base64 Encoding:** `{{$base64.encode <value>}}` -> encodes string to standard RFC 4648 Base64.
    - **Base64 Decoding:** `{{$base64.decode <value>}}` -> decodes Base64 string to plaintext.
  - **Safety & Argument Resolution:**
    - Arguments can reference request fields: `{{$hash.sha256 $request.body.client_id}}`.
    - Evaluated safely within bounded memory allocations to prevent CPU denial-of-service on large strings.
  - Delivers authentic cryptographic and encoding transformations for realistic security and token API mocking.

### 6.277 Stateful In-Memory Collection Schema Validation On-Write in Non-Strict Mode (`--validate-mutations`)
Teams frequently require a balanced operational profile between total strictness and total leniency:
- **The Lenient State Pollution Dilemma:**
  - In `--strict` mode, Mockctl validates everything: query parameters, headers, paths, and bodies. While ideal for contract compliance testing, strict mode can be too rigid during early exploratory UI prototyping where query parameters or optional headers are still in flux.
  - Conversely, standard mode is completely lenient: any request is accepted. However, if a frontend developer makes a bug in a mutation payload (`POST /users` sending `"age": "twenty"` instead of `20`), standard mode silently ingests the malformed record into the in-memory state store.
  - Subsequent collection queries or UI components retrieve the corrupt data, leading to confusing crashes in unrelated parts of the test suite.
- **Targeted Mutation Validation Guard:**
  - Mockctl introduces `--validate-mutations` (CLI flag) and `MOCKCTL_VALIDATE_MUTATIONS=true` (environment variable):
    1. **Selective Scope:** Applies schema validation *strictly and exclusively* to mutating operations (`POST`, `PUT`, `PATCH`) targeting in-memory state collections.
    2. **Read & Routing Leniency:** Read endpoints (`GET`, `HEAD`, `OPTIONS`), non-stateful mock routes, and query parameters remain completely lenient.
    3. **On-Write Enforcement:** When a client submits a payload to create or update an in-memory entity:
       - The payload is validated against the operation's `requestBody` schema.
       - If validation fails, Mockctl rejects the mutation immediately with RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "error": "STATEFUL_MUTATION_SCHEMA_VIOLATION",
           "message": "Field 'age' expected integer, received string.",
           "field": "age"
         }
         ```
       - Zero state mutations occur, preserving database integrity.
  - Combines exploratory developer velocity with bulletproof in-memory data integrity.

### 6.278 Stateful Relational Cascading Soft-Delete & Cascading Restore (`x-soft-delete` with `?cascade=true` & `POST /collection/{id}/restore?cascade=true`)
While Section 6.222 introduced soft-deletion (`deletedAt`), relational schemas require cascading lifecycle management:
- **The Relational Orphan Problem in Soft-Deletes:**
  - In relational database models (e.g. `users` having child `orders` or `posts`), soft-deleting a parent user without cascading leaves all dependent child records in an active state (`deletedAt == null`).
  - Child collection queries (`GET /orders`) continue to return records referencing a non-existent, soft-deleted parent, violating referential integrity and leaking orphaned data.
  - Furthermore, when the parent user is restored (`POST /users/1/restore`), restoring child records requires individual, tedious manual requests.
- **Cascading Soft-Delete & Restore Lifecycle Pipeline:**
  - Mockctl extends soft-delete operations with cascading referential integrity:
    1. **Cascading Soft-Delete:**
       - When `DELETE /parents/{id}` is executed on a collection declaring `x-soft-delete: true`:
       - If query parameter `?cascade=true` is present (or foreign key schema defines cascading deletion):
         - Mockctl sets `deletedAt = <RFC3339_timestamp>` on the parent entity.
         - Automatically queries all child collections sharing that parent's foreign key and sets the identical `deletedAt` timestamp across all matching child records under write lock.
         - Annotates child records with `cascadeBatchId: <uuid>` to track the deletion group.
    2. **Cascading Restoration (`POST /parents/{id}/restore?cascade=true`):**
       - Restores the parent record by clearing its `deletedAt` timestamp (`deletedAt: null`).
       - Simultaneously queries all child collections for records bearing matching `cascadeBatchId` and atomically clears their `deletedAt` timestamps.
    3. **Query Isolation:** Default collection queries (`GET /orders`) automatically filter out soft-deleted child records unless explicitly queried with `?include_deleted=true`.
  - Delivers complete, production-grade relational soft-deletion and restoration lifecycles out of the box.

### 6.279 OpenAPI Spec-Driven Webhook Dual-Secret Signature Rotation (`--webhook-secret-old` / Dual HMAC Signatures)
While Section 6.177 signs outbound webhooks with HMAC SHA-256 (`X-Hub-Signature-256`), enterprise security testing requires validating secret rotation:
- **The Secret Rotation Downtime Vulnerability:**
  - In enterprise production architectures (Stripe, GitHub, Shopify, Twilio), security policies require rotating webhook signing secrets periodically or upon credential compromise.
  - To prevent downtime during secret rotation, webhook dispatchers implement dual-secret rotation:
    - The dispatcher computes signatures using **both** the new active secret and the retiring old secret.
    - It transmits both signatures in the header (e.g. `X-Hub-Signature-256: sha256=<new_sig>, sha256=<old_sig>` or Stripe format `t=timestamp,v1=sig1,v1=sig2`).
    - The client's webhook receiver middleware checks incoming signatures against its configured secret. If either signature matches, the payload is accepted.
  - Without dual-secret simulation, engineering teams cannot verify that their webhook receivers withstand secret rotation drills without dropping live events.
- **Dual-Secret Signature Architecture:**
  - Mockctl introduces `--webhook-secret-old <secret>` (CLI flag) and `MOCKCTL_WEBHOOK_SECRET_OLD` (environment variable):
    1. **Single Secret Operation:** When only `--webhook-secret` is provided, Mockctl signs payloads with a single signature: `X-Hub-Signature-256: sha256=<sig>`.
    2. **Dual Secret Operation:** When both `--webhook-secret <new>` and `--webhook-secret-old <old>` are configured:
       - Mockctl computes HMAC-SHA256 digest $D_{new}$ using the active secret.
       - Simultaneously computes HMAC-SHA256 digest $D_{old}$ using the retiring secret.
       - Formats and injects comma-separated signatures:
         `X-Hub-Signature-256: sha256=<D_new>, sha256=<D_old>`.
       - For Stripe-compatible webhook endpoints, formats dual signature headers:
         `Stripe-Signature: t=<timestamp>,v1=<D_new>,v1=<D_old>`.
    3. **Journal Audit:** Logs both signature digests in the request journal (`GET /__mockctl/webhooks/journal`) for test verification.
  - Enables enterprise automated test suites to rigorously verify zero-downtime webhook credential rotation.

### 6.280 CORS Dynamic Wildcard Subdomain & Pattern Matching (`--cors-origins "*.staging.example.com"`)
While Section 6.285 provides an explicit `--cors-origins` whitelist, modern cloud deployments require dynamic origin matching:
- **The Ephemeral Preview Domain Dilemma:**
  - Modern frontend engineering platforms (Vercel, Netlify, Cloudflare Pages, AWS Amplify, Kubernetes review apps) automatically deploy every pull request and feature branch to a unique dynamic subdomain (e.g. `https://pr-104-myapp.staging.example.com` or `https://project-feat-auth.vercel.app`).
  - Standard CORS middlewares require exact literal string matching. Because branch URLs change with every Git commit, developers cannot statically enumerate thousands of ephemeral preview origins in `--cors-origins`.
  - Disabling CORS entirely (`--no-cors`) is dangerous and prevents testing browser security headers.
- **Wildcard Subdomain & Regex Origin Matching Engine:**
  - Mockctl extends `--cors-origins` to support wildcard globs (`*`) and RFC 1034 domain wildcards:
    1. **Glob Syntax Support:**
       - Subdomain wildcards: `*.staging.example.com` matches `https://pr-1.staging.example.com` and `https://feat-auth.staging.example.com`.
       - Cloud provider prefixes: `https://*-preview.vercel.app` matches dynamic Vercel deployments.
       - Port wildcards: `http://localhost:*` matches any local development server port.
    2. **Preflight Evaluation Pipeline:**
       - On incoming `OPTIONS` preflight or simple requests, extracts the incoming `Origin` header.
       - Compares the origin against configured exact origins and wildcard glob patterns via `path.Match` / regex compilation.
       - If a pattern matches, Mockctl reflects that specific incoming origin directly in `Access-Control-Allow-Origin: <origin>` and sets `Vary: Origin`.
       - If no pattern matches, preflight requests are rejected immediately with RFC 9110 **`403 Forbidden`**.
  - Delivers zero-friction CORS compatibility for modern CI/CD branch preview deployments.

### 6.281 Stateful Collection Geo-Spatial Proximity & Bounding-Box Filtering (`?_near=` & `?_bbox=`)
While Section 6.150 and 6.254 provide full-text search and relevance scoring, location-based applications require spatial query filtering:
- **The Spatial Mocking Bottleneck:**
  - In modern mobile and web applications (store locators, ride hailing, food delivery, logistics tracking, real estate listings), endpoints query entities based on geographic coordinates:
    - E.g. Proximity radius: `GET /stores?_near=37.7749,-122.4194,10` (stores within 10km of coordinates)
    - E.g. Map viewport bounding box: `GET /drivers?_bbox=-122.5,37.7,-122.3,37.8` (drivers within minLng, minLat, maxLng, maxLat)
  - Currently, Mockctl only supports scalar string/number comparisons (`_gt`, `_lt`). Frontend developers building map views or distance-sorted lists must download entire datasets and compute spatial trigonometry in client code.
- **In-Memory Haversine & Bounding-Box Spatial Engine:**
  - Mockctl extends collection query evaluation under read lock:
    1. **Proximity Radius Filtering (`?_near=<lat>,<lng>,<radius_km>`):**
       - Identifies latitude and longitude properties on candidate entities (auto-detecting `lat`/`latitude` and `lng`/`lon`/`longitude`, or via `?_lat_prop=lat&_lng_prop=lng`).
       - Calculates great-circle distance using the spherical Haversine formula:
         $$d = 2R rcsin\left(\sqrt{\sin^2\left(rac{\Delta\phi}{2}
ight) + \cos(\phi_1)\cos(\phi_2)\sin^2\left(rac{\Delta\lambda}{2}
ight)}
ight)$$
         (where $R = 6371	ext{ km}$).
       - Filters entities where $d \le 	ext{radius}$.
       - Injects calculated distance metadata: `_distance_km: 4.25` into each matching record.
       - Sorts results by `_distance_km ASC` by default (closest first).
    2. **Bounding-Box Filtering (`?_bbox=<min_lng>,<min_lat>,<max_lng>,<max_lat>`):**
       - Evaluates coordinate inclusion: $	ext{min\_lat} \le 	ext{lat} \le 	ext{max\_lat}$ and $	ext{min\_lng} \le 	ext{lng} \le 	ext{max\_lng}$.
  - Delivers authentic spatial and geographic query mocking for location-based frontend applications.

### 6.282 Dynamic Response Template Macro Array Generation & List Comprehension (`{{#repeat N}}` / `{{#each}}`)
Mockctl provides template macros for scalars, math, and conditionals, but generating dynamic arrays remained constrained:
- **The Dynamic Array Generation Limitation:**
  - In real-world APIs, mock responses need to return collections or arrays of dynamic length without requiring hundreds of lines of duplicated static JSON examples:
    - E.g. Returning a list of 10 items: `"items": [{{#repeat 10}} {"id": "{{$seq 'item'}}", "price": {{$randomInt 10 50}}} {{/repeat}}]`
    - E.g. Mapping an incoming batch request array into an output response array:
      `"results": [{{#each $request.body.ids}} {"id": "{{this}}", "status": "processed"} {{/each}}]`
  - Without array iteration macros, developers must manually hardcode static lists or write custom backend handlers.
- **Template Macro Block Iteration Engine:**
  - Extends the template macro parser with bounded block helpers:
    1. **`{{#repeat <N>}} ... {{/repeat}}`:**
       - Repeats the enclosed JSON template block $N$ times, joining iterations with commas (`,`).
       - Supports special contextual variables: `{{@index}}` (0-based) and `{{@count}}` (1-based).
       - Bounded iteration limit: $N$ is capped at `100` iterations to eliminate CPU/memory resource exhaustion.
    2. **`{{#each <array_ref>}} ... {{/each}}`:**
       - Resolves `<array_ref>` against the incoming request context (e.g. `$request.body.items`).
       - Iterates over elements, exposing `{{this}}` (current value) or `{{this.property}}` (object property), `{{@index}}`, and `{{@first}}`/`{{@last}}`.
       - Renders empty array `[]` if input array is missing or empty.
  - Enables single mock response templates to dynamically generate arbitrary-length arrays and reflect batch operations cleanly.

### 6.283 Stateful In-Memory Collection Named Snapshot Tagging & Point-in-Time Restore API (`POST /__mockctl/snapshots`)
While Section 6.175 provides baseline seed resetting, complex multi-step test workflows require granular state checkpoints:
- **The Test Branching Reset Penalty:**
  - End-to-end integration test suites (Playwright, Cypress, Vitest) routinely execute branching test matrix scenarios:
    - Step 1: Baseline setup.
    - Step 2: User adds 3 items to shopping cart. (State Checkpoint A)
    - Branch 1: User completes checkout successfully.
    - Branch 2: User applies invalid coupon code.
    - Branch 3: User cart times out.
  - To test Branches 2 and 3, test runners must currently call `POST /__mockctl/reset` and re-execute all initial API requests for Step 1 and Step 2 from scratch. In large test suites with hundreds of scenarios, this causes massive test slowdowns.
- **Named In-Memory Snapshot Architecture:**
  - Mockctl mounts state snapshot management endpoints:
    - **`POST /__mockctl/snapshots?name=<tag>`:**
      - Under read lock, performs an instantaneous deep-clone of the entire `MemoryStateStore` into an in-memory snapshot registry keyed by `<tag>`.
      - Returns `201 Created {"status": "snapshot_created", "name": "<tag>", "collections": N, "items": M}`.
    - **`POST /__mockctl/snapshots/<tag>/restore`:**
      - Under write lock, atomically replaces active collections with the cloned state from snapshot `<tag>` in sub-millisecond time.
      - Returns `200 OK {"status": "restored", "name": "<tag>"}`.
    - **`GET /__mockctl/snapshots`:**
      - Lists all active named snapshots with creation timestamps, memory sizes, and entity counts.
    - **`DELETE /__mockctl/snapshots/<tag>`:**
      - Deletes a named snapshot checkpoint to reclaim memory.
  - Accelerates multi-step E2E test runs by over 10x through instantaneous in-memory checkpoint branching.

### 6.284 OpenAPI Spec-Driven Mock File Streaming with Dynamic Chunk Throttling & Byte Injection (`Prefer: download-speed=`)
While Section 6.106 and 6.155 serve static files and binary byte-ranges from disk, large file testing causes repository bloat:
- **The Large File Testing Dilemma:**
  - When frontend teams build file download managers, media players, and data export screens, they must test progress indicators (e.g. "45% downloaded"), pause/resume controls, network disconnect recovery, and download speed meters.
  - Committing 50MB–1GB dummy files into Git repositories causes severe repository bloat and slow CI clone times.
  - Furthermore, serving files at full localhost loopback speed (10+ Gbps) completes transfers in milliseconds, preventing UI progress bars from ever rendering.
- **Synthetic Streamed File Generator & Bandwidth Throttler:**
  - Mockctl introduces dynamic synthetic file streaming for binary media endpoints (`application/octet-stream`, `application/pdf`, `video/mp4`, `image/*`):
    1. **Dynamic Size Specification:**
       - Client requests specify synthetic file size via query parameter `?__size=50MB` or header `Prefer: download-size=50MB` (supports `KB`, `MB`, `GB`).
    2. **Bandwidth Throttling (`Prefer: download-speed=<rate>`):**
       - Formats rate limits: `download-speed=256kbps` (or `?__speed=256kbps`, `1mbps`, `512kbps`).
    3. **Zero-Disk Streaming Pipeline:**
       - Mockctl calculates total byte length, sets `Content-Length: <size>`, and streams deterministic pseudo-random chunks (using a fast Xorshift generator) via `http.Flusher`.
       - Paces chunk delivery with precision sleep intervals to strictly adhere to the requested transfer rate.
       - Disconnection aware: immediately aborts streaming if `r.Context().Done()` fires.
  - Enables high-fidelity download UI and progress bar testing with exactly 0 bytes of disk storage.

### 6.285 RFC 9111 Client Cache-Control Revalidation Guard (`Cache-Control: no-cache` / `max-age=0`)
While Section 6.114 evaluates conditional HTTP headers (`If-None-Match`, `If-Modified-Since`), client-forced revalidations require priority:
- **The Hard Refresh Cache Bypass Gap:**
  - RFC 9111 Section 5.2 defines client cache-control request directives:
    - When a user performs a "Hard Refresh" in a web browser (e.g. `Ctrl+F5` or `Cmd+Shift+R`), the browser sends a conditional request carrying `If-None-Match` or `If-Modified-Since` accompanied by `Cache-Control: no-cache` (or `Pragma: no-cache` or `Cache-Control: max-age=0`).
  - Standard naive mock servers only inspect conditional validators (`ETag`/`Last-Modified`): if the entity has not changed, the server immediately short-circuits with `304 Not Modified`.
  - This violates RFC 9111 Section 5.2, which strictly mandates that client `no-cache` and `max-age=0` directives MUST override conditional validation, forcing the origin server to generate and return a full, fresh representation with **`200 OK`**.
- **RFC 9111 Client Revalidation Override Pipeline:**
  - In conditional caching middleware:
    1. **Directive Inspection:** Before evaluating `If-None-Match` or `If-Modified-Since`, Mockctl inspects incoming request headers for client revalidation directives:
       - `Cache-Control: no-cache`
       - `Cache-Control: max-age=0`
       - `Pragma: no-cache`
    2. **Conditional Bypass:**
       - If any revalidation directive is present:
         - Mockctl bypasses conditional 304 evaluation entirely.
         - Treats the request as an unconditional `GET`.
         - Serves the full entity representation with RFC 9110 **`200 OK`**, accompanied by updated `ETag` and fresh caching headers.
  - Guarantees 100% RFC 9111 compliance for browser hard refreshes and forced cache invalidation workflows.

### 6.286 RFC 9110 `Accept-Charset` Content Negotiation & ISO-8859-1 Transcoding (`Accept-Charset: iso-8859-1`)
While Section 6.82 normalizes media types and strips `charset=utf-8` on incoming request bodies, outgoing character encoding negotiation is required for legacy and international systems:
- **The Character Encoding Interoperability Gap:**
  - RFC 9110 Section 12.5.2 defines `Accept-Charset` content negotiation.
  - Legacy desktop applications (Delphi, VB6), financial mainframe integrations, and embedded IoT devices operate strictly in single-byte character encodings (such as ISO-8859-1 / Latin-1) and cannot parse multi-byte UTF-8 streams.
  - When an HTTP client sends `Accept-Charset: iso-8859-1, utf-8;q=0.8` or `Accept-Charset: utf-8;q=0` (explicitly forbidding UTF-8):
    - Naive servers blindly return UTF-8 JSON payloads, causing character corruption (Mojibake, corrupted accents like `é` turning into `Ã©`) in Latin-1 parsers.
    - If the client explicitly forbids UTF-8 (`utf-8;q=0`) and the server only supports UTF-8, RFC 9110 strictly mandates returning **`406 Not Acceptable`**.
- **RFC 9110 Charset Negotiation & Transcoding Pipeline:**
  - In response serialization middleware:
    1. **Charset Header Inspection:** Parses `Accept-Charset` headers into quality-weighted lists (defaulting to UTF-8 if header is omitted or contains `*`).
    2. **Transcoding Execution:**
       - If `iso-8859-1` is negotiated with higher quality weight than `utf-8`:
         - Mockctl encodes the synthesized UTF-8 response bytes through `golang.org/x/text/encoding/charmap.ISO8859_1`.
         - Characters outside the ISO-8859-1 code page are safely replaced with standard substitution characters (`?`).
         - Injects `Content-Type: <media-type>; charset=iso-8859-1` and recalculates `Content-Length`.
    3. **406 Not Acceptable Rejection:**
       - If client sends `Accept-Charset: utf-8;q=0` and does not accept `iso-8859-1`, or requests an unsupported encoding (e.g. `shift_jis`, `gb2312`), Mockctl terminates the request immediately with RFC 9110 **`406 Not Acceptable`**:
         ```json
         {
           "error": "CHARSET_NOT_ACCEPTABLE",
           "message": "Server cannot fulfill request with negotiated charsets. Supported: utf-8, iso-8859-1.",
           "supported": ["utf-8", "iso-8859-1"]
         }
         ```
  - Delivers complete RFC 9110 character set negotiation fidelity for enterprise and legacy client testing.

### 6.287 OpenAPI 3.0/3.1 Server URL Template Variable Enum Validation in Strict Mode
While Section 6.284 allows `--server-var <key>=<val>` CLI variable overrides, OpenAPI specification compliance requires validating variable values against declared enum constraints:
- **The Unchecked Server Variable Blindspot:**
  - In OpenAPI 3.0 and 3.1 specifications, server objects support parameterized URL templates with enum constraints:
    ```yaml
    servers:
      - url: https://{environment}.api.example.com/{version}
        variables:
          environment:
            default: staging
            enum: [prod, staging, sandbox]
          version:
            default: v1
            enum: [v1, v2]
    ```
  - While default variable substitution works for valid variables, in `--strict` mode or during incoming request host evaluation:
    - If a developer passes an illegal environment flag (e.g. `--server-var environment=qa` or `--server-var version=v3`), or if an incoming client `Host` header attempts to target an undeclared environment variant:
    - Standard mock servers blindly substitute the invalid string, constructing invalid base paths or silently accepting out-of-contract environment routes.
- **Strict Server Variable Enum Guard Pipeline:**
  - Mockctl enforces contract boundaries on server variables:
    1. **Startup Flag Validation:** During server boot, validates all `--server-var <key>=<val>` flags against the spec's `servers[i].variables[key].enum` definitions.
       - If a variable value does not match any entry in its declared `enum` array, Mockctl fails startup immediately with Exit Code 2 (Flag Error) and actionable terminal diagnostics:
         `❌ Error: Server variable 'environment=qa' is invalid. Permitted enum values: [prod, staging, sandbox]`.
    2. **Host Routing Validation:** In `--strict` mode, when incoming requests supply Host headers with variable prefixes, Mockctl extracts the variable segment and validates it against the active server variable enum list, returning RFC 9110 **`400 Bad Request`** on enum mismatch.
  - Guarantees strict OpenAPI server URL template contract compliance.

### 6.288 Stateful In-Memory Collection Schema Migration & Field Evolution API (`POST /__mockctl/schema/migrate`)
While Section 6.175 and 6.283 provide baseline resetting and named snapshots, schema iteration during active testing required destructive resets:
- **The In-Memory Schema Drift Dilemma:**
  - In agile test development and CI/CD pipelines, OpenAPI specifications evolve rapidly:
    - A schema field `name` is split into `firstName` and `lastName`.
    - A new mandatory property `status` with default `"active"` is added.
    - A deprecated property `legacyId` is removed.
  - When the mock server reloads an updated specification (`--watch` or `POST /__mockctl/reload`), existing in-memory state collections populated by earlier test steps fail `--strict` schema validation because existing entities contain outdated schema structures.
  - Previously, developers were forced to call `POST /__mockctl/reset`, wiping all mutated state and replaying hundreds of preceding setup calls from scratch.
- **In-Memory Schema Migration Engine:**
  - Mockctl mounts a dedicated schema evolution endpoint:
    - **Endpoint:** `POST /__mockctl/schema/migrate`
    - **Request Body:** Declarative migration directives:
      ```json
      {
        "collection": "users",
        "rename": { "name": "fullName" },
        "backfill": { "status": "active", "tier": "standard" },
        "remove": ["legacyId", "tempToken"]
      }
      ```
  - **Migration Execution Pipeline:**
    1. **Write Lock Acquisition:** Acquires an exclusive write lock across the `MemoryStateStore`.
    2. **Entity Transformation:** Iterates over all entities in the target collection:
       - Renames specified properties, preserving existing values.
       - Backfills missing properties with specified default values.
       - Deletes deprecated properties specified in the `remove` list.
       - Refreshes entity `updatedAt` timestamps.
    3. **Schema Re-Validation:** If `--strict` or `--validate-mutations` is active, validates the migrated entities against the newly active OpenAPI schema.
    4. **Commit & Telemetry:** Commits transformations and returns `200 OK {"status": "migrated", "collection": "users", "records_migrated": N}`.
  - Enables zero-friction, non-destructive schema iteration across long-running CI/CD test suites.

### 6.289 HTTP Multi-Hop Redirection Chains & Loop Testing Simulation (`Prefer: redirect-hops=N` / `Prefer: redirect-loop=true`)
While Section 6.192 provides single-hop 3xx redirections (`301`, `302`, `307`, `308`), testing HTTP client redirect handling requires multi-step flows:
- **The Redirect Interceptor Testing Problem:**
  - Frontend HTTP client libraries, Axios interceptors, mobile networking frameworks (Retrofit, URLSession), and reverse proxies implement complex redirect logic:
    - Max redirect limits (e.g. cURL default `--max-redirs 50`, Axios default `maxRedirects: 5`).
    - Header and cookie forwarding across redirect hops.
    - Infinite redirect loop detection.
  - Naive mock servers only return single-hop redirects (Endpoint A -> Endpoint B), preventing engineers from verifying that their client libraries properly follow 3, 5, or 10 sequential hops or that their infinite loop circuit breakers trigger before browser freezes occur.
- **Dynamic Redirect Chain & Loop Engine:**
  - Mockctl supports per-request redirect simulation directives via `Prefer` headers and query parameters:
    1. **Multi-Hop Redirect Chains (`Prefer: redirect-hops=<N>` / `?__redirect_hops=<N>`):**
       - When $N \ge 1$, Mockctl responds with `302 Found` (or spec-defined 3xx code) pointing to an internal transient step route:
         `Location: /__mockctl/redirect/step/1?total=N&target=<original_url>`.
       - Step routes sequentially redirect: `step/1` -> `step/2` -> ... -> `step/N`.
       - At step $N$, Mockctl redirects to the final target URL which serves the concluding `200 OK` representation.
    2. **Circular Redirect Loops (`Prefer: redirect-loop=true` / `?__redirect_loop=true`):**
       - Alternates between two circular redirect endpoints:
         `/__mockctl/redirect/loop/a` -> `302 /__mockctl/redirect/loop/b` -> `302 /__mockctl/redirect/loop/a`.
       - Allows automated test runners to assert that their HTTP client interceptors terminate with `MaxRedirectsExceeded` or `TooManyRedirectsException`.
  - Delivers complete, deterministic redirect flow simulation with zero custom backend scripting.

### 6.290 Dynamic Template Macro Math Extended Functions (`{{$math.abs}}`, `{{$math.mod}}`, `{{$math.pct}}`)
While Section 6.253 introduced basic arithmetic expressions (`add`, `sub`, `mul`, `div`, `round`), real-world mock calculations frequently require extended math:
- **The Extended Calculation Limitation:**
  - In financial, inventory, tax, and batch distribution mock APIs:
    - Percentage taxation and fee calculations: `tax = (subtotal * 18) / 100`.
    - Modulo cycling (e.g. sharding items across worker nodes, round-robin assignments, periodic slot allocation): `slot = id % 4`.
    - Absolute numeric variance (e.g. calculating price variance, coordinate deltas): `delta = |expected - actual|`.
  - Without dedicated macro functions for percentages, modulo, and absolute values, developers were forced to construct convoluted nested multiplication and division macro expressions.
- **Extended Math Macro Suite:**
  - Mockctl extends the template macro math parser:
    1. **Percentage Calculation (`{{$math.pct <base> <percentage>}}`):**
       - Evaluates $(base 	imes percentage) / 100$, rounded to 2 decimal places.
       - E.g. `{{$math.pct $request.body.subtotal 18}}` with subtotal `250.00` -> emits unquoted `45.00`.
    2. **Modulo Calculation (`{{$math.mod <a> <b>}}`):**
       - Evaluates integer/float remainder $a \pmod b$.
       - Zero-division safety: if $b == 0$, safely returns `0` and logs a warning.
       - E.g. `{{$math.mod $request.body.id 4}}` with id `10` -> emits unquoted `2`.
    3. **Absolute Value (`{{$math.abs <val>}}`):**
       - Evaluates $|val|$.
       - E.g. `{{$math.abs $request.body.delta}}` with delta `-15.75` -> emits unquoted `15.75`.
  - Seamlessly integrates with request property reflections and emits clean unquoted JSON numbers in numerical schema fields.

### 6.291 OpenAPI Spec-Driven Webhook Delivery Verification Assertion Gate API (`GET /__mockctl/webhooks/verify`)
While Section 6.211 provides a verification gate for incoming HTTP traffic, verifying asynchronous background webhooks required flaky sleeps:
- **The Asynchronous Webhook Assertion Race Condition:**
  - When an API operation triggers an asynchronous OpenAPI callback or webhook (e.g. `POST /payments` triggering a background webhook to `http://localhost:9000/webhook`), the webhook is dispatched in a separate background goroutine.
  - In automated test frameworks (Playwright, Cypress, Jest), test scripts must verify that the webhook was dispatched. Previously, test scripts had to insert arbitrary sleeps (`await sleep(1000)`) before querying the webhook journal (`GET /__mockctl/webhooks/journal`).
  - Arbitrary sleeps make test suites slow and flaky (intermittent CI failures when background goroutines take slightly longer to execute).
- **Synchronous Webhook Assertion Gate Pipeline:**
  - Mockctl mounts a dedicated synchronous webhook verification gate:
    - **Endpoint:** `GET /__mockctl/webhooks/verify`
    - **Query Parameters:**
      - `?event=<name>` (OpenAPI webhook or callback event name)
      - `?times=<count>` (expected number of successful deliveries, default: `1`)
      - `?timeout=<duration>` (maximum wait time before timeout, default: `3s`)
  - **Gate Evaluation Architecture:**
    1. **Immediate Check:** Under read lock, inspects the webhook journal. If the event has already been delivered $\ge times$, returns immediately with RFC 9110 **`200 OK`**.
    2. **Channel-Based Reactive Wait:** If delivery is still pending, the gate registers a channel listener on Mockctl's internal `WebhookDispatcher` event bus and executes a non-polling `select`:
       ```go
       select {
       case <-eventListener:
           // Webhook delivered successfully!
           return 200 OK {"verified": true, "event": event, "delivered_count": count}
       case <-time.After(timeout):
           // Delivery did not complete within timeout
           return 412 Precondition Failed {"verified": false, "error": "WEBHOOK_DELIVERY_TIMEOUT"}
       case <-r.Context().Done():
           return
       }
       ```
    3. **Assertion Outcome:**
       - **Match:** Returns `200 OK {"verified": true, "event": "orderCreated", "delivered_count": 1}`.
       - **Timeout / Mismatch:** Returns RFC 9110 `412 Precondition Failed`.
  - Eliminates flaky test sleeps and delivers deterministic, sub-second webhook assertion for CI/CD test automation.

### 6.292 RFC 9110 `Accept-Encoding` Quality Weight & Forbidden Encoding Rejection (`Accept-Encoding: identity;q=0`)
While Section 6.230 supports gzip response compression, HTTP content negotiation standards require strict quality factor enforcement:
- **The Content-Encoding Quality Factor Gap:**
  - RFC 9110 Section 12.5.3 governs the `Accept-Encoding` header:
    - A quality weight `q=0` explicitly denotes that the client *refuses* that encoding.
    - If a client sends `Accept-Encoding: identity;q=0` or `Accept-Encoding: *;q=0`, the client strictly forbids uncompressed representations or any encoding not explicitly given a positive weight.
  - If a server cannot satisfy the client's compression constraints (e.g. gzip is disabled via `--no-gzip` or the resource is ineligible for compression), RFC 9110 Section 12.5.3 strictly mandates returning **`406 Not Acceptable`**.
  - Naive mock servers ignore `q=0` and silently return uncompressed `200 OK` responses, violating protocol contracts and breaking HTTP client content negotiation unit tests.
- **RFC 9110 Accept-Encoding Negotiation Pipeline:**
  - In response compression middleware:
    1. **Encoding Quality Parsing:** Parses `Accept-Encoding` into quality-weighted tokens (e.g. `gzip;q=1.0, deflate;q=0.5, identity;q=0`).
    2. **Quality Evaluation:**
       - If `identity;q=0` and no positive-weight compression encoding matches active server encoders, Mockctl immediately halts processing and returns RFC 9110 **`406 Not Acceptable`**:
         ```json
         {
           "error": "ENCODING_NOT_ACCEPTABLE",
           "message": "Server cannot fulfill request with negotiated content encodings. Identity encoding is explicitly forbidden (q=0).",
           "supported_encodings": ["gzip", "deflate"]
         }
         ```
       - If positive-weight encodings exist, selects the encoding with the highest quality weight among server-supported algorithms.
       - Injects `Vary: Accept-Encoding` on all negotiated responses.
  - Ensures strict RFC 9110 Section 12.5.3 compliance for automated API testing.

### 6.293 OpenAPI 3.1 Polymorphic Discriminator Default Fallback Schema (`x-discriminator-default`)
While Section 6.229 validates discriminators and rejects unmapped variants in strict mode, real-world event buses require fallback resilience:
- **The Event Bus Schema Evolution Dilemma:**
  - In modern event-driven architectures (Stripe webhooks, GitHub events, cloud audit streams, Apache Kafka topics), payloads are polymorphic:
    ```yaml
    discriminator:
      propertyName: eventType
      mapping:
        "user.created": "#/components/schemas/UserCreatedEvent"
        "user.deleted": "#/components/schemas/UserDeletedEvent"
    ```
  - When an upstream service introduces a new event type (e.g. `"user.promoted"`), downstream microservices and mock consumers should not crash with a hard `422 Unprocessable Entity` ("Unknown discriminator variant").
  - Instead, the event bus design pattern falls back to a generic base event schema (e.g. `BaseEvent` containing common fields like `id`, `timestamp`, `eventType`) to preserve forward compatibility.
- **Discriminator Default Fallback Architecture:**
  - Mockctl introduces support for OpenAPI 3.1 discriminator fallback declarations:
    - Schema-level vendor extension: `x-discriminator-default: "BaseEvent"`
    - Wildcard mapping key: `mapping: { "*": "#/components/schemas/BaseEvent" }`
  - **Evaluation Pipeline:**
    1. During polymorphic payload routing and validation:
       - Extracts the discriminator property value (`eventType`).
       - Searches the explicit `mapping` dictionary and implicit schema component names.
       - If no variant matches, but a fallback schema is declared:
         - Mockctl routes validation and mock generation to the designated fallback schema (`BaseEvent`).
         - Annotates the request journal with diagnostic telemetry: `ℹ️ [Discriminator Fallback] Unmapped variant 'user.promoted' resolved to fallback 'BaseEvent'`.
       - If no fallback is declared and the mode is `--strict`, terminates with RFC 9110 `422 Unprocessable Entity`.
  - Empowers teams to model resilient, future-proof event-driven architectures without artificial validation blockages.

### 6.294 Stateful Collection Secondary Indexing & Fast Query Accelerator (`x-index: true`)
While stateful collections support rich filtering, large datasets present linear scanning performance bottlenecks:
- **The $O(N)$ In-Memory Linear Scan Bottleneck:**
  - In stateful mode, collections can hold thousands of entities (`--max-collection-records 10000`).
  - Whenever a client queries a collection with filters (e.g. `GET /orders?customerId=cust_101` or `GET /users?email=alice@work.com`):
    - `MemoryStateStore` iterates sequentially through all records under read lock, checking matching criteria on each document ($O(N)$ time complexity).
  - In high-concurrency automated load tests (k6, Locust) or end-to-end performance benchmarking, linear scanning consumes CPU cycles and increases request latency under high concurrency.
- **In-Memory Hash Index Architecture:**
  - Mockctl introduces schema-level secondary indexing declarations:
    - Schema property extension: `x-index: true` (or `x-indexed: true`).
  - **Index Lifecycle & Query Accelerator Pipeline:**
    1. **Index Initialization:** On server boot and state reset, `MemoryStateStore` constructs in-memory hash index tables (`map[string]map[any][]recordID`) for all designated properties.
    2. **Atomic Synchronization on Mutations:**
       - On `POST` / insert: Appends new entity ID to the index bucket under write lock.
       - On `PUT` / `PATCH` / update: Updates index buckets if indexed fields mutate.
       - On `DELETE`: Removes entity ID from index buckets.
    3. **Query Acceleration:**
       - When a collection query matches an indexed property (`?customerId=cust_101`):
         - Mockctl bypasses collection linear scans and performs an instantaneous $O(1)$ index hash lookup to retrieve matching record IDs directly.
         - Slices and paginates only the pre-matched records.
  - Reduces stateful query filter latency from $O(N)$ to $O(1)$, maintaining sub-millisecond response times even under heavy test loads.

### 6.295 OpenAPI Spec-Driven Mock OAuth2 Token Introspection API (`POST /__mockctl/oauth/introspect` / RFC 7662)
While Section 6.264 provides the OAuth2 mock token issuer (`POST /__mockctl/oauth/token`), microservice architectures require token verification:
- **The Resource Server Introspection Gap:**
  - In enterprise microservice architectures, backend resource services (Spring Boot Resource Server, Keycloak gatekeeper, Node.js Passport OAuth2, Go auth middleware) do not issue tokens. Instead, they receive Bearer tokens from frontend clients and verify them by calling an authorization server's **RFC 7662 OAuth 2.0 Token Introspection** endpoint (`POST /oauth/introspect`).
  - When backend developers run integration test suites against Mockctl, the resource server attempts to verify incoming tokens against Mockctl's OAuth2 endpoints. Without an RFC 7662 endpoint, backend authentication middleware fails with connection errors.
- **RFC 7662 Introspection Endpoint Architecture:**
  - Mockctl mounts a standardized introspection endpoint:
    - **Endpoint:** `POST /__mockctl/oauth/introspect` (and mirrors any path declared as `introspectionUrl` in `components.securitySchemes`).
    - **Request Format:** `application/x-www-form-urlencoded` or JSON payload carrying `token=<token_string>` and optional `token_type_hint`.
  - **Introspection Pipeline:**
    1. **Token Lookup:** Inspects Mockctl's internal token cache for the submitted token.
    2. **Evaluation & Expiration Check:**
       - If token is found and not expired:
         Returns RFC 7662 standard active payload with `200 OK`:
         ```json
         {
           "active": true,
           "scope": "read:orders write:orders",
           "client_id": "mockctl_client",
           "sub": "user_101",
           "token_type": "Bearer",
           "exp": 1735689600,
           "iat": 1735686000
         }
         ```
       - If token is not found or expired:
         Returns RFC 7662 standard inactive payload with `200 OK`:
         ```json
         {
           "active": false
         }
         ```
  - Delivers complete, end-to-end OAuth2 token lifecycle simulation across both client and microservice resource servers.

### 6.296 Dynamic Template Macro UUID Format & Version Extensions (`{{$uuid.v7}}`, `{{$uuid.short}}`, `{{$uuid.nil}}`)
While Section 6.169 provides a standard `{{$uuid}}` (UUIDv4) macro, modern databases and API designs require specific UUID formatting:
- **The UUIDv7 & Short UUID Formatting Gap:**
  - **UUIDv7 (IETF RFC 9562):** Modern database architectures (PostgreSQL, MySQL 8, MongoDB) and distributed systems standardize on UUIDv7 for primary keys because it embeds a 48-bit Unix epoch millisecond timestamp, providing natural time-ordered sorting and eliminating B-tree database index fragmentation.
  - **ShortUUID / NanoID:** Frontend applications (URL shorteners, slug generators, ticket references) format UUIDs as compact 22-character Base58 strings (e.g. `m3K8rF9qZ2xLp1v...`) to make IDs user-friendly and URL-safe.
  - **Nil UUID:** Test suites testing initial states, uninitialized foreign keys, or empty records require deterministic nil UUIDs (`00000000-0000-0000-0000-000000000000`).
- **Extended UUID Macro Suite:**
  - Mockctl introduces specialized UUID macros into the template engine:
    1. **Time-Ordered UUIDv7 (`{{$uuid.v7}}`):**
       - Generates IETF RFC 9562 compliant UUIDv7 strings containing current millisecond timestamp and cryptographically secure PRNG randomness.
       - Guarantees natural lexicographical and temporal sort ordering across generated records.
    2. **Base58 ShortUUID (`{{$uuid.short}}`):**
       - Encodes a generated UUID into a 22-character clean Base58 string (excluding ambiguous characters `0`, `O`, `I`, `l`).
    3. **Nil UUID (`{{$uuid.nil}}`):**
       - Emits the standard RFC 4122 nil UUID string: `00000000-0000-0000-0000-000000000000`.
  - Allows mock responses and generated data to adhere strictly to modern database primary key and identifier formatting standards.

### 6.297 Stateful Collection Atomic Array Modification Directives (`$push`, `$unshift`, `$pull` & `?_push=`, `?_pull=`)
While Section 6.234 provides atomic numerical increments (`$inc` / `$dec`), modifying array fields in-place required destructive replacements:
- **The Array Modification Race Condition:**
  - In stateful REST APIs, records frequently contain array properties (e.g. `tags: ["urgent", "bug"]`, `auditLog: [...]`, `items: [...]`).
  - When clients append a tag (`"frontend"`) or remove a tag (`"deprecated"`), standard REST requires fetching the entire entity, modifying the array client-side, and sending a full replacement `PUT /issues/1`.
  - In concurrent automated test runs (Cypress/Playwright parallel workers), multiple tests attempting to modify the same record's array simultaneously trigger lost-update race conditions, overwriting sibling array elements.
- **In-Memory Atomic Array Modification Engine:**
  - Mockctl introduces atomic array operations executed under write lock:
    1. **Directives via JSON Body (`PATCH /collection/{id}`):**
       - **Append (`$push`):** Appends elements to the end of the specified array:
         `{"$push": {"tags": "frontend"}}` (or `{"$push": {"tags": ["frontend", "v2"]}}`).
       - **Prepend (`$unshift`):** Inserts elements at the beginning (index 0) of the array:
         `{"$unshift": {"history": "Status changed to IN_PROGRESS"}}`.
       - **Remove (`$pull`):** Removes all matching scalar values or object elements from the array:
         `{"$pull": {"tags": "deprecated"}}`.
    2. **Directives via Query Parameters:**
       - `?_push=tags:frontend`
       - `?_unshift=history:started`
       - `?_pull=tags:deprecated`
    3. **Atomicity & Schema Guard:**
       - Executed atomically under `sync.RWMutex` write lock.
       - Validates updated array items against OpenAPI array schema bounds (`maxItems`, `uniqueItems`) before committing, rejecting violations with RFC 9110 `422 Unprocessable Entity`.
  - Delivers race-free, atomic array mutations for parallel integration test suites.

### 6.298 In-Memory Token Bucket Rate-Limiter Engine (`--rate-limit <rps>`, `--rate-limit-burst <N>`)
While Section 6.138 simulates static 429 errors during chaos testing, automated load and performance testing requires real throughput bounding:
- **The Rate-Limiting Load Testing Gap:**
  - In automated load testing (k6, Locust, JMeter, Playwright concurrent runners), test suites must verify that frontend retry interceptors, exponential backoff timers, and circuit breakers engage properly when traffic bursts exceed production rate limits.
  - While chaos injection simulates static errors, it does not evaluate actual request throughput.
  - Without a real in-memory rate-limiter, test runners cannot test client rate-limit handling against realistic throughput thresholds without setting up external NGINX or Envoy proxy sidecars.
- **Token Bucket Rate-Limiter Pipeline:**
  - Mockctl introduces an in-memory token bucket rate limiter:
    - CLI flags: `--rate-limit <req/sec>` (e.g. `--rate-limit 100`, default: unlimited) and `--rate-limit-burst <N>` (default: equal to rate-limit).
    - OpenAPI extension: Supports per-operation rate limits via `x-rate-limit: 20` or `x-rate-limit-burst: 5`.
  - **Rate Evaluation Middleware:**
    1. Tracks token refills atomically under `sync.Mutex` using nanosecond time deltas:
       $$\text{tokens} = \min(\text{burst}, \text{tokens} + \Delta t \times \text{rate})$$
    2. If tokens $\ge 1$: Deducts 1 token, permits request to proceed, and injects RFC 9264 headers:
       `RateLimit-Limit: <rate>`, `RateLimit-Remaining: <tokens>`, `RateLimit-Reset: <seconds>`.
    3. If tokens $< 1$: Rejects request immediately with RFC 9110 **`429 Too Many Requests`**:
       - Injects headers: `RateLimit-Limit: <rate>`, `RateLimit-Remaining: 0`, `RateLimit-Reset: <resetSeconds>`, and `Retry-After: <resetSeconds>`.
       - Returns structured error:
         ```json
         {
           "error": "TOO_MANY_REQUESTS",
           "message": "Rate limit exceeded. Try again in 1 second.",
           "retry_after_seconds": 1
         }
         ```
  - Enables authentic client rate-limit interceptor testing with zero external proxy infrastructure.

### 6.299 Dynamic Template Macro Faker Direct Invocations (`{{$faker.<namespace>.<method> [locale]}}`)
While Section 6.317 supports `x-faker` in OpenAPI schemas, custom response templates and inline stubs required static examples:
- **The Inline Template Faker Gap:**
  - When engineers write custom response templates (`Prefer: body=`), dynamic route overrides (`POST /__mockctl/overrides`), or inline mock examples, template macros only supported primitive types (`$uuid`, `$now`, `$math`, `$seq`).
  - Contract authors and test runners could not invoke faker methods directly in response templates, forcing them to hardcode static names and emails or write complex external generators.
- **Direct Faker Macro Dispatch Engine:**
  - Mockctl connects its underlying `gofakeit` provider directly into the template macro evaluation pipeline:
    - Syntax: `{{$faker.<namespace>.<method> [optional_locale]}}`
    - Supported namespaces: `internet` (`email`, `username`, `domainName`, `ipV4Address`), `name` (`firstName`, `lastName`, `fullName`, `prefix`), `company` (`name`, `buzzword`, `bs`), `address` (`street`, `city`, `zip`, `country`), `phone` (`number`), `finance` (`creditCardNumber`, `currencyCode`).
    - Optional locale parameter: overrides server locale for specific fields (e.g. `{{$faker.address.city "de"}}` or `{{$faker.name.fullName "fr"}}`).
  - **Execution & Type Safety:**
    - Evaluated dynamically within bounded memory allocations during template interpolation.
    - Emits unquoted JSON strings or numbers according to the method's return type.
  - Delivers unlimited, domain-authentic fake data synthesis directly within inline mock response templates.

### 6.300 Stateful Relational Referential Integrity & Orphan Detection API (`GET /__mockctl/relations/orphans`)
While Section 6.68 and 6.278 implement foreign key cascade operations, automated verification of database referential integrity was missing:
- **The Broken Referential Integrity Risk:**
  - In complex multi-step automated test suites, tests execute hundreds of mutation requests (`POST`, `PUT`, `PATCH`, `DELETE`).
  - If a buggy test script or incomplete mock mutation deletes a parent entity without cascading, child records are left referencing a non-existent parent primary key (orphaned records).
  - Without an automated integrity assertion gate, test suites have no automated way to verify that in-memory collections maintained perfect relational integrity throughout the test run.
- **Relational Orphan Diagnostic Engine:**
  - Mockctl mounts a dedicated referential integrity inspection endpoint:
    - **Endpoint:** `GET /__mockctl/relations/orphans`
    - **Query Parameter:** `?strict=true` (returns 422 if orphans exist)
  - **Inspection Pipeline:**
    1. Under read lock, traverses all active collections registered in `MemoryStateStore`.
    2. Identifies all declared foreign key relationships from OpenAPI schemas (`x-foreign-key: "parents.id"` or matching `{parent}Id` conventions).
    3. For every child collection, verifies that every non-null foreign key value exists in the target parent collection's primary key set.
    4. **Response Structure:**
       - **Clean State:** Returns RFC 9110 `200 OK`:
         ```json
         {
           "status": "healthy",
           "orphans_count": 0,
           "violations": []
         }
         ```
       - **Orphan Violations:** Returns details of all dangling references:
         ```json
         {
           "status": "integrity_violation",
           "orphans_count": 2,
           "violations": [
             {
               "child_collection": "orders",
               "child_id": "ord_42",
               "foreign_key_field": "userId",
               "invalid_parent_id": "usr_999",
               "target_parent_collection": "users"
             }
           ]
         }
         ```
  - Enables CI/CD test pipelines to execute an end-of-suite integrity assertion, catching referential integrity bugs before production deployment.

### 6.301 OpenAPI Spec-Driven Webhook Vendor Signature Profiles (`--webhook-format stripe|github|shopify|twilio`)
While Section 6.177 and 6.279 sign webhooks with generic `X-Hub-Signature-256`, official SaaS SDKs require vendor-specific signature formatting:
- **The SaaS SDK Signature Rejection Problem:**
  - Modern web applications integrate official third-party SDKs to verify webhooks:
    - Stripe: `stripe.webhooks.constructEvent(payload, header, secret)` expects `Stripe-Signature: t=1614555000,v1=<hex_sig>`
    - Shopify: `shopify.webhooks.validate(payload, header, secret)` expects `X-Shopify-Hmac-Sha256: <base64_sig>`
    - Twilio: expects `X-Twilio-Signature: <base64_sig>`
    - GitHub: expects `X-Hub-Signature-256: sha256=<hex_sig>`
  - When engineering teams test their webhook receivers against Mockctl, sending GitHub-style hex signatures to a Stripe or Shopify webhook receiver causes the official SDK to reject the mock webhook with `SignatureVerificationError`.
  - Developers were forced to disable webhook signature verification in application code, compromising test fidelity.
- **Vendor Signature Profile Architecture:**
  - Mockctl introduces `--webhook-format <vendor>` (CLI flag) and OpenAPI vendor extension `x-webhook-format`:
    1. **Stripe Profile (`stripe`):**
       - Formats signature: `Stripe-Signature: t=<unix_timestamp>,v1=<hmac_sha256_hex>`.
       - Computes HMAC digest over string `<timestamp>.<payload>`.
    2. **Shopify Profile (`shopify`):**
       - Formats signature: `X-Shopify-Hmac-Sha256: <hmac_sha256_base64>`.
       - Encodes raw binary HMAC-SHA256 digest into RFC 4648 Base64.
    3. **Twilio Profile (`twilio`):**
       - Formats signature: `X-Twilio-Signature: <hmac_sha1_or_sha256_base64>`.
    4. **GitHub Profile (`github` - default):**
       - Formats signature: `X-Hub-Signature-256: sha256=<hmac_sha256_hex>`.
  - Enables official SaaS SDK webhook receivers to verify mock webhooks with 100% production security middleware enabled.

### 6.302 Case-Insensitive Route Path Matching CLI Flag (`--case-insensitive-routes`)
While Section 6.205 added `--case-insensitive-query` for query parameters, route paths in standard Chi routers are strictly case-sensitive:
- **The Mixed-Case Route 404 Problem:**
  - In Windows, .NET IIS environments, and certain mobile client frameworks, HTTP URL paths are treated case-insensitively (`/api/v1/users` is equivalent to `/API/v1/Users` or `/Api/V1/Users`).
  - When frontend developers test against OpenAPI specifications authored in strict lowercase (`/api/v1/users`), mixed-case client requests fail immediately with `404 Not Found` ("Did you mean /api/v1/users?").
  - Requiring developers to duplicate routes in OpenAPI specs creates specification bloat and invalidates standard contract linters.
- **Case-Insensitive Route Radix Matcher:**
  - Mockctl introduces `--case-insensitive-routes` (CLI flag) and `MOCKCTL_CASE_INSENSITIVE_ROUTES=true` (environment variable):
    1. **Path Normalization:** On incoming requests, if `--case-insensitive-routes` is active and the literal route path fails exact Chi router matching:
       - Mockctl passes the requested URL path through a lowercase-normalized routing lookup table.
       - Maps the mixed-cased path to the matching declared OpenAPI operation route tree.
    2. **Context Parameter Preservation:**
       - Decodes path parameters while strictly preserving the client's original casing for parameter values (e.g. `/users/{userId}` where client sends `/Users/Alice` -> preserves `userId = "Alice"`).
    3. **Seamless Dispatch:** Dispatches request to the matched operation handler with zero 404 route mismatches.
  - Eliminates false 404 errors for Windows, .NET, and legacy mobile client SDKs.

### 6.303 OpenAPI 3.1 Strict Non-Nullable Property Enforcement & Null Value Rejection
In OpenAPI 3.1 / JSON Schema 2020-12, nullable properties must explicitly declare `"null"` in their type union:
- **The Non-Nullable Null Ingestion Hazard:**
  - In OpenAPI 3.1, a property declared with `type: "string"` is strictly non-nullable. To permit null, contract authors must explicitly declare `type: ["string", "null"]` (or `nullable: true` in 3.0).
  - In JavaScript/TypeScript frontend applications, uninitialized form fields or optional attributes frequently serialize as `null` (`{"name": null, "age": 25}`).
  - Standard mock servers treat `null` as empty or ignore type assertions, silently accepting null values into the state store.
  - In production typed backends (Go structs, Rust, Java Jackson, SQL columns marked `NOT NULL`), sending `null` triggers unmarshaling panics or database constraint crashes.
- **Strict Non-Nullable Validation Guard:**
  - In `--strict` mode (and when `--validate-mutations` is active):
    1. **Null Property Detection:** Inspects incoming request body fields for explicit JSON `null` literals (`val == nil`).
    2. **Schema Nullability Check:** Inspects the matching property schema:
       - In OpenAPI 3.1: checks if the `type` array includes `"null"`.
       - In OpenAPI 3.0: checks if `nullable: true` is explicitly declared.
    3. **Violation Rejection:**
       - If the schema does not permit null, Mockctl immediately halts processing and returns RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "error": "NON_NULLABLE_PROPERTY_VIOLATION",
           "message": "Property 'name' is non-nullable (type: 'string') and cannot be null.",
           "property": "name"
         }
         ```
  - Catches frontend client null-safety bugs and unmarshaling discrepancies before production deployment.

### 6.304 Stateful Hierarchical Tree & Graph Traversal (`?_tree=true` & `?_depth=N`)
Modern web and mobile applications render hierarchical UI components (category navigation menus, nested comments, organizational trees, file system explorers) where entities contain self-referential relations (e.g. `parentId` referencing the primary key `id` of an entity within the same collection):
- **The Flat Collection Bottleneck:**
  - Standard mock servers return flat arrays (`[{id: 1, parentId: null}, {id: 2, parentId: 1}]`).
  - Frontend developers must manually write client-side tree stitching logic, breaking realistic integration testing against backend endpoints that serve nested trees.
- **Hierarchical Traversal Engine:**
  - When `?_tree=true` (or `?_depth=N`) is supplied to a collection `GET` endpoint:
    1. **Root Entity Identification:** Locates root entities where `entity.parentId == nil || entity.parentId == "" || entity.parentId == 0`.
    2. **Parent-to-Children Indexing:** Builds an in-memory parent-to-children index under collection read lock.
    3. **Recursive Tree Assembly:** Attaches child entities under a `children: [...]` slice on each parent node.
    4. **Configurable Foreign Key:** Supports custom parent key directives via `?_parent_key=<field>` (default: `parentId`, also recognizes `parent_id`, `parent`).
    5. **Cycle Detection & Depth Capping:** Tracks visited IDs in a traversal set and strictly bounds recursion to `opts.MaxTreeDepth` (default: 10, or bounded by `?_depth=N`), eliminating infinite recursion panics from circular graph relations (`A -> B -> A`).

### 6.305 Dynamic Template Macro Regular Expression Pattern Matching & Replacement (`{{$regex.replace}}`, `{{$regex.match}}`, `{{$regex.find}}`)
When synthesizing dynamic mock responses based on incoming request parameters or request body values (e.g. sanitizing phone numbers, extracting tokens, formatting URLs, slugifying text):
- **Regular Expression Template Helpers:**
  - `{{$regex.replace <pattern> <replacement> <input>}}`: Substitutes matching substrings using Go `regexp.Regexp.ReplaceAllString` (e.g. `{{$regex.replace "[^0-9]" "" $request.body.phone}}` strips non-numeric characters).
  - `{{$regex.match <pattern> <input>}}`: Tests if an input string matches a pattern, returning boolean `true`/`false` for use inside `{{#if}}` blocks (e.g. `{{#if ($regex.match "^[A-Z]{3}-\d{4}$" $request.body.sku)}}...{{/if}}`).
  - `{{$regex.find <pattern> <capture_index> <input>}}`: Extracts specific capture group substrings from the input.
- **ReDoS Safety Guard:**
  - Compiles regular expressions with an LRU cache (1,000 patterns) and bounds pattern execution to an atomic 5ms execution budget, preventing pathological regex backtracking from blocking server goroutines.

### 6.306 HTTP Client Request Body Checksum & Digest Validation (`Digest: sha-256=...`, `Content-MD5` / RFC 3230 & RFC 9530)
In cloud storage APIs (S3/GCS multipart uploads), banking payment APIs, and signed webhook ingestion pipelines, clients transmit cryptographic integrity digests of request bodies using `Digest: sha-256=<base64>` (RFC 3230 / RFC 9530) or `Content-MD5` (RFC 1864):
- **Request Digest Validation Architecture:**
  - In `--strict` mode (or when an operation declares `Digest` or `Content-MD5` in parameter headers):
    1. Intercepts incoming requests before unmarshaling.
    2. Computes the SHA-256 (or MD5) digest across the raw ingested request body bytes.
    3. Compares the calculated hash against the client-provided header value using constant-time comparison (`crypto/subtle.ConstantTimeCompare`).
    4. If digests match, processing proceeds normally.
    5. If a digest mismatch is detected (data corruption or hashing bug in client SDK), Mockctl terminates the request with RFC 9110 **`400 Bad Request`**:
       ```json
       {
         "error": "PAYLOAD_DIGEST_MISMATCH",
         "message": "Computed sha-256 digest does not match client-provided Digest header value.",
         "expected": "sha-256=47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU=",
         "received": "sha-256=corrupted_digest_bytes"
       }
       ```
  - Enables rigorous integration testing of client SDK checksum interceptors and retry handlers.

### 6.307 HTTP Host Domain Allowlisting & Misdirected Request Defense (`--allowed-hosts` / RFC 9110 421)
Multi-tenant enterprise environments, microservice gateways, and local container orchestration testbeds require routing based on domain hostnames (`Host` / HTTP/2 `:authority`):
- **Host Domain Allowlisting Engine:**
  - Flag `--allowed-hosts <csv>` (environment variable `MOCKCTL_ALLOWED_HOSTS`, default: empty/unrestricted):
    1. Parses allowed host patterns (supports exact domains `api.dev.local` and wildcards `*.mock.local`, alongside `localhost` and loopback IPs).
    2. Strips port numbers from incoming `r.Host` before matching.
    3. If the incoming request `Host` matches the allowlist (or allowlist is empty), request is accepted.
    4. If `Host` does NOT match the allowed hosts list:
       - Returns RFC 9110 **`421 Misdirected Request`**:
         ```json
         {
           "error": "MISDIRECTED_REQUEST",
           "message": "Incoming Host 'unauthorized.example.com' is not permitted by --allowed-hosts configuration.",
           "host": "unauthorized.example.com"
         }
         ```
  - Prevents host header confusion and simulates strict reverse-proxy virtual host routing locally.

### 6.308 Stateful Collection Natural Key Upsert Semantics (`?_upsert_by=<field>` e.g. `POST /users?_upsert_by=email`)
In CRM, ERP, and e-commerce data synchronization workflows (e.g. syncing customers by `email`, syncing products by `sku`, or syncing devices by `macAddress`), client applications submit records to collection endpoints without knowing the internal surrogate primary key (`id`):
- **Natural Key Upsert Engine:**
  - Mockctl stateful collections support `?_upsert_by=<field>` (e.g. `POST /users?_upsert_by=email` or `PUT /products?_upsert_by=sku`):
    1. Extracts the natural key field name from the query parameter and its value from the incoming request body payload.
    2. Under collection write lock, scans entities for an existing record matching `entity[upsertField] == payload[upsertField]`:
       - **Match Found (Update):** Merges/replaces the existing entity in-place, strictly preserving its existing primary key (`id`) and audit timestamps, returning **`200 OK`** with the updated entity.
       - **No Match Found (Insert):** Assigns a new primary key (or uses the supplied `id`), appends the new entity to the collection, and returns **`201 Created`** with `Location: /collection/{id}`.
  - Enables seamless bulk and singular data sync testing without client-side surrogate key pre-lookups.

### 6.309 Stateful Collection Ephemeral Record Expiration & TTL Engine (`x-ttl` / `?_ttl=`)
Many API architectures manage ephemeral resources that naturally expire: authentication session tokens, one-time verification passwords (OTPs), ephemeral shopping cart reservations, and download ticket URLs:
- **Ephemeral State Lifecycle:**
  - Mockctl stateful collections introduce automatic record TTL (Time-To-Live):
    1. **TTL Specification:** Declared via schema vendor extension `x-ttl: 60` (seconds), query directive `POST /tokens?_ttl=30s`, or request body attribute `_ttl: 30`.
    2. **Timestamp Tagging:** Upon record creation, Mockctl attaches an internal expiration timestamp: `expires_at = time.Now().Add(ttl)`.
    3. **Query-Time Filter:** On subsequent `GET /collection` or `GET /collection/{id}` requests, entities whose `time.Now().After(expires_at)` are treated as non-existent:
       - `GET /collection/{id}` returns RFC 9110 **`404 Not Found`**.
       - `GET /collection` silently excludes expired entities from collection slicing and pagination.
    4. **Active Memory Reclamation:** A periodic background cleanup routine (every 30s) or on-demand garbage collection evicts expired entities from memory under write lock, preventing memory leaks during long-running E2E test runs.

### 6.310 Dynamic Schema Property Masking & Sparse Fieldsets (`?_fields=id,name,avatarUrl`)
In mobile applications, bandwidth-constrained IoT clients, and modern REST/JSON:API implementations, clients request Sparse Fieldsets (`?_fields=id,name,email` or `?fields=...`) to minimize wire payload size and accelerate JSON deserialization:
- **The Payload Bloat Problem:**
  - Standard mock servers return complete schema model definitions or full stored entities with dozens of unwanted nested attributes.
  - Frontend developers cannot accurately test whether their data mappers and state stores handle sparse objects gracefully without missing-field crashes.
- **Sparse Fieldset Projection Engine:**
  - When `?_fields=` (or `?fields=`) is supplied on collection or single-entity `GET` endpoints:
    1. **Directive Parsing:** Splits the comma-separated field list into a projection set (e.g. `{"id", "name", "avatarUrl", "profile.bio"}`).
    2. **Recursive Object Masking:** Recursively walks each returned entity (or synthesized mock payload):
       - Retains only fields explicitly listed in the projection set.
       - Supports dot-delimited nested object projections (`profile.bio` preserves `{"profile": {"bio": "..."}}` while stripping other profile attributes).
       - Always preserves the primary key `id` if present, ensuring frontend entity normalization caches remain functional.
    3. **Enveloped Collections:** When responses use an object envelope (`{ "data": [...] }`), projection applies selectively to the inner item entities while preserving top-level pagination metadata (`total`, `page`).

### 6.311 Dynamic Template Macro URL Percent-Encoding & Query Helpers (`{{$url.encode}}`, `{{$url.decode}}`, `{{$url.param}}`)
When mocking redirection endpoints (`302 Found`, `307 Temporary Redirect`), OAuth2 authorization consent screens, payment gateway callback returns, and SSO flows, template responses and `Location` headers must dynamically construct valid query strings:
- **The URL Escaping Hazard:**
  - Naive template concatenation (`Location: https://auth.com/login?redirect_uri={{$request.query.return}}`) fails when return URLs contain spaces, slashes, or ampersands, emitting malformed HTTP headers that fail browser navigation tests.
- **URL Macro Helpers:**
  - `{{$url.encode <string>}}`: RFC 3986 percent-encodes strings using Go `url.QueryEscape` (e.g. `{{$url.encode $request.query.redirect}}` encodes `https://app.com/done?x=1` into `https%3A%2F%2Fapp.com%2Fdone%3Fx%3D1`).
  - `{{$url.decode <string>}}`: Decodes percent-encoded query strings using Go `url.QueryUnescape`.
  - `{{$url.param <key> <val>}}`: Constructs safe `key=value` query parameter assignments with automatic percent-encoding of both key and value.
- Guarantees browser test suites and HTTP client redirect interceptors navigate strictly conforming URLs without malformed character exceptions.

### 6.312 Dynamic Template Macro Relative Time Arithmetic & Formatting (`{{$time.add}}`, `{{$time.format}}`, `{{$time.unix}}`)
While Section 6.13 introduced `$time.now` and `$time.now.unix`, real-world contract testing frequently requires dynamic relative timestamps—such as subscription trial expirations, token lifetimes (`exp`), past audit dates, and cache invalidation headers:
- **The Relative Time Mocking Gap:**
  - Hardcoded expiration dates in YAML specs quickly become stale, causing test assertions (e.g. `token.expires_at > now`) to fail in automated CI pipelines.
- **Time Arithmetic & Formatting Engine:**
  - `{{$time.add <duration> [base_time]}}`: Adds or subtracts standard Go time durations (`"+24h"`, `"-7d"`, `"+15m"`, `"+365d"`). If `base_time` is omitted, defaults to `time.Now().UTC()`.
  - `{{$time.format <layout> [time_val]}}`: Formats timestamps using Go reference layouts (`"2006-01-02T15:04:05Z07:00"`, `"RFC1123"`, `"DateOnly"`, `"TimeOnly"`).
  - `{{$time.unix [time_val]}}`: Emits Unix epoch seconds (or milliseconds via `{{$time.unixMilli}}`), essential for JWT token payload claims (`iat`, `nbf`, `exp`).

### 6.313 Dynamic Template Macro Random Numeric Range Generation (`{{$math.randomInt min max}}`, `{{$math.randomFloat min max precision}}`)
In financial mocking, IoT sensor streams, stock inventory tracking, and dynamic pricing APIs, response payloads require randomized numbers within realistic domain boundaries rather than static constants:
- **The Static Payload Mocking Limitation:**
  - Static examples (e.g. always returning `price: 19.99` or `temperature: 22.0`) prevent frontend charts and real-time polling widgets from simulating fluctuations during manual QA or automated UI tests.
- **Random Range Macro Helpers:**
  - `{{$math.randomInt <min> <max>}}`: Generates a pseudo-random integer in the closed interval `[min, max]`.
  - `{{$math.randomFloat <min> <max> [precision]}}`: Generates a pseudo-random floating-point number formatted to the designated decimal precision (default: 2 decimal places, e.g. `{{$math.randomFloat 10.5 99.9 2}}` -> `42.75`).
  - **Deterministic Seed Binding:** Bounded by Mockctl's central PRNG engine (seeded by `--seed`), ensuring randomized values remain 100% deterministic and reproducible across automated test suite executions.

### 6.314 Stateful Collection Compound Multi-Field Sorting & Tie-Breaking (`?_sort=status:asc,created_at:desc,name:asc`)
In modern enterprise data tables, Kanban boards, and admin dashboards, multi-column sorting is standard: users sort by primary status, break ties by creation date, and break secondary ties alphabetically:
- **The Single-Field Sort Limitation:**
  - Standard mock engines evaluate only one sort field (`?sort=name&order=desc`), failing or ignoring subsequent columns when passed comma-separated criteria.
- **Compound Multi-Sort Engine:**
  - Mockctl stateful collections parse compound sort expressions (`?_sort=status:asc,created_at:desc,name:asc` or `?sort=status,created_at&order=asc,desc`):
    1. **Directive Tokenization:** Parses criteria into an ordered list of `(field, direction)` tuples.
    2. **Multi-Key Comparator:** Implements a stable comparator under read lock:
       - Compares primary field values.
       - If equal, recursively falls through to secondary and tertiary sort keys.
       - Preserves original insertion order for identical records (stable sorting).
    3. Seamlessly handles mixed types (strings, numeric prices, ISO 8601 timestamps, booleans) with nulls sorted last.

### 6.315 Stateful Collection Seeded Random Sampling API (`?_sample=N` or `?_random=true`)
When developing and testing recommendation engines, featured product carousels, randomized home feeds, and shuffle playlists, frontend clients query a random subset of collection records:
- **The Repetitive Slicing Bottleneck:**
  - Standard pagination (`?page=1&limit=5`) always returns the identical first 5 records in deterministic order, making it impossible to test carousel rotation or recommendation UI state changes.
- **Random Sampling Architecture:**
  - When `?_sample=N` (or `?_random=true` with `?limit=N`) is requested on a stateful collection:
    1. **In-Memory Reservoir Selection:** Applies the Fisher-Yates shuffle algorithm over the filtered entity slice under collection read lock.
    2. **Bounded Output:** Returns exactly $\min(N, \text{totalMatched})$ distinct records without replacement.
    3. **Reproducible Seed Support:** Driven by the server's PRNG engine (configured via `--seed`), allowing developers to reproduce identical random sample orders in automated test runs or generate fresh samples per request when unseeded.

### 6.316 OpenAPI 3.0/3.1 Request Query Parameter Aliases & Alternate Names (`x-aliases: ["query", "searchTerm"]`)
In production microservices and public web APIs, endpoints frequently accept alternative historical names or client-framework aliases for query parameters (e.g. `?q=laptop` vs `?query=laptop` vs `?searchTerm=laptop`, or `?pageSize=20` vs `?limit=20` vs `?per_page=20`):
- **The Schema Parameter Rigidity Problem:**
  - OpenAPI specifications define a single canonical name for each parameter (e.g. `name: q`).
  - API developers annotate parameters with vendor extensions like `x-aliases: ["query", "searchTerm"]`.
  - In standard mock servers, incoming requests utilizing parameter aliases are either rejected in `--strict` mode (`400 Bad Request: Unknown query parameter 'query'`) or ignored by stateful collection filtering engines.
- **Query Parameter Aliasing Architecture:**
  - During spec compilation, Mockctl indexes all declared parameter names alongside their declared `x-aliases` array in a fast alias-lookup map.
  - When a client sends a request containing an aliased query parameter:
    1. **Canonical Mapping:** Maps the aliased parameter name to its canonical declared schema parameter name before validation.
    2. **Strict Validation:** Validates the supplied alias value against the canonical parameter's schema rules (`type`, `format`, `pattern`, `enum`).
    3. **Stateful Filtering:** Injects the mapped canonical key-value pair into the state store query filter, ensuring queries like `GET /products?searchTerm=phone` filter the collection identically to `GET /products?q=phone`.

### 6.317 Dynamic Outbound Response Header Suppression (`--suppress-headers` / `x-suppress-headers`)
In security compliance testing, OWASP hardening validation, and minimal edge proxy simulations, developers must verify that frontend clients and downstream integrations do not depend on internal server identification or platform headers (e.g. `Server`, `X-Powered-By`, `X-Mockctl-Version`):
- **The Header Leakage & Testing Problem:**
  - Mock servers automatically inject platform identification or spec-defined default headers.
  - Security engineers cannot simulate hardened environments where corporate reverse proxies strip identifying headers to prevent fingerprinting (CWE-200).
- **Outbound Header Suppression Engine:**
  - Mockctl introduces repeatable CLI flag `--suppress-headers <csv>` (environment variable `MOCKCTL_SUPPRESS_HEADERS`, default: empty) and route-level vendor extension `x-suppress-headers: ["Server", "X-Custom"]`:
    1. **Intercept Point:** Wraps the root HTTP handler in a suppressing response writer.
    2. **Case-Insensitive Normalization:** Normalizes suppress tokens via `http.CanonicalHeaderKey`.
    3. **Header Stripping:** Before flushing response headers to the client TCP wire, iterates through the configured suppression list and deletes matching keys from `w.Header()`.
    4. Enables automated security suites and penetration testing harnesses to assert client resilience when identifying headers are completely omitted.

### 6.318 Stateful Collection Grouped Aggregation Pagination (`?_groupBy=category&_limit=10&_page=1`)
While Section 6.259 introduced aggregate metrics and grouping (`?_aggregate=sum:amount&_groupBy=status`), real-world datasets with high cardinality groupings (e.g. grouping millions of transactions by 5,000 distinct `customer_id`s or `product_sku`s) present payload size and memory bottlenecks:
- **The Grouped Result Explosion Problem:**
  - Naive grouped aggregation returns all calculated bins in a single monolithic JSON payload.
  - Frontend analytics tables and dashboard charts cannot render thousands of grouped rows simultaneously, freezing browser UIs and blowing up test network budgets.
- **Grouped Aggregation Pagination Engine:**
  - When `?_groupBy=` is combined with pagination directives (`?_limit=N&_page=P` or `?_after=key`):
    1. **In-Memory Binning:** Computes aggregates per distinct group key under collection read lock.
    2. **Ordered Bin Slicing:** Sorts group keys deterministically (alphabetically or by group key) and slices the bin dictionary according to `_limit` and `_page`.
    3. **Envelope Metadata:** Returns the paginated subset of grouped bins wrapped in an envelope containing pagination totals:
       ```json
       {
         "groups": {
           "electronics": { "count": 45, "sum_amount": 12450.0 },
           "furniture": { "count": 18, "sum_amount": 8920.0 }
         },
         "pagination": {
           "total_groups": 142,
           "page": 1,
           "limit": 2,
           "has_more": true
         }
       }
       ```

### 6.319 Dynamic Template Macro String Transformation Utilities (`{{$string.slugify}}`, `{{$string.truncate}}`, `{{$string.kebab}}`, `{{$string.title}}`)
When synthesizing dynamic mock responses from client request bodies or fake generation (e.g. converting blog post titles into URL slugs, truncating user bios for previews, or normalizing casing across heterogeneous microservices):
- **The Casing & Transformation Bottleneck:**
  - Without dedicated string helpers, template authors are forced to write fragile, unreadable nested regular expression replacements.
- **String Transformation Macro Suite:**
  - `{{$string.slugify <str>}}`: Converts strings into clean, URL-friendly slugs (lowercasing, unicode diacritic stripping, replacing whitespace and punctuation with single hyphens, e.g. `"Hello World! 2026"` -> `"hello-world-2026"`).
  - `{{$string.truncate <len> [suffix] <str>}}`: Truncates string to maximum character length with optional trailing suffix (default: `"..."`).
  - `{{$string.kebab <str>}}`: Converts camelCase, PascalCase, or snake_case strings to kebab-case (`"userProfileData"` -> `"user-profile-data"`).
  - `{{$string.snake <str>}}`: Converts strings to snake_case (`"userProfileData"` -> `"user_profile_data"`).
  - `{{$string.camel <str>}}`: Converts strings to camelCase (`"user_profile_data"` -> `"userProfileData"`).
  - `{{$string.title <str>}}`: Capitalizes the first letter of each word in the string.

### 6.320 OpenAPI Compound Security Requirements Logical AND / OR Strict Evaluation
In OpenAPI 3.0 and 3.1 specifications, operations declare security requirements using an array of requirement objects:
```yaml
security:
  - ApiKeyAuth: []
    OAuth2: [read:reports] # Logical AND: Both ApiKeyAuth AND OAuth2 are strictly required!
  - InternalSecret: []      # Logical OR: Alternative single-scheme authentication
```
- **The Compound Security Evaluation Gap:**
  - Multiple security schemes within a single map define a logical **AND** relationship: the incoming request must satisfy all schemes in that map.
  - Multiple entries in the outer `security` array define a logical **OR** relationship: satisfying any one entry grants access.
  - Standard mock servers treat all schemes across the entire contract as a flat OR, granting access if an OAuth token is present even if the required companion API key header is completely missing.
- **Strict Compound Security Engine:**
  - In `--strict` mode:
    1. **Disjunction Traversal (OR):** Iterates over the outer security array.
    2. **Conjunction Enforcement (AND):** For each requirement object, verifies that *every* listed scheme passes authentication and scope authorization.
    3. **Violation Rejection:** If no single requirement object is fully satisfied, Mockctl terminates the request with RFC 9110 **`401 Unauthorized`** (or `403 Forbidden` for missing scopes), detailing which companion security scheme failed in the conjunction.

### 6.321 Stateful Collection Relational Cascade Depth & Cyclic Dependency Safety Guard (`opts.MaxCascadeDepth`)
While Section 6.136 and 6.236 implement relational `onDelete: cascade` and `onUpdate: cascade` foreign key policies across in-memory collections:
- **The Unbounded Cascade Recursion Hazard:**
  - In enterprise relational models, cascading relationships can span deep multi-level hierarchies (e.g. Department -> Team -> Project -> Task -> Comment -> Attachment).
  - If schema definitions inadvertently create indirect circular cascading paths (e.g. Entity A cascades to B, B cascades to C, C cascades to A), a single `DELETE` or `PUT` mutation triggers infinite recursive goroutine calls or stack overflow crashes.
- **Cascade Depth Bounding & Cycle Detector:**
  - Mockctl introduces `opts.MaxCascadeDepth` (default: 8 levels):
    1. **Recursion Counter:** Tracks the current cascading depth level during nested mutations.
    2. **Active Transaction Visited Set:** Maintains a map of `(collection, id)` tuples visited within the active write transaction.
    3. **Cycle Abort:** If an entity is revisited within the same transaction or recursion exceeds `MaxCascadeDepth`:
       - Rolls back all in-memory mutations applied during the transaction.
       - Halts execution immediately and returns RFC 9110 **`409 Conflict`**:
         ```json
         {
           "error": "RELATIONAL_CASCADE_CYCLE_DETECTED",
           "message": "Cascading foreign key operation aborted: circular dependency or cascade depth exceeded limit (max: 8).",
           "depth": 9,
           "collection": "departments"
         }
         ```

### 6.322 Stateful Collection Entity Historical Revisions & Audit Trail API (`GET /__mockctl/history/{collection}/{id}`)
In enterprise SaaS systems (financial ledgers, patient healthcare workflows, CRM pipelines, document review platforms), frontend and backend engineers must test "Audit History", "Changelog", and "Undo/Redo" capabilities:
- **The Ephemeral State Overwrite Problem:**
  - Standard in-memory mock servers retain only the latest state of an entity. When a record is updated via `PUT` or `PATCH`, all previous attribute states are permanently lost.
  - Automated integration test suites (Playwright, Cypress, Jest) cannot assert that modifying a sensitive field (e.g. changing user role or approving a transfer) accurately generated an audit trail record without spinning up heavy SQL databases.
- **Revision History Architecture:**
  - Mockctl maintains an in-memory ring buffer (up to 50 revisions per entity) tracking mutations across stateful collections:
    1. **Mutation Capture:** Whenever an entity is mutated (`POST`, `PUT`, `PATCH`, `DELETE`), Mockctl snapshots the change under write lock:
       - Generates sequential integer revision `version: 1, 2, ...`
       - Records UTC ISO 8601 timestamp (`time.Now().UTC()`)
       - Records HTTP method and client mutation payload
       - Calculates attribute delta (`changes: { "role": { "from": "user", "to": "admin" } }`)
       - Stores full snapshot of entity state at that point in time.
    2. **Diagnostic History Endpoint:** Exposes `GET /__mockctl/history/{collection}/{id}`:
       ```json
       {
         "collection": "users",
         "id": "usr_101",
         "total_revisions": 2,
         "revisions": [
           {
             "version": 1,
             "method": "POST",
             "timestamp": "2026-11-21T10:00:00Z",
             "snapshot": { "id": "usr_101", "name": "Alice", "role": "user" }
           },
           {
             "version": 2,
             "method": "PATCH",
             "timestamp": "2026-11-21T10:05:00Z",
             "changes": { "role": { "from": "user", "to": "admin" } },
             "snapshot": { "id": "usr_101", "name": "Alice", "role": "admin" }
           }
         ]
       }
       ```
    3. Cleared automatically upon `POST /__mockctl/reset` or scoped session flushes.

### 6.323 Dynamic Template Macro Array Utility Suite (`{{$array.join}}`, `{{$array.contains}}`, `{{$array.reverse}}`, `{{$array.slice}}`, `{{$array.length}}`)
When synthesizing dynamic mock responses, response payloads frequently depend on array fields passed in request bodies or query parameters:
- **The Array Manipulation Gap:**
  - Standard template engines lack array transformation helpers, forcing developers to resort to fragile regular expressions or hardcoded array outputs.
- **Array Macro Helpers:**
  - `{{$array.join <delimiter> <array>}}`: Joins elements of an array into a single delimited string (e.g. `{{$array.join ", " $request.body.tags}}` -> `"frontend, bug, urgent"`).
  - `{{$array.contains <item> <array>}}`: Tests if an array contains a specified value, returning boolean `true`/`false` for use inside `{{$if}}` blocks (e.g. `{{$if ($array.contains "admin" $request.body.roles) "ALLOWED" "DENIED"}}`).
  - `{{$array.reverse <array>}}`: Returns a new array with elements in reversed order.
  - `{{$array.slice <start> <end> <array>}}`: Slices an array between zero-based start and end indices with bounds checking.
  - `{{$array.length <array>}}`: Emits the integer count of items in the array as an unquoted JSON number.
- Evaluates safely under bounded memory allocations without panic on nil or scalar arguments.

### 6.324 Stateful Collection Multi-Field Compound Uniqueness (`x-unique-together: [["email", "orgId"]]`)
While Section 8.22 enforces uniqueness on single non-primary-key attributes (`x-unique: true`), real-world relational and document schemas enforce compound multi-column uniqueness:
- **The Compound Uniqueness Gap:**
  - In multi-tenant platforms, a user's `email` is not globally unique; it is unique *per organization* (`orgId`).
  - In e-commerce, a product `sku` is unique *per store* (`storeId`).
  - In project management, a task `slug` is unique *per project* (`projectId`).
  - Submitting two records with duplicate compound keys causes duplicate data corruption in mock stores that only support single-field uniqueness.
- **Compound Uniqueness Engine:**
  - Mockctl introduces schema vendor extension `x-unique-together: [["field1", "field2"], ["tenantId", "slug"]]`:
    1. **Pre-Commit Verification:** On `POST` or `PUT` mutations targeting stateful collections, Mockctl scans existing records under collection write lock.
    2. **Tuple Equality Check:** Evaluates whether any existing entity shares identical values across all fields of any declared compound uniqueness tuple.
    3. **Conflict Rejection:** If a compound duplicate is detected, Mockctl terminates the mutation and returns RFC 9110 **`409 Conflict`**:
       ```json
       {
         "error": "COMPOUND_UNIQUE_CONSTRAINT_VIOLATION",
         "message": "Record violates compound unique constraint on fields: (email, orgId).",
         "fields": ["email", "orgId"],
         "values": { "email": "alice@acme.com", "orgId": "org_42" }
       }
       ```

### 6.325 Dynamic Template Macro Boolean Logic Combinators (`{{$bool.and}}`, `{{$bool.or}}`, `{{$bool.not}}`)
When designing realistic mock API endpoints that mirror complex business rules (e.g. dynamic pricing discounts, multi-factor authorization eligibility, or workflow approval state machines):
- **The Compound Boolean Evaluation Bottleneck:**
  - Section 6.265 introduced `$if` with basic binary comparisons (`eq`, `ne`, `gt`, `gte`, `lt`, `lte`).
  - However, `$if` cannot evaluate compound logical expressions (e.g. `amount >= 100 AND country == "US"`), forcing template authors to nest cumbersome `$if` blocks that clutter mock definitions.
- **Boolean Combinator Macro Suite:**
  - `{{$bool.and expr1 expr2 ...}}`: Logical conjunction; returns boolean `true` if and only if all evaluated sub-expressions are truthy. Short-circuits on first falsy argument.
  - `{{$bool.or expr1 expr2 ...}}`: Logical disjunction; returns boolean `true` if at least one sub-expression is truthy. Short-circuits on first truthy argument.
  - `{{$bool.not expr}}`: Logical negation; inverts truthiness of the evaluated sub-expression.
- **Seamless Expression Nesting:**
  ```handlebars
  {
    "status": "{{$if ($bool.and (gte $request.body.amount 100) (eq $request.body.vip true)) "DISCOUNT_APPLIED" "STANDARD_RATE"}}",
    "can_refund": {{$bool.or (eq $request.body.role "admin") (eq $request.body.role "support")}}
  }
  ```

### 6.326 Dynamic Template Macro Object Merging & Key Inspection (`{{$object.merge}}`, `{{$object.keys}}`, `{{$object.hasKey}}`)
In dynamic mock endpoints handling extensible JSON objects, webhook transformations, and patch payloads, mock responses must inspect and combine structured objects:
- **The Object Manipulation Limitation:**
  - Mock templates have string and math helpers, but no native primitives to merge dictionary objects or inspect object keys at runtime.
- **Object Macro Helpers:**
  - `{{$object.merge obj1 obj2 ...}}`: Deeply merges two or more JSON objects into a single combined map. Properties in later objects override earlier objects, recursively merging nested maps.
  - `{{$object.keys obj}}`: Returns a JSON array of top-level string keys present in the specified object (e.g. `["id", "name", "email"]`).
  - `{{$object.hasKey key obj}}`: Returns boolean `true`/`false` indicating whether the target object contains the specified property key, enabling conditional logic based on optional payload attributes.
- Enables expressive synthesis of custom user preferences, extensible metadata envelopes, and dynamic payload echoing.

### 6.327 OpenAPI 3.1 Strict Request Property Deprecation Rejection Flag (`--reject-deprecated-properties`)
In OpenAPI 3.0 and 3.1 contracts, schema properties undergo deprecation as APIs evolve:
```yaml
properties:
  legacyUserId:
    type: string
    deprecated: true
  id:
    type: string
```
- **The Deprecation Migration Drift Problem:**
  - While Section 6.96 injects deprecation warning headers (`X-Mockctl-Deprecated-Properties`), frontend development teams frequently miss response warnings during automated CI test runs.
  - As a result, client SDKs continue sending deprecated properties to backends for months, complicating production migrations.
- **Strict Deprecation Rejection Engine:**
  - Mockctl introduces CLI flag `--reject-deprecated-properties` (environment variable `MOCKCTL_REJECT_DEPRECATED_PROPERTIES=true`):
    1. **Payload Inspection:** In `--strict` mode (or when `--reject-deprecated-properties` is enabled), Mockctl recursively traverses incoming request bodies, query parameters, and path parameters.
    2. **Deprecation Check:** If any client-submitted field matches an OpenAPI schema property marked `deprecated: true`:
       - Immediately terminates request processing.
       - Emits RFC 9110 **`422 Unprocessable Entity`**:
         ```json
         {
           "error": "DEPRECATED_PROPERTY_REJECTED",
           "message": "Property 'legacyUserId' is marked deprecated: true and rejected by server policy.",
           "property": "legacyUserId"
         }
         ```
  - Provides CI/CD pipelines an enforceable quality gate to guarantee zero deprecated property submissions before releasing frontend and mobile clients.

---

## 📂 7. Multi-File `$ref`, Symlinks, Base Path & Remote Specs

### 7.1 Multi-File Dependency Graph & Circular Reference Safety ([`internal/app/serve_loader.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app))
When an OpenAPI spec splits definitions across files:
1. **Canonical Path Resolution:** `canonicalPath = filepath.EvalSymlinks(cleanPath)`.
2. **Directory Anchor:** `baseDir = filepath.Dir(canonicalPath)`.
3. **Dependency Graph Extraction with Recursion Guard:**
   - Maintain `visitedPaths map[string]bool` during `$ref` traversal.
   - Prevents infinite recursion when schemas have circular references (e.g. `User.yaml` references `Org.yaml` and vice-versa).
   - Collect absolute paths into `DependencySet []string`.
4. The loader passes both `canonicalPath` and `DependencySet` to `SpecWatcher`, ensuring updates to child schema files trigger immediate hot-reload.
5. **Vendor Extensions (`x-*`) Safety:** Non-fatal custom vendor tags log `⚠️ [Warning]` but do NOT block route generation.

### 7.2 Swagger 2.0 vs OpenAPI 3.x Base Path & Server Variable Substitution
1. If `--base-path` is explicitly passed by user:
   - Normalize string: ensure leading slash (`/`) and strip trailing slash (e.g. `/api/v1/` -> `/api/v1`).
2. If OpenAPI 3.x:
   - Inspect `spec.Model.Servers[0].URL`.
   - **Template Variable Substitution:** If URL contains `{var}`:
     - Check if `--server-var <var>=<val>` was passed on CLI; if yes, use CLI override value.
     - Else check if environment variable `MOCKCTL_SERVER_VARS` is defined.
     - Else fall back to `server.Variables[var].Default`.
     (e.g. `https://{env}.api.com:{port}/v1` with `--server-var env=staging` -> `https://staging.api.com:8080/v1`).
   - Parse URL path component (`/v1`).
3. If Swagger 2.0: Inspect root-level `basePath` attribute (e.g. `basePath: "/v1"`).
4. Default fallback: Root `""`.

### 7.3 9-Candidate Spec Auto-Discovery Precedence Order
When `mockctl serve` is executed without a `[spec-path]` argument, the loader checks the current working directory in the following deterministic sequence:
1. `openapi.yaml`
2. `openapi.yml`
3. `openapi.json`
4. `api.yaml`
5. `api.yml`
6. `api.json`
7. `swagger.yaml`
8. `swagger.yml`
9. `swagger.json`

If no valid candidate exists, exit with Code 1 and print actionable guidance:  
`❌ No OpenAPI specification found. Please specify a file path: mockctl serve <path-to-spec>`.

### 7.4 Remote Spec Loading via HTTP / HTTPS (`http://` & `https://`)
When `spec-path` begins with `http://` or `https://`:
1. Mock:ctl initiates a GET request using a 10-second `http.Client` timeout, with transport explicitly configured with `Proxy: http.ProxyFromEnvironment` to honor corporate `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY` settings, and TLS configured with `--cacert` custom root CAs or `--insecure` (`-k`) verification bypass.
2. Streams spec into memory; parses using `openapi3.NewLoader().LoadFromData()`.
3. File watcher (`--watch`) is disabled gracefully for remote URLs, printing notice:
   `ℹ️  Remote spec loaded from URL. Live file watching is disabled.`
4. If network request fails: prints descriptive network failure message and exits with Code 1.

### 7.5 Cross-Platform Windows `$ref` Path Normalization (`filepath.ToSlash`)
OpenAPI relative schema references always use forward-slash URI separators (e.g. `$ref: './schemas/user.yaml'`).
- On Windows, standard Go `filepath.Join` converts paths using backslashes (`\`), which breaks relative URI `$ref` matching and corrupts `visitedPaths` deduplication maps.
- Mock:ctl explicitly wraps all joined `$ref` paths and dependency set keys with `filepath.ToSlash()`.
- Guarantees 100% identical multi-file schema resolution across Linux/Termux, macOS, and Windows.

### 7.6 Piped STDIN Spec Input (`mockctl serve -`)
For seamless integration into UNIX shell pipelines:
- When `spec-path` is passed as `-` (e.g. `cat openapi.yaml | mockctl serve -` or `curl -s https://api.com/spec | mockctl serve -`):
- Mock:ctl streams the specification directly from `os.Stdin` into memory buffers.
- Disables file watching (`--watch`), printing standard output notice:
  `ℹ️  Spec read from standard input (stdin). Live file watching is disabled.`

### 7.7 Multi-Server Localhost Auto-Priority & `--server-index` CLI Flag
Real-world OpenAPI specifications often list remote production and staging environments ahead of local development servers in the `servers:` list:
```yaml
servers:
  - url: https://api.production.corp/v1
    description: Production API
  - url: http://localhost:8080/v1
    description: Local Mock Server
```
- **Localhost Auto-Priority:** By default, Mock:ctl inspects all entries in `spec.Servers`. If any entry references `localhost` or `127.0.0.1`, it automatically prioritizes that entry over remote production URLs and extracts its base path prefix (e.g. `/v1`).
- **Explicit Index (`--server-index`):** If multiple servers exist and the user wishes to target a specific entry, `--server-index N` explicitly selects the `N`-th server definition (0-indexed).

### 7.8 Automatic Local `.env` File Discovery & Precedence Hierarchy
To streamline developer onboarding across teams without cluttering shell profiles:
- On startup, Mock:ctl automatically inspects the current working directory for a `.env` file.
- If located, parses and loads configuration values without overriding variables already set in the parent shell environment or provided via CLI flags.
- Strict 12-factor configuration precedence:
  ```text
  CLI Flags  >  Shell Environment Variables  >  Local .env File  >  Built-in Defaults
  ```
- Enables teams to keep project-specific ports, error rates, and seeds in `.env` without manual shell exporting.

### 7.9 Directory Multi-Specification Auto-Discovery & Prefix Mounting
When developers run `mockctl serve ./specs/` or pass a directory path:
1. **Recursive Spec Scanning:**
   - Evaluates `os.ReadDir` across the target directory, identifying files ending in `.yaml`, `.yml`, or `.json`.
   - Validates each file against OpenAPI 2.0 / 3.x schema roots (`openapi:` or `swagger:`).
2. **Base Path Reconciliation:**
   - Extracts base path from each specification's `servers[0].url` or `basePath`.
   - If base paths are unique (e.g. Spec A has `/auth/v1`, Spec B has `/billing/v1`), mounts both spec route trees directly at root without path alteration.
   - If base paths collide (e.g. both define `/api/v1` or root `/`), Mockctl prefixes each route tree with its sanitized specification filename (e.g. `/auth/api/v1/*` and `/billing/api/v1/*`).
3. **Unified Router & Observability:**
   - Compiles all operations into a single unified Chi router bound to the configured port.
   - Telemetry endpoints (`/__mockctl/routes`, `/__mockctl/coverage`, `/__mockctl/metrics`) present a unified view across all microservices with per-service tagging.

### 7.10 Cross-Platform Case-Insensitive $ref Resolution on Linux & Docker
When development teams collaborate across macOS (APFS case-insensitive by default), Windows (NTFS case-insensitive), and Linux CI runners or Docker containers (ext4 case-sensitive):
1. **The Cross-Platform Discrepancy:**
   - A developer on macOS or Windows references `$ref: "./models/User.yaml"`, while the actual file on disk is named `user.yaml` or `User.YAML`.
   - On local developer workstations, the operating system filesystem driver resolves the file transparently.
   - When committed to Git and executed inside Linux CI runners (GitHub Actions, GitLab CI) or Docker containers, standard `os.Open` fails with `os.ErrNotExist`, causing unexpected CI build failures.
2. **Mockctl Smart Fallback Resolver:**
   - In [`internal/app/serve_loader.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app), when resolving local relative file `$ref` targets:
     - Attempts standard exact-match filesystem resolution first (`os.Stat(targetPath)`).
     - If `os.IsNotExist(err)`:
       - Extracts the parent directory and target filename.
       - Scans `os.ReadDir(parentDir)` and performs a unicode case-insensitive match (`strings.EqualFold(entry.Name(), targetFileName)`).
       - If a single case-insensitive match is found, Mockctl resolves to that file and logs a helpful DX warning in verbose mode:
         `⚠️  [WARN] Case mismatch in $ref '%s' resolved to '%s' (Linux CI case-sensitivity protection)`
       - If multiple files collide case-insensitively, logs an error detailing the ambiguous targets and halts cleanly.
3. **CI/CD Determinism:**
   - Guarantees identical multi-file OpenAPI resolution behavior across macOS, Windows, Linux, and Docker environments.

---

## 💾 8. Stateful Simulation, Pre-seeding, Dynamic PKs, Slicing & Sorting

Mock:ctl's differentiator is **Stateful In-Memory Simulation** ([PKS-013](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/01-product/013-Functional-Requirements.md) FR-011):

### 8.1 Initial Pre-Seeding vs `--empty` Mode
- **Default Mode:** To provide an immediate "it just works" experience, collections are pre-populated with **3–5 realistic mock records** on startup using `data.FakeValueProvider`. Frontend developers can immediately call `GET /users` and populate their UI.
- **`--empty` Mode:** Bypasses initial pre-seeding. Collections start as empty arrays (`[]`), ideal for clean test pipelines that create their own fixtures.

### 8.2 Dynamic Primary Key Resolution
In real-world OpenAPI specifications, primary key identifiers vary across APIs:
- `/users/{id}` -> Primary Key: `id`
- `/accounts/{accountId}` -> Primary Key: `accountId`
- `/orders/{order_number}` -> Primary Key: `order_number`

Mock:ctl dynamically extracts the path parameter name and searches for records where `item[paramName] == urlValue`, falling back to `item["id"] == urlValue`. This prevents record-not-found errors on schemas that do not name their primary key `id`.

### 8.3 State Mutation Rules
- `POST /resource`: Appends new object to collection. If ID is missing, auto-generates a deterministic UUID/Numeric ID derived from PRNG seed (`opts.Seed`) under the detected primary key field. Injects RFC 9110 `Location: <resource>/<id>` header. **Primary Key Collision Check:** If the incoming payload provides an explicit ID that already exists in the collection, rejects with RFC 9110 `409 Conflict`. Returns `201 Created` on success.
- `PUT /resource/{id}` (RFC 9110 Create-or-Replace Semantics): Resolves record by dynamic primary key.
  - **New Resource Creation:** If the ID does not exist in the collection, creates a new entity with the URI primary key, auto-injects `createdAt` and `updatedAt`, sets RFC 9110 `Location: <resource>/<id>` header, and returns `201 Created`.
  - **Existing Resource Replacement:** If the ID already exists, completely replaces existing attributes with the incoming payload, auto-refreshes `updatedAt`, and returns `200 OK`.
  - **Primary Key Immutability:** In both cases, the URI path identifier `/resource/{id}` takes precedence over any ID property inside the request body; the entity's primary key cannot be altered.
- `PATCH /resource/{id}`:
  - If `Content-Type: application/json-patch+json`: Implements **RFC 6902 (JSON Patch)**, sequentially applying atomic operation objects (`add`, `replace`, `remove`) from the request array.
  - If `Content-Type: application/merge-patch+json` (or default `application/json`): Implements **RFC 7396 (Recursive JSON Merge Patch)** semantics. Non-null properties and nested objects are recursively merged into target entities (preserving unmentioned sibling keys in child objects); properties explicitly supplied as `null` are removed/unset from the stored object; primitives, booleans, and arrays are replaced atomically.
  - **Primary Key Immutability:** In both formats, the entity's primary key identifier is strictly immutable. Returns `200 OK`.
- `DELETE /resource/{id}`: Removes item by dynamic primary key from state store, returns `204 No Content`.

### 8.4 Query Parameter Slicing, Pagination & Field Sorting
When querying a collection via `GET /resource?page=1&limit=10&sort=name&order=desc`:
- **RFC 7233 / RFC 9110 HTTP Range Header Collection Pagination (`Range: items=0-9`):**
  - Evaluates item-based pagination headers from PostgREST / Supabase clients (`Range: items=start-end`).
  - Slices in-memory collection items and responds with `206 Partial Content`, `Content-Range: items start-end/totalCount`, and `Accept-Ranges: items`.
  - If `start >= totalCount`, returns RFC 9110 `416 Range Not Satisfiable` with `Content-Range: items */totalCount`.
- **Single & Multi-Field Composite Sorting:**
  - Single field: `sort=name&order=desc` (default: `asc`).
  - Multi-field composite directives: `?sort=priority:desc,createdAt:asc` or repeated `?sort=priority&order=desc&sort=createdAt&order=asc`.
  - Applies a stable multi-tier slice comparator: compares primary sort keys, and if equal, breaks ties using secondary and tertiary attributes.
- **Pagination Slicing & Multi-Framework Aliases:**
  - `limit`, `per_page`, `size` (Spring Boot), `page_size` (Django REST Framework), and `page[size]` (JSON:API) all resolve to page size.
  - `page`, `page[number]` (JSON:API) resolve to 1-indexed page number (`offset = (page - 1) * limit`).
  - Zero-indexed conversion: If `page=0` is passed (standard Spring Data JPA), Mock:ctl treats page 0 as the first page without returning an empty array.
  - `offset`, `page[offset]`: 0-indexed item offset.
  - `ids`: Supports both `?ids=1,2,3` and `?ids[]=1&ids[]=2`.
- **Cursor-Based Pagination for Infinite Scrolling:**
  - Modern production APIs and frontend infinite scrolling lists (TanStack Virtual, SWR Infinite) paginate using record cursors:
  - `?cursor=<id>` or `?after=<id>`: Slices records strictly following the entity with the specified identifier.
  - `?before=<id>`: Slices records strictly preceding the entity with the specified identifier.
  - Slices up to `limit` (default: 10) items.
  - Automatically injects the standard response header: `X-Next-Cursor: <lastItemId>`.
  - If the operation's 200 response schema defines an object envelope, populates `{"next_cursor": "<lastItemId>", "has_more": <bool>}`.
- **Slice Bounds Clamping & Out-of-Range Pagination Guard:**
  - When clients query high page numbers or offsets beyond available record count (e.g. `?page=99999&limit=10` or `?offset=5000` when total records is 20):
  - In Go, naively evaluating `slice[start:end]` when `start > len(slice)` causes a runtime slice bounds out of range panic.
  - Mock:ctl implements defensive clamping:
    ```go
    if offset >= len(records) {
        return []Record{}, totalCount
    }
    end := offset + limit
    if end > len(records) {
        end = len(records)
    }
    return records[offset:end], totalCount
    ```
  - Yields a valid, empty JSON array `[]` (with accurate `X-Total-Count: 20`) without crashing or emitting an unhandled 500 Internal Server Error.

### 8.5 Loose Type-Coerced Query Filtering, Comparison & Set Membership Operators (`_gt`, `_gte`, `_lt`, `_lte`, `_ne`, `_in`, `[in]`)
URL query values are strings (`?age=25&active=true`), while state records store native JSON types (`float64`, `bool`).
- **Loose Type Coercion:** Mock:ctl applies stringified type coercion during field filtering so `?age=25` accurately matches `{ "age": 25 }` and `?active=true` accurately matches `{ "active": true }`.
- **Comparison Filter Operators:** Real-world frontend tables and dashboard widgets perform range slicing:
  - `?field_gt=val` or `?field[gt]=val`: Greater than (numeric or ISO 8601 date).
  - `?field_gte=val` or `?field[gte]=val`: Greater than or equal to.
  - `?field_lt=val` or `?field[lt]=val`: Less than.
  - `?field_lte=val` or `?field[lte]=val`: Less than or equal to.
  - `?field_ne=val` or `?field[ne]=val`: Not equal to.
  - Example: `GET /orders?total_gte=100&status_ne=cancelled` accurately filters in-memory orders matching both conditions.
- **Set Membership Filter Operators (`_in`, `[in]`):**
  - `?status_in=active,pending` or `?status[in]=active,pending` (or repeated `?status[in]=active&status[in]=pending`):
  - Filters records where the field's value matches ANY element in the provided comma-delimited or array-specified set.
  - Supports string, numeric, and enum values with type coercion.
- **Soft-Delete & Nullability Operators (`_null`, `_not_null`, `_exists`):**
  - `?field_null=true`: Matches records where the field value is explicitly `nil` or `null`.
  - `?field_null=false` or `?field_not_null=true`: Matches records where the field is not null.
  - `?field_exists=true` / `?field_exists=false`: Matches records where the property key is present or absent in the document.
  - Ideal for soft-deletion query testing (`GET /users?deletedAt_null=true` for active users, `?deletedAt_null=false` for deleted records).
- **Array Membership Operator (`_contains`):**
  - `?tags_contains=urgent`: If the field is an array (e.g. `["urgent", "bug"]`), checks whether the array contains the specified value. If the field is a string, executes a case-insensitive substring match.
- **Nested Dot-Notation & Deep-Path Filtering:** Real-world documents store nested objects. Mock:ctl supports path traversal via dot notation (e.g. `?profile.role=admin`) and bracket paths (e.g. `?address[city]=Berlin`), navigating deeply into nested maps to match attributes accurately.

### 8.6 Form Data & Multipart Ingestion
For HTML forms and file upload testing (`multipart/form-data` or `application/x-www-form-urlencoded`):
- `POST`/`PUT` handlers call `r.ParseMultipartForm(opts.MaxBodyBytes)`.
- Extracted form fields are mapped into a key-value map and saved into the state store as native records.
- Allows standard `<form method="POST">` requests to seamlessly populate the mock database.

### 8.7 Bulk Array Ingestion (`POST /resource` with `[...]`)
When clients submit batch records via `POST /resource` with a root JSON array:
- Mock:ctl iterates through each item in the array.
- Generates a dynamic primary key identifier for any item missing one.
- Appends all items to the in-memory collection and returns `201 Created` with the inserted array.

### 8.8 Thread-Safety, Snapshot Isolation & Deep-Cloning Guard (`go test -race` Clean)
To support multi-threaded test runners (Cypress, Playwright parallel workers):
- All in-memory collection slices and maps in `MemoryStateStore` are protected by a fine-grained `sync.RWMutex`.
- Read operations (`GET`) acquire `RLock()`; write operations (`POST`, `PUT`, `DELETE`, reset) acquire `Lock()`.
- **Multi-Tenant Session Partitioning (`X-Mockctl-Session`):**
  - To support high-concurrency parallel CI test workers (e.g. `playwright test --workers=8`), `MemoryStateStore` maintains an in-memory session index: `sessions map[string]*SessionStore`.
  - When requests carry `X-Mockctl-Session: <id>` or `?__session=<id>`, operations are scoped to that worker's isolated partition.
  - Resetting state via `POST /__mockctl/reset` with a session header resets only that worker's database, allowing dozens of parallel tests to run simultaneously on a single port without collision.
- **Deep-Cloning Snapshot Isolation:**
  - In Go, returning raw pointers to in-memory maps or slices allows caller goroutines (such as response JSON serializers) to read maps while concurrent worker goroutines mutate map keys, causing catastrophic Go runtime panics (`fatal error: concurrent map read and map write`).
  - `MemoryStateStore` deep-clones records on both read and write boundaries. Callers always receive an isolated snapshot copy, guaranteeing 0 data races and 100% thread safety under extreme parallel execution.

### 8.9 Sub-Resource Relational Linking (`/parents/{parentId}/children`)
In RESTful architectures, nested endpoints model parent-child relationships (e.g. `POST /users/{userId}/posts`, `GET /users/{userId}/posts`):
- **Child Creation Foreign Key Binding:** When handling `POST /parents/{parentId}/children`, Mock:ctl automatically extracts the parent ID from the route path parameter (`userId` or `parentId`) and injects it into the child entity before insertion (`child["userId"] = pathVal`).
- **Child Query Scoping:** When handling `GET /parents/{parentId}/children`, Mock:ctl automatically filters the child collection, returning only records belonging to the matching parent ID (`item["userId"] == pathVal`), before applying query pagination or sorting.

### 8.10 Auto-Population of Schema `default:` Values on Stateful Mutations
When clients submit partial objects in `POST` or `PUT` requests:
- If the OpenAPI request body schema defines property-level defaults (e.g. `status: { type: string, default: "active" }`):
- Mock:ctl checks the parsed incoming entity: any property omitted by the client that declares a schema `default:` value is automatically injected into the stored entity.
- Prevents frontend UI rendering crashes caused by undefined optional fields on newly created records.

### 8.11 Guaranteed JSON Array Serialization (Empty Slice `[]` vs `null`)
In standard Go JSON marshaling, an uninitialized or empty slice (`var s []Record`) encodes as `null`.
- In frontend JavaScript/TypeScript, calling `.map()`, `.forEach()`, or `.length` on `null` triggers an immediate runtime exception (`TypeError: data.map is not a function`).
- Mock:ctl explicitly initializes collections and query result sets as non-nil empty slices (`items = make([]Record, 0)`).
- Guarantees that empty collections, whether at startup via `--empty` or as the result of empty search filters, always serialize as valid JSON arrays (`[]`), never `null`.

### 8.12 Dynamic Mock Generator Recursion Depth Limiter (Self-Referential Schemas)
When OpenAPI specs define self-referential or recursive models (e.g. `Category` has `subcategories: [Category]`, or `Employee` has `manager: Employee`):
- Unbounded dynamic fake generation can recurse indefinitely, overflowing the goroutine stack and crashing the server.
- Mock:ctl tracks recursion depth per schema model and enforces a **Max Recursion Depth of 3**:
  - Depths 1–3: Recursively generates nested child structures.
  - Depth > 3: Gracefully terminates the branch by setting self-referential object fields to `null` or array fields to `[]`.
- Guarantees crash-free mock data generation on arbitrary recursive schema trees.

### 8.13 Global Full-Text Search Filtering (`?q=` / `?search=`)
To support UI search bars and autocomplete components without custom server endpoints:
- When incoming queries supply `?q=<term>` or `?search=<term>`:
- **Tokenized Multi-Word Search:**
  - Mock:ctl splits the query string by whitespace into individual tokens (e.g. `?q=john developer` -> `["john", "developer"]`).
  - Evaluates search using boolean AND logic: a record matches if *all* tokens appear across any string or numeric fields of the record.
  - Supports quoted exact phrase matching: `?q="Jane Doe" developer` treats `"Jane Doe"` as a single token.
- Records matching all query tokens are retained in the filtered result set.

### 8.14 Stateful Pagination Metadata (`X-Total-Count` & RFC 8288 `Link` Headers)
When collection queries request paginated windows (`?page=1&limit=10` or `?offset=0&limit=10`):
- Mock:ctl calculates the total count of records matching active filters prior to pagination slicing.
- Automatically injects the standard response header: `X-Total-Count: <totalCount>`.
- Generates RFC 8288 pagination navigation links in the `Link` header (`rel="first"`, `rel="prev"`, `rel="next"`, `rel="last"`).
- Automatically exposed in `Access-Control-Expose-Headers` for browser JavaScript consumption.

### 8.15 Stateful Cascading Deletion for Sub-Resources
In relational RESTful APIs with nested sub-resources (e.g. `DELETE /parents/{parentId}` followed by querying `/parents/{parentId}/children`):
- When a parent entity is deleted in stateful mode:
  1. The parent entity is removed from its collection.
  2. Mock:ctl scans dependent child collections and cascades the deletion to all child records carrying foreign keys pointing to the deleted parent (`child[parentKey] == parentId`).
- Prevents orphaned in-memory records and ensures relational consistency in automated end-to-end test scenarios.

### 8.16 Stateful Auto-Timestamp Injection (`createdAt` & `updatedAt`)
In modern frontend applications, UI components, activity feeds, and data tables rely on standard timestamp properties:
- **`POST /resource`:**
  - If the operation's request body schema or stored model defines a property named `createdAt` or `created_at` with `format: date-time`:
    - If omitted by the client in the request payload, Mock:ctl automatically sets `item["createdAt"] = time.Now().UTC().Format(time.RFC3339)`.
  - If the schema defines `updatedAt` or `updated_at`:
    - Automatically sets `item["updatedAt"] = item["createdAt"]`.
- **`PUT /resource/{id}` and `PATCH /resource/{id}`:**
  - If the schema defines `updatedAt` or `updated_at` with `format: date-time`:
    - Automatically refreshes `item["updatedAt"] = time.Now().UTC().Format(time.RFC3339)`.
- Eliminates `undefined` timestamp errors in frontend UI rendering and accurately simulates real-world database ORM behaviors (e.g. Prisma, TypeORM, GORM).

### 8.17 Primary Key Collision Rejection (`409 Conflict`)
In production database backends, executing an `INSERT` with an existing primary key triggers a uniqueness constraint violation:
- When handling `POST /resource`:
  - If the incoming JSON payload specifies an explicit primary key (e.g. `{"id": 1, ...}`) that already matches an existing entity in the target collection:
  - Mock:ctl aborts insertion and returns RFC 9110 `409 Conflict`:
    ```json
    {
      "success": false,
      "error": {
        "code": "CONFLICT",
        "message": "Resource with primary key '1' already exists"
      }
    }
    ```
- Preserves database uniqueness invariants and allows frontend error handlers to be tested against duplicate key conflicts.

### 8.18 Stateful Batch / Bulk Deletion (`DELETE /resource?ids=1,2,3` & JSON Array Body)
Modern web dashboards and admin panels (e.g. bulk table selection checkboxes) execute batch deletion operations to prune multiple records in a single round-trip:
- **Query Parameter Deletion:** `DELETE /resource?ids=1,2,3` (or `DELETE /resource?ids[]=1&ids[]=2`):
  - Mock:ctl parses ID lists, resolves records from the state store under the detected primary key, and atomically deletes all matching entities.
- **Array Payload Deletion:** `DELETE /resource` with JSON body:
  - Supports primitive ID arrays (`[1, 2, 3]`) or object arrays (`[{"id": 1}, {"id": 2}]`).
- **Response Contracts:**
  - If the operation's 200 response schema defines a deletion summary or count:
    Returns `200 OK {"success": true, "deleted": 3, "ids": [1, 2, 3]}`.
  - If the operation specifies `204 No Content`:
    Returns `204 No Content` with zero body bytes.
- Atomic mutex locking guarantees no concurrent read or write can observe a partial deletion state.

### 8.19 Sparse Fieldsets, Field Projection & Negative Omission (`?fields=`, `?_select=`, `?_omit=`, `?fields=-`)
Modern frontend frameworks, mobile clients, and GraphQL-to-REST adapters request sparse fieldsets to reduce payload size and bandwidth consumption:
- **Positive Projection (`?fields=id,name,email` / `?_select=id,name`):**
  - Parses comma-delimited keys or JSON:API style `?fields[user]=id,name`.
  - Dynamically filters the returned JSON object or array of objects, projecting ONLY the requested keys.
- **Negative Projection & Property Omission (`?_omit=password,internalNotes` / `?fields=-password,-internalNotes`):**
  - When resources have dozens of properties and clients only need to exclude heavy or sensitive attributes:
  - Mockctl supports `?_omit=field1,field2` or prefixed minus syntax `?fields=-field1,-field2`.
  - Strips the omitted fields while preserving all other object properties.
  - If both positive and negative projections are supplied, positive projection takes precedence.
- Primary key fields requested are preserved, while extraneous data is pruned before serialization.

### 8.20 Relational Sub-Resource Parent Scoping Guard (`GET /parents/{parentId}/children/{childId}`)
In nested RESTful hierarchies (e.g. `/organizations/{orgId}/users/{userId}` or `/teams/{teamId}/members/{memberId}`):
- If a client requests `GET /organizations/10/users/5`:
  1. Mock:ctl resolves user `5` from the state store.
  2. Inspects the foreign key linking to the parent (e.g. `user["organizationId"]` or `user["orgId"]`).
  3. If user `5` exists, BUT belongs to organization `20` (foreign key mismatch):
     - Server returns RFC standard **`404 Not Found`** (or spec-defined 403), rather than leaking child data across parent boundaries.
- Eliminates data leakage and accurately simulates multi-tenant relational isolation in frontend integration tests.

### 8.21 Stateful Batch / Bulk Partial Updates (`PATCH /resource` with Array of Updates)
Modern frontend data tables, Kanban boards, and bulk edit modals submit batch partial updates (e.g. marking multiple tasks as completed or bulk-assigning tags) in a single request:
- Client issues `PATCH /resource` with a root JSON array of partial objects:
  ```json
  [
    { "id": 1, "status": "completed" },
    { "id": 2, "status": "in_progress", "priority": "high" }
  ]
  ```
- Mock:ctl iterates through the array items under a thread-safe write lock (`Lock()`):
  1. Locates each record by primary key (matching the `id` property).
  2. Applies RFC 7396 merge patch semantics to each target entity.
  3. Automatically refreshes `updatedAt` timestamps on modified records.
- If the operation's 200 response schema defines an array response, returns `200 OK` with the array of updated entities.
- Atomic mutex locking guarantees that either all items are updated or none are, preventing partial batch corruption.

### 8.22 Stateful Non-PK Unique Constraint Enforcement (`x-unique: true` / Duplicate Fields -> `409 Conflict`)
In relational databases and enterprise data models, business rules enforce uniqueness across non-primary-key attributes (e.g. `email`, `username`, `phone_number`):
- In OpenAPI schemas, properties or vendor extensions can declare `x-unique: true` or `uniqueItems: true`.
- When handling `POST /resource` or `PUT /resource/{id}`:
  1. Mock:ctl inspects any schema property marked unique.
  2. Scans existing records in the target collection.
  3. If another record already possesses the exact same value for that unique attribute:
     - Aborts mutation immediately and returns RFC 9110 **`409 Conflict`**:
       ```json
       {
         "success": false,
         "error": {
           "code": "UNIQUE_CONSTRAINT_VIOLATION",
           "message": "Field 'email' value 'alice@example.com' violates unique constraint",
           "field": "email"
         }
       }
       ```
- Allows frontend developers to reliably test duplicate-registration error states, user onboarding conflict toasts, and form validation error banners.

### 8.23 CLI `--state-file` Preloading & Graceful Auto-Save
To facilitate multi-session developer workflows, local demo fixtures, and automated testing pipelines without requiring manual curl fixture import scripts:
- When `--state-file <path>` (or `MOCKCTL_STATE_FILE`) is passed:
  - **Startup Boot:**
    - If `<path>` exists on disk: Mock:ctl reads and deserializes the JSON fixture, pre-populating `MemoryStateStore` with existing collections and records prior to binding the network port.
    - If `<path>` does not exist: Logs notice `ℹ️ State file '<path>' not found. Initializing with default seed records.`
  - **Shutdown Auto-Save:**
    - When server receives a termination signal (`SIGINT`, `SIGTERM`, keyboard `q`):
    - Acquires read lock, deep-clones in-memory collections, and atomic-writes the serialized JSON back to `<path>`.
    - Logs confirmation: `💾 Persisted active state store snapshot to: <path>`.

### 8.24 Relational Foreign Key RESTRICT Deletion Guard (RFC 9110 409 Conflict)
In relational database designs (e.g. parent-child schemas like `departments` -> `users` or `orders` -> `order_items`), cascading deletion is not always desirable:
- When a schema specifies `onDelete: restrict` on a relation, or when a client requests `DELETE /parents/{id}?cascade=false`:
  1. Mock:ctl queries associated child collections for records containing a matching foreign key (`parentId == id`).
  2. If dependent child records exist, deletion of the parent is blocked.
  3. Returns RFC 9110 `409 Conflict` with a structured problem payload:
     ```json
     {
       "error": "Conflict",
       "status": 409,
       "message": "Cannot delete record '1' from collection 'departments': 4 dependent child records exist in 'users' with foreign key 'departmentId'.",
       "violating_collection": "users",
       "dependent_count": 4
     }
     ```
- Prevents accidental foreign key corruption and allows frontend applications to test deletion restriction modals and dependency warning prompts.

### 8.25 Relational Foreign Key `onDelete: set-null` Deletion Policy
In relational schemas, some child records should survive parent deletion while decoupling their relationship:
- When a schema specifies `onDelete: set-null` on an entity relation (e.g. `users.departmentId` referencing `departments.id`):
  1. When a parent record is deleted (`DELETE /departments/sales`):
  2. Instead of cascading deletion to child users or returning a 409 Conflict, Mock:ctl queries child collections for matching foreign keys.
  3. Updates all referencing child records in-place, setting their foreign key property (`departmentId`) to `nil` (`null`).
  4. Auto-refreshes child records' `updatedAt` timestamps.
- Completes the triad of relational referential integrity policies (`CASCADE`, `RESTRICT`, `SET-NULL`), allowing full lifecycle testing of decoupled entities.

### 8.26 Pristine Immutable Seed Fixture (`--seed-file`)
While `--state-file` is designed for persistence (auto-saving mutated state on shutdown), automated CI/CD test suites need a pristine, immutable baseline fixture that never gets overwritten:
- **CLI Flag:** `--seed-file <path>` (or `MOCKCTL_SEED_FILE=<path>`).
- **Boot Behavior:**
  - On startup, loads the JSON fixture into the in-memory database as the initial state.
  - Keeps an in-memory immutable clone of this seed fixture.
- **Reset Behavior (`POST /__mockctl/reset`):**
  - When CI suites execute `POST /__mockctl/reset` between test cases, Mockctl discards all runtime mutations and instantly re-seeds the collections from the immutable seed fixture.
- **Zero Disk Mutation:**
  - Unlike `--state-file`, the file at `--seed-file` is NEVER written to or modified on server shutdown or during operation, preserving pristine repository test fixtures.

### 8.27 Stateful Collection Bulk Upsert (`PUT /resource` with Array Body `[...]`)
While `PUT /resource/{id}` handles singular create-or-replace, real-world data synchronization workflows (e.g. bulk catalog updates or sync operations) submit JSON arrays to collection endpoints:
- When a client sends a `PUT` request with a root JSON array to a collection route (e.g. `PUT /api/v1/products` with `[...]`):
  1. Mockctl acquires a write lock on the target collection in `MemoryStateStore`.
  2. Evaluates each object in the array against the collection's primary key (`id` or custom PK).
  3. If an entity with the given primary key already exists:
     - Fully replaces the existing entity attributes.
     - Auto-refreshes its `updatedAt` timestamp to current UTC time.
  4. If no entity exists with that primary key:
     - Inserts the new record into the collection.
     - Auto-populates schema default values and `createdAt` / `updatedAt` timestamps.
  5. If an item lacks a primary key:
     - Auto-generates a deterministic UUID/Numeric ID derived from `opts.Seed`.
- Guarantees 100% idempotent batch synchronization under a single atomic lock acquisition.

### 8.28 Stateful Reset-on-Reload (`--reset-on-reload`)
During rapid schema iteration with `--watch`, updating schema fields or seed fixtures while preserving old state records can lead to schema mismatch errors or corrupt relational graphs:
- When `--reset-on-reload` is enabled (`MOCKCTL_RESET_ON_RELOAD=true`):
  1. Whenever `SpecWatcher` detects a spec or schema file change and recompiles routes:
  2. Acquires write lock on `MemoryStateStore`.
  3. Flushes all existing collections and session stores.
  4. Re-initializes state using baseline fixtures (re-cloning from `--seed-file`, spec examples, or empty).
  5. Re-seeds `FakeValueProvider` PRNG with `opts.Seed`.
  6. Logs confirmation: `🔄 [Reset-on-Reload] In-memory database cleanly reset and re-seeded.`
- Ensures active test sessions always evaluate against pristine data structures matching the updated spec.

### 8.29 Stateful Deep Ingestion: Nested Child Object Primary Key Auto-Generation
In real-world REST applications, parent documents frequently contain nested arrays of dependent child objects (e.g. `POST /invoices` with `lines: [...]`, `POST /surveys` with `questions: [...]`):
- **Child Entity Traversal:**
  - When clients issue `POST` or `PUT` stateful mutations with complex JSON objects:
  - Mockctl recursively inspects any object properties containing arrays of nested objects.
  - If a nested object defines a primary key field (`id`, `_id`, or declared PK) in its OpenAPI schema and the client omits the field:
    1. Generates a deterministic UUID or numeric identifier derived from the current PRNG seed (`opts.Seed`).
    2. Injects the identifier directly into the nested child object before persisting to `MemoryStateStore`.
  - Guarantees that frontend frameworks (React, Vue, Angular) rendering sub-collections receive stable, unique keys on every table row or list item.

### 8.30 PKS-026 Nested Sub-Resource "Flat Path" Composite Key Routing (`/users/{userId}/posts/{postId}`)
In accordance with [PKS-026 Database Design Section 2.2](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/026-Database-Design(Memory-State).md#L30-L45), real-world REST APIs frequently express hierarchical parent-child relationships through nested path segments:
- **The Flat Path Composite Key Strategy:**
  - Rather than maintaining complex deeply nested recursive data structures that complicate thread-safety and slicing, Mockctl flattens hierarchical relationships into composite collection keys:
    - `GET /users/123/posts` ➔ Composite Collection Key: `users/123/posts`
    - `POST /users/123/posts` ➔ Composite Collection Key: `users/123/posts`, Auto-injected Foreign Key: `userId: "123"`
    - `GET /users/123/posts/456` ➔ Composite Collection Key: `users/123/posts`, Entity Primary Key: `456`
    - `DELETE /users/123/posts/456` ➔ Composite Collection Key: `users/123/posts`, Entity Primary Key: `456`
- **Parent-Child Data Isolation & Foreign Key Scoping:**
  - When `POST /users/123/posts` creates a child entity, Mockctl automatically injects the parent identifier (`userId: "123"`) into the stored child record.
  - Queries to `GET /users/123/posts` only return records belonging to user `123`. A separate request to `GET /users/456/posts` resolves against collection `users/456/posts` and returns an empty array `[]`, guaranteeing complete isolation between parent entities.
  - If a client requests `GET /users/123/posts/456`, but the post was created under user `789`, Mockctl validates the parent scoping constraint and returns RFC 9110 `404 Not Found`.
- **Automatic Cascading Lifecycle (`DELETE /users/123`):**
  - When a parent entity is deleted via `DELETE /users/123`, Mockctl scans all composite collection keys matching the prefix `users/123/*` and purges child sub-collections, preventing orphaned records in memory.

---

## 🛠️ 9. Built-in CI/CD Management Endpoints (`/__mockctl/*`)

Headless servers expose dedicated, collision-free management routes under the `/__mockctl/` namespace:

| Endpoint | Method | Response Contract | Purpose |
|---|---|---|---|
| `/__mockctl/health` | `GET` | `200 OK {"status":"healthy","uptime":"..."}` | Docker/Kubernetes readiness and liveness probes; supports `/health/live` & `/health/ready`. |
| `/__mockctl/health/live` | `GET` | `200 OK {"status":"alive"}` | Kubernetes process liveness probe (alias `/healthz`). |
| `/__mockctl/health/ready` | `GET` | `200 OK {"status":"ready"}` or `503` | Kubernetes traffic readiness probe (alias `/readyz`; 503 during drain/compilation). |
| `/__mockctl/metrics` | `GET` | Prometheus text metrics (or JSON) | Prometheus and CI test performance observability endpoint. |
| `/__mockctl/coverage` | `GET` | `200 OK {"totalOperations":N,"coveredOperations":N,"coveragePercentage":F,...}` | Live OpenAPI contract test coverage telemetry and uncalled route audit. |
| `/__mockctl/verify` | `GET` | `200 OK {"verified":true}` or `412` | Fast single-query invocation assertion check for CI/CD; supports `?method=`, `?path=`, `?status=`, `?times=`, `?min_times=`, `?max_times=`. |
| `/__mockctl/spec` | `GET` | Raw OpenAPI YAML or JSON payload | Allows test runners to fetch the live active API contract. |
| `/__mockctl/routes` | `GET` | `200 OK {"count":N,"routes":[...]}` | Lists all active routes, methods, and summaries; supports `?tag=<name>&method=<verb>`. |
| `/__mockctl/collections` | `GET` | `200 OK {"collections":[...]}` | Fast summary of active collections, primary keys & counts. |
| `/__mockctl/docs` | `GET` | HTML single-page documentation app | Interactive Swagger/Scalar documentation explorer with Try It Out console. |
| `/__mockctl/requests` | `GET` | 200 OK {"count":N,"requests":[...]} (or HAR 1.2 JSON) | Returns recorded request history for test assertions; supports `?format=har`. |
| `/__mockctl/requests` | `DELETE` | `200 OK {"success":true,"cleared":N}` | Clears recorded request history buffer between test assertions. |
| `/__mockctl/reset` | `POST` | `200 OK {"success":true,"message":"state reset"}` | Flushes all (or `?collection=X` or `X-Mockctl-Session`) state & re-seeds PRNG. |
| `/__mockctl/state` | `GET` | `200 OK {"collectionName":[...]}` | Exports complete JSON snapshot of in-memory database; supports `?collection=<name>`. |
| `/__mockctl/state` | `POST` | `200 OK {"success":true,"imported":N}` | Injects/replaces in-memory state with JSON test fixture. |
| `/__mockctl/webhooks/trigger` | `POST` | `200 OK {"triggered":true,"webhook":"...","status_code":200}` | Triggers out-of-band OpenAPI 3.1 webhook dispatch to target URL. |
| `/__mockctl/webhooks/subscribe` | `POST` | `200 OK {"subscribed":true,"webhook":"..."}` | Registers dynamic webhook subscriber for stateful mutation event dispatch. |
| `/__mockctl/overrides` | `POST` | `200 OK {"override_id":"...","status":200}` | Registers transient in-memory route stub (supports `times:N` auto-expiration). |
| `/__mockctl/overrides` | `GET` | `200 OK {"count":N,"overrides":[...]}` | Lists all active transient route stubs. |
| `/__mockctl/overrides` | `DELETE` | `200 OK {"success":true,"cleared":N}` | Clears all transient route stubs between test runs. |
| `/__mockctl/reload` | `POST` | `200 OK {"reloaded":true,"routes":N}` or `422` | Programmatically triggers zero-downtime spec hot-reload for headless CI/CD runners. |
| `/__mockctl/events` | `GET` | `text/event-stream` | Real-time SSE telemetry stream (IMP-007); pushes request logs, metrics & 2s heartbeats. |
| `/__mockctl/chaos` | `GET` | `200 OK {"success":true,"data":{...}}` | Returns active chaos configuration parameters (PKS-027 Section 6.3). |
| `/__mockctl/chaos` | `PATCH` | `200 OK {"success":true,"status":"chaos_updated"}` | Dynamically reconfigures error rate, latency & status code without restarting server. |

### 9.1 Deterministic PRNG Re-Seeding & Pristine Fixture Reload on State Reset
When state is reset (via `POST /__mockctl/reset` or keyboard `s` hotkey):
- If `X-Mockctl-Session: <id>` is provided, only that worker's partition is cleared, leaving other test sessions intact.
- The `MemoryStateStore` is cleared and re-populated:
  - If `--seed-file` is configured, state is instantly re-populated from the pristine immutable seed fixture snapshot.
  - Else if `--empty` is active, collections start with 0 records.
  - Else, collections are re-populated with initial spec example seed records (3–5 items).
- The `data.FakeValueProvider` PRNG source is re-seeded with `opts.Seed`.
- **Result:** Automated test suites running in loops receive 100% byte-identical mock sequences across consecutive runs.

### 9.2 Live State Snapshot Export & Fixture Ingestion
For automated testing frameworks (Cypress, Playwright, Jest):
- `GET /__mockctl/state`: Returns the entire in-memory state store serialized as a JSON dictionary of collections. If `?collection=<name>` is provided, returns an isolated JSON slice containing only entities and sequence metadata for the specified collection (Section 6.160). Enables tests to take state checkpoints or verify end-of-run state without downloading multi-megabyte payloads.
- `POST /__mockctl/state`: Accepts a JSON map of collections and atomically replaces the active in-memory database. Enables fast test fixture preloading without server restarts.

### 9.3 Selective Collection Reset (`POST /__mockctl/reset?collection=name`)
In large integration test suites (e.g. Cypress checkout flows), tests frequently need to clean up dynamic test transactions while keeping user accounts or reference catalogs intact:
- Calling `POST /__mockctl/reset?collection=orders` (or `POST /__mockctl/reset/orders`):
  1. Identifies the named collection.
  2. Resets only that collection back to its initial seeded records (or empty if `--empty`).
  3. Leaves all other collections and session records completely untouched.
- Returns `200 OK {"success": true, "collection": "orders", "message": "collection reset"}`.

### 9.4 Lightweight Collection Metadata & Count API (`GET /__mockctl/collections`)
While `GET /__mockctl/state` exports complete item snapshots (which can be megabytes in size for large test databases), automated test suites (Cypress, Playwright, Jest) frequently only need to assert collection existence and record counts:
- `GET /__mockctl/collections` returns a compact JSON summary:
  ```json
  {
    "collections": [
      { "name": "users", "count": 5, "primary_key": "id" },
      { "name": "orders", "count": 12, "primary_key": "order_number" }
    ],
    "total_collections": 2,
    "total_records": 17
  }
  ```
- Minimizes test assertion latency and eliminates unnecessary memory serialization overhead.

### 9.5 Live Request Journaling & Automated Test Verification API (`GET` & `DELETE /__mockctl/requests`)
In end-to-end integration and component testing (Cypress, Playwright, Jest, Vitest, Go test runners), tests frequently need to assert whether an outbound HTTP request was actually sent, what payload was delivered, what headers were transmitted, and what response status code was returned, similar to WireMock or MSW request verification:
- Mock:ctl maintains an in-memory thread-safe circular FIFO buffer of the last 1,000 received requests:
  - Captures: `id`, `timestamp` (RFC 3339 UTC), `duration_ms`, `method`, `path`, `query_params`, `headers`, `body` (truncated safely to 2KB if large), and `response: { status, headers, body }`.
- **Inspection API (`GET /__mockctl/requests`):**
  - Query filtering: `?path=/api/v1/users`, `?method=POST`, `?status=201`, `?since=2026-11-10T14:00:00Z`, `?since_id=req-42`, `?q=alice`, `?limit=50`.
  - Filters out internal management routes (`/__mockctl/*`) and `/favicon.ico` by default unless `?include_internal=true` is supplied.
  - Returns `200 OK`:
    ```json
    {
      "count": 1,
      "requests": [
        {
          "id": "req-1",
          "timestamp": "2026-10-24T18:00:00Z",
          "duration_ms": 12,
          "method": "POST",
          "path": "/api/v1/users",
          "query": {},
          "headers": {
            "Content-Type": "application/json",
            "User-Agent": "Playwright/1.40"
          },
          "body": "{\"name\":\"Alice\",\"email\":\"alice@example.com\"}",
          "response": {
            "status": 201,
            "headers": {
              "Content-Type": "application/json",
              "Location": "/api/v1/users/1"
            },
            "body": "{\"id\":1,\"name\":\"Alice\"}"
          }
        }
      ]
    }
    ```
- **Reset API (`DELETE /__mockctl/requests`):**
  - Clears the circular journal buffer between test cases:
    ```json
    {
      "success": true,
      "cleared": 1
    }
    ```
- **W3C HAR 1.2 Export (`GET /__mockctl/requests?format=har`):**
  - Formats all captured request and response entries into standard W3C HTTP Archive 1.2 JSON (`{"log":{"version":"1.2","entries":[...]}}`).
  - Enables instant visual drag-and-drop debugging into Chrome DevTools Network tab, Postman, or Charles Proxy.
- Eliminates the need for separate mock assertion proxies, providing seamless test observability directly out of the box.

### 9.6 Interactive OpenAPI Documentation Portal (`GET /__mockctl/docs` & `--docs`)
To enable frictionless developer exploration, interactive debugging, and QA manual endpoint validation:
- When `--docs` is passed (or accessed via `GET /__mockctl/docs`):
  - Mock:ctl serves a lightweight, self-contained HTML page that embeds a modern OpenAPI documentation explorer (such as Scalar / Swagger UI).
  - Automatically loads the live active spec payload directly from `/__mockctl/spec`.
  - Configures the interactive "Try It Out" client to point directly to `http://127.0.0.1:<port>`.
  - Enables developers, QA testers, and product managers to visually inspect route paths, request schemas, status codes, and test endpoints live in their browser without installing any external tools or node packages.

### 9.7 Live Prometheus & Health Metrics Endpoint (`GET /__mockctl/metrics`)
To support cloud-native telemetry, CI/CD automated test performance monitoring, and k6/Locust load testing:
- **Prometheus Text Format (Default):**
  - Calling `GET /__mockctl/metrics` returns standard Prometheus text exposition format metrics:
    ```prometheus
    # HELP mockctl_requests_total Total number of simulated HTTP requests handled
    # TYPE mockctl_requests_total counter
    mockctl_requests_total{method="GET",status="200",route="/api/v1/users/{id}"} 142
    # HELP mockctl_goroutines_active Current number of active Go goroutines
    # TYPE mockctl_goroutines_active gauge
    mockctl_goroutines_active 18
    # HELP mockctl_memory_alloc_bytes Number of allocated heap bytes
    # TYPE mockctl_memory_alloc_bytes gauge
    mockctl_memory_alloc_bytes 12582912
    # HELP mockctl_uptime_seconds Process uptime in seconds
    # TYPE mockctl_uptime_seconds gauge
    mockctl_uptime_seconds 342.5
    ```
- **Route Template Normalization & Cardinality Protection:**
  - Dynamic request URLs containing variable identifiers (e.g. `/api/v1/users/usr_98234` or `/orders/ORD-555`) are strictly normalized to their declared OpenAPI route templates (`/api/v1/users/{id}` or `/orders/{orderId}`) before incrementing counters.
  - Unmatched 404 routes are bounded under `route="/{unmatched}"`.
  - Prevents unbounded Prometheus metric cardinality explosion and scraper memory exhaustion during high-concurrency automated load testing.
- **JSON Format:**
  - If client sends `Accept: application/json`, Mockctl serializes the metrics into a clean JSON dictionary for programmatic CI assertion.
- Integrates seamlessly with existing `internal/runtime/metrics.go` collector infrastructure.

### 9.8 Live OpenAPI Contract Coverage Telemetry & CI Quality Gate (`GET /__mockctl/coverage`)
In enterprise CI/CD testing pipelines, tracking contract coverage is critical to preventing blind spots in automated test suites:
- Calling `GET /__mockctl/coverage`:
  - Returns real-time contract coverage statistics compiled across all received requests:
    ```json
    {
      "totalOperations": 18,
      "coveredOperations": 15,
      "coveragePercentage": 83.33,
      "covered": [
        "GET /api/v1/users",
        "POST /api/v1/users",
        "GET /api/v1/users/{id}"
      ],
      "uncovered": [
        "DELETE /api/v1/users/{id}",
        "POST /api/v1/users/{id}/reset-password",
        "GET /api/v1/export"
      ]
    }
    ```
- **CI Pipeline Gating:**
  - Automated test runners can inspect `coveragePercentage` directly via API or configure `--min-coverage 80` to fail CI runs if critical API paths are skipped.

### 9.9 Automated Request Verification Gate API (`GET /__mockctl/verify`)
To simplify integration testing without requiring JSON parsing or test assertion libraries:
- `GET /__mockctl/verify?method=POST&path=/api/v1/orders&times=1`
- Evaluates the recorded in-memory request journal:
  - If match count == `times` (or >= `min_times`): Returns `200 OK {"verified": true, "count": 1, "expected": 1}`.
  - If match count does not satisfy expectation: Returns RFC 9110 `412 Precondition Failed {"verified": false, "count": 0, "expected": 1, "message": "Expected 1 request(s) but found 0"}`.
- Allows shell scripts and CI jobs to gate test runs with a single `curl -f` assertion.

### 9.10 Dynamic Specification Hot-Reload API (`POST /__mockctl/reload`)
In headless containerized environments (Docker, Kubernetes) and CI runners operating without an interactive TTY, test harnesses can programmatically trigger an instant spec reload without restarting the server process:
- **Endpoint:** `POST /__mockctl/reload`
- **Optional Request Body:** `{"spec_path": "...", "reset_state": false}`
- **Behavior:** Parses the new specification AST, compiles routes, and atomically swaps the router with zero dropped TCP connections. If the spec has syntax errors, keeps the previous router active and returns RFC 9110 `422 Unprocessable Entity {"error": "..."}`. Returns `200 OK {"reloaded": true, "routes": N, "spec": "..."}` on success.

### 9.11 Dynamic Transient Route Override API (`/__mockctl/overrides`)
For scenario-specific test mocking in Cypress, Playwright, Jest, and Vitest test suites:
- `POST /__mockctl/overrides`: Injects an in-memory route stub that intercepts matching requests before the OpenAPI router. Supports `times: N` (auto-removes after N invocations) and session scoping via `X-Mockctl-Session: <id>`.
- `GET /__mockctl/overrides`: Returns a JSON list of all active transient stubs and their remaining match counts.
- `DELETE /__mockctl/overrides`: Clears all registered stubs, returning `200 OK {"success": true, "cleared": N}`.

### 9.12 Dynamic Webhook Subscription API (`POST /__mockctl/webhooks/subscribe`)
For end-to-end event-driven architecture testing:
- `POST /__mockctl/webhooks/subscribe`: Registers a dynamic subscriber URL for a declared OpenAPI 3.1 webhook event (e.g. `orderCreated`).
- When stateful mutations (`POST /orders`) commit a new entity matching the webhook schema, Mockctl automatically pushes an asynchronous HTTP POST event to all active subscriber URLs.
- **Automated HMAC SHA-256 Signature Generation:**
  - When `--webhook-secret` (or environment variable `MOCKCTL_WEBHOOK_SECRET`) is configured, every outbound webhook request automatically computes and injects:
    - `X-Hub-Signature-256: sha256=<hex-digest>` (RFC 2104 HMAC-SHA256 signature calculated over the raw JSON payload)
    - `X-Signature-Timestamp: <unix-epoch-seconds>`
  - Enables enterprise webhook consumer SDKs (GitHub Octokit, Stripe Node/Python, Shopify Webhooks) in CI test suites to verify cryptographic payload authenticity without disabling security middlewares.

### 9.13 Live Real-Time Server-Sent Events Observability Stream (`GET /__mockctl/events`)
For zero-polling real-time integration test assertions and live development dashboards:
- **Streaming Pipeline (PKS-027 Section 6.4 & IMP-007):**
  - Directly exposes `internal/runtime/admin_sse.go:handleSSEEvents` backed by `internal/runtime/broker.go`.
  - Connects client via `GET /__mockctl/events` with streaming headers:
    ```http
    Content-Type: text/event-stream
    Cache-Control: no-cache, no-transform
    X-Accel-Buffering: no
    ```
  - Emits real-time event blocks:
    ```http
    event: request
    data: {"sequence_id":"0000000000000001","timestamp":"2026-11-13T02:00:00Z","http_method":"GET","path":"/api/v1/users","status_code":200,"latency_ms":5}
    ```
  - Injects a 2-second heartbeat frame (`event: heartbeat\ndata: {}\n\n`) to prevent proxy timeout terminations.
  - Enforces a 5-connection concurrency semaphore and automatically drains channels upon disconnect to prevent goroutine and buffer memory leaks.

### 9.14 Dynamic Runtime Chaos Engineering Control API (`GET` & `PATCH /__mockctl/chaos`)
In accordance with [PKS-027 Section 6.3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/027-API-Design-Guidelines.md#L65-L75) and [IMP-006 Phase 3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/implementation_plans/006-CLI-Wiring-And-Admin-API.md):
- **Dynamic Inspection (`GET /__mockctl/chaos`):**
  - Returns the currently active chaos configuration in JSON:
    ```json
    {
      "success": true,
      "data": {
        "error_rate": 0,
        "error_code": 500,
        "latency_ms": 0,
        "jitter_ms": 0
      }
    }
    ```
- **Dynamic Reconfiguration (`PATCH /__mockctl/chaos`):**
  - Accepts JSON payload:
    ```json
    {
      "error_rate": 20,
      "latency_ms": 500,
      "error_code": 503
    }
    ```
  - Reuses the existing `runtime.ChaosEvaluator` infrastructure from IMP-004/006, atomically updating active chaos thresholds across all simulated routes with zero server restarts or dropped client TCP sockets.

### 9.15 Admin API LAN Security & Local Token Enforcement (`--admin-token`, `--admin-allow-remote`) — EDL-058

> **Post-audit rewrite (2026-12-27):** This section supersedes the previous model (external + valid token ⇒ allowed). Rules below follow PKS-027 v1.1 §§5–6 and decision EDL-058; code lands in Step 3.

In accordance with [PKS-027 Section 5.1 & 5.2 (v1.1)](file:///data/data/com.termux/files/home/chatgpt/Mockctl/docs/02-engineering/027-API-Design-Guidelines.md) and [IMP-006 Phase 3](file:///data/data/com.termux/files/home/chatgpt/Mockctl/implementation_plans/006-CLI-Wiring-And-Admin-API.md):
- When `mockctl serve` binds to non-localhost interfaces (`--host 0.0.0.0`), `adminSecurityMiddleware` enforces:
  - **External default-deny:** non-loopback requests to `/__mockctl/*` are rejected with `403 Forbidden` even when a valid token is presented.
  - **Remote opt-in:** only with `--admin-allow-remote` (`MOCKCTL_ADMIN_ALLOW_REMOTE=true`) AND a configured token are external requests admitted; they MUST include:
    ```http
    Authorization: Bearer <token>
    ```
    Missing/invalid tokens ⇒ `401 Unauthorized`; no token configured ⇒ fail-closed `403`.
  - **Loopback split:** loopback read-only GET admin requests need no token; mutating admin requests (POST/PUT/PATCH/DELETE) always need a valid token (`401` on missing/invalid), regardless of origin.
  - **Health carve-out:** `GET /__mockctl/health` is unauthenticated and returns exactly `{"status":"ok"}`; granular probes exist only as `/__mockctl/health/live` and `/__mockctl/health/ready` (bare aliases are removed per EDL-061).
  - **Spec-defined OAuth mirror paths** (e.g. a spec's `token_url`) are mock surface and exempt from admin-token rules (EDL-062); `/__mockctl/oauth/*` stays admin namespace.
  - Validates tokens using `crypto/subtle.ConstantTimeCompare`.
  - **Token resolution precedence:** `--admin-token` flag > `MOCKCTL_ADMIN_TOKEN` env (incl. `.env`) > `~/.mockctl/admin.token` file (reused machine identity; serve generates it `0600` on startup if missing, mirroring daemon bootstrap).

---

## 🔄 10. Multi-File Fault-Tolerant Hot-Reload Watcher Engine

### 10.1 Watcher Polling Specification ([`internal/app/watcher.go`](file:///data/data/com.termux/files/home/chatgpt/Mockctl/internal/app))
- **Monitored Targets:** The canonical root spec file PLUS all child files in `DependencySet`.
- **Mechanism:** Cross-platform polling via `os.Stat` every 250ms. Zero external dependencies or OS inotify handle exhaustion.
- **Debouncing:** When modification timestamp or file size changes on *any* monitored file, sleep 150ms to allow IDE atomic save buffers to complete flush.
- **Temporary Swap / Deletion Tolerance:**
  - If editor performs an atomic rename (swap file deletion):
  - Do NOT crash or terminate!
  - Print notice: `⚠️  [12:34:56] Spec file temporarily unavailable. Existing routes remain active.`
  - Resume monitoring until file is re-established.
- **Syntax Error Fault-Tolerance:**
  - If developer saves invalid YAML (e.g. indentation error in child schema):
  - Log warning: `⚠️  [12:34:56] Hot-reload failed: YAML syntax error in 'user.yaml' at line 42. Existing routes remain active.`
  - Keep running the previous working engine without dropping active connections.

### 10.2 Zero-Downtime Socket Preservation & Atomic Hot-Swap
- **Persistent Socket Listener:** The TCP socket listener (`net.Listener`) is **NEVER closed or rebound** during hot-reload.
- **Atomic Router Hot-Swap:**
  1. Parse modified spec and compile new `RuntimeEngine`.
  2. Acquire `sync.RWMutex.Lock()` on `ProjectGateway`.
  3. Swap active Chi handler pointer to new engine.
  4. Release lock.
- **Result:** In-flight requests and open HTTP keep-alive connections are preserved with 0ms downtime and zero `ECONNRESET` disconnects.

### 10.3 Hot-Reload Route Delta Diagnostics & Real-Time Diff Logging
To give developers instant clarity on which endpoints were affected when modifying large OpenAPI specifications:
- During hot-reload compilation, Mockctl compares the newly compiled route table against the previous active route registry.
- Computes the route delta:
  - Added endpoints (`+ METHOD /path`)
  - Modified endpoints (`~ METHOD /path`)
  - Dropped endpoints (`- METHOD /path`)
- Outputs a colored, informative terminal log line:
  `🔄 [Hot-Reload] Spec updated: +2 added, ~1 modified, -0 removed (Chi router hot-swapped in 3.2ms)`
- In verbose mode (`-v`), prints the exact modified path signatures, speeding up developer iteration.

---

## 🎨 11. Terminal User Experience, JSON Logging & Safe TTY

### Lipgloss Color Palette
* **Primary (Indigo):** `#6366F1`
* **Success (Green):** `#10B981`
* **Warning (Amber):** `#F59E0B`
* **Error (Rose):** `#EF4444`
* **Dim (Gray):** `#6B7280`

### Responsive Mobile / Desktop Layout & Dynamic Window Resize (`SIGWINCH`)
Mock:ctl adapts dynamically to terminal dimensions:
* **Dynamic Window Resize (`SIGWINCH`):** Listens for `syscall.SIGWINCH` signals (e.g. rotating an Android phone running Termux between portrait and landscape). The terminal layout adapts immediately without restarting the server.
* **Desktop Mode (Width >= 70 cols):** Renders full rounded box with Lipgloss borders.
* **Compact / Mobile Mode (Width < 70 cols, e.g. Termux Portrait):** Renders a sleek, borderless compact banner that prevents awkward terminal line wraps:
  ```text
  🚀 Mock:ctl Headless Server v1.0.0
  📍 Local:   http://127.0.0.1:8081  (or http://localhost:8081)
  🌐 Network: http://192.168.1.50:8081
  📄 Spec:    ./api.yaml (Watch: ON | CORS: ON)
  📖 Docs:    http://127.0.0.1:8081/__mockctl/docs
  ⚡ Latency: 200ms (±50ms) | Error: 10%
  ──────────────────────────────────────
  Available Endpoints:
    GET     /api/v1/users
    POST    /api/v1/users
    ... and 18 more endpoints (-v to view all)
  Ready. [r: reload | s: reset | c: clear | Ctrl+C: quit]
  ```

### Physical Mobile / Wi-Fi Device Testing & LAN IP Discovery
When running Mock:ctl on a development machine (or Termux on Android), developers frequently test frontend applications running on physical mobile devices, tablets, or other machines connected to the same local Wi-Fi network:
- Mock:ctl enumerates active non-loopback network interfaces (`net.Interfaces()`) to detect the machine's local network IPv4 address (e.g. `192.168.x.x` or `10.x.x.x`).
- Renders `🌐 Network: http://<lan_ip>:<port>` prominently in the startup banner.
- Allows mobile developers to immediately connect to the mock API without manually running `ifconfig` or `ip addr`.

### Ephemeral Port 0 Discovery in Quiet Mode (`-p 0 -q`)
When `-p 0` is passed with `--quiet` (standard for Playwright/Jest child process spawns):
- Mock:ctl suppresses the ASCII banner.
- Prints a single clean line to stdout:
  ```text
  http://127.0.0.1:54321
  ```
- Parent test runners can cleanly read this URL from stdout without parsing complex terminal UI boxes.

### Live Request Log Formats: Pretty vs Structured JSON
1. **Pretty Mode (`--log-format pretty`, Default):**
   - ANSI-Sanitized (`shared.SanitizeANSI`), monotonic duration, method color badges, OpenAPI `operationId` / `summary` diagnostics, and RFC 8594 deprecation warning:
   ```text
   [12:34:56] GET    /api/v1/users       200 OK          (12ms)  [listUsers: Fetch active users list]
   [12:34:58] POST   /api/v1/users       201 Created     (204ms) [createUser: Register new user]
   [12:35:02] GET    /api/v1/legacy      200 OK          (14ms)  [legacyInfo] ⚠️ [Deprecated]
   [12:35:10] GET    /api/v1/orders      500 Chaos Error (215ms) [listOrders]
   ```
2. **Structured JSON Mode (`--log-format json`, CI/CD):**
   - Outputs one newline-delimited JSON object per request for machine parsing, including OpenAPI operation metadata when matched:
   ```json
   {"timestamp":"2026-10-24T18:00:00Z","level":"info","method":"GET","path":"/api/v1/users","status":200,"duration_ms":12,"client_ip":"127.0.0.1","operation_id":"listUsers","summary":"Fetch active users list"}
   ```

### Verbose Mode Truncation Guard & Sensitive Header Redaction (`--verbose`)
In `--verbose` mode, headers and request/response bodies are printed:
1. **Sensitive Header Redaction (CWE-532):** To prevent accidental credential leaks during screen shares, terminal recordings, and CI/CD pipelines, sensitive headers (`Authorization`, `Proxy-Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key`) are automatically masked in console and JSON logs:
   ```text
   Authorization: Bearer [REDACTED]
   Cookie: [REDACTED]
   ```
2. **Payload Body Truncation:** To protect terminal responsiveness on Termux and low-bandwidth remote SSH sessions, payload bodies are truncated at **2KB (2048 bytes)** with an appended summary:
   ```text
   Payload: {"users": [{"id": 1, ...}]} ... [body truncated, total 5242880 bytes]
   ```

### Safe TTY Raw Mode State Machine, Backgrounding Guard (`SIGTTIN`) & Catastrophic Panic Restoration
```text
Interactive TTY Check (term.IsTerminal)
   │
   ├── False or Non-Interactive (CI / Pipe / nohup / < /dev/null)
   │     └── Skip raw mode completely; listen exclusively to portable signals (os.Interrupt, syscall.SIGTERM)
   │
   └── True (Interactive Console)
         │
         ├── Process Group Check (Background Job: tcgetpgrp != getpgrp, e.g. 'mockctl serve &')
         │     └── Bypass raw mode & skip stdin reading (prevents OS SIGTTIN suspension); log notice & wait on signals
         │
         └── Foreground Terminal
               │
               ▼
            term.MakeRaw(stdin)
            defer func() {
                if r := recover(); r != nil {
                    _ = term.Restore(int(os.Stdin.Fd()), oldState)
                    panic(r) // Re-panic after clean terminal recovery
                }
                _ = term.Restore(int(os.Stdin.Fd()), oldState)
            }()
               │
               ▼
            Read single bytes in background loop:
              'r' / 'R' ──> Trigger manual spec reload
              't' / 'T' ──> Print registered route table to console
              's' / 'S' ──> Reset in-memory state store & PRNG seed
              'c' / 'C' ──> Clear screen (\033[H\033[2J) & re-render banner
              '?' / 'h' ──> Toggle keyboard shortcuts help overlay box
              'q' / Ctrl+C ──> Trigger context cancellation
              io.EOF ───────> Exit keyboard worker goroutine cleanly (Zero 100% CPU spinning)
```

### Interactive Help Overlay (`?` / `h`)
When developer presses `?` or `h` in active interactive raw TTY mode, Mock:ctl displays a clean Lipgloss-styled help card:
```text
┌──────────────── Keyboard Shortcuts ────────────────┐
│  r / R  - Hot-reload OpenAPI spec from disk        │
│  t / T  - Print registered route table to console  │
│  s / S  - Reset in-memory state & PRNG seed        │
│  d / D  - Dump in-memory state snapshot to JSON    │
│  v / V  - Toggle verbose request/response logs     │
│  c / C  - Clear log screen and re-render banner    │
│  ? / h  - Show this help cheat-sheet               │
│  q / ^C - Gracefully stop mock server              │
└────────────────────────────────────────────────────┘
```

---

## 🔒 12. Security Compliance & Defensive Guards

| Rule | Requirement | Defensive Implementation in IMP-009 |
|---|---|---|
| **Gosec G304 (CWE-22)** | Prevent Path Traversal | `filepath.Clean` and `filepath.EvalSymlinks` on all paths before reading. |
| **Gosec G104 (CWE-703)** | Handle All Errors | All `http.ResponseWriter.Write`, listener closes, and channels are checked. |
| **Gosec G301/G302** | Secure Permissions | No temporary files written with loose permissions. |
| **PKS-028 (ANSI Safety)** | Prevent Terminal Injection | All live access logs (Method, Path, User-Agent) pass through `shared.SanitizeANSI`. |
| **PKS-028 (NO_COLOR)** | Accessibility Compliance | Lipgloss automatically checks `NO_COLOR` environment variable to strip escape codes. |
| **DoS Protection** | Memory Exhaustion Guard | `http.MaxBytesReader` restricts request body parsing to `opts.MaxBodyBytes` (default: 10MB). |
| **Terminal Safety** | Prevent Shell Glitches | `defer term.Restore()` guaranteed on normal exit & panic unwind; 2KB verbose body truncation. |
| **Concurrency Guard** | Prevent Race Conditions | Direct listener reuse avoids TOCTOU race conditions; `sync.RWMutex` across state collections. |
| **Circular Ref Guard** | Prevent Stack Overflow | Visited map avoids infinite recursion in schema dependency trees. |
| **Stdin EOF Guard** | Prevent CPU Lockup | Background / EOF stdin detection halts keyboard worker without spinning. |
| **XST Security** | Cross-Site Tracing Guard | Explicitly reject `TRACE` and `CONNECT` methods with 405 Method Not Allowed. |
| **Strict Auth Guard** | Security Scheme Enforcement | In `--strict` mode, endpoints with `security:` require valid Bearer or API Key credentials. |
| **Strict MIME Guard** | Content-Type Validation | In `--strict` mode, unmatched payload types return 415 Unsupported Media Type. |
| **Anti-Cache Guard** | Prevent Stale State | Injects `Cache-Control: no-cache, no-store, must-revalidate` on all mock responses. |
| **Format Safety** | Strict Input Constraints | In `--strict` mode, parameters must conform to declared formats (email, uuid, date-time). |
| **Credential Guard** | Leak Prevention | Automatically strips `writeOnly: true` fields (passwords, secrets) from all mock responses. |
| **Credential Masking (CWE-532)** | Sensitive Header Redaction | Mask `Authorization`, `Cookie`, `X-Api-Key` headers in `--verbose` and JSON logs. |
| **Leak Guard (Context)** | Socket / Resource Exhaustion | `select` on `r.Context().Done()` during chaos delay terminates goroutines if client disconnects. |
| **Content Negotiation** | RFC 9110 Media Type Matching | In `--strict` mode, reject unmatched `Accept` headers with `406 Not Acceptable`. |
| **Payload Decompression** | Transparent Body Decoding | Auto-decompresses `gzip` and `deflate` request bodies before validation and ingestion. |
| **Windows Path Safety** | Uniform URI Normalization | `filepath.ToSlash` ensures cross-platform relative `$ref` resolution without backslash errors. |
| **Recursion Guard (Gen)** | Prevent Stack Overflow | Depth limit of 3 terminates recursive/self-referential models with `null`/`[]`. |
| **JSON Array Safety** | Prevent Frontend TypeError | Empty collections strictly serialize as non-nil `[]` rather than JSON `null`. |
| **Dynamic Validation Code** | RFC 9110 Compliance | Returns `400 Bad Request` when spec declares only `400` on validation errors, else `422 Unprocessable Entity` (`400` on malformed JSON or missing body). |
| **Default Field Guard** | Schema Default Continuity | Injects schema `default:` values into state mutations when omitted by client. |
| **PNA Guard** | W3C Private Network Access | Reflects `Access-Control-Allow-Private-Network` to support cloud preview clients. |
| **Discriminator Guard** | Polymorphic Strict Validation | Validates incoming payloads against specific variant mapped by `discriminator`. |
| **Snapshot Safety** | Payload Ingestion Limit | `POST /__mockctl/state` enforces `MaxBodyBytes` to prevent memory exhaustion attacks. |
| **Enum Guard** | Schema Constraint Enforcement | In `--strict` mode, rejects values outside `enum`; fake generator selects exclusively from `enum`. |
| **Required Body Guard** | Mandatory Payload Check | Rejects empty payloads with `400 Bad Request` when `requestBody.required: true`. |
| **URL Parameter Guard** | RFC 3986 Path Decoding | Decodes URL-encoded path params via `url.PathUnescape` before key lookups and regex checks. |
| **Auth Override Guard** | Anonymous Exemption | Operation-level `security: []` overrides global security, permitting public endpoints in `--strict` mode. |
| **Cascading Deletion Safety** | Relational Consistency | Deleting parent entity cascades removal to dependent child records to prevent orphaned state. |
| **Graceful Drain Guard** | In-Flight Request Protection | 5-second shutdown context timeout cleanly drains active connections before socket closure. |
| **CORS Header Echo Guard** | Credentialed Header Exposure | Reflects incoming `Access-Control-Request-Headers` when `CORSCredentials=true` instead of `*`. |
| **Base Path Guard** | URL Path Consistency | Normalizes custom `--base-path` with leading slash and trimmed trailing slash. |
| **AdditionalProperties Guard**| Undeclared Field Rejection | In `--strict` mode, rejects undeclared properties when `additionalProperties: false`. |
| **OAuth2/OIDC Scheme Guard** | Enterprise Auth Validation | In `--strict` mode, validates RFC 6750 Bearer credentials for `oauth2` and `openIdConnect`. |
| **Retry-After Header Guard** | Resilience Interceptor Support | Injects RFC 7231 `Retry-After: 1` on simulated `429` and `503` responses for client retry engines. |
| **SIGHUP Signal Guard** | Daemon Hot-Reload | Traps POSIX `syscall.SIGHUP` for zero-downtime reload in headless container environments. |
| **Multi-Reader Body Buffer Guard**| Stream Rewind Safety | Buffers read bytes & re-wraps `r.Body` with `io.NopCloser` to avoid `io.EOF` exhaustion. |
| **Basic Auth Guard** | RFC 7617 HTTP Basic Auth | In `--strict` mode, validates Basic Auth format and sets `WWW-Authenticate: Basic` header on failure. |
| **Duplicate PK Guard** | RFC 9110 Conflict Safety | Rejects `POST` with existing primary key ID with `409 Conflict` to prevent duplicate state corruption. |
| **MIME Parameter Guard** | RFC 2045 Media Type Normalization | `mime.ParseMediaType` strips charset parameters preventing false 415 rejections. |
| **Example Precedence Guard** | Deterministic Mock Selection | Follows strict 4-tier resolution hierarchy: Prefer override > named examples map > singular example > fake generator. |
| **Socket Hijack Guard** | Authentic Network Disconnect | Uses `http.Hijacker` on error code 0 to sever raw TCP socket simulating real `ECONNRESET`. |
| **Selective Reset Guard** | Scoped Test Fixture Reset | `POST /__mockctl/reset?collection=name` resets targeted table while preserving active session state. |
| **Windows Signal Build Tag Guard** | Cross-Platform Build Safety | Decouples POSIX signals with `//go:build !windows` preventing compiler failures on Windows. |
| **Optimistic Concurrency Guard** | RFC 9110 Precondition Safety | Validates `If-Match: "<etag>"` on mutations; returns 412 Precondition Failed on mismatch. |
| **Vary Header Caching Guard** | RFC 9110 Cache Isolation | Injects `Vary: Origin, Accept-Encoding` to prevent cross-origin and proxy cache poisoning. |
| **Path Param Type Guard** | Strict Parameter Validation | In `--strict` mode, validates path parameter schema types (e.g. integer), returning 400 on error. |
| **Comparison Filter Guard** | Stateful Range Queries | Evaluates `_gt`, `_gte`, `_lt`, `_lte`, `_ne` operators on numbers and RFC 3339 timestamps. |
| **JSON Syntax Offset Guard** | Developer Experience (DX) | Formats `*json.SyntaxError` with character offset into structured 400 Bad Request. |
| **Collection Summary Guard** | Low-Overhead CI Assertions | Exposes `GET /__mockctl/collections` returning lightweight collection metadata and counts. |
| **Job Control SIGTTIN Guard**| Background Execution Safety | Bypasses TTY raw mode if process is in background (`tcgetpgrp != getpgrp`) to avoid suspension. |
| **Default Parameter Guard** | OpenAPI Schema Continuity | Injects schema `default:` values into omitted query parameters and request headers. |
| **Collection Envelope Guard**| Response Schema Fidelity | Wraps collection records in object envelope (`{ data: [...], total: N }`) if declared in 200 schema. |
| **Idempotency Replay Guard** | Fintech / Payments Reliability | Replays cached response with `X-Mockctl-Idempotent-Replay: true` on matching idempotency keys. |
| **Deep WriteOnly Guard** | Recursive Data Leak Prevention | Traverses nested objects and array elements to strip `writeOnly: true` secrets from responses. |
| **RFC 7807 Problem Details** | Standardized Error Reporting | Formats error responses as RFC 7807 Problem Details when `application/problem+json` is requested. |
| **Desktop Null Origin Guard**| Electron / Tauri Compatibility | Sets `Access-Control-Allow-Origin: null` for local file and desktop webview requests with credentials. |
| **Chunked Stream DoS Guard** | Memory Exhaustion Prevention | Enforces `MaxBodyBytes` on chunked streams without Content-Length, rejecting with 413. |
| **JSON Patch (RFC 6902) Guard**| Atomic Patch Operations | Sequentially executes `add`, `replace`, and `remove` operations for `application/json-patch+json`. |
| **Object Bounds Guard** | Strict Schema Validation | Validates `minProperties` and `maxProperties` boundaries on object request payloads. |
| **Decompression Bomb Guard (CWE-409)** | Zip Bomb Memory Exhaustion | Enforces `MaxBodyBytes` via `http.MaxBytesReader` / `io.LimitReader` on decompressed gzip/deflate stream. |
| **Const Keyword Guard** | OpenAPI 3.1 Schema Enforcement | In `--strict` mode, validates payload equality against `const`; fake generator synthesizes exact `const` value. |
| **Range Partial Content Guard** | RFC 9110 Media Streaming | Responds with `206 Partial Content`, `Content-Range`, and sliced bytes for `Range` header requests on binary endpoints. |
| **Bulk Deletion Safety** | Stateful Batch Removal | Safely batch deletes records by ID list (`?ids=1,2,3` or array body) with thread-safe atomic lock. |
| **Multi-Server Priority Guard** | Target Server Resolution | Auto-prioritizes localhost server entries or selects via `--server-index` flag. |
| **.env Precedence Guard** | 12-Factor Configuration Hierarchy | Strictly enforces CLI Flags > Shell Env > Local .env > Defaults without leaking or overwriting shell env. |
| **Set Membership Guard** | Stateful Collection Filtering | Evaluates `_in` and `[in]` operators for set membership queries against in-memory records. |
| **Multipart File Part Guard** | Strict Binary Upload Validation | In `--strict` mode, verifies multipart file parts for properties declaring `format: binary`. |
| **Per-Request Delay Guard** | Selective Chaos Testing | Overrides `opts.DelayMs` via `Prefer: wait=N` or `?__delay=N` without affecting global traffic. |
| **PUT Create-or-Replace Guard** | RFC 9110 Idempotent Insertion | Creates non-existent records with 201 Created and replaces existing entities with 200 OK. |
| **HTTP Date Caching Guard** | RFC 9110 Conditional Revalidation | Evaluates `If-Modified-Since` (304) and `If-Unmodified-Since` (412) against entity timestamps. |
| **Nested Path Query Guard** | Deep Document Traversal | Evaluates dot-notation (`profile.role`) and bracket paths against nested in-memory JSON objects. |
| **Sparse Fieldset Guard** | Bandwidth & Payload Optimization | Projects only requested properties (`?fields=` or `?_select=`) in mock JSON responses. |
| **Array Boundary & Unique Guard** | OpenAPI Schema Consistency | Validates `minItems`, `maxItems`, `uniqueItems` on input and generates conformant array mocks. |
| **Sub-Resource Parent Scope Guard** | Multi-Tenant Isolation | Verifies child foreign key matches parent ID; rejects mismatched items with 404 Not Found. |
| **Parameter Deprecation Guard** | RFC 8594 Early Sunset Notice | Emits `Deprecation: @true` and warning log badges when clients send deprecated query/header params. |
| **HTTP/2 Cleartext (h2c) Guard** | RFC 9113 Protocol Multiplexing | Wraps router with `h2c.NewHandler` to serve cleartext HTTP/2 and HTTP/1.1 on the same port. |
| **Cursor Pagination Guard** | Infinite Scroll Query Support | Evaluates `?after=` and `?cursor=`, slicing records and returning `X-Next-Cursor` metadata. |
| **Bulk PATCH Update Guard** | Stateful Batch Mutation | Applies atomic partial updates across records from a JSON array body in a single lock acquisition. |
| **Deterministic PK Seed Guard** | Test Reproducibility | Derives auto-generated primary keys (UUIDs and numeric IDs) from `opts.Seed`. |
| **DependentRequired Guard** | OpenAPI 3.1 Conditional Schema | In `--strict` mode, enforces dependent property presence when parent property is supplied. |
| **AllowEmptyValue Flag Guard** | Query Parameter Semantics | Respects `allowEmptyValue: true`, permitting valueless flags without false 400 validation failures. |
| **MIME Sniffing (nosniff) Guard** | OWASP Content Security | Injects `X-Content-Type-Options: nosniff` across all responses to prevent browser MIME sniffing. |
| **ContentMedia/Encoding Guard** | String Encoding Validation | Validates and synthesizes Base64 and embedded JSON strings for `contentEncoding` / `contentMediaType`. |
| **State Store Deep Clone Guard** | Data Race & Pointer Isolation | Deep-clones records on all read and write boundaries preventing concurrent map race panics. |
| **State File Preload & Save Guard** | Automated Fixture Persistence | Preloads initial database from `--state-file` and auto-saves snapshot on clean shutdown. |
| **SIGUSR1 Snapshot Guard** | Headless Post-Mortem Debugging | Traps POSIX `SIGUSR1` to dump an instant JSON snapshot to disk without stopping server. |
| **Multi-Param Segment Guard** | RFC 6570 Composite URI Templates | Decomposes multi-parameter path segments (`/files/{name}.{ext}`) using compiled named regex. |
| **Non-PK Uniqueness Guard** | Unique Field Integrity | Enforces `x-unique: true` on non-PK fields, returning `409 Conflict` on duplicate value submissions. |
| **PrefixItems Tuple Guard** | OpenAPI 3.1 Tuple Validation | Validates positional element schemas in arrays declaring `prefixItems` in `--strict` mode. |
| **OneOf Ambiguity Guard** | Strict Polymorphic Discrimination | Verifies payload matches exactly one variant in non-discriminator `oneOf` unions, rejecting matches != 1. |
| **CWE-200 Server Header Guard** | Information Leakage Defense | Sets sanitized `Server: Mockctl` header and suppresses host paths, Go versions, and OS architectures. |
| **RFC 9264 RateLimit Guard** | Simulated Rate Limiting Compliance | Injects standard `RateLimit-Limit`, `RateLimit-Remaining: 0`, and `RateLimit-Reset: 1` headers on 429 chaos responses. |
| **Per-Request Header Override Guard** | Dynamic Response Customization | Parses `Prefer: header="Key: Val"` and `?__header=Key:Val` and dynamically injects headers into mock responses. |
| **OpenAPI 3.1 If/Then/Else Guard** | Conditional Schema Validation | In `--strict` mode, evaluates JSON Schema `if` conditional branches and enforces `then` or `else` sub-schemas. |
| **Matrix/Label Path Param Guard** | RFC 6570 URI Template Matching | Decomposes semicolon-prefixed matrix parameters (`;id=123`) and dot-prefixed label parameters (`.123`) into route context. |
| **Slice Bounds Clamping Guard** | Out-of-Range Pagination Defense | Defensively clamps memory slice ranges (`offset >= len`) preventing runtime slice bounds out of range panics on high page queries. |
| **Relational Restrict Guard** | Referential Integrity Preservation | Returns RFC 9110 `409 Conflict` on parent deletions when dependent child records exist and `onDelete: restrict` is configured. |
| **Request Journal Buffer Guard** | E2E Automated Test Verification | Records incoming HTTP requests in a circular FIFO buffer, accessible via `GET /__mockctl/requests` and clearable via `DELETE`. |
| **Operation Diagnostics Guard** | Structured Tracing & Observability | Dynamically enriches live console logs and structured JSON access logs with OpenAPI `operationId` and `summary`. |
| **SSE Stream Connection Guard** | Real-Time Stream Resource Leak Defense | Listens on `r.Context().Done()` during `text/event-stream` chunk writes to terminate goroutines if client closes stream. |
| **Unevaluated Schema Guard** | OpenAPI 3.1 Strict Composition Defense | In `--strict` mode, tracks evaluated properties across `allOf`/`oneOf`/`anyOf` and rejects un-evaluated keys with 422. |
| **PatternProperties Guard** | Dynamic Dictionary Schema Integrity | Validates regex-patterned dictionary keys in `--strict` mode and synthesizes valid matching keys in mock generation. |
| **Request Interpolation Guard** | Dynamic Echo & Cross-Site Injection Defense | Sanitizes and merges client-submitted request fields into matching response schema properties without leaking unescaped scripts. |
| **Asynchronous Webhook Guard** | Callback Loop & SSRF Defense | Restricts asynchronous OpenAPI callback dispatch to a strict 5-second HTTP timeout and validates URI format. |
| **Soft-Delete Query Guard** | State Store Document Isolation | Safely evaluates `_null`, `_not_null`, and `_exists` filters against in-memory state without nil pointer dereference panics. |
| **Multi-Word Search Guard** | Tokenized Search Performance Guard | Limits tokenization to max 10 whitespace words per query to prevent regex/string search denial-of-service on large collections. |
| **Reverse-Proxy Fallback Guard** | Upstream Error Isolation & Host Rewrite | Strips hop-by-hop headers and safely rewrites `Host` header when proxying unmatched routes via `httputil.NewSingleHostReverseProxy`. |
| **Docs Portal XSS Guard** | Embedded Documentation UI Security | Serves OpenAPI docs HTML with strict CSP headers, preventing inline script injection from user specs. |
| **Composite Sort Guard** | Multi-Tier Slicing Stability | Enforces stable tie-breaking and max 5 sorting columns to prevent sort comparator CPU loops. |
| **Pipe/Space Param Guard** | Parameter Delimiter Safety | Validates and limits pipe/space-delimited array splits to max 1,000 elements to prevent memory exhaustion. |
| **Static Directory Traversal Guard** | CWE-22 Path Traversal Defense | Enforces `filepath.Clean` and verifies resolved path stays within root `opts.StaticDir` boundary. |
| **Set-Null Deletion Guard** | Referential Integrity Safety | Safely clears foreign keys on child records without orphaned references or concurrent map lock conflicts. |
| **Slow-Drip Flusher Guard** | Throttling Socket Disconnect Defense | Checks `r.Context().Done()` during slow-drip pauses to terminate streaming if client disconnects early. |
| **Cookie Injection Guard** | RFC 6265 Cookie Header Sanitization | Validates cookie name/value characters against CRLF injection (`\r\n`) before setting `Set-Cookie`. |
| **PropertyNames Strict Guard** | Dictionary Key Validation Integrity | In `--strict` mode, validates JSON keys against `propertyNames` schema constraints, rejecting invalid keys with 422. |
| **Session Partitioning Guard** | Multi-Tenant Data Leak Defense | Restricts state store lookups strictly to active session ID, preventing cross-test data leaks in CI. |
| **Trace Header Injection Guard** | Header CRLF Injection Defense | Sanitizes incoming `traceparent` and correlation headers before propagating into response headers. |
| **HAR Export Memory Guard** | Request Journal DoS Protection | Restricts HAR export generation to max 1,000 recorded interactions, streaming JSON safely to prevent OOM. |
| **Multi-Type Union Guard** | OpenAPI 3.1 Type Safety | Validates payload types against declared multi-type arrays in `--strict` mode, rejecting invalid types with 422. |
| **Not Constraint Guard** | Inverted Schema Assertion Defense | Rejects payloads matching forbidden `not:` schemas with 422 Unprocessable Entity in `--strict` mode. |
| **Sunset Header Format Guard** | RFC 8594 Date Format Compliance | Formats `Sunset` timestamp strictly into RFC 1123 HTTP-date notation, preventing malformed date headers. |
| **Callback Event Selector Guard** | Webhook Parameter Validation | Validates requested callback event name against declared OpenAPI `callbacks:` map, rejecting unknown events. |
| **Example Diagnostic Guard** | Example Misconfiguration Defense | Rejects unmapped example names with 400 Bad Request in `--strict` mode and emits `X-Mockctl-Warning` in standard mode. |
| **Negative Projection Guard** | Property Omission Security | Enforces validation on negative projection keys, preventing metadata corruption when omitting fields. |
| **Template Macro Injection Guard** | Dynamic Expression Injection Defense | Restricts template macros to predefined safe tokens (`{{$uuid}}`, `{{$isoTimestamp}}`, etc.) and escaped request paths without code execution. |
| **Throttling Preset Guard** | Network Latency Bounds Defense | Restricts `--throttle` inputs to recognized presets (`slow-3g`, `fast-3g`, `lte`, `offline`), rejecting unknown profiles. |
| **Contains Array Bound Guard** | OpenAPI 3.1 Array Schema Integrity | In `--strict` mode, validates matching array elements against `contains`, `minContains`, and `maxContains` bounds. |
| **DeepObject Recursion Guard** | RFC 6570 Parser Safety | Limits `deepObject` parameter parsing recursion to max depth 5 and max 100 leaf keys, defending against hash collision DoS. |
| **Idempotency Cache TTL & Eviction Guard** | Circular Memory DoS Defense | Enforces 1-hour sliding TTL and 10,000 max capacity ring buffer to prevent memory leakage during high-volume CI runs. |
| **Deprecated Property Warning Guard** | Migration Safety & Schema Integrity | Inspects request payloads against schema property deprecation flags and non-destructively injects `X-Mockctl-Deprecated-Properties` warning headers. |
| **Seed Fixture Immutability Guard** | Pristine Fixture Corruption Defense | Treats `--seed-file` as read-only fixture, disallowing disk writes and re-seeding strictly from in-memory baseline clones. |
| **Dynamic Body Override Guard** | Payload Injection Sanitization | Sanitizes raw injected JSON bodies (`Prefer: body=` / `?__body=`) to prevent memory exhaustion and malformed payloads. |
| **ExternalValue Path Traversal Guard** | CWE-22 File Traversal Defense | Enforces `filepath.Clean` and directory containment on `externalValue` URIs and `Prefer: file=` relative paths, preventing escape from workspace. |
| **String Format Strict Guard** | Semantic Data Integrity | In `--strict` mode, validates RFC formats (`email`, `uuid`, `uri`, `ipv4`, `ipv6`, `hostname`, `date-time`, `date`, `time`, `byte`), rejecting malformed values with 422. |
| **CORS Expose Header Aggregation Guard** | Browser Header Exposure Security | Dynamically aggregates all outgoing custom headers into `Access-Control-Expose-Headers` while filtering sensitive internal credentials. |
| **Port File Atomic Write Guard** | Race-Free CI Process Synchronization | Writes allocated TCP port to `--port-file` atomically and safely deletes file upon server shutdown to maintain clean filesystem state. |
| **AllowReserved Query Parameter Guard** | RFC 3986 Parameter Parsing Safety | Preserves unencoded RFC 3986 reserved characters safely without triggering query parser panics or unescaped parameter injection. |
| **Metrics Telemetry Buffer Guard** | Memory Exhaustion Prevention | Pools metrics JSON encoding buffers (`AcquireTelemetryBuffer`) and bounds `/__mockctl/metrics` exposition to avoid GC pressure under load testing. |
| **ExclusiveMinimum Dual-Type Guard** | OpenAPI 3.0 vs 3.1 Type Safety | Handles `exclusiveMinimum`/`exclusiveMaximum` whether defined as boolean (3.0) or number (3.1) without runtime type assertion panics. |
| **DependentSchemas Guard** | OpenAPI 3.1 Conditional Integrity | In `--strict` mode, validates dependent sub-schemas when parent property is present, preventing partial object corruption. |
| **ReadOnly Ingestion Guard** | API Contract Immutability Defense | Rejects request payloads containing `readOnly: true` properties with 422 Unprocessable Entity in `--strict` mode. |
| **Form-Urlencoded Coercion Guard** | Web Form Injection Defense | Safely parses and type-coerces `application/x-www-form-urlencoded` payloads against OpenAPI schema without type panics. |
| **OAuth2 Scope Authorization Guard** | RFC 6750 Access Control Defense | Verifies bearer token scopes against declared security requirements, rejecting unauthorized requests with 403 Forbidden. |
| **Content-Disposition Guard** | RFC 6266 Header Injection Defense | Sanitizes synthesized attachment filenames against CRLF (`\r\n`) and path traversal characters before setting header. |
| **OpenAPI Links HATEOAS Guard** | Runtime Pointer Traversal Defense | Safely resolves `$response.body#/...` JSON pointers against active response payloads without nil pointer panics. |
| **XML Entity Expansion (XXE) Guard** | OWASP XML Security | Disables external DTD resolution and entity expansion when parsing and serializing `application/xml` payloads. |
| **Hot-Reload Delta Diff Guard** | Route Registry Integrity | Atomically computes route differences during hot-swap without dropping active HTTP listener connections. |
| **Redirection Location Guard** | RFC 9110 SSRF & CRLF Defense | Validates `Location` header targets against CRLF injection (`\r\n`) and sanitizes redirect URLs before emission. |
| **ETag Comparison & List Guard** | RFC 9110 Parser & Concurrency Safety | Safely parses comma-separated lists of ETags and enforces weak vs strong comparison semantics without crashing or false matches. |
| **Plural Example Bounds Guard** | OpenAPI 3.1 Array Bound Safety | Safely bounds `schema.examples` index selection (`Prefer: example-index=`) against array length, falling back to index 0 on overflow. |
| **Max-Duration Timer Guard** | CI/CD Runner Resource Protection | Arms non-blocking `time.AfterFunc` timer for `--max-duration`, ensuring deterministic graceful shutdown without orphaned goroutines or hanging processes. |
| **Bulk Upsert Lock Guard** | Stateful Collection Atomic Safety | Wraps multi-entity array upserts in atomic mutex transactions, rejecting arrays missing declared primary keys. |
| **Implicit Discriminator Guard** | Polymorphic Schema Recursion Defense | Limits implicit schema title resolution to depth 10, preventing recursive reference loops when polymorphic models lack explicit mapping. |
| **Query API Key Guard** | Strict Security Audit Safety | Validates presence of query parameter API keys in `--strict` mode without leaking credential tokens into server debug logs. |
| **Keep-Alive Socket Guard** | RFC 9110 Connection Lifecycle Safety | Enforces idle socket timeouts and handles `Connection: close` requests cleanly to prevent socket starvation and leaked TCP file descriptors. |
| **Coverage Tracker Memory Guard** | CI Telemetry Bounded Safety | Restricts `CoverageTracker` metrics map to spec-declared operations, preventing memory inflation from unbounded route probes. |
| **Method Tunneling Security Guard** | HTTP Method Whitelist Defense | Restricts `X-HTTP-Method-Override` and `?_method=` to valid HTTP verbs (`PUT`, `PATCH`, `DELETE`, `GET`), rejecting `TRACE` and `CONNECT` with 405. |
| **Reset-on-Reload Mutex Guard** | Stateful Concurrency Safety | Acquires exclusive write lock on `MemoryStateStore` during `--reset-on-reload` re-seeding, preventing race conditions with in-flight worker requests. |
| **Schema Anchor Recursion Guard** | JSON Schema 2020-12 Fragment Defense | Limits `$anchor` pointer resolution to depth 10, preventing cyclic anchor loops (`$ref: "#loop"`) from causing stack overflow panics. |
| **Response Truncation Hijacker Guard** | Connection Cutoff Resource Safety | Closes hijacked TCP connection sockets cleanly during `Prefer: error=truncate` without leaking file descriptors or goroutines. |
| **Case-Insensitive Collision Guard** | Query Parameter Parsing Integrity | Prefers exact-case matches when parameter names collide case-insensitively, preventing ambiguous binding in strict schemas. |
| **Seed Override Bounds Guard** | PRNG Entropy Isolation | Bounds per-request seed integers and scopes PRNG instantiation strictly to the request context to prevent global state pollution. |
| **Callback Expression SSRF Guard** | Webhook Dispatch Security | Restricts evaluated dynamic callback URLs to valid `http`/`https` schemes and enforces a strict 5s client timeout. |
| **WebSocket Upgrade Guard** | RFC 6455 Fast Rejection | Immediately rejects `Upgrade: websocket` with RFC 9110 426 Upgrade Required, preventing dangling handshakes. |
| **Cookie API Key Injection Guard** | RFC 6265 Header Parsing Safety | Validates cookie name/value characters against CRLF injection before performing strict security scheme lookup. |
| **SSE Event ID Sequence Guard** | WHATWG EventSource Protocol Safety | Sanitizes and clamps `Last-Event-ID` integer parsing to prevent integer overflow and runaway sequence counters. |
| **Verify Endpoint Query Guard** | CI Assertion Injection Defense | Validates `method` and `times` parameters on `/__mockctl/verify`, returning 400 Bad Request on negative counts or malformed verbs. |
| **TLS ClientHello Intercept Guard** | Terminal Protocol Diagnostic | Intercepts byte `0x16` safely without dropping connection handler goroutines or triggering unhandled TLS panics. |
| **Directory Indexing Guard** | CWE-548 Information Disclosure Defense | Disallows automatic directory HTML listing on `--static-dir` endpoints lacking `index.html`, returning 404 Not Found. |
| **Wildcard Media Type Guard** | RFC 9110 Media Type Safety | Safely parses and matches wildcard MIME types (`*/*`, `application/*`) without regex backtracking or unhandled nil media type panics. |
| **ContentSchema Recursive Guard** | Nested Schema Validation Defense | Enforces recursive depth limit (depth <= 5) on decoded JSON payloads validating against `contentSchema` to prevent recursion stack overflow. |
| **CORS Route Method Guard** | Preflight Accuracy Defense | Dynamically inspects Chi route table for requested path, exposing only registered methods in `Access-Control-Allow-Methods`. |
| **Nested PK Ingestion Guard** | Stateful Relation Integrity | Bounds child object traversal depth to 5 levels and generates unique deterministic IDs for omitted child primary keys. |
| **Expect 100-Continue Guard** | RFC 9110 Section 10.1.1 Fast-Fail | Evaluates `Expect: 100-continue` against `opts.MaxBodyBytes`, rejecting oversized payloads with 417 before data transfer begins. |
| **TTY Route Table Dump Guard** | Terminal Output Security | Sanitizes route paths, methods, and summaries through ANSI sanitizers before rendering interactive `t` route table overlay. |
| **Request Journal Pollution Guard** | Request Log Isolation Defense | Automatically excludes internal management calls (`/__mockctl/*`) and `/favicon.ico` from `GET /__mockctl/requests` by default, preserving test assertion hygiene unless `?include_internal=true` is set. |
| **PK Loose Type Coercion Guard** | Stateful Path Parameter Safety | Compares string-extracted path IDs (`"42"`) against both string and numeric primary key types in memory store, preventing false 404 Not Found errors during CRUD simulations. |
| **Schema-Aware PK Generation Guard** | API Contract Type Defense | Inspects OpenAPI primary key property schema (`type: integer` vs `type: string`) during auto-generation, synthesizing sequential integers for numeric PKs and UUIDs for strings to prevent client-side validation failures. |
| **Dynamic Spec Format Guard** | Schema Interoperability Defense | Dynamically converts and serializes the active OpenAPI specification into requested format (JSON vs YAML) via `GET /__mockctl/spec?format=json|yaml` without disk re-reading or cache mutation. |
| **RFC 9112 Request Smuggling Guard** | HTTP Request Smuggling Defense | Rejects requests bearing both `Content-Length` and `Transfer-Encoding: chunked` headers with RFC 9112 400 Bad Request in `--strict` mode, neutralizing desync vulnerabilities. |
| **CORS Max-Age Bounding Guard** | Browser Preflight Cache Safety | Restricts `--cors-max-age` to non-negative integer durations (default 86400s), enabling explicit cache bypass when set to 0 without emitting malformed header values. |
| **Journal Telemetry Guard** | CI/CD Telemetry Integrity | Captures response status, response headers, and execution duration in request journal, enabling status-filtered query assertions. |
| **Vendor Header Override Guard** | Ergonomic Override Defense | Honors `X-Mockctl-Status`, `X-Mockctl-Example`, and `X-Mockctl-Delay` vendor headers with strict boundary clamping. |
| **Corporate Proxy Guard** | Enterprise Network Compliance | Configures `http.ProxyFromEnvironment` on remote loaders, webhook dispatchers, and fallback proxies to respect corporate proxy firewalls. |
| **Discriminator Validation Guard** | Polymorphic Schema Defense | In `--strict` mode, validates presence of discriminator property and rejects unmapped variants with RFC 9110 422 Unprocessable Entity. |
| **Gzip Threshold & Binary Guard** | Compression Performance Defense | Enforces 256-byte minimum compression threshold and bypasses pre-compressed binary media types, preventing payload inflation. |
| **Route Diagnostic Suggestion Guard** | Developer Experience Safety | Computes fuzzy Levenshtein path distance on unmatched routes, rendering "Did you mean?" suggestions and available methods. |
| **Enterprise TLS CA Guard** | Corporate PKI & Proxy Safety | Loads custom CA certificate bundles or enables insecure verification, preventing x509 unknown authority handshake errors. |
| **Unsupported Encoding Guard** | RFC 9110 Decompression Safety | Rejects unsupported request `Content-Encoding` formats with 415 and `Accept-Encoding: gzip, deflate` in `--strict` mode. |
| **Journal Checkpoint Guard** | Non-Destructive E2E Safety | Safely filters request journal records by timestamp (`?since=`) and sequence identifier (`?since_id=`) without buffer mutation. |
| **Discriminator Pointer Guard** | Polymorphic Interoperability | Sanitizes canonical JSON Pointer prefixes (`#/components/schemas/`) from discriminator mappings, normalizing component lookups. |
| **Header Schema Validation Guard** | Strict Header Boundary Defense | Enforces schema type, format, and enum constraints on declared request headers (`in: header`), rejecting invalid values with 400 Bad Request. |
| **Reset Content Body Guard** | RFC 9110 Protocol Conformance | Strictly suppresses body, `Content-Type`, and `Content-Length` headers on `205 Reset Content` responses. |
| **Header Echoing Macro Guard** | Safe String Interpolation | Sanitizes extracted request header values before macro interpolation, preventing CRLF injection into response bodies. |
| **Webhook Delay Guard** | Asynchronous Timing Safety | Bounds webhook delay timers to max 60s and aborts pending dispatches during server shutdown to prevent leaked goroutines. |
| **JSON Patch Test Guard** | RFC 6902 Atomic Precondition | Evaluates `test` patch operations with zero mutations applied on equality mismatch, returning 422 Unprocessable Entity. |
| **Readiness Drain Probe Guard** | Zero-Downtime Container Lifecycle | Transitions `/health` to 503 Service Unavailable during shutdown drain, signaling load balancers to cease traffic routing. |
| **CORP Header Guard** | W3C Cross-Origin Isolation | Injects `Cross-Origin-Resource-Policy: cross-origin` when CORS is active, enabling WebAssembly and Canvas isolation. |
| **Journal Full-Text Search Guard** | Telemetry Search Performance | Limits `?q=` substring searches to 100 characters and bounds memory traversal across circular journal records. |
| **Webhook Manual Trigger Guard** | Out-of-Band Event Injection Defense | Validates webhook existence against OpenAPI 3.1 `webhooks:` map and enforces 5s dispatch timeout with SSRF-safe URL validation. |
| **Response Header Synthesis Guard** | Schema Constraint Fidelity | Synthesizes conformant dynamic values (UUID, date-time, bounded ranges) from response header schemas when static examples are absent. |
| **Verification Algebra Guard** | Relational Assertion Integrity | Enforces strict bounds checking on `min_times`, `max_times`, `times`, and response `status` on `/__mockctl/verify`, rejecting invalid negative limits. |
| **Route Tag Filtering Guard** | Route Reflection Defense | Case-insensitively filters routes by OpenAPI tag and HTTP method, preventing empty allocations or regex compilation vulnerabilities. |
| **Problem XML Serialization Guard** | RFC 7807 Multi-Format Parity | Emits compliant RFC 7807 `<problem xmlns="urn:ietf:rfc:7807">` documents with proper XML character escaping and entity injection defense. |
| **Collection Slice Export Guard** | State Store Boundary Safety | Validates collection existence and deep-clones entities before serializing `GET /__mockctl/state?collection=`, returning 404 for non-existent collections. |
| **Spec Hot-Reload Safety Guard** | Zero-Downtime Router Replacement | Validates newly submitted spec AST before router swap on `POST /__mockctl/reload`, preserving active router and returning 422 on syntax errors. |
| **RFC 7396 Recursive Deep Merge Guard** | Data Integrity Preservation | Recursively traverses nested JSON objects during `PATCH` operations, preserving unmentioned sibling properties while unsetting `null` fields. |
| **Range Item Bounds Guard** | Memory Slice Out-of-Bounds Defense | Clamps `Range: items=start-end` against total collection count, returning RFC 9110 416 Range Not Satisfiable when start offset exceeds bounds. |
| **SSE Stream Frame Bounding Guard** | Streaming Resource Leak Defense | Enforces max frame count limit (`--sse-count` / `Prefer: sse-count=`) and stops stream immediately upon client context cancellation. |
| **Style/Explode Query Deserialization Guard** | RFC 6570 Schema Type Safety | Safely parses `form`, `spaceDelimited`, `pipeDelimited`, and `deepObject` query styles into typed slices/maps without panic or unhandled slice splits. |
| **Cookie Session Injection Guard** | Cross-Tenant Session Safety | Sanitizes and validates `mockctl_session` cookie values against CRLF injection and partitions state store safely across browser test workers. |
| **Binary Base64 Decoding Guard** | Browser Binary Asset Fidelity | Safely validates and decodes Base64 payloads into raw binary bytes for binary MIME types, preventing broken image/PDF rendering. |
| **Implicit Discriminator Resolution Guard** | OpenAPI 3.x Polymorphic Compliance | Implicitly maps discriminator values to `#/components/schemas/{value}` when `mapping` is omitted, eliminating false 422 rejections. |
| **Kubernetes Granular Probe Guard** | Zero-Downtime Container Lifecycle | Separates liveness (`/health/live`) from readiness (`/health/ready`), signaling ingress to cease traffic without triggering container restarts. |
| **Multi-Type Array Schema Guard** | JSON Schema 2020-12 Type Safety | Normalizes and validates union type arrays (`type: ["string", "null"]`) without Go runtime type-assertion panics. |
| **RFC 8288 Link Query Preservation Guard** | Client Navigation Continuity | Clones and preserves all incoming query filters and sort parameters when computing pagination link headers (`rel="next"`). |
| **Multi-Spec Namespace Collision Guard** | Microservice Routing Integrity | Detects base path collisions when mounting directories of specs, prefixing colliding routes with sanitized spec filenames. |
| **Transient Route Override Guard** | Test Scenario Isolation | In-memory route stubs intercept matching requests with strict bounds checking and auto-expire when `times` counter reaches zero. |
| **Vendor Extension Precedence Guard** | Operation Parameter Hierarchy | Strictly evaluates `Prefer:` > `x-mock-*` > CLI flags, avoiding unintentional global configuration overwrites. |
| **TTY Verbose State Mutex Guard** | Race-Free Terminal Logging | Protects dynamic `opts.Verbose` toggle under `sync.RWMutex`, preventing data races with concurrent worker logging goroutines. |
| **UTF-8 Content-Length Framing Guard** | RFC 9110 Octet Framing Defense | Explicitly calculates `Content-Length` from serialized UTF-8 byte slice length, eliminating framing desync on multi-byte international text. |
| **Webhook Subscription Loop Guard** | Event-Driven SSRF & Loop Defense | Validates dynamic subscriber URLs against localhost loopback traps and enforces a strict 5-second asynchronous client timeout. |
| **Static File ETag Traversal Guard** | RFC 7232 Cache & CWE-22 Defense | Emits safe `W/"<size>-<mtime>"` ETags for static files and validates `304 Not Modified` without permitting directory traversal. |
| **Webhook HMAC Cryptographic Guard** | Out-of-Band Auth Fidelity | Automatically computes and injects RFC 2104 HMAC SHA-256 signatures (`X-Hub-Signature-256`, `X-Signature-Timestamp`) for webhook payloads using `--webhook-secret`, preventing signature verification failures in real SDKs. |
| **Multipart Part MIME Whitelist Guard** | File Upload Schema Validation | Validates each individual multipart boundary part's `Content-Type` against OpenAPI `encoding[part].contentType` whitelist in `--strict` mode, rejecting invalid MIME uploads with `415 Unsupported Media Type`. |
| **Metric Cardinality Protection Guard** | Observability Memory Bounding | Normalizes dynamic URL path instances (e.g. `/users/123`) to OpenAPI route templates (`/users/{id}`) in `mockctl_requests_total` metric tags, preventing scraper memory explosion and out-of-memory crashes. |
| **DeepObject Nested Array Guard** | RFC 6570 Matrix Deserialization | Correctly deserializes nested array brackets in deepObject query parameters (`?filter[tags][]=val1&filter[tags][]=val2`) into typed slices rather than string representations. |
| **Linux Case-Insensitive Ref Guard** | Cross-Platform CI/CD Portability | Evaluates directory entries with case-insensitive fallback resolution when `$ref` file casing differs from disk on Linux/Docker filesystems, preventing CI breakage from macOS/Windows git commits. |
| **Dynamic Vary Token Merging Guard** | RFC 7234 / RFC 9111 Cache Integrity | Dynamically parses, appends, and deduplicates response `Vary` tokens when adding conditional headers (`Accept-Encoding`, `Origin`, `Accept`), preserving upstream cache headers without malformed duplicates. |
| **Sub-Resource Composite Key Isolation Guard** | Relational Multi-Tenancy Safety | Maps nested routes (`/users/{userId}/posts`) to composite collection keys (`users/{userId}/posts`), ensuring strict parent-child tenant data isolation and auto-injecting parent foreign keys on child mutations. |
| **Accept Header Quality Weight Guard** | RFC 9110 Content Negotiation | Parses quality factors (`q` weights) in `Accept` headers, sorting matched representations by priority and strictly rejecting forbidden media types (`q=0`) with `406 Not Acceptable`. |
| **Polymorphic Variant Selection Guard** | OpenAPI 3.x Schema Flexibility | Evaluates `Prefer: variant=<name>` and `Prefer: oneof-index=N`, synthesizing the exact requested polymorphic `oneOf`/`anyOf` sub-schema variant without modifying spec definitions. |
| **Mutation Schema Default Injection Guard** | ORM Behavioral Fidelity | Automatically inspects request body schemas during stateful `POST`/`PUT` mutations, populating omitted optional properties with declared `default` values to eliminate client-side undefined runtime crashes. |
| **SPA History Fallback Sandbox Guard** | Web Framework Routing Parity | In `--spa` mode, safely rewrites unmatched non-API `GET` requests to `./dist/index.html` with strict path traversal validation, preventing directory disclosure while enabling client-side routing. |
| **TTY Snapshot Dump Mutex Guard** | Race-Free State Export | Acquires read-lock on `MemoryStateStore` when developer presses `d` hotkey, writing snapshot JSON atomically to disk without blocking active HTTP server threads. |
| **Admin API LAN Perimeter Guard** | Network Segregation & PKS-027 (EDL-058) | `adminSecurityMiddleware` denies external admin calls by default (403 even with a valid token); remote access only via `--admin-allow-remote` opt-in + valid `--admin-token` (401 on missing/invalid). Loopback GET open; mutating calls token-required. |
| **Dynamic Chaos Mutex Guard** | Race-Free Resilience Injection | Safely applies runtime chaos parameter updates (`PATCH /__mockctl/chaos`) under `sync.RWMutex`, allowing dynamic fault injection without thread contention or dropped connections. |
| **SSE Connection Semaphore Guard** | Telemetry Stream Resource Bounding | Enforces a hard semaphore limit of 5 concurrent listeners on `GET /__mockctl/events` and drains message channels on client disconnect to prevent socket and memory leaks. |
| **Webhook Exponential Backoff Guard** | Out-of-Band Delivery Resiliency | Retries transient webhook delivery failures up to `--webhook-retries` times with exponential backoff (500ms, 1s, 2s) and records every attempt in request journal. |
| **Server Variable Substitution Guard** | URI Template Precedence Safety | Applies `--server-var` CLI overrides to OpenAPI 3.x `servers[0].url` variable templates with enum constraint validation, preventing illegal URI construction. |
| **CORS Origin Whitelist Guard** | Cross-Origin Security Perimeter | Restricts `Access-Control-Allow-Origin` to explicit `--cors-origins` whitelist, rejecting unauthorized preflight `OPTIONS` requests with RFC 9110 403 Forbidden. |
| **Fallback MIME Registry Guard** | Minimal Container Portability | Pre-populates built-in MIME mappings for `.wasm`, `.mjs`, `.woff2`, `.webp`, `.svg`, ensuring proper browser execution on minimal Alpine/Docker images lacking `/etc/mime.types`. |
| **Process PID Lifecycle Guard** | CI/CD Automation Hygiene | Atomically writes process ID to `--pid-file` on startup and ensures deferred removal on graceful shutdown, preventing orphan processes in CI pipelines. |
| **Custom Environment File Guard** | 12-Factor Configuration Safety | Loads environment variables from explicit `--env-file <path>` before CLI flag evaluation, validating file existence and maintaining strict configuration precedence. |
| **Integer Numeric Range Guard** | Strict Contract Validation | Enforces whole number checks (rejecting fractional floats) and bounds checks for `format: int32` and `format: int64` in `--strict` mode, catching overflow bugs before backend deployment. |
| **Response Header Macro Sanitization Guard** | Dynamic Header Interpolation | Evaluates template macros (`{{$uuid}}`, `{{$request.header.Name}}`) within custom response headers while escaping control characters to prevent header splitting. |
| **Header Control Character Sanitization Guard** | RFC 9112 & CWE-113 Smuggling Defense | Inspects all incoming request header keys and values, rejecting any containing CR (`\r`), LF (`\n`), or NUL (`\0`) with RFC 9110 400 Bad Request. |
| **Route Specificity Shadowing Guard** | Router Determinism & Shadowing Defense | Sorts all routes by static segment count, parameter count, and wildcard depth prior to registration, preventing `/users/{id}` from swallowing `/users/me` across randomized Go map iterations. |
| **ECMA-262 Regex Lookaround Guard** | Regex Dialect Interoperability | Safely processes ECMA-262 lookaround assertions (`(?=...)`) in string `pattern` schemas using compatible engine with graceful diagnostic logging, avoiding Go RE2 panics and 500 errors. |
| **Query Parameter Schema Default Guard** | Query Evaluation Fidelity | Auto-populates declared OpenAPI query parameter `default` values when omitted in client requests before executing stateful collection filtering, sorting, or pagination slicing. |
| **Boolean Flag-Style Coercion Guard** | Web URL Parameter Usability | Safely coerces valueless boolean query flag parameters (`?active` or `?published`) to boolean `true`, eliminating false-positive `400 Bad Request` validation rejections in `--strict` mode. |
| **Response Header Canonicalization Guard** | RFC 9110 Header Integrity | Normalizes custom and spec response headers via `http.CanonicalHeaderKey`, enforcing strict precedence hierarchy and eliminating conflicting duplicate casing lines on HTTP wire streams. |
| **Large Integer Precision Guard** | 64-bit ID Mantissa Defense | Enforces `json.Decoder.UseNumber()` across all JSON ingestion and state persistence boundaries, preventing IEEE 754 float64 mantissa truncation (> $2^{53}-1$) on Snowflake IDs and database BIGINTs. |
| **MultipleOf Float Epsilon Guard** | Floating-Point Arithmetic Defense | Employs decimal scaling and an epsilon threshold (`1e-9`) for numeric `multipleOf` checks, preventing false-positive `422` validation rejections caused by Go binary float modulo inaccuracy. |
| **HTTP Parameter Pollution Guard** | Query Injection Defense (CWE-235) | In `--strict` mode, validates that scalar schema properties do not receive duplicate query parameter keys, rejecting parameter pollution attempts with RFC 9110 400 Bad Request. |
| **Reverse Proxy Forwarded Header Guard** | Cloud Ingress URL Resolution | Translates `Forwarded`, `X-Forwarded-Proto`, and `X-Forwarded-Host` headers when constructing absolute `Location:`, pagination `Link:`, and OpenAPI documentation URLs behind proxies. |
| **Extended String Format Guard** | OpenAPI 3.1 Semantic Validation | Extends strict format validation to support RFC 3986 relative URIs (`uri-reference`), ISO 8601 durations (`duration`), and RFC 3987 internationalized resource identifiers (`iri`). |
| **Compound Multi-Field Sort Guard** | Relational In-Memory Fidelity | Evaluates comma-separated sort directives (`?sort=field1:asc,field2:desc`), sorting primarily by first field and executing secondary tie-breaking comparisons matching SQL ORDER BY behaviors. |
| **Deterministic Collection Shuffle Guard** | Frontend Pagination Testing DX | Applies a seed-backed Fisher-Yates shuffle to collection slices when `Prefer: shuffle` is received, enabling order-resilient UI testing while preserving 100% deterministic reproducibility. |
| **URI Length Bounding Guard** | RFC 9110 & CWE-400 Defense | Fast-fails incoming requests with URIs exceeding 8192 bytes with RFC 9110 414 URI Too Long before route parsing or memory buffering. |
| **Unix Domain Socket Guard** | Local IPC Permission Safety | Binds Unix domain sockets with restrictive `0660` permissions and guarantees atomic unlinking on shutdown, preventing socket file littering. |
| **Deep Dotted Macro Path Guard** | Dynamic Response Injection Fidelity | Resolves nested dotted paths (`user.profile.name`) and array indices (`items[0].id`) across JSON request bodies, preventing empty string macro injection. |
| **Media Range Specificity Guard** | RFC 9110 Content Negotiation | Breaks quality factor ties according to media range specificity hierarchy (`type/subtype` > `type/*` > `*/*`), ensuring the most specific client representation wins. |
| **Schema Primary Key Extension Guard** | Contract Indexing Accuracy | Honors explicit `x-primary-key` and `x-pk` extensions on schemas to index entities by business identifiers (`sku`, `code`) rather than generic path parameter names. |
| **Property Default Precedence Guard** | Mock Response Fidelity | Prioritizes schema property-level `default:` attributes before generating random fake values in Tier 8 fallback, aligning generated mocks with API design intent. |
| **Singular Query Array Auto-Wrap Guard** | Client Serialization Usability | Automatically wraps single scalar query values into typed single-element slices when schema defines `type: array`, eliminating false `422/400` validation failures. |
| **Clock Skew Future Date Caching Guard** | RFC 9110 Cache Desync Defense | Ignores `If-Modified-Since` headers bearing timestamps in the future (> 1s clock skew) compared to server clock, serving unconditional `200 OK` full responses to prevent cache poisoning. |
| **Response Header Schema Guard** | Spec Response Header Synthesis | Generates realistic mock values conforming to declared `responses[status].headers` schemas, bounds, and enums, registering them into CORS `Access-Control-Expose-Headers`. |
| **Bulk Query Filter Deletion Guard** | Criteria-Based Resource Purging | Applies collection filter criteria to `DELETE /resource?param=val`, atomically removing matching records under write lock, cascading foreign key deletions, and returning deletion counts. |
| **Reverse-Regex Mock Generation Guard** | Client Validation Interoperability | Generates realistic strings strictly conforming to regular expressions declared in OpenAPI string `pattern` schemas, guaranteeing synthetic mock responses pass client-side schema validators. |
| **Collection Memory Bound Guard** | CWE-400 Memory Exhaustion Defense | Enforces `--max-collection-records` per collection in stateful mode, returning RFC 9110 `507 Insufficient Storage` when limit is exceeded to prevent OOM panics. |
| **Relational Query Embedding Guard** | Relational In-Memory Join Safety | Resolves relational foreign keys safely during `?_embed=` and `?_expand=` queries with depth-1 bounding to prevent circular reference loops. |
| **Schema Faker Extension Guard** | Vendor Extension Sanitization | Validates `x-faker` and `x-fake` directives against an approved whitelist of generator namespaces, safely falling back to schema type generation on unknown tokens. |
| **Unsupported Verb 501 Guard** | RFC 9110 Method Recognition Defense | Rejects globally unrecognized HTTP verbs (WebDAV, custom methods) with RFC 9110 501 Not Implemented, strictly preserving 405 Method Not Allowed semantics. |
| **Server-Timing Header Guard** | W3C Timing Metric Sanitization | Formats and bounds `Server-Timing` metric identifiers and durations, preventing header splitting and registering tokens in `Access-Control-Expose-Headers`. |
| **Preloaded Fixture Validation Guard** | Startup Contract Drift Defense | In `--strict` mode or with `--validate-fixtures`, validates preloaded state fixtures against OpenAPI schemas on boot, failing fast with Exit Code 1 on corrupted data. |
| **Lenient Base Path Routing Guard** | Multi-Client Ingress Disambiguation | Resolves conflicting client `baseURL` configurations by mounting routes concurrently at spec base path prefix and clean root path without route collision. |
| **Soft-Delete Lifecycle Guard** | Stateful Audit Trail Preservation | Preserves soft-deleted entities under `deletedAt` timestamps, isolating active records and preventing accidental data loss in test suites. |
| **Locale Negotiation Guard** | Internationalization Type Safety | Validates requested `Accept-Language` tags against supported locale generators, falling back safely to base languages without runtime panics. |
| **Multipart JSON Deserialization Guard** | Nested Payload Schema Integrity | Deserializes JSON-encoded multipart form parts into structured Go maps before validation, preventing false 422 type errors. |
| **Trusted Proxy Anti-Spoofing Guard** | IP Authentication Defense (CWE-290) | Validates socket `RemoteAddr` against trusted CIDR whitelist before honoring forwarded headers, preventing localhost authentication bypass. |
| **Relational FK OnUpdate Guard** | Relational Mutation Consistency | Enforces `onUpdate` cascade, restrict, and set-null rules on primary key mutations, preventing orphaned foreign key references. |
| **304 Representation Header Cleansing Guard** | RFC 9110 HTTP Parser Safety | Strips `Content-Type` and `Content-Length` from `304 Not Modified` responses, preventing client HTTP socket hanging and premature EOF crashes. |
| **Return Preference Guard** | RFC 7240 Preference-Applied Compliance | Enforces `return=minimal` (suppressing body) and `return=representation` on mutating requests, echoing `Preference-Applied: return=...`. |
| **JSON Patch Copy/Move Guard** | RFC 6902 Atomic Pointer Safety | Implements atomic `copy` and `move` operations, verifying source pointer presence and rolling back entire patch on pointer failure. |
| **Relative Time Macro Math Guard** | Temporal Expression Bounding | Parses relative time offset expressions (`+30d`, `-1h`), bounding duration spans to 100 years to prevent numeric overflow. |
| **Fixture Macro Ingestion Guard** | Boot-Time Template Safety | Recursively pre-processes template macros in preloaded fixture files with depth and cycle guards prior to state ingestion. |
| **Operation ID Override Guard** | Spec Refactoring Decoupling | Resolves `operation_id` to declared HTTP method and path in transient route stubs, rejecting undeclared operation IDs with 404. |
| **Enum VarNames Coercion Guard** | Schema Extension Type Safety | Coerces symbolic enum names from `x-enum-varnames` to declared primitive codes in `--strict` mode, rejecting unmapped values with 422. |
| **Atomic Numeric Mutation Guard** | Concurrency State Synchronization | Applies `$inc` and `$dec` counter modifications under mutex write lock, preventing lost updates in parallel test suites. |
| **Security Headers Profile Guard** | OWASP Top 10 Header Hardening | Enforces standard production security headers (`X-Frame-Options`, `HSTS`, `Referrer-Policy`) to pass automated security audits. |
| **MIME Example Scoping Guard** | Content Negotiation Isolation | Scopes example lookups strictly to the active media type content block, eliminating cross-MIME representation corruption. |
| **Compressed Fixture Stream Guard** | Resource Footprint Optimization | Validates gzip magic bytes (`0x1F, 0x8B`) on `.json.gz` state files and streams decompression safely within memory bounds. |
| **Clear-Site-Data Injection Guard** | W3C Client Purge Compliance | Sanitizes and validates directive tokens (`cache`, `cookies`, `storage`, `executionContexts`) before setting `Clear-Site-Data`. |
| **Reserved Character Strict Guard** | RFC 3986 URI Encoding Enforcement | Rejects unencoded RFC 3986 reserved characters in query parameters with `allowReserved: false` in `--strict` mode. |
| **Multipart Byte-Range Guard** | RFC 9110 Streaming Conformance | Formats multiple disjoint byte ranges into `206 Partial Content` with `multipart/byteranges; boundary=...` and individual `Content-Range` parts. |
| **Inbound Webhook Verification Guard** | Event-Driven Schema & HMAC Safety | Validates inbound webhook payloads against OpenAPI 3.1 `webhooks:` requestBody schemas and verifies `X-Hub-Signature-256` HMAC signatures before logging to journal. |
| **Multipart ReadOnly/WriteOnly Guard** | Form Payload Schema Integrity | Rejects `readOnly: true` schema properties in `multipart/form-data` uploads with RFC 9110 422 Unprocessable Entity in `--strict` mode. |
| **Template Macro Math Expression Guard** | Safe Numerical Calculation Injection | Safely parses and calculates math operations (`add`, `sub`, `mul`, `div`, `round`) in template macros, enforcing numeric safety and preventing division-by-zero panics. |
| **Search Relevance Scoring Guard** | In-Memory Full-Text Query Ranking | Calculates term frequency and field-weighted relevance scores for stateful `?q=` queries, sorting matching records by `_score` descending. |
| **Zero-Downtime Socket Handoff Guard** | High-Availability POSIX Upgrades | Traps `SIGUSR2`, passes active listener file descriptors to a spawned child process, and drains parent connections cleanly without dropping client TCP traffic. |
| **If-Range Validator Guard** | RFC 9110 Download Resume Safety | Evaluates `If-Range: <etag> | <HTTP-date>`: serves `206 Partial Content` on validator match, falls back to `200 OK` full body on mismatch to prevent file corruption. |
| **SSE Comment Heartbeat Guard** | Cloud Ingress Idle Timeout Defense | Emits periodic W3C comment frames (`: ping\n\n`) on idle SSE streams, preventing reverse proxy 60-second connection drops without polluting client events. |
| **Safe Method Idempotency Guard** | RFC 9110 Method Safety Enforcement | Enforces read-only semantics on `GET`, `HEAD`, `OPTIONS`, `TRACE`, ignoring or rejecting state mutations to preserve caching idempotency. |
| **Collection Aggregate Metrics Guard** | In-Memory Summary Computation | Computes numerical and count aggregates (`count`, `sum`, `avg`, `min`, `max`) and grouping (`?_groupBy=`) under read lock without data races. |
| **Page Size Limit Clamping Guard** | CWE-400 Unbounded Memory Defense | Clamps client-requested pagination limits to `--max-page-size` (default: 100), injecting warning headers and preventing OOM crashes. |
| **Object Form Deserialization Guard** | RFC 6570 Parameter Serialization | Deserializes non-exploded object query parameters (`style: form, explode: false`) from alternating comma tuples into typed Go maps. |
| **Trailer Header Guard** | RFC 9110 Chunked Trailer Integrity | Validates client `TE: trailers` and flushes calculated checksums and execution metrics via `http.TrailerPrefix` after chunked body completion. |
| **Dynamic Schema Reference Guard** | JSON Schema 2020-12 Dynamic Scope | Resolves `$dynamicRef` against active dynamic scope stack enclosing `$dynamicAnchor`, eliminating false 422 errors on recursive schemas. |
| **OAuth2 Mock Token Issuer Guard** | RFC 6749 Authentication Sandbox | Mounts self-contained token endpoint (`POST /__mockctl/oauth/token`), issuing valid Bearer tokens and caching them for `--strict` validation. |
| **Conditional Template Macro Guard** | Safe Expression Evaluation | Safely parses and evaluates `{{$if}}` ternary conditionals with comparison operators (`eq`, `ne`, `gt`, `contains`), bounding recursion depth. |
| **Relational Child Filter Guard** | Relational In-Memory Join Safety | Performs sub-query joins for `?_has=<child>` under read lock, filtering parent entities by child record existence without data races. |
| **Early Hints Flush Guard** | RFC 8297 Informational Streaming | Transmits interim `103 Early Hints` with preload `Link` headers before latency delays, maintaining socket continuity for final `200 OK` delivery. |
| **Simple Path Deserialization Guard** | RFC 6570 Path Parameter Serialization | Deserializes default `style: simple` array (`/1,2,3`) and object (`/k,v`) path segments into typed Go structures for schema validation. |
| **SSE Route Broadcast Guard** | Live Real-Time Stream Distribution | Dispatches on-demand SSE data frames to all active client connections on a specific route via thread-safe subscription registry. |
| **Webhook Dead-Letter Queue Guard** | Out-of-Band Failure Recovery | Buffers permanently failed webhook deliveries in inspectable circular DLQ with manual redelivery endpoints (`/__mockctl/webhooks/dlq`). |
| **Atomic Sequence Macro Guard** | Deterministic Incremental Numbering | Evaluates `{{$seq}}` counters under atomic operations, generating collision-free sequential identifiers for billing and ticket mocking. |
| **Cache Freshness Simulation Guard** | RFC 9111 & SWR Client Verification | Injects calculated `Age: <seconds>` and custom `Cache-Control` directives via per-request preferences, enabling SWR cache testing. |
| **Multi-Collection Transaction Guard** | All-or-Nothing Atomicity Defense | Executes multi-collection mutation batches under global write lock with automatic staged rollback on constraint violation (ACID atomicity). |
| **Media Type Parameter Guard** | Parameter-Aware Content Negotiation | Matches client `Accept` headers with parameters (`version=2.0`, `profile`) to exact declared schemas under `responses[status].content`. |
| **Search Highlight & Snippet Guard** | Autocomplete & Search Highlighting | Wraps search match tokens with `<mark>`/`<em>` tags and extracts contextual truncated snippets in `_highlightResult` metadata. |
| **Crypto & Encoding Macro Guard** | Safe Cryptographic Transformations | Evaluates `{{$hash.sha256}}`, `{{$hash.hmac_sha256}}`, and `{{$base64.encode}}` macros safely within memory limits for token mocking. |
| **Mutation Validation Guard** | Selective State Store Integrity | Enforces strict schema validation specifically on state-mutating requests (`POST`, `PUT`, `PATCH`) while leaving read routes lenient. |
| **Cascading Soft-Delete Guard** | Relational Audit Trail Safety | Automatically propagates `deletedAt` timestamps to child records on parent soft-delete, and atomically clears timestamps on cascade restore. |
| **Dual Secret Rotation Guard** | Zero-Downtime Webhook Security | Computes and emits dual HMAC SHA-256 signatures for active and retiring secrets (`--webhook-secret-old`), verifying receiver rotation drills. |
| **Wildcard CORS Origin Guard** | Dynamic Preview Subdomain Safety | Evaluates glob patterns (`*.staging.example.com`, `https://*-preview.vercel.app`) in `--cors-origins`, reflecting authorized dynamic origins while rejecting unauthorized domains. |
| **Geo-Spatial Haversine Guard** | Spatial Calculation Safety | Computes great-circle distances via Haversine formula for `?_near=` and bounds for `?_bbox=`, sorting by proximity without data races. |
| **Array Macro Bounding Guard** | CWE-400 Loop Resource Bounding | Enforces a strict upper bound of 100 iterations on `{{#repeat}}` and `{{#each}}` macro blocks, preventing CPU exhaustion and OOM crashes. |
| **Named Snapshot Registry Guard** | Sub-Millisecond Point-in-Time Restore | Clones in-memory collections under read lock into named tags (`POST /__mockctl/snapshots`), reverting database state instantly without disk I/O. |
| **Synthetic Stream Throttle Guard** | Zero-Disk Bandwidth Emulation | Streams pseudo-random binary bytes at specified bandwidth rates (`Prefer: download-speed=`), aborting on client disconnect with zero disk usage. |
| **Client Revalidation Guard** | RFC 9111 Hard Refresh Conformance | Overrides conditional `304 Not Modified` when client sends `Cache-Control: no-cache` or `max-age=0`, serving fresh `200 OK` full bodies. |
| **Charset Negotiation Guard** | RFC 9110 Character Encoding Safety | Transcodes UTF-8 to ISO-8859-1 when requested by legacy clients, and returns 406 Not Acceptable when UTF-8 is forbidden (`q=0`). |
| **Server Variable Enum Guard** | Strict URL Template Compliance | Validates `--server-var` overrides and incoming Host headers against declared OpenAPI `variable.enum` lists in `--strict` mode. |
| **Schema Migration Guard** | In-Memory Database Evolution Safety | Executes declarative field renames, default backfills, and removals under write lock across active collections without state loss. |
| **Redirect Chain & Loop Guard** | HTTP Interceptor & Loop Testing | Generates multi-hop redirect chains (`Prefer: redirect-hops=N`) and circular redirect loops to test client max-redirect safety. |
| **Extended Math Macro Guard** | Safe Financial & Modulo Calculations | Computes `{{$math.pct}}`, `{{$math.mod}}`, and `{{$math.abs}}` with division-by-zero protection, outputting clean JSON numbers. |
| **Webhook Verification Gate Guard** | Zero-Sleep Event Assertion Safety | Reactive channel-based gate (`GET /__mockctl/webhooks/verify`) blocking up to timeout for webhook completion, eliminating flaky CI test sleeps. |
| **Encoding Quality Weight Guard** | RFC 9110 Compression Negotiation | Evaluates client quality weights for `Accept-Encoding`, rejecting forbidden encodings (`identity;q=0`) with RFC 9110 406 Not Acceptable. |
| **Discriminator Fallback Guard** | Open-Ended Event Bus Resilience | Routes unmapped discriminator variants to declared fallback schema (`x-discriminator-default`), preventing false 422 rejections. |
| **Secondary Index Accelerator Guard** | $O(1)$ Query Optimization Safety | Maintains in-memory hash index tables (`map[string][]recordID`) for properties marked `x-index: true`, accelerating filter lookups. |
| **Token Introspection Guard** | RFC 7662 Resource Server Verification | Mounts `POST /__mockctl/oauth/introspect` verifying token validity and scopes, enabling microservice authorization testing. |
| **Extended UUID Format Guard** | RFC 9562 Time-Ordered Primary Keys | Generates time-ordered UUIDv7 (`{{$uuid.v7}}`), Base58 ShortUUIDs (`{{$uuid.short}}`), and nil UUIDs for modern primary key testing. |
| **Atomic Array Mutation Guard** | Race-Free List Modification Safety | Applies `$push`, `$unshift`, and `$pull` array modifications under write lock, preventing lost-update race conditions in parallel tests. |
| **Token Bucket Rate-Limiter Guard** | Throughput Bounding & 429 Simulation | Enforces `--rate-limit` and burst thresholds using in-memory token buckets, emitting RFC 9110 429 and RFC 9264 headers on excess traffic. |
| **Faker Macro Dispatch Guard** | Domain-Specific Fake Synthesis | Evaluates `{{$faker.<ns>.<method>}}` expressions dynamically within bounded memory allocations, synthesizing authentic mock data. |
| **Relational Orphan Detection Guard** | Referential Integrity Safety | Traverses collections under read lock (`GET /__mockctl/relations/orphans`), detecting orphaned foreign keys and asserting clean database state. |
| **Vendor Webhook Signature Guard** | Official SaaS SDK Verification | Formats webhook signatures according to vendor profiles (`stripe`, `shopify`, `twilio`, `github`), enabling official SDK verification. |
| **Case-Insensitive Route Guard** | Cross-Platform Path Normalization | Maps mixed-cased client paths (`/Users`) to declared OpenAPI routes (`/users`) via normalized radix lookup when enabled. |
| **Strict Non-Nullable Guard** | Typed Backend Null-Safety Defense | Rejects JSON `null` values for properties lacking `"null"` in their schema `type` union with RFC 9110 422 in `--strict` mode. |
| **Tree Traversal & Depth Guard** | Hierarchical Cycle & Recursion Safety | Limits tree graph traversal (`?_tree=true`) to max depth 10 with a visited node set, eliminating cyclic reference stack overflows. |
| **Regex Macro ReDoS Guard** | Bounded Pattern Execution Safety | Compiles regex macros with an LRU 1,000 cache and bounds evaluation to a 5ms execution context, preventing ReDoS CPU starvation. |
| **Payload Digest Integrity Guard** | RFC 3230 / RFC 9530 Checksum Verification | Compares SHA-256 / MD5 request body hashes with constant-time equality in `--strict` mode, catching payload corruption. |
| **Host Allowlist Domain Guard** | Virtual Host Routing Compliance | Validates incoming `Host` and `:authority` headers against `--allowed-hosts`, returning RFC 9110 421 Misdirected Request on mismatch. |
| **Natural Key Upsert Guard** | Business Key Concurrency Safety | Executes `?_upsert_by=<field>` mutations under collection write lock, ensuring atomic update-or-insert without duplicate business keys. |
| **Ephemeral Record TTL Guard** | In-Memory Ephemeral State Safety | Filters expired records at query time and purges expired state via periodic sweeps, preventing stale data leakage and memory growth. |
| **Sparse Fieldset Projection Guard** | Payload Bandwidth Optimization Safety | Slices requested properties (`?_fields=`) recursively while strictly preserving primary key `id` and top-level envelope metadata. |
| **URL Macro Sanitization Guard** | RFC 3986 Percent-Encoding Safety | Encodes query arguments and redirect parameters safely via `{{$url.encode}}`, preventing malformed Location header exceptions. |
| **Time Arithmetic Evaluation Guard** | Bounded Relative Timestamp Safety | Parses and evaluates time offsets (`{{$time.add}}`) within 64-bit integer duration bounds, preventing overflow panics. |
| **Random Range Bounds Guard** | Deterministic Seeded PRNG Safety | Enforces `min <= max` on `{{$math.randomInt}}` and `{{$math.randomFloat}}`, routing calculations through seeded PRNG for reproducible test runs. |
| **Compound Multi-Sort Comparator Guard** | Multi-Key Stable Ordering Safety | Evaluates comma-separated sort criteria (`?_sort=`) sequentially under read lock, preserving insertion order on complete ties. |
| **Random Sampling Reservoir Guard** | Seeded Fisher-Yates Shuffle Safety | Samples distinct collection records without replacement (`?_sample=N`), bounding selections to slice length without out-of-bounds panics. |
| **Query Parameter Alias Guard** | Schema Parameter Normalization | Maps declared `x-aliases` to canonical parameter schemas before strict validation and collection filtering. |
| **Outbound Header Suppression Guard** | Fingerprinting & Information Leakage Defense | Strips configured `--suppress-headers` (`Server`, `X-Powered-By`) safely from final wire response before transmission. |
| **Grouped Aggregation Slicing Guard** | Bounded Metric Memory Safety | Paginates high-cardinality grouped aggregation bins (`?_limit=N&_page=P`), preventing payload explosion on large group counts. |
| **String Macro Casing Guard** | Safe Text Transformation | Evaluates `{{$string.slugify}}`, `{{$string.truncate}}`, and casing helpers safely within bounded memory allocations. |
| **Compound Security Conjunction Guard** | Logical AND Authentication Defense | Enforces simultaneous verification of all schemes in multi-scheme security maps, rejecting partial auth in `--strict` mode. |
| **Relational Cascade Depth Guard** | Circular Reference & Stack Overflow Defense | Bounds recursive foreign key cascade updates/deletions to `MaxCascadeDepth` (8 levels) with cycle detection, returning 409 Conflict. |
| **Entity Revision History Guard** | Stateful Audit Trail Safety | Maintains bounded 50-item circular ring buffer of entity revisions, preventing memory growth while exposing changelog diagnostics. |
| **Array Macro Safety Guard** | Bounded Array Transformation | Evaluates `{{$array.join}}`, `{{$array.contains}}`, and `{{$array.slice}}` safely within memory limits, preventing nil panics. |
| **Compound Uniqueness Guard** | Multi-Column Unique Constraint Safety | Enforces `x-unique-together` tuple uniqueness across collection mutations under write lock, rejecting duplicates with RFC 9110 409 Conflict. |
| **Boolean Logic Combinator Guard** | Short-Circuit Evaluation Safety | Evaluates `{{$bool.and}}`, `{{$bool.or}}`, and `{{$bool.not}}` with short-circuiting logic, preventing redundant recursive macro executions. |
| **Object Deep Merge Guard** | Circular Reference & Depth Defense | Recursively merges objects (`{{$object.merge}}`) with depth cap of 10, preventing stack overflow from recursive self-referential payloads. |
| **Strict Deprecation Rejection Guard** | Schema Lifecycle Enforcement | Rejects client request payloads containing `deprecated: true` properties with RFC 9110 422 in `--strict` mode when enabled. |

---

## 🚪 13. Standard UNIX Exit Codes & Container Detection

### Exit Codes Taxonomy
| Exit Code | Classification | Cause |
|---|---|---|
| `0` | `SUCCESS` | Clean shutdown via SIGINT/SIGTERM, keyboard `q`, or `--dry-run` validation pass. |
| `1` | `GENERAL_ERROR` | Spec file not found, network URL download failed, or unrecoverable error. |
| `2` | `FLAG_ERROR` | Invalid CLI arguments, illegal port number, or negative latency. |
| `3` | `SPEC_SYNTAX_ERROR` | Spec contains syntax/schema errors (when `--watch=false` or `--dry-run`). |
| `4` | `PORT_CONFLICT` | Requested port is busy AND `--strict-port=true`. |

### Docker & Container Auto-Host Detection
```text
Startup Check:
  If MOCKCTL_HOST is explicitly set: Use MOCKCTL_HOST.
  Else if running in container (os.Getenv("MOCKCTL_DOCKER") == "true" OR fileExists("/.dockerenv")):
    Default Host = "0.0.0.0" (enables container port exposure).
  Else:
    Default Host = "127.0.0.1" (secure localhost binding).
```

---

## 🚫 14. Explicit Out-of-Scope Boundaries (PKS-015 Scope Creep Guard)

To preserve focus and ensure a rapid, rock-solid release, the following capabilities are explicitly declared **OUT OF SCOPE for IMP-009**:
1. **HTTPS / TLS Self-Signed Certificate Generation:** Mock:ctl headless runs standard plaintext HTTP on localhost/LAN. HTTPS termination in production belongs in reverse proxies (e.g. Caddy/Nginx) or Phase 3.
2. **WebSocket & gRPC Protocol Mocking:** Explicitly scheduled for Phase 3 of the Product Roadmap.
3. **Persistent Disk Database Synchronization:** `mockctl serve` is deliberately ephemeral in-memory. Persistent multi-project BBolt storage is exclusively managed by `mockctl daemon` and `mockctl studio`.

---

## 📅 15. Implementation Phases & LOC Budgets

| Phase | Files to Create / Modify | Estimated LOC | Responsibility |
|---|---|---|---|
| **Phase 1** | `internal/runtime/gateway.go` | ~45 lines modified (Total: ~155 LOC) | Default engine root dispatch, `OPTIONS *` & `POST /__mockctl/*` |
| **Phase 2** | `internal/app/serve_loader.go` | ~245 LOC (New File) | Remote URL loader, 9-candidate discovery, symlinks, relative `$ref`, circular guard |
| **Phase 3** | `internal/app/serve.go` | ~295 LOC (New File) | `ServeOptions`, auto-port fallback, server lifecycle, JSON logger, RFC 7240 |
| **Phase 4** | `internal/app/watcher.go` | ~165 LOC (New File) | Multi-file polling watcher, syntax typo catch, zero-downtime atomic swap |
| **Phase 5** | `cmd/mockctl/serve.go` | ~245 LOC (New File) | Cobra command, flags (`--dry-run`, `--no-cors`), responsive banner, SIGWINCH, TTY loop |
| **Phase 6** | `internal/app/serve_test.go`<br>`internal/app/serve_protocols_test.go`<br>`internal/app/serve_stateful_test.go`<br>`internal/app/serve_advanced_test.go`<br>`internal/app/serve_chaos_test.go` | ~295 LOC (New File)<br>~295 LOC (New File)<br>~295 LOC (New File)<br>~295 LOC (New File)<br>~295 LOC (New File) | 435 table-driven integration tests & `goleak` verification |

*All Go source code files strictly adhere to the `< 300 LOC` constraint.*

---

## 🧪 16. Comprehensive Table-Driven Testing Matrix

| # | Test Function Name | Test Input & Scenario | Expected Assertion |
|---|---|---|---|
| 1 | `TestServe_AutoPortDiscovery` | Port 8080 pre-occupied by a dummy listener; `StrictPort = false` | Automatically binds port 8081; returns 200 OK |
| 2 | `TestServe_StrictPort_Failure` | Port 8080 pre-occupied; `StrictPort = true` | Exits with error containing "port is not available"; does not bind 8081 |
| 3 | `TestServe_SymlinkResolution` | Spec is a symlink pointing to `../shared/api.yaml` | Canonical path resolved; endpoints loaded cleanly |
| 4 | `TestServe_RelativeRef_MultiFile` | Spec references `$ref: './schemas/user.yaml'` | Resolves relative schema without broken reference error |
| 5 | `TestServe_CircularRef_Safety` | Spec has circular `$ref` between User and Team schemas | Traverses dependency graph without stack overflow or panic |
| 6 | `TestServe_RemoteURL_SpecLoading` | Serve spec from mock HTTP test server (`http://.../api.yaml`) | Downloads into memory; serves endpoints identically to local spec |
| 7 | `TestServe_AutoDiscovery_YmlExtension` | Directory contains `api.yml`; command run with no args | Auto-discovers and serves `api.yml` |
| 8 | `TestServe_Swagger2_BasePath` | Swagger 2.0 spec with `basePath: "/v1"` | Requests to `/v1/users` succeed with 200 OK |
| 9 | `TestServe_OpenAPI3_ServerURL_Variables` | Spec has `url: https://{env}.api.com:{port}/v1` | Replaces variables with defaults; resolves base path `/v1` |
| 10 | `TestServe_DryRun_Validation` | Run with `--dry-run` on valid and invalid specs | Valid spec exits with code 0; invalid spec exits with code 3 |
| 11 | `TestServe_EphemeralPort0_QuietMode_Discovery` | Run with `-p 0 -q` | Stdout outputs single URL `http://127.0.0.1:<port>` |
| 12 | `TestServe_AntiCaching_Headers` | Standard `GET /users` request | Contains `Cache-Control: no-cache, no-store, must-revalidate` |
| 13 | `TestServe_RFC8594_Deprecation_HeaderAndLog` | Call endpoint with `deprecated: true` | Response sets `Deprecation: @true`; log includes warning badge |
| 14 | `TestServe_ServerWide_OPTIONS_Asterisk` | Send HTTP `OPTIONS *` to server | Returns `204 No Content` with `Allow` header |
| 15 | `TestServe_SIGWINCH_TerminalResize` | Send `SIGWINCH` signal during execution | Server updates layout bounds without crashing or interrupting traffic |
| 16 | `TestServe_TTY_ClearScreenHotkey` | Send `c` key into interactive TTY raw stdin | Triggers ANSI screen clear and re-renders banner cleanly |
| 17 | `TestServe_TrailingSlash_Normalized` | Spec defines `/users`, client requests `/users/` | Returns 200 OK instead of 404 Not Found |
| 18 | `TestServe_DynamicPrimaryKey_Resolution` | Spec defines `/users/{userId}`, PUT sends `{"userId": 10}` | Successfully resolves and updates item by `userId` |
| 19 | `TestServe_RFC9110_MethodNotAllowed` | Spec defines `POST /users`, client calls `DELETE /users` | Returns `405 Method Not Allowed` with `Allow: POST, HEAD` |
| 20 | `TestServe_HEAD_Method_Support` | Spec defines `GET /users`, client calls `HEAD /users` | Returns `200 OK` with headers and empty body bytes |
| 21 | `TestServe_Strict204_NoContent_ZeroBody` | Spec defines `DELETE /users/1` returning 204 | Body is exactly 0 bytes; Content-Type header omitted |
| 22 | `TestServe_201Created_LocationHeader` | Execute stateful `POST /users` creating new user | Response has status 201 and `Location: /users/<id>` header |
| 23 | `TestServe_ReadOnly_WriteOnly_SchemaEnforcement` | Spec has `password` (`writeOnly`) and `id` (`readOnly`) | `GET` omits password; `--strict` validates readOnly semantics |
| 24 | `TestServe_CORS_ExposeHeaders` | Client sends preflight or GET with Origin | Contains `Access-Control-Expose-Headers: X-Mockctl, Location, ...` |
| 25 | `TestServe_NoCORS_Disabled` | Start server with `--no-cors`; client sends Origin | Response omits all CORS access control headers |
| 26 | `TestServe_SpecDefined_ResponseHeaders` | Spec defines response header `X-Total-Count: 42` | Response includes `X-Total-Count: 42` header |
| 27 | `TestServe_WildcardPathParameter_Mapping` | Spec defines route `/files/{filepath*}` | Request to `/files/images/avatar.png` resolves successfully |
| 28 | `TestServe_Gzip_Compression` | Client calls `GET /users` with `Accept-Encoding: gzip` | Response is compressed with `Content-Encoding: gzip` |
| 29 | `TestServe_StrictMode_RequiredHeaders` | Spec requires `X-Api-Key`; client omits it in `--strict` mode | Returns `400 Bad Request` with missing header detail |
| 30 | `TestServe_StrictMode_FormatValidation_EmailUUID` | Client sends invalid email format in `--strict` mode | Returns `400 Bad Request` with format error |
| 31 | `TestServe_StrictMode_415_UnsupportedMediaType` | Client sends `Content-Type: text/xml` to JSON endpoint | Returns `415 Unsupported Media Type` in `--strict` mode |
| 32 | `TestServe_StrictMode_NullableField_Support` | Send `{"middleName": null}` for nullable field | Accepted as valid 200 OK without type error |
| 33 | `TestServe_ConditionalRequest_304NotModified` | Send `If-None-Match` matching response ETag | Returns `304 Not Modified` with zero body |
| 34 | `TestServe_StrictMode_SecurityScheme_401` | Spec requires `bearerAuth`; client omits Authorization | Returns `401 Unauthorized` in `--strict` mode |
| 35 | `TestServe_RFC7240_PreferHeader` | Client calls `GET /users` with `Prefer: code=404` | Returns `404 Not Found` per RFC 7240 override |
| 36 | `TestServe_QueryParam_Override_CodeAndExample` | Client calls `GET /users?__code=404` | Returns `404 Not Found` per URL query override |
| 37 | `TestServe_FormData_Multipart_Stateful_Mutation` | Client posts `multipart/form-data` with fields | In-memory store creates record with matching fields |
| 38 | `TestServe_BulkArray_Ingestion_Stateful` | Client posts JSON array `[{"name":"A"},{"name":"B"}]` | In-memory store inserts both items with IDs; returns 201 |
| 39 | `TestServe_QuerySorting_AscDesc` | Query `GET /users?sort=name&order=desc` | Returns items sorted alphabetically in descending order |
| 40 | `TestServe_Concurrent_Stateful_Mutations_RaceSafe` | 20 concurrent goroutines executing CRUD mutations | Completes with 0 data races (`go test -race` clean) |
| 41 | `TestServe_Polymorphic_AllOf_OneOf_AnyOf` | Spec uses `allOf` (composition) and `oneOf` | Renders merged `allOf` properties and first `oneOf` variant |
| 42 | `TestServe_OpenAPI_DefaultResponse_Fallback` | Simulates status code with no exact match | Returns schema & mock data from OpenAPI `default:` block |
| 43 | `TestServe_Security_Reject_TRACE_CONNECT` | Client issues HTTP `TRACE /users` | Returns `405 Method Not Allowed` with a structured `METHOD_NOT_ALLOWED` JSON diagnostic; TRACE is never reflected and clients should ignore the body |
| 44 | `TestServe_PreSeededData_Vs_Empty` | Test default run vs `--empty` run | Default returns 3 items; `--empty` returns empty array `[]` |
| 45 | `TestServe_QueryPagination_Slicing` | Query collection with `?page=1&limit=2` | Returns exactly 2 items for the requested page |
| 46 | `TestServe_QueryFiltering_TypeCoercion` | Query `GET /users?age=25` against numeric JSON field | Matches and returns record where age equals 25 |
| 47 | `TestServe_BinaryResponse` | Spec defines `image/png` response | Returns valid PNG header & binary bytes |
| 48 | `TestServe_ManagementEndpoints` | Client calls `/__mockctl/health`, `spec`, `routes`, `reset` | Returns 200 OK and valid JSON payloads for all utility routes |
| 49 | `TestServe_DeterministicPRNG_ReSeedingOnReset` | Trigger state reset; generate new mock data | Sequence matches initial startup mock data exactly |
| 50 | `TestServe_Watcher_MultiFile_HotReload` | Modify referenced child file `schemas/user.yaml` | Watcher detects dependency change; reloads endpoints |
| 51 | `TestServe_Watcher_ZeroDowntime_KeepAlive` | Hot-reload triggered during persistent HTTP keep-alive session | Request succeeds without TCP connection drop or reset |
| 52 | `TestServe_Watcher_SyntaxErrorTolerance` | Append invalid YAML (`invalid: [syntax:`) | Logs warning; existing routes remain 200 OK |
| 53 | `TestServe_DeterministicSeed` | Two runs with `--seed 42` | Generated fake user names/emails are 100% byte-identical |
| 54 | `TestServe_MaxBytesReader_PayloadTooLarge` | Send payload exceeding `MaxBodyBytes` | Server aborts with 413 Payload Too Large / connection reset |
| 55 | `TestServe_VerboseBody_Truncation` | Send 50KB payload with `--verbose` | Body truncated in logs at 2048 bytes with indicator |
| 56 | `TestServe_JSONLogFormat` | Run with `--log-format json`; send request | Standard JSON output verified on stdout |
| 57 | `TestServe_NonInteractiveStdin_EOF` | Pass closed pipe to server stdin | Worker exits cleanly without CPU spinning |
| 58 | `TestServe_TTY_PanicRecovery_TerminalRestore` | Simulate runtime panic in test handler | Terminal state restored before panic bubble |
| 59 | `TestServe_GracefulShutdown_NoLeaks` | Cancel context during in-flight requests | Server exits cleanly within 1s; `goleak` reports 0 leaks |
| 60 | `TestServe_RequestBody_Decompression_GzipDeflate` | Send compressed payload with `Content-Encoding: gzip` | Server decompresses, validates schema, and ingests into state |
| 61 | `TestServe_StrictMode_ContentNegotiation_406` | Client sends an unsupported `Accept` (e.g. `image/png`) to a JSON spec | Returns `406 Not Acceptable` with supported media types (`application/xml` is a supported synthesis format, so it negotiates successfully) |
| 62 | `TestServe_RFC7396_JSONMergePatch_Stateful` | `PATCH /users/1` with `{"role":"admin","bio":null,"id":99}` | `role` updated, `bio` removed, primary key `id` stays 1 |
| 63 | `TestServe_ContextCancellation_ChaosDelay` | Send request with `--delay 5000`; cancel context after 50ms | Handler aborts immediately; zero lingering goroutine leaks |
| 64 | `TestServe_VerboseLog_SensitiveHeader_Redacted` | Request with `Authorization: Bearer secret` and `Cookie` | Log output displays `Bearer [REDACTED]` and masked cookies |
| 65 | `TestServe_StrictMode_CookieParameter_Validation` | Spec defines `in: cookie, required: true`; client omits cookie | Returns `400 Bad Request` with missing cookie detail |
| 66 | `TestServe_SubResource_RelationalLinking` | `POST /users/42/posts` then `GET /users/42/posts` | Created post has `userId: 42`; `GET` returns only posts for user 42 |
| 67 | `TestServe_Windows_Ref_PathNormalization` | Relative `$ref: ./schemas/user.yaml` evaluated across platforms | `filepath.ToSlash` normalizes URI; resolves without error |
| 68 | `TestServe_StrictMode_422_UnprocessableEntity` | Spec defines `422` response block; client sends invalid body | Returns `422 Unprocessable Entity` with field-level error details |
| 69 | `TestServe_Stateful_SchemaDefaultField_Injection` | `POST /orders` omits field with schema `default: "pending"` | Stored entity contains `"status": "pending"` |
| 70 | `TestServe_EmptyCollection_ArraySerialization` | Query collection on `--empty` mode or filtering with 0 matches | JSON response body is `[]` (empty array), never `null` |
| 71 | `TestServe_MockGenerator_RecursionDepthLimit` | Spec has self-referential model (`Folder.subfolders: [Folder]`) | Mock payload generator terminates at depth 3 without stack overflow |
| 72 | `TestServe_StrictMode_NumericAndStringConstraints` | Send payload violating `minimum: 10` or regex `pattern` in `--strict` mode | Returns 422/400 validation error |
| 73 | `TestServe_QueryParam_BracketAndArrayStyles` | Query `GET /users?tags[]=admin&tags[]=dev` and `?filter[status]=active` | Parsed into arrays and nested maps; records filtered correctly |
| 74 | `TestServe_RFC3339_UTC_TimestampSerialization` | Spec defines `format: date-time` and `format: date` | Output matches strict RFC 3339 UTC regex (`...Z`) and `YYYY-MM-DD` |
| 75 | `TestServe_CORS_PrivateNetworkAccess_PNA` | Preflight with `Access-Control-Request-Private-Network: true` | Sets `Access-Control-Allow-Private-Network: true` |
| 76 | `TestServe_Stateful_GlobalSearch_Query` | Call `GET /users?q=alice` | Matches record containing "alice" in string field |
| 77 | `TestServe_Stateful_Pagination_XTotalCountHeader` | Query `GET /users?page=1&limit=2` on 5 items | Sets `X-Total-Count: 5` and RFC 8288 `Link` header |
| 78 | `TestServe_Management_StateSnapshot_ExportImport` | `GET /__mockctl/state` followed by `POST /__mockctl/state` | Exports valid JSON state; restores records correctly |
| 79 | `TestServe_StrictMode_Polymorphic_DiscriminatorValidation` | Submit payload with `petType: "cat"` in `--strict` mode | Validates against Cat schema; invalid type returns 422/400 |
| 80 | `TestServe_Stdin_SpecLoading` | Pass `-` as spec path with spec piped through stdin | Serves routes correctly; disables `--watch` with notice |
| 81 | `TestServe_TTY_HelpOverlayHotkey` | Send `?` or `h` byte to raw stdin listener | Renders interactive shortcuts help overlay box |
| 82 | `TestServe_CustomGlobalHeaders_Flag` | Run with `--header "X-Tenant: Corp" --header "X-Env: Test"` | Responses include both custom response headers |
| 83 | `TestServe_StrictMode_Security_EmptyArray_AnonymousOverride` | Root spec declares `bearerAuth`; endpoint defines `security: []` | Endpoint succeeds with 200 OK without Authorization header in `--strict` mode |
| 84 | `TestServe_StrictMode_EnumConstraint_Validation` | Endpoint defines `enum: ["red", "blue"]`; client sends `{"color": "green"}` | Returns 422/400 validation error in `--strict` mode |
| 85 | `TestServe_StrictMode_RequiredRequestBody_Enforcement` | Operation defines `requestBody.required: true`; client posts empty body | Returns 400 Bad Request with missing required body error |
| 86 | `TestServe_Stateful_CascadingDeletion_SubResources` | Create child under parent, then `DELETE /parents/1` | Subsequent `GET /parents/1/children` returns empty collection `[]` |
| 87 | `TestServe_URLEncoded_PathParameter_Decoding` | Request `GET /users/john%2Bdoe%40example.com` | `url.PathUnescape` decodes param to `john+doe@example.com`; state lookup succeeds |
| 88 | `TestServe_GracefulShutdown_DrainTimeout` | In-flight request sleeps 100ms; trigger server shutdown | Request finishes successfully before server closes within 5s |
| 89 | `TestServe_CORS_EchoRequestHeaders_WithCredentials` | Request with `Origin` and `Access-Control-Request-Headers: X-Custom, Authorization` | Sets `Access-Control-Allow-Headers: X-Custom, Authorization` and `Allow-Credentials: true` |
| 90 | `TestServe_BasePath_CLI_Override` | Start server with `--base-path /api/v2`; call `/api/v2/users` | Successfully routes request; `/users` without base path returns 404 |
| 91 | `TestServe_StartupBanner_LAN_IP_Display` | Render startup banner in test environment | Banner string includes valid detected `http://192.168.x.x` or loopback fallback |
| 92 | `TestServe_Stateful_AutoTimestamp_CreatedAt_UpdatedAt` | `POST /users` creates user without timestamp fields; then `PUT /users/1` | `createdAt` & `updatedAt` set on creation; `updatedAt` refreshed on PUT |
| 93 | `TestServe_StrictMode_Disallow_AdditionalProperties` | Spec defines `additionalProperties: false`; payload sends `{"extra":"bad"}` | Returns `422/400 Validation Error` rejecting unrecognized property |
| 94 | `TestServe_StrictMode_OAuth2_OpenIDConnect_BearerToken` | Spec requires `oauth2` (with required scope) or `openIdConnect`; request sends valid Bearer token | Endpoint succeeds with 200 OK; missing Bearer returns 401. Note: `openIdConnect` specs are rejected by the pinned kin-openapi v0.9.0 validator at load time, so only `oauth2` is exercised |
| 95 | `TestServe_Chaos_RetryAfter_Header_429_503` | Configure `--error-code 429` (or `503`) with error rate 100% | Error response contains standard `Retry-After: 1` header |
| 96 | `TestServe_Signal_SIGHUP_HotReload` | Send `syscall.SIGHUP` signal to running headless server | Server reloads spec without terminating listener; logs reload notice |
| 97 | `TestServe_RequestBody_MultiReader_RewindBuffer` | Request processed through decompression, verbose log, validation & state ingestion | All stages read body payload successfully without `io.EOF` exhaustion |
| 98 | `TestServe_StrictMode_BasicAuth_RFC7617_401` | Operation declares HTTP Basic Auth; client omits or sends invalid base64 | Returns 401 Unauthorized with `WWW-Authenticate: Basic realm="Mockctl"` |
| 99 | `TestServe_Stateful_POST_DuplicatePrimaryKey_409Conflict` | Client issues `POST /users` with existing record ID | Rejects insertion with RFC 9110 409 Conflict |
| 100 | `TestServe_StrictMode_ContentType_MIMEParseMediaType_Charset` | Client sends `Content-Type: application/json; charset=utf-8` | Parses media type cleanly; succeeds without false 415 rejection |
| 101 | `TestServe_OpenAPI_NamedExamples_DeterministicPrecedence` | Operation defines multiple named examples in spec | Accurately returns first named example by default, or specific example on Prefer header |
| 102 | `TestServe_Stateful_Pagination_Aliases_Size_PageSize` | Query `GET /users?size=2&page=0` and `GET /users?page_size=2` | Framework aliases parse into limit/page cleanly; returns matching sliced records |
| 103 | `TestServe_Chaos_TCP_Socket_Reset_Disconnect` | Configure `--error-code 0` or send `Prefer: error=disconnect` | Uses `http.Hijacker` to close raw socket; client receives connection reset |
| 104 | `TestServe_Management_SelectiveCollectionReset` | Post to `/__mockctl/reset?collection=orders` | Resets orders collection while preserving existing users collection records |
| 105 | `TestServe_CrossPlatform_Signal_WindowsBuildTags` | Verify POSIX signals are isolated via `//go:build !windows` | Signal handler builds and passes unit tests cleanly |
| 106 | `TestServe_Stateful_OptimisticConcurrency_IfMatch_412PreconditionFailed` | `PUT /users/1` with stale `If-Match: "etag-old"` | Rejects update with RFC 9110 412 Precondition Failed |
| 107 | `TestServe_Caching_Vary_Origin_AcceptEncoding_Header` | Client sends CORS `GET /users` with `Accept-Encoding: gzip` | Response sets `Vary: Origin, Accept-Encoding` header |
| 108 | `TestServe_StrictMode_PathParameter_SchemaType_Validation` | Route `/users/{id}` (integer); client calls `GET /users/abc` in `--strict` mode | Returns 400 Bad Request with invalid path parameter error |
| 109 | `TestServe_Stateful_ComparisonFilterOperators` | Query `GET /orders?total_gte=100&status_ne=cancelled` | Returns records matching comparison and inequality filters |
| 110 | `TestServe_MalformedJSON_ByteOffset_Details` | Post malformed JSON body `{"name": "test",}` | Returns 400 Bad Request detailing JSON syntax error offset |
| 111 | `TestServe_Management_CollectionsSummary_Endpoint` | Client calls `GET /__mockctl/collections` | Returns 200 OK with lightweight list of collections, counts, and primary keys |
| 112 | `TestServe_BackgroundJob_SIGTTIN_Guard` | Run mockctl with stdin detached / background job simulation | Worker skips raw mode; server runs stably without SIGTTIN freeze |
| 113 | `TestServe_OpenAPI_DefaultParameterValue_Injection` | Spec defines query param `status: { default: "active" }`; client omits it | Applies default value in filtering; returns only active items |
| 114 | `TestServe_Collection_ResponseEnvelope_Wrapping` | Spec defines 200 schema as object with `data: [...]` and `total: int` | Sliced records wrapped inside `data` and `total` matches count |
| 115 | `TestServe_Stateful_IdempotencyKey_Replay` | Two identical `POST` requests with same `Idempotency-Key` header | Second call returns identical response with `X-Mockctl-Idempotent-Replay: true` without duplicating record |
| 116 | `TestServe_DeepRecursive_WriteOnly_Stripping` | Response schema has nested object/array with `writeOnly: true` (e.g. `card.cvv`) | Strips secret property across all nested object levels |
| 117 | `TestServe_RFC7807_ProblemDetails_Formatting` | Trigger validation error on endpoint declaring `application/problem+json` | Response matches RFC 7807 schema with `type`, `title`, `status`, `detail` |
| 118 | `TestServe_DesktopCORS_OriginNull_Support` | Send preflight and request with `Origin: null` with credentials enabled | Sets `Access-Control-Allow-Origin: null` allowing Electron/local file clients |
| 119 | `TestServe_ChunkedRequest_Streaming_MaxBytesReader_413` | Stream chunked bytes exceeding `MaxBodyBytes` without Content-Length | Reader aborts stream and server returns `413 Payload Too Large` |
| 120 | `TestServe_Stateful_RFC6902_JSONPatch_Operations` | `PATCH /users/1` with `application/json-patch+json` array of ops | Evaluates `add`, `replace`, `remove` operations; returns 200 OK with updated entity |
| 121 | `TestServe_StrictMode_Object_MinMaxProperties_Validation` | Send object with 0 keys when `minProperties: 1` in `--strict` mode | Returns 422/400 validation error rejecting property count violation |
| 122 | `TestServe_DecompressionBomb_Protection_CWE409` | Send gzip bomb expanding beyond `MaxBodyBytes` | Decompression terminates at `MaxBodyBytes`; returns 413 without OOM |
| 123 | `TestServe_OpenAPI31_Const_ValidationAndMockGen` | Spec defines `const: "card"`; test matching/mismatched payloads and mock gen | Matching succeeds; mismatch returns 422/400; mock payload emits exact `const` value |
| 124 | `TestServe_RFC9110_Range_PartialContent_206` | Binary mock endpoint with `Range: bytes=0-15` | Returns `206 Partial Content`, `Content-Range: bytes 0-15/TOTAL`, and 16 bytes |
| 125 | `TestServe_Stateful_BatchBulkDeletion` | Call `DELETE /users?ids=1,2` and `DELETE /users` with `[3, 4]` | Both records removed from state store; returns 200/204 |
| 126 | `TestServe_MultiServer_LocalhostAutoPriority` | Spec has `https://prod.com/v1` first, `http://localhost:8080/v2` second | Auto-selects localhost entry (base path `/v2`); `--server-index 0` selects prod |
| 127 | `TestServe_EnvFile_DiscoveryAndPrecedence` | Local `.env` has `MOCKCTL_PORT=9000`; shell has `MOCKCTL_PORT=9001`; flag `--port 9002` | Follows precedence CLI (9002) > Shell (9001) > .env (9000) > default (8080) |
| 128 | `TestServe_Stateful_SetMembershipFilter_In` | Query `GET /users?status_in=active,pending` and `?status[in]=active` | Filters collection returning only records matching in-set values |
| 129 | `TestServe_StrictMode_Multipart_BinaryFilePart_Validation` | Spec requires binary file upload; client submits multipart form with missing/empty file | Returns `400 Bad Request` indicating missing binary file part |
| 130 | `TestServe_PerRequest_Latency_ChaosOverride` | Send `Prefer: wait=2` and `?__delay=2000` to fast server | Only targeted request experiences 2s latency; subsequent requests return <10ms |
| 131 | `TestServe_Stateful_PUT_CreateOrReplace_201_200` | `PUT /users/99` on non-existent ID, then `PUT /users/99` again | First call returns 201 Created with Location; second returns 200 OK |
| 132 | `TestServe_HTTPDate_LastModified_IfModifiedSince_304` | Send `GET /users/1` with `If-Modified-Since` matching `Last-Modified` | Returns 304 Not Modified with zero body bytes |
| 133 | `TestServe_HTTPDate_IfUnmodifiedSince_412Precondition` | Update record, then call `PUT /users/1` with stale `If-Unmodified-Since` | Rejects mutation with RFC 9110 412 Precondition Failed |
| 134 | `TestServe_Stateful_NestedDotPath_QueryFiltering` | Query `GET /users?profile.role=admin` and `?address[city]=Berlin` | Traverses nested object map hierarchy; matches only conforming records |
| 135 | `TestServe_SparseFieldsets_FieldProjection` | Call `GET /users/1?fields=id,name` | Returns JSON object containing only `id` and `name` attributes |
| 136 | `TestServe_OpenAPI_ArrayBounds_MinMaxItems_UniqueItems` | Validate request array against `minItems: 2, maxItems: 4, uniqueItems: true` | Validates boundaries and duplicates in `--strict`; generator emits unique items within bounds |
| 137 | `TestServe_SubResource_RelationalParentScoping_404` | Request `GET /orgs/10/users/5` where user 5 belongs to `orgId: 20` | Returns 404 Not Found enforcing parent-child relational scoping |
| 138 | `TestServe_HTTP2_Cleartext_H2C_Multiplexing` | Send `h2c` prior-knowledge HTTP/2 request (`curl --http2-prior-knowledge`) | Server responds cleanly over HTTP/2 without invalid version error |
| 139 | `TestServe_Stateful_CursorBased_Pagination` | Query `GET /users?after=2&limit=2` | Returns records with IDs > 2 and sets `X-Next-Cursor` header |
| 140 | `TestServe_Stateful_Batch_BulkPatch_Updates` | `PATCH /users` with array `[{"id": 1, "status": "done"}, {"id": 2, "status": "done"}]` | Updates both records atomically and returns array of updated entities |
| 141 | `TestServe_Stateful_POST_Deterministic_SeedPK` | Two separate runs with `--seed 42`; execute `POST /users` twice | Auto-generated IDs are 100% byte-identical across both runs |
| 142 | `TestServe_StrictMode_OpenAPI31_DependentRequired` | Post body with `credit_card` but omitting `cvv` and `billing_address` | Returns 422/400 validation error detailing missing dependent fields |
| 143 | `TestServe_StrictMode_QueryParam_AllowEmptyValue` | Request `GET /export?csv` where `allowEmptyValue: true` in spec | Request succeeds with 200 OK without parameter empty rejection |
| 144 | `TestServe_Security_XContentTypeOptions_NoSniff` | Send standard mock requests | Response contains `X-Content-Type-Options: nosniff` header |
| 145 | `TestServe_StrictMode_ContentMediaType_ContentEncoding` | Spec defines `contentEncoding: base64` & `contentMediaType: application/json` | Validates Base64/JSON strings in `--strict`; synthesizes valid payloads in mock gen |
| 146 | `TestServe_StateStore_DeepClone_ConcurrentIsolation` | Goroutine reads and serializes collection while another goroutine mutates record keys | 0 race conditions, zero concurrent map read/write runtime panics |
| 147 | `TestServe_StateFile_Preload_And_AutoSave` | Start with `--state-file fixture.json`, mutate record, trigger graceful shutdown | Server loads fixture on startup and auto-saves updated state to file on exit |
| 148 | `TestServe_Signal_SIGUSR1_SnapshotDump` | Send `syscall.SIGUSR1` to server | Creates `mockctl-snapshot-<timestamp>.json` with active state without dropping connections |
| 149 | `TestServe_MultiParam_PathSegment_Decomposition` | Spec defines `/files/{name}.{ext}`; request `GET /files/photo.png` | Decomposes parameters into `name: "photo"` and `ext: "png"`; routes and validates cleanly |
| 150 | `TestServe_Stateful_NonPK_UniqueConstraint_409` | Spec defines `email` with `x-unique: true`; `POST /users` sends existing email | Returns RFC 9110 409 Conflict with unique constraint violation detail |
| 151 | `TestServe_StrictMode_OpenAPI31_PrefixItems_Tuple` | Array with `prefixItems: [number, string]`; submit `["abc", "xyz"]` | Returns 422/400 validation error rejecting positional type mismatch at index 0 |
| 152 | `TestServe_StrictMode_OpenAPI31_OneOf_Ambiguity` | Send payload matching 2 variants of `oneOf` without discriminator | Returns 422/400 validation error rejecting ambiguous multiple variant match |
| 153 | `TestServe_Security_ServerHeader_CWE200_Sanitized` | Inspect HTTP response headers on mock endpoints and error handlers | Contains `Server: Mockctl` with zero runtime, OS, or filesystem path disclosure |
| 154 | `TestServe_Chaos_RFC9264_RateLimit_Headers` | Trigger 429 chaos via `Prefer: code=429` | Response contains `RateLimit-Limit`, `RateLimit-Remaining: 0`, `RateLimit-Reset: 1`, and `Retry-After: 1` |
| 155 | `TestServe_PerRequest_Custom_Response_Headers` | Request with `Prefer: header="X-Custom-Trace: xyz-999"` | Response contains `X-Custom-Trace: xyz-999` |
| 156 | `TestServe_StrictMode_OpenAPI31_If_Then_Else` | Spec has `if: { country: US }, then: { required: [postalCode] }`; post body `{ country: "US" }` without postalCode | Returns 422/400 validation error rejecting missing conditional field |
| 157 | `TestServe_PathParams_RFC6570_Matrix_And_Label_Styles` | Spec defines matrix (`;id=123`) and label (`.123`) path params; request matching endpoints | Parameters correctly parsed and bound to request context |
| 158 | `TestServe_Stateful_SliceBoundsClamping_HighPage` | Request collection with `?page=99999&limit=10` when total records is 5 | Returns 200 OK with safe empty array `[]` and `X-Total-Count: 5` (no slice panic) |
| 159 | `TestServe_Stateful_Relational_FK_Restrict_Deletion_409` | Entity relation specifies `onDelete: restrict`; execute `DELETE /parents/1` when children exist | Returns RFC 9110 409 Conflict with foreign key constraint error; parent not deleted |
| 160 | `TestServe_Management_Request_Journal_Buffer` | Send requests to mock routes, then call `GET /__mockctl/requests` and `DELETE /__mockctl/requests` | Journal returns recorded request entries with method/path/body, and DELETE clears the buffer |
| 161 | `TestServe_Observability_OperationId_Summary_Logging` | Request operation declaring `operationId: listUsers` and `summary: Get all users` | Console log / JSON log includes `operation_id` and `summary` fields |
| 162 | `TestServe_SSE_LiveChunkStreaming` | Endpoint with `content: text/event-stream`; request with `Accept: text/event-stream` | Streams multiple `data: ...` frames using `http.Flusher`, terminated by `data: [DONE]` |
| 163 | `TestServe_StrictMode_OpenAPI31_UnevaluatedProperties` | Payload with undeclared properties when `unevaluatedProperties: false` in `allOf` schema | Returns RFC 9110 422 Unprocessable Entity detailing unevaluated keys |
| 164 | `TestServe_StrictMode_OpenAPI31_PatternProperties` | Payload with dynamic keys conforming to regex `^x-.*$` in `--strict` mode | Validates values against pattern schema; invalid value yields 422/400 validation error |
| 165 | `TestServe_RequestAware_DynamicField_Echoing` | Request `POST /users` with `{"name":"Akash","email":"akash@test.com"}` | Response 201 echoes submitted `name` and `email` while auto-generating remaining fields |
| 166 | `TestServe_OpenAPI_AsyncCallback_WebhookDispatch` | Operation defines `callbacks:`; request supplies `callbackUrl: http://target/webhook` | Server returns 200/202, then background goroutine dispatches POST to `callbackUrl` |
| 167 | `TestServe_Stateful_SoftDelete_And_ArrayContains_Filter` | Query `?deletedAt_null=true` and `?tags_contains=urgent` on in-memory state | Returns only active records containing the requested tag element in array |
| 168 | `TestServe_Stateful_MultiWord_Tokenized_FullTextSearch` | Query `?q=john+developer` across records with separate name and role fields | Matches records where both tokens exist (AND logic) across any string/numeric fields |
| 169 | `TestServe_ProxyFallback_UnmatchedRoute` | Start with `--proxy-fallback http://dummy-upstream`; request route not in spec | Proxies request to upstream server, returns upstream response without 404 |
| 170 | `TestServe_Docs_InteractiveOpenAPIPortal` | Request `GET /__mockctl/docs` with `--docs` flag enabled | Returns 200 OK with HTML document referencing `/__mockctl/spec` and Try It Out client |
| 171 | `TestServe_Stateful_MultiField_CompositeSorting` | Query `GET /tasks?sort=priority:desc,createdAt:asc` on in-memory state | Returns tasks sorted primarily by priority (desc) with ties broken by createdAt (asc) |
| 172 | `TestServe_QueryParam_PipeAndSpace_DelimitedStyles` | Spec defines `pipeDelimited` and `spaceDelimited` query arrays; request `?roles=a|b&tags=x%20y` | Parses query parameters into multi-element slices according to declared serialization styles |
| 173 | `TestServe_StaticDir_FileServing` | Start with `--static-dir ./fixtures/public`; request `GET /avatar.png` | Serves file from disk with accurate MIME type; unmatched file returns 404/proxy |
| 174 | `TestServe_Stateful_Relational_FK_SetNull_Deletion` | Entity relation specifies `onDelete: set-null`; delete parent record `DELETE /departments/1` | Parent is deleted and child records have `departmentId` updated to `null` |
| 175 | `TestServe_Chaos_ProgressiveSlowDrip_Flusher` | Request with `Prefer: drip=20` or `?__drip=20` | Server flushes payload in sequential 64-byte chunks with ~20ms intervals using `http.Flusher` |
| 176 | `TestServe_PerRequest_Custom_Response_Cookies` | Request with `Prefer: cookie="session=mock_jwt; Path=/; HttpOnly"` | Response contains `Set-Cookie: session=mock_jwt; Path=/; HttpOnly` header |
| 177 | `TestServe_StrictMode_OpenAPI31_PropertyNames` | Spec defines `propertyNames: { pattern: "^[a-z]+$" }`; post body with key `"INVALID_KEY"` | Returns RFC 9110 422 Unprocessable Entity rejecting non-conforming property name |
| 178 | `TestServe_MultiTenant_SessionIsolation` | Send parallel requests with `X-Mockctl-Session: s1` and `s2`; reset `s1` | Session `s1` is cleared while session `s2` records remain intact |
| 179 | `TestServe_DistributedTracing_HeaderPropagation` | Request with `traceparent: 00-4bf92f...` and `X-Correlation-ID: c-123` | Response echoes both `traceparent` and `X-Correlation-ID` headers unchanged |
| 180 | `TestServe_Management_Requests_HARExport` | Send mock traffic, then call `GET /__mockctl/requests?format=har` | Returns 200 OK with valid W3C HAR 1.2 JSON containing `log.version` and `entries` |
| 181 | `TestServe_StrictMode_OpenAPI31_MultiTypeUnion` | Spec defines `type: ["string", "integer"]`; send integer `42` and string `"abc"` | Both payloads succeed; sending boolean `true` returns RFC 9110 422 Unprocessable Entity |
| 182 | `TestServe_StrictMode_OpenAPI31_NotConstraint` | Spec defines `not: { properties: { role: { const: "admin" } } }`; send `{ role: "admin" }` | Returns RFC 9110 422 Unprocessable Entity rejecting forbidden payload match |
| 183 | `TestServe_RFC8594_Sunset_Header_Simulation` | Operation has `deprecated: true` and `x-sunset: "2026-12-31T23:59:59Z"` | Response contains `Deprecation: @true` and `Sunset: Thu, 31 Dec 2026 23:59:59 GMT` |
| 184 | `TestServe_OpenAPI_AsyncCallback_EventSelector` | Operation defines multiple callbacks; request with `Prefer: callback=paymentFailed` | Dispatches the specific `paymentFailed` callback schema payload to webhook URL |
| 185 | `TestServe_ExampleSelection_Diagnostics_And_Warning` | Request `Prefer: example=missing` in standard mode and strict mode | Strict mode returns 400 Bad Request; standard mode falls back with `X-Mockctl-Warning` header |
| 186 | `TestServe_NegativeFieldProjection_Omission` | Request with `?_omit=password,internalNotes` or `?fields=-password,-internalNotes` | Response JSON object omits requested fields while preserving all other properties |
| 187 | `TestServe_DynamicMockTemplateMacros` | Example contains `{{$uuid}}`, `{{$isoTimestamp}}`, `{{$randomInt}}` | Serialized mock response interpolates valid UUID, RFC 3339 UTC timestamp, and integer |
| 188 | `TestServe_StandardizedNetworkThrottlingPresets` | Start with `--throttle fast-3g` or call with `Prefer: throttle=slow-3g` | Request latency is throttled within preset bounds; `throttle=offline` hijacks socket immediately |
| 189 | `TestServe_StrictMode_OpenAPI31_ContainsArrayValidation` | Spec defines `contains` schema with `minContains: 2`; send array with 1 matching item | Fails in strict mode with 422 Unprocessable Entity; array with 2 matching items succeeds with 200 OK |
| 190 | `TestServe_OpenAPI_DeepObject_ParameterParsing` | Send `?filter[user][name]=alice&filter[tags][]=go` (RFC 6570 deepObject) | Parameter parser parses recursive nested maps/arrays; strict schema validation passes |
| 191 | `TestServe_Fintech_IdempotencyCache_SlidingTTLAndEviction` | Replay same `Idempotency-Key` within 1hr vs after TTL expiration; exceed 10,000 keys | Returns cached replay with `X-Mockctl-Idempotent-Replay: true`; evicted/expired keys execute fresh transaction. Implemented as the cache-level test `TestFintech_IdempotencyCache_SlidingTTLAndEviction` in `internal/runtime/idempotency_cache_test.go` (the 1h TTL/10k capacity are not observable over HTTP; the HTTP replay path is covered by scenario #115) |
| 192 | `TestServe_OpenAPI_DeprecatedProperty_WarningHeader` | Send POST payload containing schema property marked with `deprecated: true` | Response contains `X-Mockctl-Deprecated-Properties: oldField` header without failing request |
| 193 | `TestServe_PristineSeedFixture_Reset` | Start with `--seed-file fixture.json`, mutate state, call `POST /__mockctl/reset` | State re-seeds perfectly from pristine fixture; disk seed fixture file remains completely unmutated |
| 194 | `TestServe_DynamicBodyOverride_HeaderAndQuery` | Request with `Prefer: body={"custom":"data"}` and `?__body={"custom":"data"}` | Returns exact injected JSON body with 200 OK and matching Content-Length |
| 195 | `TestServe_ExternalValue_URI_Resolution` | Spec defines `externalValue: './fixtures/avatar.png'` on example | Resolves relative file path and streams exact binary bytes with image/png Content-Type |
| 196 | `TestServe_StrictMode_StandardStringFormatValidation` | Send invalid email `"not-email"`, invalid UUID `"123"`, and invalid IP `"999.999"` | Rejected in strict mode with RFC 9110 422 Unprocessable Entity detailing format violations |
| 197 | `TestServe_CORS_DynamicHeaderExposure` | Mock endpoint emits `X-Mockctl-Warning`, `Sunset`, and custom spec headers | `Access-Control-Expose-Headers` includes all generated and spec custom response headers |
| 198 | `TestServe_PortFile_ArtifactGenerationAndCleanup` | Start server with `-p 0 --port-file /tmp/mockctl.port`; verify file and shutdown | Target file contains allocated port integer; file is cleanly removed on server exit |
| 199 | `TestServe_OpenAPI_AllowReserved_QueryParamDecoding` | Parameter has `allowReserved: true`; request `?target=https://api.com/v1:auth` | Reserved characters (`:/?`) are preserved unescaped without triggering 400 Bad Request |
| 200 | `TestServe_Management_Metrics_PrometheusAndJSON` | Call `GET /__mockctl/metrics` (default and with `Accept: application/json`) | Returns Prometheus text format metrics with counter/gauge lines; returns JSON when requested |
| 201 | `TestServe_OpenAPI30_vs_31_ExclusiveMinimumCompatibility` | Test numeric bounds with OpenAPI 3.0 boolean vs OpenAPI 3.1 float64 schema | Both schemas validate numeric boundaries accurately without runtime type-assertion panics |
| 202 | `TestServe_StrictMode_OpenAPI31_DependentSchemas` | Spec defines `dependentSchemas.creditCard`; submit payload with `creditCard` missing `cvv` | Fails with RFC 9110 422 Unprocessable Entity; payload with valid `cvv` succeeds with 200 OK |
| 203 | `TestServe_StrictMode_ReadOnly_PropertyRejection` | Submit `POST /users` with payload containing property marked `readOnly: true` (e.g. `createdAt`) | Rejected in strict mode with RFC 9110 422 Unprocessable Entity ("Property 'createdAt' is readOnly") |
| 204 | `TestServe_StrictMode_FormUrlEncoded_Validation` | Submit `POST /oauth/token` (`application/x-www-form-urlencoded`) with invalid enum grant_type | Rejects invalid enum with 422 Unprocessable Entity when the operation declares a 422 response (otherwise 400, per the project's strict-validation status convention); valid coerced values succeed with 200 OK |
| 205 | `TestServe_StrictMode_OAuth2_ScopeEnforcement` | Endpoint requires scope `admin`; request with bearer token having only `read:users` | Returns RFC 6750 403 Forbidden with `WWW-Authenticate: Bearer error="insufficient_scope", scope="admin"` |
| 206 | `TestServe_ContentDisposition_BinaryFileDownload` | Request `GET /invoices/123/pdf` returning `application/pdf`; also test `Prefer: disposition=inline` | Default response contains `Content-Disposition: attachment; filename="invoice-123.pdf"`; override sets `inline` |
| 207 | `TestServe_OpenAPI_Links_To_RFC8288_Header` | Operation declares `links.GetUserById`; execute mutating request | Response contains standard RFC 8288 header: `Link: </api/v1/users/usr_9981>; rel="getUserById"` |
| 208 | `TestServe_OpenAPI_XML_Serialization` | Request with `Accept: application/xml` on schema declaring `xml.name` and `xml.attribute` | Returns valid XML payload with renamed tag, XML attribute syntax, and `Content-Type: application/xml` |
| 209 | `TestServe_Watcher_RouteDelta_Diagnostics` | Modify spec while `--watch` active, adding 1 endpoint and updating 1 summary | Watcher logs dynamic route diff: `+1 added, ~1 modified, -0 removed` without crashing |
| 210 | `TestServe_HTTP_Redirect_LocationHeader` | Request endpoint returning 302/307; test with `Prefer: location=https://example.com/dest` | Sets `Location: https://example.com/dest` with minimal redirect body |
| 211 | `TestServe_RFC9110_ETag_WeakComparison_And_List` | Send `If-None-Match: "v1", W/"33a64df5"` against active ETag `"33a64df5"` | Evaluates weak comparison across list; returns 304 Not Modified |
| 212 | `TestServe_RFC9110_IfMatch_StrongComparisonRejection` | Send mutating PUT with `If-Match: W/"33a64df5"` against active ETag `"33a64df5"` | Rejects weak ETag for mutating request with RFC 9110 412 Precondition Failed |
| 213 | `TestServe_OpenAPI31_PluralSchemaExamples_IndexSelector` | Spec defines `schema.examples: [{role:"admin"}, {role:"editor"}]`; request with `Prefer: example-index=1` | Resolves and returns second example `{role:"editor"}` |
| 214 | `TestServe_MaxDuration_AutoShutdown` | Start server with `--max-duration 500ms`; wait 600ms | Server triggers graceful shutdown and terminates cleanly with exit code 0 |
| 215 | `TestServe_Stateful_BulkUpsert_PUT_Array` | Send `PUT /products` with array `[{id:1, name:"Updated"}, {id:99, name:"New"}]` | Updates existing record 1 and inserts new record 99 atomically; returns 200 OK |
| 216 | `TestServe_OpenAPI_Discriminator_ImplicitSchemaName` | Spec defines `discriminator` with `propertyName: "petType"` but no `mapping:`; send `{petType: "Dog"}` | Resolves schema name implicitly to `#/components/schemas/Dog`; validates correctly |
| 217 | `TestServe_StrictMode_Query_APIKey_Validation` | Operation requires API key in query (`token`); request without `?token=` | Rejected in strict mode with RFC 9110 401 Unauthorized |
| 218 | `TestServe_OpenAPI_Coverage_Tracking_And_Threshold` | Run test traffic against 3 of 4 spec operations; request `GET /__mockctl/coverage`; exit with `--min-coverage 80` | Telemetry reports 75% coverage and lists uncovered route; shutdown fails with exit code 1 |
| 219 | `TestServe_HTTP_Method_Tunneling_Override` | Send `POST /users/1` with `X-HTTP-Method-Override: DELETE` and `POST /users/1?_method=PUT` | Rewrites method internally and executes matched DELETE and PUT routes with 200/204 |
| 220 | `TestServe_Watcher_ResetOnReload` | Mutate collections, enable `--reset-on-reload`, trigger file change hot-reload | Router hot-reloads and in-memory database cleanly flushes and re-seeds from baseline |
| 221 | `TestServe_OpenAPI31_Anchor_And_Defs_Resolution` | Spec defines schema in `$defs` with `$anchor: "User"`; endpoint references `$ref: "#User"` | Indexes anchor and resolves model properties accurately without reference error |
| 222 | `TestServe_Chaos_Response_Truncation_Hijacker` | Request endpoint with `Prefer: error=truncate` or `?__error=truncate` | Writes partial headers and initial bytes, then abruptly closes TCP socket via Hijacker |
| 223 | `TestServe_QueryParam_CaseInsensitive_Matching` | Start with `--case-insensitive-query`; send `?UserId=10` against spec parameter `userId` | Matches `userId` parameter schema and filters stateful collection correctly |
| 224 | `TestServe_PerRequest_DeterministicSeed_Override` | Send request with `Prefer: seed=999` and `X-Mockctl-Seed: 999` | Generates identical synthetic response payload across workers independently of global seed |
| 225 | `TestServe_OpenAPI_Callback_DynamicRuntimeExpression_URL` | Post payload `{"notificationUrl": "http://target:9000/hook"}` on operation defining callback URL `{$request.body#/notificationUrl}` | Server extracts dynamic URL from body and dispatches simulated callback POST to that target |
| 226 | `TestServe_WebSocket_Upgrade_426_Rejection` | Client sends HTTP request with `Connection: Upgrade` and `Upgrade: websocket` | Returns RFC 9110 / RFC 6455 426 Upgrade Required with empty Upgrade header and Phase 3 notice |
| 227 | `TestServe_StrictMode_Cookie_APIKey_Validation` | Endpoint requires cookie API key `session_token`; request without cookie | Rejected in strict mode with RFC 9110 401 Unauthorized ("Missing required authentication cookie") |
| 228 | `TestServe_SSE_LastEventID_Resumption` | Request SSE stream with `Last-Event-ID: 10` | Stream synthesizes sequential frames starting with `id: 11` using http.Flusher |
| 229 | `TestServe_Management_Verify_Endpoint_Assertions` | Execute 2 POSTs; query `GET /__mockctl/verify?method=POST&path=/users&times=2` vs `times=3` | Returns 200 OK for matched count; returns RFC 9110 412 Precondition Failed for count mismatch |
| 230 | `TestServe_Plaintext_Port_TLS_ClientHello_Warning` | Send raw TLS ClientHello record byte (`0x16`) to plaintext HTTP port | Intercepts packet safely; outputs yellow terminal warning `⚠️ [HTTPS on Plaintext Port]` |
| 231 | `TestServe_StaticDir_CWE548_DirectoryListing_Forbidden` | Request directory path `GET /assets/` without `index.html` under `--static-dir` | Returns 404 Not Found suppressing HTML directory browsing (CWE-548 defense) |
| 232 | `TestServe_Wildcard_MIME_MediaType_ContentNegotiation` | Spec defines `*/*` response; client requests `Accept: */*` or `Accept: application/*` | Successfully negotiates media type and returns valid payload without 406 or 415 |
| 233 | `TestServe_OpenAPI31_ContentSchema_Validation_And_Synthesis` | String property defines base64 + JSON + `contentSchema`; send invalid inner JSON in `--strict` mode | Returns 422 Unprocessable Entity on schema violation; mock synthesis outputs valid encoded payload |
| 234 | `TestServe_CORS_Preflight_RouteSpecific_AllowMethods` | Send `OPTIONS /api/v1/users/1` preflight request | `Access-Control-Allow-Methods` returns exact registered methods for path (`GET, PUT, PATCH, DELETE, HEAD, OPTIONS`) |
| 235 | `TestServe_Stateful_NestedArray_PrimaryKey_AutoGeneration` | Send `POST /orders` with nested `items: [{"name": "Item A"}]` omitting child `id` | Injects deterministic seed-derived UUID into `items[0].id` before persisting in state store |
| 236 | `TestServe_Expect100Continue_FastFail_MaxBodyBytes` | Send request with `Expect: 100-continue` and `Content-Length: 20000000` (exceeding 10MB limit) | Immediately returns RFC 9110 417 Expectation Failed without sending 100 Continue |
| 237 | `TestServe_TTY_RouteTableHotkey_Display` | Send `t` byte into interactive TTY raw stdin | Renders formatted ANSI route table of all registered endpoints directly to console |
| 238 | `TestServe_RequestJournal_InternalTraffic_FilteredByDefault` | Send app request and call health/verify; query `GET /__mockctl/requests` (default and `?include_internal=true`) | Default excludes internal `/__mockctl/*` and favicon calls; param reveals all entries |
| 239 | `TestServe_Stateful_PrimaryKey_LooseTypeCoercion` | Pre-seed entity with integer `id: 42`; request `GET /users/42` | Matches and returns record 200 OK without false 404 string mismatch |
| 240 | `TestServe_Stateful_SchemaAware_IntegerPK_AutoGeneration` | Spec defines `id: { type: integer }`; submit `POST /orders` omitting `id` | Generates sequential integer ID (e.g. 1, 2) instead of string UUID |
| 241 | `TestServe_Management_Spec_DynamicFormatConversion` | Load YAML spec; request `GET /__mockctl/spec?format=json` and `Accept: application/json` | Returns valid JSON-serialized OpenAPI specification |
| 242 | `TestServe_RFC9112_RequestSmuggling_DualLengthEncoding_Rejection` | Send request with both `Content-Length: 10` and `Transfer-Encoding: chunked` in `--strict` mode | Rejected with RFC 9112 400 Bad Request ("Conflicting Content-Length and Transfer-Encoding headers") |
| 243 | `TestServe_CORS_Configurable_MaxAge_Flag` | Start server with `--cors-max-age 0`; send `OPTIONS` preflight | Response sets `Access-Control-Max-Age: 0` bypassing browser preflight cache |
| 244 | `TestServe_RequestJournal_ResponseTelemetry_And_StatusFilter` | Issue request returning 201; query `GET /__mockctl/requests?status=201` vs `?status=400` | Matched entry includes `response.status: 201` and `duration_ms`; non-matching query returns count 0 |
| 245 | `TestServe_VendorHeaders_Status_Example_Delay_Overrides` | Send request with `X-Mockctl-Status: 404`, `X-Mockctl-Example: error_v1`, and `X-Mockctl-Delay: 100` | Returns 404 status, resolves specified example payload, and delays for 100ms |
| 246 | `TestServe_CorporateProxy_Environment_Compliance` | Set `HTTP_PROXY` and load remote spec or trigger webhook | Transport respects proxy environment variables without network connection hang |
| 247 | `TestServe_StrictMode_Discriminator_Missing_Or_UnknownVariant_422` | Submit polymorphic payload missing `petType` or with `petType: "dragon"` in `--strict` mode | Returns RFC 9110 422 Unprocessable Entity with `MISSING_DISCRIMINATOR` / `INVALID_DISCRIMINATOR_VARIANT` |
| 248 | `TestServe_Gzip_MinThreshold_And_BinaryBypass` | Request <256 byte payload and `.png` binary asset with `Accept-Encoding: gzip` | Small body and binary image return uncompressed without gzip header inflation |
| 249 | `TestServe_UnmatchedRoute_FuzzyDiagnostic_Suggestion_404` | Request non-existent route `GET /user` when spec defines `/users` | Returns 404 Not Found with `"suggestion": "Did you mean 'GET /users'?"` and `"available_methods": ["GET", "POST"]` |
| 250 | `TestServe_Enterprise_CustomCACert_And_Insecure_Flag` | Start with `--insecure` or `--cacert custom.pem`; download spec over HTTPS | Successfully loads remote specification without x509 unknown authority error |
| 251 | `TestServe_StrictMode_UnsupportedContentEncoding_415` | Send request with `Content-Encoding: br` in `--strict` mode | Rejected with RFC 9110 415 Unsupported Media Type and `Accept-Encoding: gzip, deflate` |
| 252 | `TestServe_RequestJournal_SinceTimestamp_And_SinceID_Filters` | Execute 3 requests; query `GET /__mockctl/requests?since=<ts>` and `?since_id=req-2` | Returns only incremental requests captured strictly after specified timestamp/ID |
| 253 | `TestServe_Discriminator_CanonicalJSONPointer_Normalization` | Spec defines `mapping: { dog: '#/components/schemas/Dog' }`; post `{ petType: "dog" }` | Strips JSON Pointer prefix and validates against Dog component schema |
| 254 | `TestServe_StrictMode_HeaderParameter_SchemaType_Validation` | Operation declares integer header `X-Count`; send `X-Count: abc` in `--strict` mode | Rejected with RFC 9110 400 Bad Request ("Header parameter 'X-Count' must be of type integer") |
| 255 | `TestServe_RFC9110_ResetContent_205_ZeroBody_Omission` | Endpoint responds with 205 Reset Content | Emits zero body bytes and strips Content-Type and Content-Length headers |
| 256 | `TestServe_TemplateMacro_RequestHeader_Echoing` | Send request with `X-Correlation-ID: corr-123`; example defines `{{$request.header.X-Correlation-ID}}` | Interpolates header value into response payload |
| 257 | `TestServe_Webhook_ConfigurableDelay_Simulation` | Configure `--webhook-delay 200ms` or send `Prefer: callback-delay=200` | Webhook callback POST dispatches after 200ms delay without blocking main HTTP response |
| 258 | `TestServe_StrictMode_RFC6902_JSONPatch_TestPrecondition_Failure` | Record has `status: active`; send patch with `{"op": "test", "path": "/status", "value": "pending"}` in `--strict` mode | Returns RFC 9110 422 Unprocessable Entity with zero mutations applied |
| 259 | `TestServe_HealthCheck_GracefulShutdown_ReadinessDrain_503` | Initiate graceful shutdown; query `GET /__mockctl/health` during 5s drain period | Returns 503 Service Unavailable ("draining") signaling container load balancer |
| 260 | `TestServe_CORS_Cross_Origin_Resource_Policy_CORP` | Send request with CORS enabled (default) | Response includes `Cross-Origin-Resource-Policy: cross-origin` header |
| 261 | `TestServe_RequestJournal_FullText_Substring_QueryFilter` | Send payloads containing unique string "secret-token-xyz"; query `GET /__mockctl/requests?q=secret-token` | Returns matching journal entry and count 1, filtering out non-matching requests |
| 262 | `TestServe_OpenAPI31_Webhooks_ManualTrigger_Endpoint` | Spec defines `webhooks.orderCompleted`; invoke `POST /__mockctl/webhooks/trigger` | Dispatches webhook HTTP request to target URL and returns 200 OK delivery confirmation |
| 263 | `TestServe_ResponseHeaders_DynamicSynthesis_FromSchema` | Operation defines header with `schema: { type: string, format: uuid }` but no example | Returns 200 with synthetically generated valid UUID header value |
| 264 | `TestServe_VerificationGate_Status_And_MaxTimes_Assertions` | Issue 2 requests returning 201; query `GET /__mockctl/verify?status=201&times=2` and `?max_times=0` | Status match returns 200 OK; max_times violation returns RFC 9110 412 Precondition Failed |
| 265 | `TestServe_Management_Routes_Tag_And_Method_Filtering` | Spec defines 10 routes across tags; query `GET /__mockctl/routes?tag=Auth&method=POST` | Returns filtered route array containing only matching Auth POST operations |
| 266 | `TestServe_RFC7807_ProblemDetails_XML_Negotiation` | Trigger validation error with `Accept: application/problem+xml` | Returns 422 with RFC 7807 `<problem xmlns="urn:ietf:rfc:7807">` XML document |
| 267 | `TestServe_State_CollectionScoped_Snapshot_Export` | Populate collections 'users' and 'orders'; query `GET /__mockctl/state?collection=orders` | Returns JSON slice containing only 'orders' records and sequence count |
| 268 | `TestServe_Management_Spec_HotReload_Endpoint` | Trigger `POST /__mockctl/reload` with new spec path | Atomically compiles new routes, returns 200 OK, and preserves server port |
| 269 | `TestServe_Stateful_RFC7396_JSONMergePatch_DeepMerge` | Patch nested object `{"profile": {"city": "Paris"}}`; original has `bio` | Merges `city` while preserving existing `profile.bio` property |
| 270 | `TestServe_RangeHeader_Collection_Item_Pagination` | Request `Range: items=0-4` on 20-item collection | Returns 206 Partial Content with `Content-Range: items 0-4/20` |
| 271 | `TestServe_SSE_Deterministic_FrameCount_And_Pacing` | Request with `Prefer: sse-count=3, sse-interval=20ms` | Emits exactly 3 data frames with 20ms pacing followed by `data: [DONE]` |
| 272 | `TestServe_QueryParam_Style_Explode_Deserialization_Matrix` | Query with `?color=blue|black` (pipeDelimited) and `?user[name]=John` (deepObject) | Deserializes into string slice and nested map, validating against schema |
| 273 | `TestServe_MultiTenant_CookieBased_Session_Isolation` | Send request with `Cookie: mockctl_session=worker-1`; mutate state | Scopes mutations to worker-1 partition, isolating from worker-2 |
| 274 | `TestServe_BinaryResponse_Base64_AutoDecoding` | Endpoint returns `image/png` with Base64 example string | Decodes to raw binary bytes and sets Content-Type image/png |
| 275 | `TestServe_Discriminator_Implicit_Component_Mapping` | Polymorphic schema defines discriminator without `mapping`; submit variant | Resolves implicitly to `#/components/schemas/{variant}` and validates |
| 276 | `TestServe_Kubernetes_Liveness_And_Readiness_Probes` | Query `GET /__mockctl/health/live` and `/health/ready` during drain | Liveness returns 200 OK alive; readiness returns 503 draining |
| 277 | `TestServe_OpenAPI31_MultiType_Schema_Array_Validation` | Schema defines `type: ["string", "null"]`; submit string and null | Both payloads validate successfully without type-assertion panics |
| 278 | `TestServe_RFC8288_LinkHeader_QueryFilter_Preservation` | Query `GET /orders?status=active&sort=date:desc&page=1` | Response sets `Link` with `next` target preserving `status=active&sort=date:desc` |
| 279 | `TestServe_Directory_MultiSpec_Unified_Mounting` | Start `mockctl serve ./specs/` with two microservice specs | Both spec route sets mount and serve cleanly on a single unified port |
| 280 | `TestServe_Management_Overrides_TransientRouteStub` | Post transient override for `POST /checkout` with `times: 1`; invoke twice | First call returns override 500; second call auto-expires stub and returns mock 200 |
| 281 | `TestServe_OpenAPI_OperationLevel_VendorExtensions` | Spec operation declares `x-mock-delay: 100ms` and `x-mock-status: 202` | Request experiences 100ms latency and returns 202 status without runtime headers |
| 282 | `TestServe_TTY_VerboseToggle_Hotkey` | Send `v` key into raw stdin listener; verify verbose state | Toggles `opts.Verbose` on, logging headers/body; second `v` toggles off |
| 283 | `TestServe_RFC9110_ContentLength_UTF8_MultiByte_Accuracy` | Response contains multi-byte UTF-8 string (Hindi / emoji `🚀`) | `Content-Length` header strictly matches `len([]byte)` rather than rune count |
| 284 | `TestServe_OpenAPI31_Webhooks_DynamicSubscription_Dispatch` | Register subscriber on `orderCreated`; mutate state via `POST /orders` | Asynchronously dispatches HTTP POST webhook carrying new entity payload to subscriber URL |
| 285 | `TestServe_StaticDir_ETag_ConditionalCaching_304` | Request static file with matching `If-None-Match: "etag"` | Responds with RFC 9110 304 Not Modified and empty body |
| 286 | `TestServe_Webhook_HMAC_SHA256_Signature_Generation` | Webhook triggered with `--webhook-secret=topsecret`; inspect outbound POST headers | Includes `X-Hub-Signature-256: sha256=<hex>` and `X-Signature-Timestamp` matching HMAC payload |
| 287 | `TestServe_StrictMode_Multipart_Part_ContentType_Validation` | Multipart POST with part declaring `application/json` but OpenAPI specifies `image/png` | In `--strict` mode, rejects with RFC 9110 422 Unprocessable Entity detailing part MIME mismatch |
| 288 | `TestServe_Prometheus_RouteTemplate_Cardinality_Protection` | Send 50 requests with varying IDs `/users/usr_1`, `/users/usr_2`; inspect `GET /__mockctl/metrics` | Groups counts under the normalized template label `path="/users/{id}"` (the metric label is `path`, not `route`), preventing metric cardinality explosion |
| 289 | `TestServe_QueryParam_DeepObject_NestedArray_Parsing` | Request with `?filter[tags][]=urgent&filter[tags][]=bug` | Deserializes into string slice `["urgent", "bug"]` inside `filter.tags` map |
| 290 | `TestServe_Linux_CaseInsensitive_Ref_Fallback_Resolver` | Multi-file spec on Linux references `$ref: "./User.yaml"` while file on disk is `user.yaml` | Successfully resolves file fallback without `os.ErrNotExist` error and logs DX warning |
| 291 | `TestServe_RFC9111_VaryHeader_DynamicToken_Merging` | Endpoint response sets `Vary: Accept-Encoding`; mock handler adds `Origin` | Resulting response header is `Vary: Accept-Encoding, Origin` without duplicate tokens |
| 292 | `TestServe_Stateful_PKS026_Nested_SubResource_CompositeKey_Routing` | `POST /users/123/posts` creates post; query `GET /users/123/posts` and `GET /users/456/posts` | First returns post with `userId: "123"`; second returns empty array `[]` (PKS-026 flat path isolation) |
| 293 | `TestServe_RFC9110_Accept_QualityFactor_QWeight_Resolution` | Spec defines XML and JSON; client requests `Accept: application/xml;q=0.9, application/json;q=0.8` | Returns XML response according to highest quality weight `q=0.9` |
| 294 | `TestServe_Polymorphic_OneOf_Variant_Selection_PreferHeader` | Response schema defines `oneOf: [CreditCard, PayPal]`; client sends `Prefer: variant=PayPal` | Synthesizes and returns `PayPal` schema properties rather than default 0th index |
| 295 | `TestServe_Stateful_Mutation_Schema_Default_Injection` | Schema defines `status: {default: "active"}`; `POST /users` payload omits `status` | Newly created entity in memory store automatically includes `status: "active"` |
| 296 | `TestServe_StaticDir_SPA_HTML5_History_Fallback` | Start server with `--static-dir ./dist --spa`; request non-existent file path `GET /dashboard` | Falls back to serving `./dist/index.html` with `Content-Type: text/html; charset=utf-8` |
| 297 | `TestServe_TTY_StateDump_Hotkey` | Send `d` byte into interactive TTY raw stdin listener | Dumps active in-memory state snapshot into timestamped JSON file and prints confirmation banner |
| 298 | `TestServe_AdminAPI_LAN_Security_Token_Enforcement` | Bind `--host 0.0.0.0 --admin-token secret123` (opt-in OFF); call `POST /__mockctl/reset` from external IP | Rejected with 403 even with valid token (EDL-058 default-deny); with `--admin-allow-remote` added: succeeds with `Authorization: Bearer secret123`, missing/invalid token ⇒ 401 |
| 298a | `TestServe_AdminAPI_Loopback_MutatingRequiresToken` | Loopback `POST /__mockctl/reset` without token; then with valid token | 401 without token (EDL-058 loopback split); succeeds with valid token |
| 298b | `TestServe_AdminAPI_Loopback_GetTokenFree` | Loopback `GET /__mockctl/requests` without token | 200 (read-only GET needs no token on loopback) |
| 298c | `TestServe_Health_UnauthenticatedCarveOut` | External `GET /__mockctl/health` without token, opt-in OFF | 200 with body exactly `{"status":"ok"}` |
| 299 | `TestServe_Chaos_Dynamic_Patch_Reconfiguration` | Send `PATCH /__mockctl/chaos` with `{"error_rate": 50, "latency_ms": 200}`; invoke mock endpoint | Mock endpoint immediately reflects 200ms latency and 50% error rate without server restart |
| 300 | `TestServe_RealTime_SSE_Events_Stream_Integration` | Connect to `GET /__mockctl/events`; invoke `POST /orders` mock mutation | Pushes real-time `event: request` JSON containing request payload and 201 status code |
| 301 | `TestServe_Webhook_Asynchronous_Delivery_Exponential_Backoff` | Webhook subscriber returns 503 twice then 200; inspect request journal | Retries delivery after 500ms then 1000ms; succeeds on third attempt and records all attempts |
| 302 | `TestServe_ServerURL_Variable_CLI_Override` | Spec has `url: https://{env}.api.com`; start with `--server-var env=staging` | Resolves server base path template to `https://staging.api.com` overriding spec default |
| 303 | `TestServe_CORS_Allowed_Origins_Whitelist_Rejection` | Start with `--cors-origins "http://localhost:3000"`; send `Origin: https://evil.com` on `OPTIONS` | Preflight rejected with RFC 9110 403 Forbidden and `Access-Control-Allow-Origin` omitted |
| 304 | `TestServe_StaticDir_FallbackMIME_Wasm_Mjs` | Serve static `.wasm` and `.mjs` files on container without `/etc/mime.types` | Returns `application/wasm` and `text/javascript` rather than generic `application/octet-stream` |
| 305 | `TestServe_Process_PID_File_Lifecycle` | Start server with `--pid-file /tmp/test.pid`; check file contents; send SIGTERM | File contains valid current process PID on boot; file is cleanly removed after server shuts down |
| 306 | `TestServe_Custom_EnvFile_Precedence_Loading` | Supply `--env-file /tmp/custom.env` defining `MOCKCTL_PORT=9099`; verify bound port | Server binds port 9099 overriding default `.env` values |
| 307 | `TestServe_StrictMode_Numeric_Int32_Int64_Bounds_Rejection` | Send `{"count": 42.5}` and `{"id": 3000000000}` to `format: int32` endpoint in `--strict` mode | Returns RFC 9110 422/400 Validation Error for fractional float and integer overflow |
| 308 | `TestServe_TemplateMacro_ResponseHeader_Interpolation` | Spec defines `X-Correlation-ID: {{$request.header.X-Request-ID}}`; send request with `X-Request-ID: abc-123` | Response returns `X-Correlation-ID: abc-123` via dynamic template macro interpolation |
| 309 | `TestServe_RFC9112_Header_ControlChar_Sanitization` | Send request with header containing CRLF injection (`X-Injected: val\r\nSet-Cookie: evil`) | Request is immediately rejected with RFC 9110 400 Bad Request preventing smuggling/splitting |
| 310 | `TestServe_Route_Specificity_Static_Over_Param_Shadowing_Defense` | Spec has `/users/me` and `/users/{id}`; send `GET /users/me` across 20 randomized boots | Always invokes `/users/me` mock handler; never intercepted by `{id}` route |
| 311 | `TestServe_StrictMode_ECMA262_Regex_Lookaround_Compatibility` | Spec defines `pattern: '^(?=.*[a-z])(?=.*[A-Z]).{6,}$'`; send valid password in `--strict` mode | Validates payload without Go RE2 panic or 500 error; logs diagnostic DX warning if fallback used |
| 312 | `TestServe_Stateful_QueryParam_Schema_Default_AutoPopulation` | Spec defines `in: query` with `default: 20` for `limit` and `default: "active"` for `status`; send `GET /users` | Response slices exactly 20 items and filters `status: "active"` without client passing query params |
| 313 | `TestServe_QueryParam_Boolean_FlagStyle_Presence_Coercion` | Spec defines `active` as `type: boolean`; send `GET /users?active` and `GET /users?active=false` | First request coerces `active` to `true` with 200 OK; second request filters inactive records |
| 314 | `TestServe_RFC9110_ResponseHeader_CaseInsensitive_Deduplication` | Spec sets `X-Request-Id: 123`; CLI passes `--header "x-request-id: 456"`; verify response headers | Header is canonicalized to `X-Request-Id: 456` without duplicate conflicting wire lines |
| 315 | `TestServe_JSON_Large_Integer_Snowflake_Precision_UseNumber` | `POST /entities` with `{"id": 9007199254740993}`; query `GET /entities/9007199254740993` | Preserves exact 64-bit integer string without IEEE 754 float64 truncation (off-by-one bug) |
| 316 | `TestServe_StrictMode_MultipleOf_Float_Epsilon_Tolerance` | Send `{"price": 19.99}` to schema with `multipleOf: 0.01` in `--strict` mode | Accepts payload with 200 OK without Go binary float modulo inaccuracy |
| 317 | `TestServe_StrictMode_HTTP_Parameter_Pollution_Rejection` | Send `GET /users?id=123&id=456` where `id` is scalar `type: string` in `--strict` mode | Rejects request with RFC 9110 400 Bad Request detailing parameter pollution (CWE-235) |
| 318 | `TestServe_ReverseProxy_Forwarded_AbsoluteURL_Synthesis` | Send `POST /users` with `X-Forwarded-Proto: https` and `X-Forwarded-Host: api.company.com` | Created response returns `Location: https://api.company.com/users/1` and pagination `Link:` with https |
| 319 | `TestServe_StrictMode_Extended_StringFormats_Validation` | Validate `format: uri-reference` (`/users/42`), `format: duration` (`P3Y6M4D`), and `format: iri` | Correctly accepts valid relative paths, ISO 8601 durations, and IRIs in `--strict` mode |
| 320 | `TestServe_Stateful_MultiField_Compound_Sorting` | Query `GET /users?sort=status:asc,createdAt:desc` across mock collections | Sorts primarily by `status` and breaks ties using secondary `createdAt` timestamp |
| 321 | `TestServe_Deterministic_Collection_Shuffle_PreferHeader` | Send `GET /users` with `Prefer: shuffle` across repeated runs with identical `--seed` | Shuffles returned slice deterministically; results identical on repeat seed runs |
| 322 | `TestServe_RFC9110_URILength_Bounding_414URITooLong` | Send GET request with URI > 8192 bytes | Terminated immediately with RFC 9110 414 URI Too Long without router execution |
| 323 | `TestServe_UnixDomainSocket_Listener_Lifecycle` | Start server with `--socket /tmp/test_mock.sock`; connect via UDS client | Binds socket with 0660 permissions; serves requests; cleanly unlinks socket on exit |
| 324 | `TestServe_TemplateMacro_DeepNested_ArrayIndex_Resolution` | Payload has `{"order": {"items": [{"id": "item-99"}]}}`; macro echoes `{{$request.body.order.items[0].id}}` | Resolves and interpolates `item-99` accurately into response body |
| 325 | `TestServe_RFC9110_ContentNegotiation_Specificity_TieBreaking` | Client sends `Accept: application/*;q=0.9, application/json;q=0.9` | Specific subtype `application/json` wins over wildcard `application/*` on identical q weight |
| 326 | `TestServe_Stateful_Schema_PrimaryKey_VendorExtension` | Spec declares `x-primary-key: "sku"` on schema; mutate with `PUT /inventory/SKU-456` | In-memory store indexes and identifies entity by `sku` rather than generic path parameter |
| 327 | `TestServe_FakeGenerator_PropertyLevel_Default_Precedence` | Spec defines `role: { type: string, default: "member" }` without example; generate mock response | Emits `"member"` rather than random gofakeit string in Tier 8 fallback response |
| 328 | `TestServe_QueryParam_SingularToArray_AutoWrapping` | Query parameter schema defines `type: array`; client sends singular scalar `?tags=urgent` | Auto-wraps into `[]string{"urgent"}`; passes `--strict` validation and filters correctly |
| 329 | `TestServe_RFC9110_IfModifiedSince_FutureDate_ClockSkew_200OK` | Client sends `If-Modified-Since` timestamp in future (> 1s server clock skew) | Header ignored per RFC 9110 Section 13.1.3; returns 200 OK with full body rather than 304 |
| 330 | `TestServe_OpenAPI_ResponseHeaders_SchemaSynthesis` | Spec declares `responses[200].headers` with schemas (int, enum, uuid); issue GET request | Generated response contains valid synthesized headers conforming to schemas and exposed in CORS |
| 331 | `TestServe_Stateful_Collection_BulkDelete_QueryFilter` | Issue `DELETE /orders?status=cancelled` across stateful collections with active and cancelled orders | Atomically deletes only cancelled orders; returns 200 OK with deletion count and remaining records intact |
| 332 | `TestServe_OpenAPI_String_Pattern_ReverseRegex_MockGeneration` | Spec defines `pattern: '^[A-Z]{3}-[0-9]{4}$'` on string schema; request mock response | Generated fake data value strictly matches regex pattern without violating client-side validators |
| 333 | `TestServe_Stateful_MaxCollectionRecords_Limit_507` | Start server with `--max-collection-records 5`; attempt to insert 6th record in stateful collection | 6th insertion rejected with RFC 9110 507 Insufficient Storage, preventing unbounded memory growth |
| 334 | `TestServe_Stateful_Relational_Embed_And_Expand_Query` | Request `GET /posts/1?_embed=comments` and `GET /comments/101?_expand=post` | Inlines matching comments array in post, and inlines parent post object in comment |
| 335 | `TestServe_OpenAPI_Schema_XFaker_Extension_Synthesis` | Schema property declares `x-faker: "phone.number"`; generate mock response | Emits realistic telephone number string matching gofakeit Phone format without failing client mask |
| 336 | `TestServe_RFC9110_Global_Unsupported_Verb_501NotImplemented` | Send request with unrecognized HTTP verb `PROPFIND /users` | Immediately terminates with RFC 9110 501 Not Implemented and supported methods payload |
| 337 | `TestServe_W3C_ServerTiming_Header_Integration` | Start server with `--server-timing`; issue API request | Response sets `Server-Timing` header with route/validate/db/synth/total metrics exposed in CORS |
| 338 | `TestServe_Stateful_Preloaded_Fixture_Schema_Validation_OnBoot` | Start server with `--strict --state-file corrupted.json` with missing required field | Server startup fails immediately with Exit Code 1 detailing exact collection and index violations |
| 339 | `TestServe_LenientBasePath_DualRoute_Mounting` | Spec defines `servers[0].url: /api/v1`; start with `--lenient-base-path` | Both `GET /api/v1/users` and `GET /users` return identical mock data and mutate same state |
| 340 | `TestServe_Stateful_SoftDelete_Lifecycle_And_AutoExclusion` | Schema defines `deletedAt`; issue `DELETE /users/1`; subsequent `GET /users` excludes record | Soft-deleted record excluded from list; direct GET returns 404; `?include_deleted=true` includes record |
| 341 | `TestServe_HTTP_AcceptLanguage_MultiLocale_MockSynthesis` | Send `GET /users` with `Accept-Language: de-DE, de;q=0.9` | Synthesizes authentic German names, cities, and street addresses without schema failure |
| 342 | `TestServe_Multipart_Nested_JSON_Part_Deserialization` | Multipart upload with part `metadata` having `contentType: application/json` | Deserializes JSON string into map; passes schema validation for `type: object` and ingests into state |
| 343 | `TestServe_TrustedProxies_CIDR_AntiSpoofing_Guard` | Remote socket sending `X-Forwarded-For: 127.0.0.1` when RemoteAddr not in `--trusted-proxies` | Strips forwarded header; remote IP enforced; management endpoints require `--admin-token` (CWE-290 Defense) |
| 344 | `TestServe_Stateful_Relational_FK_OnUpdate_Policies` | Parent entity defines `onUpdate: cascade` and `onUpdate: restrict`; update parent primary key | Cascades PK mutation to child foreign keys when cascade configured; blocks with 409 Conflict when restrict |
| 345 | `TestServe_RFC9110_304_Representation_Header_Cleansing` | Send GET request with `If-None-Match` matching entity ETag | Returns 304 Not Modified; Content-Type and Content-Length unconditionally omitted; body is exactly 0 bytes |
| 346 | `TestServe_RFC7240_Prefer_Return_Minimal_And_Representation` | Send `POST /users` with `Prefer: return=minimal` and `Prefer: return=representation` | Minimal returns 204/0 bytes with `Preference-Applied: return=minimal`; Representation returns full entity body |
| 347 | `TestServe_Stateful_RFC6902_JSONPatch_Copy_And_Move` | `PATCH /users/1` with ops `copy` (from billing to shipping) and `move` (from temp to name) | Correctly copies and moves values across record fields atomically; invalid `from` rolls back with 422 |
| 348 | `TestServe_TemplateMacro_Relative_Time_Math_Offset` | Payload template has `{{$now + 7d}}` and `{{$now - 1h}}` | Resolves future and past RFC 3339 timestamps relative to current time within expected duration bounds |
| 349 | `TestServe_Stateful_Preloaded_Fixture_Macro_Interpolation` | Preloaded fixture contains `createdAt: "{{$now - 1d}}"` and `expiresAt: "{{$now + 30d}}"` | Pre-processes macros on boot; records in memory have fresh dynamic timestamps satisfying validity checks |
| 350 | `TestServe_Management_Overrides_OperationId_Targeting` | Call `POST /__mockctl/overrides` with `{"operation_id": "getUserById", "status": 202}` | Resolves route to `GET /users/{id}` from spec; subsequent request returns 202 status code |
| 351 | `TestServe_StrictMode_OpenAPI_XEnumVarNames_Coercion` | Schema has `enum: [0, 1]` with `x-enum-varnames: [Inactive, Active]`; send `{"status": "Active"}` | Coerces symbolic name `"Active"` to `1` in `--strict` mode without type mismatch error |
| 352 | `TestServe_Stateful_Atomic_Field_Increment_And_Decrement` | Send `PATCH /posts/1?_inc=views:1` and body with `{"$dec": {"stock": 2}}` | Under mutex lock, increments views by 1 and decrements stock by 2 without race conditions |
| 353 | `TestServe_SecurityHeaders_Profile_And_HSTS_Simulation` | Start server with `--security-headers --hsts`; request mock endpoint | Response contains `Strict-Transport-Security`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy` |
| 354 | `TestServe_Negotiated_MediaType_Scoped_Example_Resolution` | Spec defines `application/json` and `application/xml` both with example `std`; request with `Accept: application/xml` | Resolves XML example markup strictly without returning unmarshaled JSON representation |
| 355 | `TestServe_Transparent_Gzip_StateFile_Ingestion_And_Export` | Preload compressed `--state-file fixture.json.gz`; trigger shutdown auto-save | Transparently decompresses on startup and writes valid gzip compressed stream on auto-save |
| 356 | `TestServe_W3C_ClearSiteData_Dynamic_Header_Injection` | Send request with `Prefer: clear-site-data="cache, cookies, storage"` | Response sets W3C compliant `Clear-Site-Data: "cache", "cookies", "storage"` header exposed in CORS |
| 357 | `TestServe_StrictMode_QueryParam_AllowReserved_False_Rejection` | Parameter defines `allowReserved: false`; send unencoded reserved chars `?url=https://api.com` in `--strict` | Rejected with RFC 9110 400 Bad Request detailing unencoded reserved character violation |
| 358 | `TestServe_Protocols_RFC9110_Multipart_Byte_Range_Requests` | Send `Range: bytes=0-10, 20-30` to PDF mock endpoint | Returns 206 Partial Content with `multipart/byteranges; boundary=...` and separate Content-Range parts |
| 359 | `TestServe_Management_OpenAPI31_Inbound_Webhook_Receiver_And_Journal` | Post event to `POST /__mockctl/webhooks/receive/orderCreated` with payload and HMAC header | Validates payload against OpenAPI 3.1 webhook schema, checks HMAC signature, records in journal |
| 360 | `TestServe_StrictMode_Multipart_ReadOnly_Field_Rejection` | In `--strict` mode, post `multipart/form-data` with text field `fileId` marked `readOnly: true` | Terminated with RFC 9110 422 Unprocessable Entity detailing readOnly violation |
| 361 | `TestServe_TemplateMacro_Math_Expressions_Evaluation` | Mock response contains macro `{{$math.add $request.body.subtotal $request.body.tax}}` | Evaluates arithmetic sum and renders as unquoted JSON number in response |
| 362 | `TestServe_Stateful_FullTextSearch_Relevance_Scoring_Rank` | Query collection with `?q=laptop`; item A has "laptop" in title, item B has "laptop" in body | Item A is ranked first with higher `_score` descending in response results |
| 363 | `TestServe_Lifecycle_POSIX_SIGUSR2_Zero_Downtime_Socket_Handoff` | Send SIGUSR2 to server process on POSIX system | Child process inherits socket listener, serves request on same port, parent drains cleanly |
| 364 | `TestServe_Protocols_RFC9110_IfRange_Validation_And_Fallback` | Send `Range: bytes=0-10` with matching and mismatched `If-Range` header | Returns 206 on ETag match; falls back to 200 OK with full representation on ETag mismatch |
| 365 | `TestServe_Protocols_SSE_Comment_Heartbeat_Keeps_Alive` | Connect to streaming endpoint with `--sse-heartbeat 1s`; idle for 2 seconds | Emits `: ping\n\n` comment frames resetting proxy timers without triggering onmessage handlers |
| 366 | `TestServe_StrictMode_SafeMethod_StateMutation_Rejection` | Send `GET /users/1?_inc=views:1` with mutation payload in `--strict` mode | Rejected with RFC 9110 405/400 Bad Request; guarantees safe methods remain strictly read-only |
| 367 | `TestServe_Stateful_Collection_Aggregate_And_GroupBy_Metrics` | Query `GET /orders?_aggregate=sum:amount,avg:rating&_groupBy=status` | Returns calculated sum, avg, count and grouped bins under read lock in response envelope |
| 368 | `TestServe_Stateful_Pagination_MaxPageSize_Clamping` | Request `GET /users?limit=999999` with `--max-page-size 50` | Clamps returned slice to 50 records; response sets `X-Mockctl-Warning: Page size limit clamped` |
| 369 | `TestServe_StrictMode_QueryParam_StyleForm_ExplodeFalse_Object` | Query parameter has schema `type: object`; send `?filter=status,active,priority,high` | Deserializes alternating comma tuples into map; passes strict validation and filters collection |
| 370 | `TestServe_Protocols_RFC9110_Chunked_Trailer_Headers` | Stream chunked response with `TE: trailers`; verify `Trailer:` header | Flushes dynamic `X-Checksum-SHA256` and `Server-Timing` trailer metadata after body stream completion |
| 371 | `TestServe_StrictMode_OpenAPI31_DynamicRef_And_DynamicAnchor` | Schema defines recursive AST node with `$dynamicAnchor` & `$dynamicRef` | Validates recursive multi-level payload against dynamic scope without false 422 rejection |
| 372 | `TestServe_Management_OAuth2_Token_Issuer_And_Strict_Auth` | Call `POST /__mockctl/oauth/token` with `client_credentials`; call protected route | Returns valid Bearer token; subsequent request with issued token passes `--strict` security scope checks |
| 373 | `TestServe_TemplateMacro_Conditional_If_Expression_Evaluation` | Mock payload contains `{{$if (eq $request.query.role "admin") "SUPER" "USER"}}` | Evaluates condition dynamically; returns `"SUPER"` when `?role=admin` and `"USER"` otherwise |
| 374 | `TestServe_Stateful_Relational_Child_Attribute_Filtering` | Query `GET /users?_has=orders&orders.status=pending` | Returns only parent users possessing child orders with `status=pending` via sub-query join |
| 375 | `TestServe_Protocols_RFC8297_103_Early_Hints_Simulation` | Request endpoint with `Prefer: early-hints` and `--delay 200ms` | Flushes `103 Early Hints` with preload `Link` immediately; follows with `200 OK` after delay |
| 376 | `TestServe_StrictMode_PathParam_StyleSimple_Array_And_Object` | Send path `/users/1,2,3` and `/users/role,admin` matching `style: simple` schemas | Deserializes comma segments into typed slice and map; passes strict validation and routing |
| 377 | `TestServe_Protocols_SSE_Route_Broadcast_To_Active_Clients` | Client connects to `/stream`; POST to `/__mockctl/events/broadcast?route=/stream` | Active client receives live SSE frame immediately with matching event name and JSON data |
| 378 | `TestServe_Management_Webhook_DeadLetterQueue_DLQ_Lifecycle` | Webhook fails 3 retries; check `GET /__mockctl/webhooks/dlq` then call retry endpoint | Event is present in DLQ with error history; retry re-attempts delivery and purges on success |
| 379 | `TestServe_TemplateMacro_Atomic_Sequence_Counter_Evaluation` | Mock template has `"INV-{{$seq 'inv' 100 1}}"`; trigger 3 sequential requests | Generates `"INV-100"`, `"INV-101"`, and `"INV-102"` without collisions or duplicates |
| 380 | `TestServe_Protocols_RFC9111_Cache_Age_And_SWR_Simulation` | Send request with `Prefer: age=120, cache-control="max-age=60, stale-while-revalidate=120"` | Sets `Age: 120` and custom Cache-Control header exposed in CORS for SWR client testing |
| 381 | `TestServe_Stateful_MultiCollection_Atomic_Transaction_Rollback` | Call `POST /__mockctl/tx` with 2 valid ops and 1 failing op (negative stock) | Transaction aborts with 422; verifies zero mutations committed across all target collections |
| 382 | `TestServe_Protocols_OpenAPI_MediaType_Parameter_Negotiation` | Request `Accept: application/json; version=2.0`; spec defines V1 and V2 schemas | Returns exact V2 schema representation matching version parameter; sets Content-Type with version |
| 383 | `TestServe_Stateful_FullTextSearch_Highlighting_And_Snippets` | Query collection with `?q=laptop&_highlight=true&_snippet=description:40` | Response contains `_highlightResult` with `<mark>laptop</mark>` tags and truncated contextual snippet |
| 384 | `TestServe_TemplateMacro_Crypto_Hash_And_Base64_Encoding` | Mock payload contains `{{$hash.sha256 $request.body.token}}` and `{{$base64.encode $request.body.id}}` | Evaluates dynamic SHA-256 hash and Base64 encoded string in response matching input values |
| 385 | `TestServe_Stateful_ValidateMutations_Flag_Enforcement` | Start with `--validate-mutations`; send invalid payload to `POST /users` | Rejects mutation with RFC 9110 422; verifies in-memory state store remains clean and uncorrupted |
| 386 | `TestServe_Stateful_Relational_Cascading_SoftDelete_And_Restore` | Soft-delete parent with `?cascade=true`; then call `POST /parents/1/restore?cascade=true` | Child records receive deletedAt on parent delete, and are atomically restored on parent cascade restore |
| 387 | `TestServe_Management_Webhook_DualSecret_Rotation_Signatures` | Configure `--webhook-secret new_key --webhook-secret-old old_key`; trigger webhook | Outbound webhook header contains both signatures `sha256=<new>, sha256=<old>` for rotation testing |
| 388 | `TestServe_CORS_Dynamic_Wildcard_Subdomain_Origin_Matching` | Configure `--cors-origins "*.staging.app.com"`; request with `Origin: https://pr-42.staging.app.com` | Origin matches glob; reflects origin in `Access-Control-Allow-Origin` and sets `Vary: Origin` |
| 389 | `TestServe_Stateful_GeoSpatial_Near_Radius_And_BBox_Filtering` | Query `GET /stores?_near=37.7749,-122.4194,10` and `GET /stores?_bbox=-123,37,-122,38` | Returns stores within 10km sorted by `_distance_km ASC`; bbox matches latitude/longitude bounds |
| 390 | `TestServe_TemplateMacro_Array_Repeat_And_Each_Iteration` | Template contains `{{#repeat 3}} {"id": {{@index}}} {{/repeat}}` and `{{#each $request.body.ids}}` | Renders 3-item array with indices 0..2 and maps request array elements into response |
| 391 | `TestServe_Management_Named_Snapshot_Tag_And_Restore` | Create snapshot `tagA`; mutate collection; restore `tagA` via `POST /__mockctl/snapshots/tagA/restore` | State reverts instantly to checkpoint tagA; subsequent GET returns pre-mutation records |
| 392 | `TestServe_Protocols_Synthetic_File_Streaming_And_Throttling` | Request binary route with `Prefer: download-size=1MB, download-speed=512kbps` | Streams exactly 1MB synthetic bytes paced at 512kbps rate; sets Content-Length with zero disk I/O |
| 393 | `TestServe_Protocols_RFC9111_Client_NoCache_Conditional_Bypass` | Send `If-None-Match: "etag"` with `Cache-Control: no-cache` (Hard Refresh) | Bypasses 304 Not Modified; serves fresh 200 OK full representation with Content-Length |
| 394 | `TestServe_Protocols_RFC9110_AcceptCharset_ISO88591_Transcoding` | Request `Accept-Charset: iso-8859-1`; verify response encoding | Transcodes payload to ISO-8859-1 bytes; sets `Content-Type: application/json; charset=iso-8859-1` |
| 395 | `TestServe_StrictMode_ServerVariable_Enum_Validation` | Spec defines `env: enum[prod, staging]`; pass `--server-var env=invalid` in `--strict` | Fails server boot with Exit Code 2 detailing permitted enum values; rejects invalid Host |
| 396 | `TestServe_Management_Schema_Migrate_Rename_And_Backfill` | Call `POST /__mockctl/schema/migrate` with rename `name->fullName` and backfill `status` | Migrates collection records under write lock; subsequent GET returns updated fields |
| 397 | `TestServe_Protocols_MultiHop_Redirect_Chains_And_Loops` | Request with `Prefer: redirect-hops=3` and `Prefer: redirect-loop=true` | Chains 3 sequential 302 redirects to final 200 OK; loop alternates circular redirects |
| 398 | `TestServe_TemplateMacro_Math_Pct_Mod_And_Abs_Evaluation` | Template contains `{{$math.pct 200 15}}`, `{{$math.mod 10 3}}`, `{{$math.abs -42}}` | Emits unquoted numbers `30.00`, `1`, and `42` in mock response JSON payload |
| 399 | `TestServe_Management_Webhook_Verify_Assertion_Gate` | Trigger payment mutation; call `GET /__mockctl/webhooks/verify?event=paymentSucceeded&timeout=2s` | Blocks synchronously on channel until webhook dispatches; returns 200 OK on match |
| 400 | `TestServe_Protocols_RFC9110_AcceptEncoding_Quality_And_Forbidden_Rejection` | Request `Accept-Encoding: identity;q=0, *;q=0`; server has no compression | Returns RFC 9110 406 Not Acceptable detailing forbidden identity encoding |
| 401 | `TestServe_StrictMode_OpenAPI31_Discriminator_Default_Fallback` | Event payload has unmapped `eventType: "custom.action"`; schema has `x-discriminator-default` | Validates against BaseEvent fallback schema without 422 error; logs fallback telemetry |
| 402 | `TestServe_Stateful_Secondary_Index_Lookup_Acceleration` | Schema defines `x-index: true` on `customerId`; query collection with `?customerId=cust_1` | Uses in-memory index table for O(1) hash lookup; returns matching records accurately |
| 403 | `TestServe_Management_OAuth2_Token_Introspection_RFC7662` | Call `POST /__mockctl/oauth/introspect` with valid token issued by mock server | Returns 200 OK with `active: true`, granted scopes, client_id, and exp timestamp |
| 404 | `TestServe_TemplateMacro_UUIDv7_ShortUUID_And_NilUUID` | Template contains `{{$uuid.v7}}`, `{{$uuid.short}}`, and `{{$uuid.nil}}` | Emits time-ordered UUIDv7, 22-char Base58 short UUID, and standard nil UUID string |
| 405 | `TestServe_Stateful_Atomic_Array_Push_Unshift_And_Pull` | Send PATCH with `{"$push": {"tags": "v1"}}` and `{"$pull": {"tags": "deprecated"}}` | Modifies array fields atomically under write lock without lost updates in parallel runs |
| 406 | `TestServe_Protocols_TokenBucket_RateLimiter_And_429_Emission` | Configure `--rate-limit 10 --rate-limit-burst 5`; send burst of 15 rapid requests | First 5 pass; subsequent requests return RFC 9110 429 with RFC 9264 headers and Retry-After |
| 407 | `TestServe_TemplateMacro_Faker_Direct_Invocation_Evaluation` | Template contains `{{$faker.internet.email}}` and `{{$faker.name.fullName "de"}}` | Synthesizes realistic email and German name strings matching requested faker methods |
| 408 | `TestServe_Management_Relational_Orphan_Detection_Audit` | Delete parent user directly; query `GET /__mockctl/relations/orphans` | Detects orphaned child order referencing deleted user ID; returns integrity violation report |
| 409 | `TestServe_Management_Webhook_Vendor_Signature_Profiles` | Configure `--webhook-format stripe`; trigger webhook event | Outbound webhook header contains `Stripe-Signature: t=...,v1=...` with timestamped HMAC |
| 410 | `TestServe_Protocols_CaseInsensitive_Route_Path_Matching` | Start with `--case-insensitive-routes`; send request to `/API/v1/Users` | Maps to spec route `/api/v1/users`; preserves path parameter casing and returns 200 OK |
| 411 | `TestServe_StrictMode_OpenAPI31_NonNullable_Property_Rejection` | Schema has `type: "string"` (non-nullable); send `{"name": null}` in `--strict` mode | Rejected with RFC 9110 422 Unprocessable Entity detailing non-nullable constraint violation |
| 412 | `TestServe_Stateful_Hierarchical_Tree_And_Depth_Traversal` | Seed parent-child records; query `GET /categories?_tree=true&_depth=3` | Stitches records into nested `children` arrays; caps recursion safely on cyclic links |
| 413 | `TestServe_TemplateMacro_Regex_Replace_And_Match_Evaluation` | Response template uses `{{$regex.replace "[^0-9]" "" $request.body.phone}}` and `{{$regex.match "^[A-Z]{3}" $request.body.sku}}` | Replaces non-digits in phone and returns boolean true for valid SKU pattern |
| 414 | `TestServe_Protocols_RFC9530_Digest_Header_Validation` | Send request with valid vs corrupted `Digest: sha-256=...` in `--strict` mode | Valid digest succeeds with 200 OK; corrupted digest returns RFC 9110 400 Bad Request |
| 415 | `TestServe_Protocols_AllowedHosts_Domain_Allowlisting_421` | Start server with `--allowed-hosts "api.local,localhost"`; send request with `Host: evil.com` | Request rejected with RFC 9110 421 Misdirected Request; valid host succeeds |
| 416 | `TestServe_Stateful_Natural_Key_UpsertBy_Field` | Post existing email to `POST /users?_upsert_by=email`, then new email | Updates existing entity preserving primary key with 200 OK; inserts new entity with 201 Created |
| 417 | `TestServe_Stateful_Ephemeral_Record_TTL_Expiration` | Insert record with `?_ttl=100ms`; query immediately vs after 150ms sleep | Query immediately returns 200 OK; query after TTL expiration returns RFC 9110 404 Not Found |
| 418 | `TestServe_Stateful_Sparse_Fieldsets_Dynamic_Masking` | Query collection with `?_fields=id,name,profile.role` | Returns only requested attributes and preserves primary key; unrequested attributes stripped |
| 419 | `TestServe_TemplateMacro_URLEncode_And_Decode_Evaluation` | Template contains `Location: /auth?next={{$url.encode $request.query.url}}` | Produces valid RFC 3986 percent-encoded URI; decoding restores original URL |
| 420 | `TestServe_TemplateMacro_Time_Arithmetic_Add_And_Format` | Template uses `{{$time.add "+72h"}}` and `{{$time.format "2006-01-02" ($time.add "+24h")}}` | Evaluates accurate future timestamp offset and formats matching designated layout |
| 421 | `TestServe_TemplateMacro_Math_RandomInt_And_RandomFloat` | Template uses `{{$math.randomInt 10 50}}` and `{{$math.randomFloat 5.0 15.0 2}}` | Synthesizes numbers strictly within specified ranges; deterministic under `--seed` |
| 422 | `TestServe_Stateful_Compound_MultiField_Sorting_TieBreaking` | Query `GET /users?_sort=role:asc,created_at:desc,name:asc` across 10 records | Accurately sorts by primary role, breaks ties by creation date, and breaks secondary ties by name |
| 423 | `TestServe_Stateful_Random_Sampling_FisherYates_Seeded` | Collection has 20 items; query `GET /items?_sample=5` with `--seed 42` | Returns exactly 5 distinct items; repeat request yields identical reproducible sample |
| 424 | `TestServe_QueryParam_Aliases_XAliases_Mapping` | Parameter defines `x-aliases: ["searchTerm"]`; send `GET /items?searchTerm=phone` | Maps to canonical `q` parameter, passes `--strict` validation, and filters collection |
| 425 | `TestServe_Outbound_Response_Header_Suppression` | Start server with `--suppress-headers "Server,X-Mockctl-Version"`; inspect response | Both headers are stripped from outbound response; other headers intact |
| 426 | `TestServe_Stateful_Grouped_Aggregation_Pagination` | Collection has 20 categories; query `?_groupBy=category&_limit=5&_page=2` | Returns second page of 5 category bins with `total_groups: 20` pagination metadata |
| 427 | `TestServe_TemplateMacro_String_Slugify_Truncate_Casing` | Template uses `{{$string.slugify "Hello World!"}}` and `{{$string.truncate 5 "..." "abcdefgh"}}` | Produces `"hello-world"` and `"abcde..."` in mock response payload |
| 428 | `TestServe_StrictMode_Compound_Security_Logical_AND_Evaluation` | Endpoint requires `ApiKeyAuth` AND `OAuth2`; request only supplies Bearer token | Rejected in `--strict` mode with RFC 9110 401 Unauthorized detailing missing ApiKeyAuth |
| 429 | `TestServe_Stateful_Relational_Cascade_MaxDepth_And_Cycle_Guard` | Collections have circular cascade links A -> B -> A; trigger `DELETE /a/1` | Aborts cascade safely, rolls back transaction, and returns RFC 9110 409 Conflict |
| 430 | `TestServe_Stateful_Entity_History_Revision_Audit_Trail` | Create entity, update via PATCH, query `GET /__mockctl/history/users/1` | Returns revisions array with 2 versions, delta changes, and complete snapshots |
| 431 | `TestServe_TemplateMacro_Array_Join_Contains_Reverse_Length` | Template uses `{{$array.join ", " $request.body.tags}}` and `{{$array.contains "admin" $request.body.roles}}` | Synthesizes joined string and evaluates boolean containment accurately |
| 432 | `TestServe_Stateful_Compound_Uniqueness_XUniqueTogether_409` | Schema defines `x-unique-together: [["email", "orgId"]]`; post 2 records with matching tuple | First succeeds with 201 Created; second rejected with RFC 9110 409 Conflict |
| 433 | `TestServe_TemplateMacro_Boolean_Logic_And_Or_Not` | Template uses `{{$bool.and (gte 10 5) (eq "A" "A")}}` and `{{$bool.not false}}` | Evaluates nested compound truthiness; returns boolean true in unquoted JSON |
| 434 | `TestServe_TemplateMacro_Object_Merge_Keys_HasKey` | Template uses `{{$object.merge $defaults $request.body}}` and `{{$object.hasKey "token" $request.body}}` | Merges objects deeply and evaluates property key existence boolean |
| 435 | `TestServe_StrictMode_Reject_Deprecated_Properties_Flag_422` | Start with `--reject-deprecated-properties`; send body containing `deprecated: true` property | Terminated with RFC 9110 422 Unprocessable Entity detailing deprecated field violation |

---

## 🚦 17. Definition of Done (DoD) Checklist

> **Local verification status (2026-12-24, non-CI):** feature checklist items below are checked against the implemented code and a green local `go test ./... -count=1` (includes `goleak` via `internal/app/serve_harness_test.go`), `go vet ./...`, and `gofmt`.
> **Intentionally left unchecked (CI-only):** `go test -race` data-race gate, `golangci-lint`, `gosec`, and GitHub Actions workflow checks were not run locally.

- [x] `mockctl serve <spec>` starts an HTTP server serving mock endpoints directly at root or detected base path.
- [x] `mockctl run <spec>` alias executes identically.
- [x] Remote HTTP/HTTPS URLs (`mockctl serve https://...`) load and serve cleanly with 10s fetch timeout.
- [x] `--dry-run` validates spec, verifies relative `$ref`s, prints route table, and exits with code 0 without binding port.
- [x] If requested port is busy, automatically warns and assigns the next free port without failing.
- [x] When `-p 0 -q` is used, prints single clean URL (`http://127.0.0.1:<port>`) for parent test runner capture.
- [x] Dual-stack binding supports `127.0.0.1` and `localhost` preventing Node.js 18+ `ECONNREFUSED`.
- [x] Dynamic server `WriteTimeout` accommodates configured chaos latency without socket starvation.
- [x] Trailing slash requests (`/users/`) normalize to route path (`/users`) without 404 errors.
- [x] Spec auto-discovery follows 9-candidate precedence (`.yaml`, `.yml`, `.json` for `openapi`, `api`, and `swagger`).
- [x] Multi-file specs with relative `$ref`s resolve properly with circular reference recursion protection.
- [x] OpenAPI 3.x `servers[0].url` template variables (e.g. `{env}`) substitute default values before base path detection.
- [x] Collections pre-seed 3–5 items by default, and `--empty` starts with an empty array.
- [x] Stateful collections support dynamic primary keys (`id`, `userId`, `orderNumber`) and pagination slicing (`?page=1&limit=10`).
- [x] Stateful collections support field sorting (`?sort=field&order=asc|desc`).
- [x] Query parameter filtering applies loose type coercion for numeric and boolean fields.
- [x] In-memory state mutations support `multipart/form-data` and batch JSON array ingestion (`[...]`).
- [x] Stateful `POST` resource creation sets RFC 9110 `Location: <resource>/<newId>` response header.
- [x] Schema generator strips `writeOnly: true` properties from mock responses, guarding passwords.
- [x] In `--strict` mode, string formats (`email`, `uuid`, `date-time`) are validated with `400 Bad Request` on failure.
- [x] In `--strict` mode, unmatched payload types return RFC 9110 `415 Unsupported Media Type`.
- [x] In `--strict` mode, schemas with `nullable: true` or `type: ["string", "null"]` accept `null` values without error.
- [x] Conditional requests matching `If-None-Match` return RFC 9110 `304 Not Modified` with zero body.
- [ ] Concurrent stateful operations are 100% thread-safe under `sync.RWMutex` with 0 data races. *(CI-only: `go test -race` not run locally)*
- [x] Mock responses set anti-caching headers (`Cache-Control: no-cache, no-store, must-revalidate`, `Pragma`, `Expires`).
- [x] Operations with `deprecated: true` set RFC 8594 `Deprecation: @true` header and render yellow log badge.
- [x] Gateway accurately handles server-wide capability probes (`OPTIONS *`) with `204 No Content`.
- [x] Configurable request body limit (`--max-body-bytes`) protects memory with 10MB default.
- [x] Automatic Gzip compression enabled when client requests `Accept-Encoding: gzip` (configurable via `--no-gzip`).
- [x] Automatic `HEAD` method support enabled for all `GET` routes via `middleware.GetHead`.
- [x] Strict RFC 9110 `204 No Content` implementation: zero body bytes and header omission.
- [x] CORS middleware sets `Access-Control-Expose-Headers` for `X-Mockctl`, `Location`, `ETag`, `X-Mockctl-Latency`, and `Allow`.
- [x] `--no-cors` flag and `MOCKCTL_NO_CORS` environment variable disable CORS headers when required.
- [x] OpenAPI spec-defined response headers (e.g. `X-Total-Count`) are extracted and set in mock responses.
- [x] Wildcard/catch-all path parameters (`{proxy+}` / `{path*}`) map to Chi wildcard routes (`/*`).
- [x] RFC 7240 `Prefer: code=XXX` headers dynamically override status codes per-request.
- [x] URL query parameter overrides (`?__code=XXX`, `?__example=XXX`) dynamically override status codes in browser.
- [x] RFC 9110 compliant: Method mismatch returns `405 Method Not Allowed` with `Allow` header.
- [x] In `--strict` mode, missing required headers (`in: header`) return `400 Bad Request`.
- [x] In `--strict` mode, endpoints with OpenAPI `security:` return `401 Unauthorized` when credentials are absent.
- [x] Operations with OpenAPI `default:` response block fall back to that schema when unmapped error occurs.
- [x] Schema generator resolves `allOf` by deep property merging and renders first variant for `oneOf`/`anyOf`.
- [x] Explicit XST security guard rejects `TRACE` and `CONNECT` methods with `405 Method Not Allowed`.
- [x] Binary endpoints (`image/*`, `application/pdf`) return valid dummy binary bytes.
- [x] Responsive banner renders compact layout on Termux/mobile screens (< 70 cols) and full box on desktop.
- [x] Listens for `syscall.SIGWINCH` to dynamically adapt terminal layout on mobile phone rotation.
- [x] Pressing `c` in interactive TTY raw mode clears log screen and re-renders banner cleanly.
- [x] Top-level panic recovery guarantees terminal settings are restored even upon unhandled panic.
- [x] Live access logs support ANSI pretty formatting and structured single-line JSON (`--log-format json`).
- [x] In `--verbose` mode, request and response body logging safely truncates at 2KB.
- [x] In `--verbose` and JSON logs, sensitive headers (`Authorization`, `Cookie`, `X-Api-Key`) are automatically redacted.
- [x] Transparent request body decompression (`Content-Encoding: gzip/deflate`) operates before validation and state ingestion.
- [x] In `--strict` mode, unmatchable client `Accept` headers return RFC 9110 `406 Not Acceptable`.
- [x] `PATCH` operations implement RFC 7396 JSON Merge Patch (null removes property; URI primary key immutable).
- [x] Chaos delay wait loops observe `r.Context().Done()` to prevent lingering goroutine leaks upon early client aborts.
- [x] In `--strict` mode, parameters marked `in: cookie` are validated with `400 Bad Request` if missing.
- [x] Stateful nested sub-resources (`/parents/{parentId}/children`) link foreign keys on `POST` and scope queries on `GET`.
- [x] Cross-platform `$ref` path normalization (`filepath.ToSlash`) prevents Windows backslash resolution failures.
- [x] In `--strict` mode, validation errors return `422 Unprocessable Entity` when defined in spec, otherwise `400 Bad Request`.
- [x] Stateful mutations automatically inject schema `default:` values for omitted optional fields.
- [x] Empty collections and zero-match query results serialize as JSON `[]`, never `null`.
- [x] Dynamic mock generation enforces a recursion depth limit of 3 for self-referential schemas.
- [x] In `--strict` mode, numeric, string, and array constraints (`min`, `max`, `pattern`, `minLength`, `uniqueItems`) are validated.
- [x] Query parameter parser supports comma-delimited, repeated, bracketed (`tags[]=`), and DeepObject (`filter[k]=`) syntax.
- [x] Generated timestamps for `date-time` format adhere to strict RFC 3339 UTC notation (`...Z`), and `date` to `YYYY-MM-DD`.
- [x] CORS preflight responds with `Access-Control-Allow-Private-Network: true` when requested by Chrome.
- [x] Stateful collections support case-insensitive global full-text search via `?q=` and `?search=`.
- [x] Paginated queries compute and inject `X-Total-Count` and RFC 8288 `Link` navigation headers.
- [x] Management endpoints `GET /__mockctl/state` and `POST /__mockctl/state` export and live-restore in-memory state.
- [x] In `--strict` mode, polymorphic schemas with `discriminator` resolve mappings and validate against specific variants.
- [x] Piped standard input (`mockctl serve -`) streams spec from `os.Stdin` and disables file watching.
- [x] Pressing `?` or `h` in interactive TTY raw mode toggles keyboard shortcuts help overlay.
- [x] Repeatable `--header` flag injects custom static headers across all mock responses.
- [x] Utility endpoints (`/__mockctl/health`, `spec`, `routes`, `reset`) are fully functional.
- [x] Resetting state (`POST /__mockctl/reset` or `s` hotkey) re-seeds fake data PRNG for 100% deterministic test continuity.
- [x] Non-browser HTTP requests without `Origin` header are handled cleanly without blank CORS headers.
- [x] `--watch` hot-reloads valid changes without restarting TCP socket listener (zero-downtime keep-alive).
- [x] `--watch` tolerates YAML syntax errors or temporary file deletion without crashing.
- [x] `--seed` generates 100% deterministic, reproducible mock data for automated frontend tests.
- [x] `--delay`, `--jitter`, `--error-rate`, and `--error-code` accurately simulate real-world network failures.
- [x] `--static` mode disables state mutations for idempotent testing.
- [x] Safe TTY raw mode clean restore upon exit (`Ctrl+C` or `q`) and non-interactive `io.EOF` busy-loop guard.
- [x] Cross-platform portable signal traps (`os.Interrupt`, `syscall.SIGTERM`).
- [x] Standard UNIX exit codes (0, 1, 2, 3, 4) properly implemented.
- [x] In `--strict` mode, operation-level `security: []` overrides root security, permitting anonymous access to public endpoints (login, register).
- [x] In `--strict` mode, request parameters and body fields violating OpenAPI `enum` constraints return `422/400 Validation Error`, and fake generation strictly samples from `enum`.
- [x] In `--strict` mode, empty payloads on operations with `requestBody.required: true` return `400 Bad Request`.
- [x] In stateful mode, deleting a parent resource (`DELETE /parents/{id}`) cascades deletion to dependent sub-resource records.
- [x] URL-encoded path parameters (RFC 3986 `%2B`, `%2F`, `%40`) are unescaped via `url.PathUnescape` for accurate state lookup and format validation.
- [x] Server shutdown enforces a 5-second graceful connection drain timeout before terminating listeners.
- [x] CORS preflight reflects incoming `Access-Control-Request-Headers` when credentials are enabled.
- [x] Custom base path prefix (`--base-path`) mounts routes cleanly and overrides spec-defined base path.
- [x] Startup banner detects and displays non-loopback LAN IP (`http://192.168.x.x:<port>`) for physical mobile/Wi-Fi testing.
- [x] Stateful `POST` auto-injects RFC 3339 UTC `createdAt` and `updatedAt` timestamps, and `PUT`/`PATCH` refreshes `updatedAt`.
- [x] In `--strict` mode, payloads violating schema `additionalProperties: false` return `422/400 Validation Error`.
- [x] In `--strict` mode, operations secured by `type: oauth2` or `type: openIdConnect` validate RFC 6750 Bearer credentials.
- [x] Simulated 429 and 503 chaos responses auto-inject standard RFC 7231 `Retry-After: 1` header.
- [x] Traps POSIX `syscall.SIGHUP` signal to trigger zero-downtime hot-reload in headless container environments.
- [x] Multi-reader request body buffer pipeline prevents `io.EOF` exhaustion across logging, validation, and state ingestion.
- [x] In `--strict` mode, operations with `type: http, scheme: basic` validate Basic Auth credentials and return `401` with `WWW-Authenticate: Basic` header on failure.
- [x] Stateful `POST /resource` rejects payloads with existing primary key IDs with RFC 9110 `409 Conflict`.
- [x] In `--strict` mode, `Content-Type` is normalized via `mime.ParseMediaType` preventing false 415 failures on charset parameters.
- [x] Mock response synthesis follows strict 4-tier named example resolution hierarchy (Prefer > examples map > singular example > generator).
- [x] Stateful pagination supports multi-framework aliases (`size`, `page_size`, `page[number]`, `page[size]`).
- [x] Supports authentic connection severance and TCP socket resets via `http.Hijacker` (`--error-code 0` / `Prefer: error=disconnect`).
- [x] Management endpoint `POST /__mockctl/reset?collection=name` selectively flushes targeted collection without clearing unrelated state.
- [x] Decouples POSIX-only signals with `//go:build !windows` and `//go:build windows` to ensure zero compilation errors on Windows OS.
- [x] Mutating requests (`PUT`/`PATCH`/`DELETE`) with `If-Match` validate entity ETag and return `412 Precondition Failed` on mismatch.
- [x] Responses inject `Vary: Origin, Accept-Encoding` for RFC 9110 compliant caching across proxies and CDNs.
- [x] In `--strict` mode, path parameter schema types (e.g. integer) are strictly validated with `400 Bad Request` on mismatch.
- [x] Stateful collection queries support range and inequality comparison operators (`_gt`, `_gte`, `_lt`, `_lte`, `_ne`).
- [x] Malformed JSON syntax errors in request bodies return structured `400 Bad Request` with exact byte character offset.
- [x] Endpoint `GET /__mockctl/collections` returns compact metadata list of collections, item counts, and primary keys.
- [x] TTY raw mode worker detects background processes via `tcgetpgrp` to prevent Linux/Termux `SIGTTIN` suspension.
- [x] Schema `default:` values for query parameters and headers are automatically applied when omitted by the client.
- [x] Collection endpoints return wrapped object envelopes (`{ data: [...], total: N }`) when defined in 200 response schema.
- [x] Mutating `POST` requests bearing matching `Idempotency-Key` or `X-Idempotency-Key` headers replay cached responses.
- [x] Properties marked `writeOnly: true` are recursively stripped across all nested objects and array elements.
- [x] Error responses conform to RFC 7807 Problem Details (`application/problem+json`) when declared in contract.
- [x] Requests originating from `Origin: null` (Electron, Tauri, `file://`) receive `Access-Control-Allow-Origin: null`.
- [x] Chunked request streams (`Transfer-Encoding: chunked`) are bounded by `http.MaxBytesReader` and return 413 on overflow.
- [x] Stateful `PATCH` requests with `application/json-patch+json` execute sequential RFC 6902 atomic patch operations.
- [x] In `--strict` mode, object request payloads are validated against schema `minProperties` and `maxProperties` bounds.
- [x] Decompressed request body stream enforces MaxBodyBytes to protect against CWE-409 decompression bombs.
- [x] OpenAPI 3.1 `const` keyword is strictly validated on input and deterministically output in mock synthesis.
- [x] HTTP Range requests on binary endpoints return RFC 9110 `206 Partial Content` with `Content-Range` header.
- [x] Stateful batch deletion (`?ids=1,2,3` or JSON array body) atomically removes multiple records.
- [x] Multi-server specs auto-prioritize localhost entries or allow explicit selection via `--server-index`.
- [x] Local `.env` file auto-discovery strictly follows CLI > Shell Env > `.env` > Defaults precedence.
- [x] Stateful query filtering supports set membership operators (`_in` and `[in]`).
- [x] In `--strict` mode, multipart form uploads validate required binary file parts (`format: binary`).
- [x] Per-request latency overrides via `Prefer: wait=N` and `?__delay=N` delay targeted request without affecting global latency.
- [x] Stateful `PUT /resource/{id}` implements RFC 9110 create-or-replace semantics (`201 Created` vs `200 OK`).
- [x] RFC 9110 HTTP-date caching evaluates `If-Modified-Since` (304) and `If-Unmodified-Since` (412) against `Last-Modified` timestamps.
- [x] Stateful collection queries traverse nested object structures using dot notation (`profile.role`) and bracket paths.
- [x] Sparse fieldset queries (`?fields=` or `?_select=`) dynamically project requested fields and prune unrequested attributes.
- [x] OpenAPI array boundaries (`minItems`, `maxItems`, `uniqueItems`) are validated on input and respected during mock synthesis.
- [x] Nested sub-resource requests (`/parents/{parentId}/children/{childId}`) enforce relational parent scoping, returning 404 on foreign key mismatch.
- [x] Deprecated query parameters and request headers emit RFC 8594 `Deprecation` header and render warning log badges.
- [x] Plaintext HTTP/2 (`h2c`) multiplexing cleanly handles cleartext HTTP/2 prior-knowledge and HTTP/1.1 traffic on the same port.
- [x] Stateful collection queries support cursor-based pagination (`?cursor=`, `?after=`, `?before=`) injecting `X-Next-Cursor` metadata.
- [x] Stateful `PATCH /resource` with JSON array body executes atomic batch partial updates across records by primary key.
- [x] Auto-generated entity primary keys (UUIDs and numeric IDs) are deterministically derived from `opts.Seed`.
- [x] In `--strict` mode, OpenAPI 3.1 `dependentRequired` schema rules validate dependent field presence when parent is supplied.
- [x] In `--strict` mode, query parameters marked `allowEmptyValue: true` accept valueless flags without validation rejection.
- [x] All mock responses inject standard `X-Content-Type-Options: nosniff` header for OWASP MIME-sniffing defense.
- [x] In `--strict` mode, string properties declaring `contentEncoding: base64` and `contentMediaType: application/json` are strictly validated, and conforming strings are synthesized in mock generation.
- [x] MemoryStateStore deep-clones records across all read and write boundaries, guaranteeing pointer isolation and zero concurrent map race panics.
- [x] `--state-file` preloads collections from a JSON fixture on boot and auto-saves the active state to disk on clean shutdown.
- [x] Traps POSIX `SIGUSR1` signal to dump an instant in-memory database snapshot (`mockctl-snapshot-<timestamp>.json`) to disk without interrupting traffic.
- [x] RFC 6570 composite path segments (`/files/{name}.{ext}`) are decomposed via compiled named regex for independent variable matching.
- [x] Stateful `POST` and `PUT` enforce uniqueness on non-PK fields marked `x-unique: true`, returning RFC 9110 `409 Conflict` on duplicates.
- [x] In `--strict` mode, positional array tuples declared via `prefixItems` are strictly validated against positional element schemas.
- [x] In `--strict` mode, non-discriminator `oneOf` unions enforce exact-match count == 1, rejecting ambiguous payloads matching multiple or zero variants.
- [x] All mock responses emit a sanitized `Server: Mockctl` header and prevent CWE-200 runtime/OS information disclosure.
- [x] Simulated 429 chaos responses inject standard IETF RFC 9264 headers (`RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`) alongside `Retry-After`.
- [x] Per-request custom response header overrides (`Prefer: header="Key: Val"` and `?__header=Key:Val`) inject targeted headers dynamically.
- [x] In `--strict` mode, OpenAPI 3.1 `if` / `then` / `else` conditional schemas evaluate condition and validate corresponding branch.
- [x] OpenAPI path parameter matrix style (`;id=123`) and label style (`.123`) parse parameter values cleanly into route context.
- [x] In stateful pagination, out-of-range slicing queries (e.g. `?page=99999`) safely clamp slice bounds to return `[]` without runtime panics.
- [x] In stateful deletion, parent deletion with `onDelete: restrict` (or `?cascade=false`) returns RFC 9110 `409 Conflict` when child records exist.
- [x] Live request journaling buffer records incoming request snapshots, exposed via `GET /__mockctl/requests` and cleared via `DELETE /__mockctl/requests`.
- [x] Live console logs and structured JSON logs dynamically enrich request records with OpenAPI `operationId` and `summary` when matched.
- [x] Responses declaring `text/event-stream` stream live SSE event chunks using `http.Flusher` with client disconnect cancellation.
- [x] In `--strict` mode, OpenAPI 3.1 `unevaluatedProperties: false` and `unevaluatedItems: false` reject un-evaluated properties across schema compositions with 422.
- [x] In `--strict` mode, OpenAPI 3.1 `patternProperties` validate regex-keyed dictionaries, and mock generators synthesize valid patterned keys.
- [x] Dynamic request field echoing merges client-submitted request values into matching response schema properties.
- [x] OpenAPI 3.x `callbacks:` and `webhooks:` trigger asynchronous simulated HTTP POST callback dispatches in background goroutines.
- [x] Stateful collection queries support soft-delete and nullability filtering (`?_null=`, `?_not_null=`, `?_exists=`) and array membership (`?_contains=`).
- [x] Stateful full-text search (`?q=`) performs tokenized whitespace multi-word AND matching with quoted exact phrase support.
- [x] Unmatched requests proxy transparently to upstream server when `--proxy-fallback` is configured instead of returning 404.
- [x] Interactive OpenAPI documentation explorer is accessible at `/__mockctl/docs` and enabled via `--docs` flag.
- [x] Stateful collections support multi-field composite sorting (`?sort=priority:desc,createdAt:asc`) with stable tie-breaking.
- [x] Query array parameters serialize and deserialize accurately with `pipeDelimited` and `spaceDelimited` styles.
- [x] Local static assets directory (`--static-dir`) mounts and serves files directly with accurate MIME types while preserving OpenAPI route precedence.
- [x] In stateful deletion, parent deletion with `onDelete: set-null` updates referencing child records' foreign keys to `null`.
- [x] Simulated progressive slow-drip latency (`Prefer: drip=N` and `?__drip=N`) streams chunks incrementally using `http.Flusher` with client abort detection.
- [x] Per-request dynamic response cookie injection (`Prefer: cookie=` and `?__cookie=`) injects RFC 6265 compliant `Set-Cookie` headers.
- [x] In `--strict` mode, OpenAPI 3.1 `propertyNames` schema rules validate object keys/property names against pattern and length constraints.
- [x] Multi-tenant session isolation (`X-Mockctl-Session`) partitions state and request journals for parallel test workers with selective reset support.
- [x] Incoming distributed tracing and correlation headers (`traceparent`, `tracestate`, `X-Correlation-ID`, `X-Request-ID`) propagate automatically to response headers.
- [x] Request journal supports standard W3C HAR 1.2 archive export via `GET /__mockctl/requests?format=har`.
- [x] In `--strict` mode, OpenAPI 3.1 multi-type union schemas (`type: ["string", "integer"]`) validate that values match at least one allowed type.
- [x] In `--strict` mode, OpenAPI 3.1 `not` schema constraints reject payloads satisfying forbidden structures with 422 Unprocessable Entity.
- [x] Deprecated operations declaring `x-sunset` inject RFC 1123 formatted `Sunset: <HTTP-date>` headers alongside `Deprecation: @true`.
- [x] OpenAPI asynchronous callback simulation supports event selection via `Prefer: callback=eventName` and `?__callback=eventName`.
- [x] Unmapped example requests return 400 Bad Request in `--strict` mode and inject `X-Mockctl-Warning` in standard mode.
- [x] Negative field projection and property omission (`?_omit=field1,field2` and `?fields=-field1`) strip omitted fields from responses while preserving all other properties.
- [x] Dynamic mock response template macros (`{{$uuid}}`, `{{$isoTimestamp}}`, `{{$randomInt}}`, `{{$request.body.name}}`) interpolate dynamic values into string properties before serialization.
- [x] Standardized network throttling presets (`--throttle slow-3g | fast-3g | lte | offline`) and per-request overrides simulate realistic network conditions.
- [x] In `--strict` mode, OpenAPI 3.1 `contains`, `minContains`, and `maxContains` array constraints validate that collections contain the required number of matching elements.
- [x] OpenAPI parameter serialization style `deepObject` (RFC 6570) parses recursive bracket notation query parameters into hierarchical maps and arrays.
- [x] Fintech idempotency cache enforces 1-hour sliding TTL and 10,000 key circular ring buffer with `X-Mockctl-Idempotent-Replay: true` headers.
- [x] Property-level OpenAPI deprecations in request payloads trigger `X-Mockctl-Deprecated-Properties` warning headers without failing client requests.
- [x] Pristine immutable seed fixture (`--seed-file`) preloads state on boot and instantly re-seeds state on `POST /__mockctl/reset` without modifying the disk fixture file.
- [x] Per-request dynamic response body and file injection (`Prefer: body=`, `?__body=`, `Prefer: file=`, `?__file=`) override mock response payloads on a per-request basis.
- [x] OpenAPI 3.0/3.1 `externalValue` URI in examples resolves relative file paths and streams exact fixture content with accurate MIME types.
- [x] In `--strict` mode, standard RFC string formats (`email`, `uuid`, `uri`, `ipv4`, `ipv6`, `hostname`, `date-time`, `date`, `time`, `byte`) are validated against input payloads with 422 errors on violation.
- [x] CORS middleware dynamically aggregates all outgoing custom headers into `Access-Control-Expose-Headers` for browser JavaScript inspection.
- [x] Ephemeral port allocation with `--port-file <path>` writes the bound port integer to the target file and cleans it up on shutdown.
- [x] Query parameters declaring `allowReserved: true` preserve unencoded RFC 3986 reserved characters without validation or routing errors.
- [x] `GET /__mockctl/metrics` exposes live runtime and mock traffic metrics in Prometheus exposition format (and JSON).
- [x] Schema validation handles both OpenAPI 3.0 boolean style and OpenAPI 3.1 numeric style for `exclusiveMinimum` and `exclusiveMaximum`.
- [x] In `--strict` mode, OpenAPI 3.1 `dependentSchemas` triggers conditional sub-schema validation when companion properties are present.
- [x] In `--strict` mode, request payloads containing properties marked `readOnly: true` are rejected with RFC 9110 422 Unprocessable Entity.
- [x] In `--strict` mode, `application/x-www-form-urlencoded` payloads are parsed, coerced to schema types, and validated against requestBody schemas.
- [x] In `--strict` mode, OAuth2 / OIDC operations validate bearer token scopes, returning RFC 6750 403 Forbidden with `error="insufficient_scope"` on permission mismatches.
- [x] Binary and file download responses automatically inject RFC 6266 `Content-Disposition: attachment; filename="..."` with inline view overrides.
- [x] OpenAPI 3.0/3.1 `links` mappings dynamically synthesize standard RFC 8288 `Link` response headers for hypermedia test navigation.
- [x] OpenAPI `xml:` schemas serialize conformant XML payloads respecting `xml.name`, `xml.attribute: true`, and `xml.wrapped: true` on `Accept: application/xml`.
- [x] File watcher (`--watch`) calculates and logs colored route table diffs (`+N added, ~N modified, -N removed`) on spec reload.
- [x] HTTP 3xx redirection responses (`301`, `302`, `303`, `307`, `308`) inject RFC 9110 compliant `Location` headers and minimal redirect HTML payloads with per-request override support (`Prefer: location=` / `?__location=`).
- [x] Conditional request validation supports RFC 9110 weak ETag comparison (`W/"..."`) and comma-separated ETag lists for `If-None-Match`, while strictly requiring strong comparison for mutating `If-Match`.
- [x] OpenAPI 3.1 plural `schema.examples` array resolution selects the first example by default, with per-request index targeting via `Prefer: example-index=N` and `?__example_index=N`.
- [x] `--max-duration <duration>` / `MOCKCTL_MAX_DURATION` triggers clean graceful server termination with exit code 0 to protect CI/CD runner quotas.
- [x] Stateful `PUT /resource` accepting a JSON array body `[...]` performs atomic bulk upsert (updating matching PK items and inserting non-existing items).
- [x] OpenAPI polymorphic schemas using `discriminator` without explicit `mapping:` automatically fall back to implicit schema name resolution (`#/components/schemas/{value}`).
- [x] In `--strict` mode, operations secured by API keys declared `in: query` validate parameter presence and reject missing keys with RFC 9110 401 Unauthorized.
- [x] HTTP/1.1 connection management synthesizes standard `Keep-Alive: timeout=60, max=1000` headers and honors client `Connection: close` requests.
- [x] Contract test coverage tracking records invoked operations, serves telemetry via `GET /__mockctl/coverage`, dumps JSON via `--coverage-file`, and asserts CI threshold via `--min-coverage <percentage>`.
- [x] HTTP method tunneling rewrites incoming `POST` requests to `PUT`, `PATCH`, or `DELETE` when `X-HTTP-Method-Override`, `X-Method-Override`, or `?_method=` is supplied, rejecting `TRACE`/`CONNECT`.
- [x] Spec watcher flag `--reset-on-reload` cleanly flushes and re-seeds the in-memory state store from baseline fixtures upon detecting schema changes.
- [x] OpenAPI 3.1 / JSON Schema 2020-12 `$anchor` and `$defs` declarations index and resolve internal fragment references (`$ref: "#myAnchor"`) without reference resolution failures.
- [x] Chaos fault injection `Prefer: error=truncate` / `?__error=truncate` flushes partial headers and the first body chunk before abruptly closing the raw TCP socket via `http.Hijacker`.
- [x] Query parameter matching with `--case-insensitive-query` enables case-insensitive lookups (`strings.EqualFold`) against declared OpenAPI query schemas, bridging cross-framework casing differences.
- [x] Per-request deterministic seed override (`Prefer: seed=N`, `?__seed=N`, `X-Mockctl-Seed: N`) scopes PRNG seeding to the individual request without altering global server state or conflicting with parallel test workers.
- [x] OpenAPI callback dynamic runtime expressions (e.g. `{$request.body#/callbackUrl}`) are evaluated against incoming requests and simulated webhook POST dispatches target the extracted dynamic URL.
- [x] WebSocket handshake connection attempts (`Upgrade: websocket`) are immediately rejected with RFC 6455 / RFC 9110 `426 Upgrade Required`, empty `Upgrade:` header, and Phase 3 roadmap notice.
- [x] In `--strict` mode, operations secured by API keys declared `in: cookie` validate cookie presence and reject missing cookies with RFC 9110 401 Unauthorized.
- [x] Streaming SSE responses (`text/event-stream`) synthesize incremental `id: <n>` tags and resume event sequence numbering from `<n>+1` when reconnecting clients pass `Last-Event-ID: <n>`.
- [x] Dedicated test assertion gate `GET /__mockctl/verify?method=...&path=...&times=...` returns `200 OK` on match and RFC 9110 `412 Precondition Failed` on assertion mismatch for one-line CI verification.
- [x] Incoming TLS ClientHello packets (`0x16`) on plaintext HTTP ports are intercepted safely and render a prominent yellow terminal diagnostic warning (`⚠️ [HTTPS on Plaintext Port]`).
- [x] Static directory serving under `--static-dir` strictly suppresses automatic HTML directory indexing when `index.html` is absent, returning `404 Not Found` for CWE-548 defense.
- [x] Wildcard media type content negotiation transparently matches `*/*`, `application/*`, and `text/*` in client `Accept` headers and OpenAPI specifications without 406/415 rejections.
- [x] In `--strict` mode, OpenAPI 3.1 `contentSchema` validates decoded base64 string payloads against inner schema rules, rejecting malformed data with RFC 9110 422 Unprocessable Entity.
- [x] Preflight `OPTIONS /path` requests dynamically reflect the route's exact registered HTTP methods in `Access-Control-Allow-Methods` rather than a static list.
- [x] Stateful `POST` and `PUT` operations recursively traverse nested object arrays and auto-generate deterministic seed-derived UUIDs or numeric IDs for child objects lacking primary keys.
- [x] HTTP `Expect: 100-continue` fast-fail evaluates payload size against `--max-body-bytes`, immediately rejecting oversized uploads with RFC 9110 `417 Expectation Failed` before receiving body data.
- [x] Pressing `t` in interactive TTY raw mode prints a compact, ANSI-formatted route table of all mounted endpoints directly into the terminal log view.
- [x] Built-in request journal `GET /__mockctl/requests` filters out internal management endpoints (`/__mockctl/*`) and `/favicon.ico` by default to preserve E2E test assertion counts, unless `?include_internal=true` is provided.
- [x] Stateful route matching (`/resource/{id}`) performs loose type coercion between string path parameters (`"42"`) and numeric/integer stored entity primary keys (`42`), preventing false 404 Not Found errors.
- [x] Primary key auto-generation on stateful `POST` endpoints inspects the schema definition of the ID field, synthesizing incremental integers for integer PKs (`type: integer`) and UUIDs for string PKs (`type: string`).
- [x] OpenAPI spec export endpoint `GET /__mockctl/spec` dynamically serializes the active specification to JSON or YAML based on the `?format=json|yaml` query parameter or `Accept` negotiation header.
- [x] In `--strict` mode, HTTP requests containing both `Content-Length` and `Transfer-Encoding: chunked` are rejected with RFC 9112 400 Bad Request to eliminate HTTP request smuggling attack vectors.
- [x] Flag `--cors-max-age <seconds>` / `MOCKCTL_CORS_MAX_AGE` configures the `Access-Control-Max-Age` header on CORS preflight `OPTIONS` responses, allowing explicit bypass when set to `0`.
- [x] Built-in request journal `GET /__mockctl/requests` records response status, response headers, and handler duration, and supports HTTP status filtering via `?status=<code>`.
- [x] Direct vendor headers `X-Mockctl-Status` (or `X-Mockctl-Code`), `X-Mockctl-Example`, and `X-Mockctl-Delay` override response status, named example, and artificial latency per request.
- [x] Remote spec loaders, dynamic webhook dispatchers, and upstream fallback proxies configure `http.ProxyFromEnvironment` to honor `HTTP_PROXY`, `HTTPS_PROXY`, and `NO_PROXY`.
- [x] In `--strict` mode, polymorphic schemas with `discriminator` validate property presence and known variant mapping, rejecting non-conforming payloads with RFC 9110 `422 Unprocessable Entity`.
- [x] Gzip compression middleware enforces a 256-byte minimum body threshold and automatically bypasses pre-compressed binary media types (`image/*`, `application/zip`, `application/gzip`).
- [x] Unmatched HTTP requests returning 404 Not Found analyze registered routes and include an intelligent `"suggestion": "Did you mean '...'?"` with available HTTP methods.
- [x] CLI flags `--cacert <file>` and `--insecure` (`-k`) configure custom enterprise root CA bundles and TLS certificate verification bypass on remote loaders and webhook targets.
- [x] In `--strict` mode, incoming request bodies with unsupported compression encodings (`br`, `zstd`, `compress`) are rejected with RFC 9110 `415 Unsupported Media Type` and challenge header `Accept-Encoding: gzip, deflate`.
- [x] Request journal `GET /__mockctl/requests` supports non-destructive incremental test verification via `?since=<timestamp>` and `?since_id=<id>` query filters.
- [x] Polymorphic `discriminator.mapping` targets normalize canonical JSON Pointer prefixes (`#/components/schemas/`) and relative file references to component schema models.
- [x] In `--strict` mode, HTTP request headers declared in the specification (`in: header`) are validated against schema type, format, and enum constraints, returning RFC 9110 `400 Bad Request` on violation.
- [x] Responses with HTTP status code `205 Reset Content` strictly omit message body, `Content-Length`, and `Content-Type` headers in adherence to RFC 9110 Section 15.3.6.
- [x] Dynamic template macro `{{$request.header.<Header-Name>}}` interpolates incoming HTTP request header values directly into mock responses and examples.
- [x] Asynchronous webhook dispatches support configurable delay timers via `--webhook-delay <duration>` / `MOCKCTL_WEBHOOK_DELAY` and per-request `Prefer: callback-delay=<ms>`.
- [x] In `--strict` mode, RFC 6902 JSON Patch `test` operations are evaluated against stored entity state, rejecting precondition mismatches with RFC 9110 `422 Unprocessable Entity` without committing partial mutations.
- [x] Health check `GET /__mockctl/health` transitions from `200 OK` to `503 Service Unavailable {"status":"draining"}` during server graceful shutdown drain to signal container orchestrators.
- [x] Permissive CORS middleware injects `Cross-Origin-Resource-Policy: cross-origin` (CORP) to support WebAssembly, SharedArrayBuffer, and cross-origin isolated client environments.
- [x] Request journal `GET /__mockctl/requests` supports full-text case-insensitive substring searching across URLs, headers, and request/response payloads via `?q=<term>` and `?search=<term>`.
- [x] Out-of-band OpenAPI 3.1 webhooks can be manually triggered via `POST /__mockctl/webhooks/trigger`, dynamically synthesizing payloads if omitted and dispatching HTTP POST events to target URLs.
- [x] Declared response headers lacking explicit `example` definitions dynamically synthesize realistic fake values conforming to `header.schema` (UUID, date-time, bounded ranges) to maintain contract fidelity.
- [x] Automated verification gate `GET /__mockctl/verify` supports complete assertion algebra including `status=<code-filter>` and `max_times=<limit>` for negative/bounded assertions.
- [x] Route reflection endpoint `GET /__mockctl/routes` supports targeted query filtering by OpenAPI tag (`?tag=<name>`) and HTTP verb (`?method=<verb>`).
- [x] RFC 7807 Problem Details content negotiation supports `application/problem+xml`, serializing schema-compliant `<problem xmlns="urn:ietf:rfc:7807">` XML payloads when requested.
- [x] State snapshot endpoint `GET /__mockctl/state` supports collection scoping via `?collection=<name>`, returning isolated collection state and record counts without full database dumps.
- [x] Specification hot-reload endpoint `POST /__mockctl/reload` compiles new spec AST and swaps active router atomically with zero dropped connections, preserving server ports.
- [x] Stateful `PATCH` operations implement RFC 7396 Section 3 recursive deep merge for nested JSON objects, preserving unmentioned sibling properties and unsetting fields with explicit `null`.
- [x] Collection pagination supports RFC 7233 / RFC 9110 HTTP `Range: items=start-end` headers, returning `206 Partial Content` with `Content-Range: items start-end/total` and `416 Range Not Satisfiable` on out-of-bounds queries.
- [x] Server-Sent Events (SSE) streaming supports deterministic total frame count (`Prefer: sse-count=`, `--sse-count`) and chunk interval pacing (`Prefer: sse-interval=`, `--sse-interval`) terminated by `data: [DONE]`.
- [x] Query parameter deserialization conforms strictly to the OpenAPI 3.x `style` and `explode` matrix (`form`, `spaceDelimited`, `pipeDelimited`, `deepObject`), parsing complex parameters into typed Go slices and maps.
- [x] Multi-tenant session state partitioning inspects HTTP `Cookie: mockctl_session=<id>` alongside request headers and query parameters, enabling seamless parallel test isolation in browser automation frameworks.
- [x] Binary media type responses (`image/*`, `application/pdf`, etc.) automatically detect and decode Base64 example strings into raw binary bytes, preventing corrupted asset rendering in browsers.
- [x] Polymorphic schemas declaring `discriminator` without `mapping` implicitly resolve property values directly to schema component names (`#/components/schemas/{value}`).
- [x] Kubernetes health endpoints `GET /__mockctl/health/live` and `GET /__mockctl/health/ready` separate container liveness from traffic readiness, returning 503 during graceful shutdown drain.
- [x] OpenAPI 3.1 multi-type schema arrays (`type: ["string", "null"]`) validate union types safely without Go runtime type-assertion panics.
- [x] RFC 8288 pagination `Link` headers clone and preserve all active client query parameters (filters, sorting, search, projection) across `first`, `prev`, `next`, and `last` navigation URLs.
- [x] Directory and glob specification input (`mockctl serve ./specs/`) discovers and mounts multiple microservice specifications on a unified HTTP server with automatic collision-safe path prefixing.
- [x] Transient route override API `POST` and `DELETE /__mockctl/overrides` mounts scenario-specific route stubs with configurable `times: N` auto-expiration and session scoping.
- [x] Operation-level vendor extensions (`x-mock-delay`, `x-mock-status`, `x-mock-example`) configure per-endpoint latency and status defaults directly from the OpenAPI specification.
- [x] Interactive TTY shortcut `v` (or `V`) toggles `--verbose` request logging on and off dynamically during runtime without restarting the server.
- [x] HTTP `Content-Length` calculation computes exact octet lengths from serialized UTF-8 byte buffers (`len(bodyBytes)`), preventing truncated framing on international characters and emojis.
- [x] Dynamic webhook subscription endpoint `POST /__mockctl/webhooks/subscribe` registers target URLs and automatically dispatches background event POSTs upon matching stateful CRUD mutations.
- [x] Static asset serving under `--static-dir` honors standard RFC 9110 / RFC 7232 conditional caching, emitting `ETag` and `Last-Modified` and returning `304 Not Modified` on cache hits.
- [x] Outbound OpenAPI 3.1 webhooks automatically compute and attach RFC 2104 HMAC SHA-256 signatures (`X-Hub-Signature-256`, `X-Signature-Timestamp`) when `--webhook-secret` is configured.
- [x] In `--strict` mode, multipart form parts are validated against declared `encoding[part].contentType` MIME type whitelists, rejecting unauthorized file types with RFC 9110 `422 Unprocessable Entity`.
- [x] Live Prometheus metrics endpoint `GET /__mockctl/metrics` normalizes dynamic URL request paths to OpenAPI route templates (`route="/resource/{id}"`), guarding scrapers against metric cardinality explosion.
- [x] OpenAPI 3.x `deepObject` query parameter parsing supports nested array bracket notations (`?filter[tags][]=val1&filter[tags][]=val2`), deserializing into typed string/primitive slices.
- [x] Multi-file `$ref` resolution on Linux and Docker environments incorporates a case-insensitive fallback filesystem scanner, resolving cross-platform casing discrepancies between macOS/Windows git commits and ext4 filesystems.
- [x] Response headers dynamically parse, merge, and deduplicate RFC 7234 / RFC 9111 `Vary` tokens (`Vary: Accept-Encoding, Origin, Accept`) without clobbering upstream cache headers or producing malformed duplicate entries.
- [x] Nested sub-resource routes (`/users/{userId}/posts/{postId}`) adhere strictly to PKS-026 Section 2.2 composite collection key architecture (`users/{userId}/posts`), ensuring strict parent-child tenant data isolation and automatic foreign key injection on child creations.
- [x] RFC 9110 / RFC 7231 content negotiation parses weighted `Accept` headers (`q` factors from 0.0 to 1.0), selecting the highest-priority supported media representation and rejecting explicitly forbidden types (`q=0`) with `406 Not Acceptable`.
- [x] Polymorphic `oneOf` and `anyOf` response schemas dynamically select and synthesize requested variants via `Prefer: variant=<name>`, `Prefer: oneof-index=N`, or `?__variant=<name>`, allowing test suites to evaluate every polymorphic branch without modifying OpenAPI contracts.
- [x] Stateful `POST` and `PUT` resource creation automatically evaluates the request body OpenAPI schema and populates declared `default:` property values for any omitted optional fields, preventing client runtime crashes.
- [x] Static asset server supports Single Page Application (SPA) routing via `--spa` and `MOCKCTL_SPA=true`, falling back unmatched non-API `GET` requests to `./dist/index.html` with HTML5 History API routing compliance.
- [x] Interactive raw TTY mode supports shortcut `d` (or `D`) to immediately dump an in-memory state snapshot to disk (`mockctl-snapshot-<timestamp>.json` or configured `--state-file`) with zero dropped requests or server pauses.
- [x] Administrative endpoints `/__mockctl/*` enforce the EDL-058 admin-access policy (PKS-027 v1.1 §§5–6) via `internal/app/serve_admin_security.go` + `serve_admin_contract.go`: external denied by default with 403 even with a valid token, remote only via `--admin-allow-remote` + valid `--admin-token` (401 on missing/invalid), loopback GET token-free, mutating token-required, `/__mockctl/health` unauthenticated. **Implemented Step-3 Batch 2; re-verified Step-4.**
- [x] Dynamic chaos control API (`GET` and `PATCH /__mockctl/chaos`) allows automated test runners to inspect and reconfigure error rates, latency delays, and error codes on the fly without server restarts.
- [x] Real-time Server-Sent Events endpoint `GET /__mockctl/events` hooks into `internal/runtime/admin_sse.go` and `runtime.EventBroker`, pushing telemetry event streams and 2-second heartbeats with strict semaphore bounding.
- [x] Asynchronous webhook dispatches implement simulated delivery retries up to `--webhook-retries` times with exponential backoff (500ms, 1s, 2s), recording all delivery attempts in the request journal.
- [x] OpenAPI 3.x `servers[].url` template variables support dynamic CLI overrides via repeatable `--server-var <key>=<value>` flags, with precedence over contract default values.
- [x] CORS middleware supports explicit origin whitelisting via `--cors-origins <csv>`, reflecting approved origins and rejecting preflight `OPTIONS` requests from unauthorized origins with RFC 9110 `403 Forbidden`.
- [x] Built-in fallback MIME table ensures `.wasm`, `.mjs`, `.woff2`, `.webp`, and `.svg` static assets serve with correct `Content-Type` on minimal Alpine/Docker images lacking `/etc/mime.types`.
- [x] Process lifecycle management writes active PID to `--pid-file` upon startup and removes the PID file during graceful shutdown.
- [x] Explicit custom environment file loading (`--env-file <path>`) loads variables from specified path before flag evaluation, taking precedence over default `.env` lookup.
- [x] OpenAPI numeric integer schema validation enforces whole numbers (rejecting floats like `42.5` in `--strict` mode) and bounds checks `format: int32` and `format: int64`.
- [x] Dynamic mock response template macros (`{{$request.header.Name}}`, `{{$uuid}}`, `{{$isoTimestamp}}`, etc.) dynamically interpolate into OpenAPI custom response header values.
- [x] RFC 9112 HTTP header sanitization scans request header keys and values, rejecting control characters (`\r`, `\n`, `\0`) with RFC 9110 `400 Bad Request` to prevent request smuggling and header splitting (CWE-113).
- [x] Route specificity sorting orders OpenAPI routes by literal static segments, parameterized segments, and wildcard depth prior to registration, preventing `/users/{id}` from swallowing `/users/me` across randomized Go map iterations.
- [x] ECMA-262 regex pattern evaluation safely processes lookaround assertions (`(?=...)`, `(?!...)`) in string schemas, logging diagnostic warnings and preventing Go RE2 engine panics or 500 errors in `--strict` mode.
- [x] Stateful query evaluation automatically resolves and populates declared OpenAPI query parameter `default:` values (e.g. `limit: 20`, `status: "active"`) when omitted by clients, applying accurate contract pagination and filtering.
- [x] Boolean query parameter parsing coerces valueless flag-style presence (`?active` or `?published`) to boolean `true`, eliminating false-positive `400 Bad Request` validation rejections in `--strict` mode.
- [x] Response headers dynamically normalize through `http.CanonicalHeaderKey`, enforcing strict precedence hierarchy (`Prefer:` > `--header` > Spec > Defaults) and deduplicating conflicting header lines on the wire.
- [x] JSON payload decoding across request ingestion, state store, and request journaling utilizes `json.Decoder.UseNumber()`, preserving 64-bit integer precision for Snowflake IDs and database BIGINTs (> $2^{53}-1$).
- [x] Floating-point `multipleOf` validation employs an epsilon threshold (`1e-9`) and decimal scaling, eliminating false-positive `422 Unprocessable Entity` errors on decimal prices (e.g. `19.99` with `0.01`) caused by binary float modulo inaccuracies.
- [x] In `--strict` mode, HTTP parameter pollution defense inspects query parameters and rejects duplicate keys for scalar schemas (`?id=1&id=2`) with RFC 9110 `400 Bad Request` (CWE-235).
- [x] Reverse proxy forwarded header translation inspects `Forwarded`, `X-Forwarded-Proto`, and `X-Forwarded-Host` headers when constructing absolute URLs for `Location:`, RFC 8288 pagination `Link:`, and embedded OpenAPI documentation consoles.
- [x] OpenAPI 3.1 extended semantic string formats (`format: uri-reference`, `format: duration`, `format: iri`, `format: iri-reference`) are strictly validated against their respective RFC specifications in `--strict` mode.
- [x] Stateful in-memory collection queries support multi-field compound sorting (`?sort=field1:asc,field2:desc`), evaluating primary sort keys and applying secondary tie-breaking comparisons matching relational database query behaviors.
- [x] In-memory collection slicing supports RFC 7240 `Prefer: shuffle` (and `?__shuffle=true`), applying a deterministic Fisher-Yates shuffle derived from `opts.Seed` for frontend infinite scroll and sort resilience testing.
- [x] Incoming request URIs exceeding 8192 bytes (8KB) are immediately terminated in early middleware with RFC 9110 `414 URI Too Long` (CWE-400), guarding regex parsers and heap memory against oversized queries.
- [x] Unix domain socket listener mode (`--socket <path>` and `MOCKCTL_SOCKET`) binds an IPC socket with `0660` permissions, serves HTTP traffic cleanly, and unlinks the socket file on graceful shutdown.
- [x] Dynamic template macro interpolation supports deep nested dotted paths with array indices (`{{$request.body.order.items[0].id}}`) and RFC 6901 JSON Pointers (`{{$request.body#/order/items/0/id}}`) across JSON request bodies.
- [x] Content negotiation media range resolution breaks quality factor (`q`) weight ties according to RFC 9110 Section 12.5.1 specificity hierarchy, ensuring specific types (`application/json`) take precedence over wildcards (`*/*`).
- [x] Resource schemas declaring `x-primary-key` or `x-pk` extensions override generic path parameter names, indexing in-memory entities by declared business keys (`sku`, `code`).
- [x] Tier 8 fake response generator fallback prioritizes schema property-level `default:` attributes before generating random gofakeit strings, ensuring mock responses reflect contract intent.
- [x] In `--strict` mode, singular scalar query parameters matching `type: array` schemas are automatically wrapped into single-element slices, preventing false `422/400 Validation Error` failures from client single-item query serialization.
- [x] RFC 9110 HTTP date conditional caching ignores `If-Modified-Since` timestamps in the future (> 1s server clock skew), serving unconditional `200 OK` responses with full entity bodies to prevent cache desynchronization.
- [x] Dynamic response header generator synthesizes mock values conforming to schemas, formats, enums, and bounds declared under `responses[status].headers`, exposing them in `Access-Control-Expose-Headers`.
- [x] Stateful in-memory collection endpoints support criteria-based bulk deletion via query parameters (`DELETE /collection?status=inactive`), atomically purging matched records and returning deletion counts.
- [x] Fake data generator synthesizes realistic mock strings conforming strictly to regular expressions declared in OpenAPI string `pattern` schemas, guaranteeing synthetic mock responses pass client-side schema validators.
- [x] Flag `--max-collection-records <N>` enforces an upper bound on in-memory collection entity counts, returning RFC 9110 `507 Insufficient Storage` on excess insertions to prevent out-of-memory denial of service (CWE-400).
- [x] Stateful collection queries support relational cross-collection embedding (`?_embed=<relation>`) and parent expansion (`?_expand=<relation>`), inlining matching records with depth-1 circular reference protection.
- [x] Schema properties declaring `x-faker` or `x-fake` vendor extensions dispatch to matching faker generators (`phone.number`, `internet.avatar`), synthesizing realistic domain-specific mock values.
- [x] Requests carrying globally unrecognized HTTP verbs (WebDAV `PROPFIND`, `MKCOL`, etc.) are terminated with RFC 9110 `501 Not Implemented`, preserving `405 Method Not Allowed` exclusively for recognized verbs.
- [x] Flag `--server-timing` / `MOCKCTL_SERVER_TIMING` injects W3C compliant `Server-Timing` headers detailing sub-millisecond execution durations (`route`, `validate`, `db`, `synth`, `total`), exposed in CORS.
- [x] In `--strict` mode or with `--validate-fixtures`, preloaded JSON fixtures (`--state-file`, `--seed-file`) are validated against OpenAPI schemas on boot, failing startup with Exit Code 1 on invalid data.
- [x] Flag `--lenient-base-path` / `MOCKCTL_LENIENT_BASE_PATH` mounts API routes concurrently at both the spec-declared base path prefix (`/v1/users`) and clean root path (`/users`), eliminating client `baseURL` mismatches.
- [x] Stateful collection mutations and queries support native soft-deletion (`x-soft-delete` / `deletedAt`), automatically excluding soft-deleted items unless requested via `?include_deleted=true`, and supporting restore via `POST /collection/{id}/restore`.
- [x] HTTP `Accept-Language` content negotiation and `--locale <lang>` configure the fake data generator to synthesize realistic localized names, addresses, cities, and phone numbers in requested languages.
- [x] Multipart form parts declaring `contentType: application/json` in OpenAPI `encoding` definitions are automatically deserialized as JSON objects before schema validation and state store ingestion.
- [x] Flag `--trusted-proxies <CIDRs>` / `MOCKCTL_TRUSTED_PROXIES` enforces CIDR whitelisting on socket remote addresses before honoring `X-Forwarded-For`, stripping forged headers from untrusted clients (CWE-290).
- [x] Stateful in-memory storage enforces relational foreign key update policies (`onUpdate: cascade`, `onUpdate: restrict`, `onUpdate: set-null`) when parent primary keys are mutated, preserving referential integrity.
- [x] RFC 9110 `304 Not Modified` responses unconditionally strip representation metadata headers (`Content-Type`, `Content-Length`, `Content-Encoding`, `Transfer-Encoding`), sending exactly 0 body bytes.
- [x] Mutating requests (`POST`, `PUT`, `PATCH`, `DELETE`) respect RFC 7240 `Prefer: return=minimal` (returning zero body bytes / 204) and `Prefer: return=representation`, setting `Preference-Applied: return=...`.
- [x] Stateful `PATCH` requests with `application/json-patch+json` execute atomic RFC 6902 `copy` and `move` operations, preserving all-or-nothing transaction atomicity.
- [x] Dynamic template macros support relative date/time offset math (`{{$now + 7d}}`, `{{$now - 1h}}`), automatically serializing future and past timestamps in RFC 3339 format.
- [x] Preloaded fixture JSON files (`--state-file`, `--seed-file`) execute dynamic template macro pre-processing on boot and reset, replacing dynamic macros with fresh values before state store ingestion.
- [x] Transient route override endpoint `POST /__mockctl/overrides` accepts `operation_id`, automatically resolving target method and path from the compiled specification.
- [x] In `--strict` mode, schemas declaring `x-enum-varnames` accept symbolic enum names from request payloads and coerce them to declared enum codes without validation error.
- [x] Stateful collections support atomic numerical field increment and decrement mutations (`?_inc=`, `?_dec=`, `$inc`, `$dec`), preventing lost updates under concurrent test execution.
- [x] Flags `--security-headers` and `--hsts` / `MOCKCTL_SECURITY_HEADERS` inject hardened security headers (`Strict-Transport-Security`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy`), exposed in CORS.
- [x] Named response example lookups (`Prefer: example=<name>`) are strictly scoped to the negotiated media type's `content[mime].examples` definition, preventing cross-MIME format mismatches.
- [x] Preloaded state files and seed files ending in `.json.gz` or `.gz` are transparently decompressed on boot and compressed on shutdown via streaming gzip readers/writers.
- [x] Per-request dynamic header injection supports W3C `Clear-Site-Data` via `Prefer: clear-site-data="..."` and `?__clear_site_data=...`, registering the header in `Access-Control-Expose-Headers`.
- [x] In `--strict` mode, query parameters declaring `allowReserved: false` reject unencoded RFC 3986 reserved characters with RFC 9110 `400 Bad Request`.
- [x] Adheres to RFC 9110 Section 14.1.2 for multi-range requests, returning `206 Partial Content` with `multipart/byteranges` boundary packaging and individual `Content-Range` parts.
- [x] Mounts inbound OpenAPI 3.1 webhook receiver at `POST /__mockctl/webhooks/receive/{name}` validating request bodies against spec schemas and HMAC signatures, recorded in `GET /__mockctl/webhooks/journal`.
- [x] In `--strict` mode, validates multipart form text parts against schema `readOnly: true` properties, rejecting client-submitted read-only fields with RFC 9110 `422 Unprocessable Entity`.
- [x] Dynamic template macros support arithmetic math expressions (`{{$math.add}}`, `{{$math.sub}}`, `{{$math.mul}}`, `{{$math.div}}`, `{{$math.round}}`) evaluating numerical request inputs into computed mock fields.
- [x] Stateful collection full-text search (`?q=` / `?search=`) computes field-weighted term relevance scores (`_score`), ranking title matches above body matches by default.
- [x] POSIX systems support zero-downtime binary restarts on `SIGUSR2`, passing active listener file descriptors to a spawned child process without connection drops.
- [x] Evaluates RFC 9110 `If-Range: <etag> | <HTTP-date>` headers on partial requests: returns `206 Partial Content` on validator match, or falls back to full `200 OK` on mismatch.
- [x] Flag `--sse-heartbeat <duration>` / `MOCKCTL_SSE_HEARTBEAT` emits periodic W3C comment frames (`: ping\n\n`) on idle SSE streams to prevent proxy idle connection drops.
- [x] Safe HTTP methods (`GET`, `HEAD`, `OPTIONS`, `TRACE`) enforce RFC 9110 read-only semantics, rejecting or ignoring state mutations (`?_inc=`, `?_dec=`, mutation bodies).
- [x] Stateful collection `GET` queries support aggregation directives (`?_aggregate=sum:f,avg:f,count,min:f,max:f`) and grouping (`?_groupBy=f`) returning structured metric summaries.
- [x] Flag `--max-page-size <N>` / `MOCKCTL_MAX_PAGE_SIZE` enforces an upper bound on client pagination limit parameters, clamping excessive requests to prevent CWE-400 OOM panics.
- [x] Query parameter deserialization conforms to RFC 6570 `style: form, explode: false` for `type: object`, deserializing alternating comma-separated key-value tuples into typed maps.
- [x] Adheres to RFC 9110 Section 6.5 for chunked responses, announcing `Trailer:` headers and emitting trailing checksums and timings via `http.TrailerPrefix`.
- [x] Resolves OpenAPI 3.1 / JSON Schema 2020-12 `$dynamicRef` and `$dynamicAnchor` dynamic scopes, validating recursive and polymorphic schemas without false errors.
- [x] Mounts embedded RFC 6749 OAuth2 mock token issuer (`POST /__mockctl/oauth/token`) generating standard Bearer tokens recognized by `--strict` validator.
- [x] Dynamic template macros support safe conditional ternary logic (`{{$if <cond> <then> <else>}}`) with comparison operators (`eq`, `ne`, `gt`, `contains`).
- [x] Stateful collection queries support relational child attribute filtering (`?_has=<child>&<child>.<prop>=<val>`), returning parent entities with matching children.
- [x] Simulates RFC 8297 `103 Early Hints` by flushing interim informational preload headers prior to simulated server latency and body delivery.
- [x] Adheres to RFC 6570 Section 3.2.2 for default `style: simple` path parameters, deserializing comma-separated array and object segments into typed structures.
- [x] Mounts SSE route broadcast API (`POST /__mockctl/events/broadcast?route=...`) pushing on-demand live event frames to active client connections.
- [x] Routes permanently failed webhooks into an inspectable Dead-Letter Queue (`GET /__mockctl/webhooks/dlq`) with manual redelivery support (`POST /__mockctl/webhooks/dlq/{id}/retry`).
- [x] Dynamic template macros support thread-safe atomic sequence counters (`{{$seq}}` and `{{$seq 'name' start step}}`) for sequential identifier mocking.
- [x] Simulates RFC 9111 cache freshness via `Prefer: age=<seconds>` and custom `Cache-Control` overrides to enable frontend SWR cache testing.
- [x] Mounts atomic transaction API `POST /__mockctl/tx` executing multi-collection mutations under write lock with complete all-or-nothing rollback.
- [x] Matches client `Accept` headers with parameters (`version=2.0`, `profile`) to exact declared schemas under `responses[status].content`.
- [x] Stateful collection full-text search supports match highlighting (`?_highlight=true`) and contextual snippet extraction (`?_snippet=field:N`).
- [x] Dynamic template macros support cryptographic hashing (`{{$hash.sha256}}`, `{{$hash.hmac_sha256}}`) and base64 encoding/decoding (`{{$base64.encode}}`).
- [x] Flag `--validate-mutations` / `MOCKCTL_VALIDATE_MUTATIONS` enforces strict schema validation on state mutations while leaving read routing lenient.
- [x] Stateful soft-deletions and restorations support relational cascading (`?cascade=true`), maintaining referential integrity across parent and child collections.
- [x] Outbound webhooks support dual-secret signature rotation (`--webhook-secret-old`), emitting dual HMAC SHA-256 signatures in `X-Hub-Signature-256`.
- [x] CORS origin whitelist supports wildcard glob patterns (`*.example.com`, `https://*-preview.vercel.app`), reflecting dynamically matching subdomains.
- [x] Stateful collections support geo-spatial filtering (`?_near=lat,lng,radius` and `?_bbox=minLng,minLat,maxLng,maxLat`) with distance sorting and `_distance_km` metadata.
- [x] Dynamic template macros support array iteration blocks (`{{#repeat N}}` and `{{#each <array>}}`) bounded to 100 iterations.
- [x] Mounts named snapshot checkpoint API (`POST /__mockctl/snapshots?name=tag` and `/snapshots/{tag}/restore`), reverting state in sub-millisecond time.
- [x] Supports synthetic large file generation (`Prefer: download-size=`) with precision bandwidth throttling (`Prefer: download-speed=`) and zero disk footprint.
- [x] Enforces RFC 9111 client revalidation semantics: `Cache-Control: no-cache` and `max-age=0` bypass conditional 304 evaluation, serving fresh 200 OK responses.
- [x] Adheres to RFC 9110 Section 12.5.2 for `Accept-Charset`, transcoding UTF-8 to ISO-8859-1 and emitting `406 Not Acceptable` when requested charsets are unsupported.
- [x] Validates server URL template variable substitutions against declared OpenAPI `variable.enum` lists in `--strict` mode.
- [x] Mounts in-memory schema migration API `POST /__mockctl/schema/migrate` executing atomic field renames, default backfills, and removals without state loss.
- [x] Simulates multi-hop redirect chains (`Prefer: redirect-hops=N`) and circular redirect loops (`Prefer: redirect-loop=true`) for client interceptor testing.
- [x] Dynamic template macros support extended math operations (`{{$math.pct}}`, `{{$math.mod}}`, `{{$math.abs}}`) with division-by-zero protection.
- [x] Mounts synchronous outbound webhook verification gate `GET /__mockctl/webhooks/verify` blocking reactively up to timeout to eliminate flaky test sleeps.
- [x] Adheres to RFC 9110 Section 12.5.3 for `Accept-Encoding`, respecting quality weights and rejecting forbidden encodings (`identity;q=0`) with `406 Not Acceptable`.
- [x] Supports OpenAPI 3.1 discriminator fallback schemas (`x-discriminator-default`), routing unrecognized variants to base schemas without false errors.
- [x] Maintains in-memory hash index tables for schema properties marked `x-index: true`, accelerating stateful query filter lookups to $O(1)$ time.
- [x] Mounts RFC 7662 OAuth 2.0 token introspection endpoint (`POST /__mockctl/oauth/introspect`) returning active status and token metadata.
- [x] Dynamic template macros support time-ordered UUIDv7 (`{{$uuid.v7}}`), Base58 ShortUUID (`{{$uuid.short}}`), and nil UUID (`{{$uuid.nil}}`).
- [x] Stateful collections support atomic array modification operations (`$push`, `$unshift`, `$pull` and query equivalents) under write lock.
- [x] Implements in-memory token bucket rate limiting (`--rate-limit <rps>`, `--rate-limit-burst <N>`), emitting RFC 9110 `429 Too Many Requests` and RFC 9264 headers on excess traffic.
- [x] Dynamic template macros support direct faker method dispatches (`{{$faker.<namespace>.<method> [locale]}}`) in response templates.
- [x] Mounts relational orphan detection diagnostic endpoint `GET /__mockctl/relations/orphans` asserting referential integrity across active collections.
- [x] Outbound webhooks support vendor signature formatting profiles (`--webhook-format stripe|github|shopify|twilio`).
- [x] Flag `--case-insensitive-routes` maps mixed-case client request paths to declared OpenAPI specification routes.
- [x] In `--strict` mode, strictly rejects JSON `null` values for schema properties not explicitly declaring `"null"` in their type definitions with RFC 9110 `422 Unprocessable Entity`.
- [x] Stateful collections support hierarchical tree and graph traversal (`?_tree=true`, `?_depth=N`), nesting self-referential parent-child records into `children: [...]` arrays with cycle detection.
- [x] Dynamic template macros support regular expression pattern matching and replacement (`{{$regex.replace}}`, `{{$regex.match}}`, `{{$regex.find}}`) with bounded 5ms execution budgets.
- [x] In `--strict` mode, validates incoming request body checksums against RFC 3230 / RFC 9530 `Digest` and `Content-MD5` headers, rejecting corrupted payloads with RFC 9110 `400 Bad Request`.
- [x] CLI flag `--allowed-hosts` validates incoming `Host` and `:authority` headers, returning RFC 9110 `421 Misdirected Request` on unauthorized domain hostnames.
- [x] Stateful collections support natural key upsert operations (`?_upsert_by=<field>`), atomically updating existing entities in-place or inserting new records.
- [x] Stateful collections support ephemeral record time-to-live expiration (`x-ttl`, `?_ttl=`), filtering expired records from query results and reclaiming memory.
- [x] Stateful collections and synthesized mocks support sparse fieldsets (`?_fields=id,name,nested.field`), dynamically projecting requested attributes while preserving primary keys.
- [x] Dynamic template macros support URL percent-encoding and query building (`{{$url.encode}}`, `{{$url.decode}}`, `{{$url.param}}`) conforming to RFC 3986.
- [x] Dynamic template macros support relative time arithmetic and custom layout formatting (`{{$time.add}}`, `{{$time.format}}`, `{{$time.unix}}`).
- [x] Dynamic template macros support bounded random integer and floating-point range generation (`{{$math.randomInt}}`, `{{$math.randomFloat}}`) linked to deterministic PRNG seeding.
- [x] Stateful collections support compound multi-field sorting with tie-breaking (`?_sort=f1:asc,f2:desc,f3:asc`), maintaining stable ordering across mixed data types.
- [x] Stateful collections support seeded random subset sampling (`?_sample=N`, `?_random=true`) via Fisher-Yates shuffle algorithms without replacement.
- [x] Query parameter handling supports OpenAPI `x-aliases` mapping, resolving alias names to canonical schemas for validation and stateful filtering.
- [x] Outbound response headers support suppression via `--suppress-headers` and `x-suppress-headers`, stripping specified identifying headers before transmission.
- [x] Stateful collection grouped aggregation queries support pagination (`?_groupBy=f&_limit=N&_page=P`), returning paginated bin subsets and group counts.
- [x] Dynamic template macros support string transformations (`{{$string.slugify}}`, `{{$string.truncate}}`, `{{$string.kebab}}`, `{{$string.snake}}`, `{{$string.camel}}`, `{{$string.title}}`).
- [x] In `--strict` mode, compound security requirements in a single object enforce logical AND evaluation, requiring all companion credentials.
- [x] Stateful collections enforce relational cascade recursion limits (`opts.MaxCascadeDepth`) and active cycle detection, aborting circular cascades with RFC 9110 409 Conflict.
- [x] Mounts entity revision history endpoint `GET /__mockctl/history/{collection}/{id}`, returning mutation changelogs and historical state snapshots.
- [x] Dynamic template macros support array utilities (`{{$array.join}}`, `{{$array.contains}}`, `{{$array.reverse}}`, `{{$array.slice}}`, `{{$array.length}}`).
- [x] Stateful collections enforce multi-field compound uniqueness (`x-unique-together`), rejecting duplicate tuples with RFC 9110 `409 Conflict`.
- [x] Dynamic template macros support boolean logic combinators (`{{$bool.and}}`, `{{$bool.or}}`, `{{$bool.not}}`) with short-circuit evaluation.
- [x] Dynamic template macros support dictionary object manipulation (`{{$object.merge}}`, `{{$object.keys}}`, `{{$object.hasKey}}`).
- [x] Flag `--reject-deprecated-properties` in `--strict` mode strictly rejects client requests containing properties marked `deprecated: true` with RFC 9110 `422 Unprocessable Entity`.
- [x] 100% test pass rate across all 435 test scenarios with zero goroutine leaks (`goleak`). *(local `go test ./... -count=1`; 435 matrix rows → 424 unique `TestServe_*` functions)*
- [ ] Zero `golangci-lint` and `gosec` issues. *(CI-only: not run locally)*
