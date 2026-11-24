# Self-Hosted PaaS --- Product and Engineering Roadmap

> **Project goal:** Build an open-source, self-hosted PaaS that small
> teams, startups, developers, and organisations can install in their
> own private environments to deploy and manage applications without
> needing to operate every infrastructure component manually.

The product should be **simple by default, configurable when needed, and
extensible by design**. It is a practical alternative to Coolify, not a
feature-for-feature replacement.

## Local backend setup

Run the API from the `backend` directory with `go run ./cmd/server`.
The server reads `configs/config.yaml` for its HTTP address. During local
development, GitHub App settings can be placed in `backend/.env`; process
environment variables override values from that file. The GitHub integration
is optional, so the API starts without it, but `GET /api/v1/repositories`
returns `503 Service Unavailable` until it is configured.

```dotenv
GITHUB_APP_ID=123456
GITHUB_INSTALLATION_ID=12345678
GITHUB_CLIENT_ID=optional
GITHUB_PRIVATE_KEY=C:/path/to/your/private-key.pem
```

`GITHUB_PRIVATE_KEY` is a path to the PEM file, not the PEM contents. Keep
`.env` and the private key out of version control. The GitHub App must be
installed for the account or organization whose repositories you want to list.

------------------------------------------------------------------------

## 1. Product principles

-   Users install and operate the platform in infrastructure they
    control.
-   The source code is available; users are not dependent on a hosted
    control plane.
-   Common deployment workflows should work with sensible defaults.
-   Advanced users can configure the underlying infrastructure and
    integrations.
-   Infrastructure components should be optional where practical.
-   Existing applications should continue running if the dashboard or
    control plane becomes unavailable.
-   The first release should cover common use cases reliably rather than
    attempt to support every possible deployment model.

## 2. Intended users

-   Individual developers and homelab users.
-   Small engineering teams and startups.
-   Freelancers and agencies hosting client applications.
-   Organisations that need to deploy inside private networks or private
    infrastructure.

## 3. High-level architecture

``` text
                       User
                        |
                React Web Dashboard
                        |
                 HTTPS / API / SSE
                        |
                 Go Control Plane
              /          |          \
       API/Auth       Job Engine    Metadata
                         |          SQLite
                  Secure Agent API
                         |
                One or more Node Agents
                         |
              Linux host / infrastructure
                         |
       +-----------------+------------------+
       |                 |                  |
     Podman          systemd/Quadlet       Caddy
       |                 |                  |
  Containers         Service lifecycle   Routing/TLS
       |
  Apps, databases, volumes and networks
```

### Main components

  -----------------------------------------------------------------------
  Component               Responsibility          Initial technology
  ----------------------- ----------------------- -----------------------
  Web dashboard           Projects, servers,      React, TypeScript, Vite
                          deployments,            
                          configuration and       
                          monitoring              

  Control plane           API, authentication,    Go
                          metadata, jobs and      
                          orchestration           

  Node agent              Collect host            Go
                          information and manage  
                          local workloads         

  Metadata store          Users, servers,         SQLite
                          projects, apps and      
                          deployment state        

  Container runtime       Run application and     Podman
                          service containers      

  Service lifecycle       Keep managed workloads  systemd + Quadlet
                          running across reboots  

  Reverse proxy           Route domains and       Caddy
                          provide HTTPS           

  Desktop companion       Optional native client  Tauri + Rust, later
                          and local integrations  
  -----------------------------------------------------------------------

### Platform support boundary

-   **Initial server target:** Linux.
-   **Dashboard clients:** Any modern browser, including Windows, macOS
    and Linux.
-   **Future desktop client:** Windows, macOS and Linux through Tauri.
-   **Future server integrations:** K3s and external Kubernetes.
-   Windows/macOS browser access does not imply that the initial node
    agent supports running production workloads on those operating
    systems.

## 4. Infrastructure modes

The platform should avoid making one orchestration technology mandatory.

  Mode                  Purpose                                   Priority
  --------------------- ----------------------------------------- ----------
  Single-node Podman    Homelabs and individual developers        First
  Multi-node Podman     Small teams with multiple Linux servers   Later
  K3s                   Lightweight cluster orchestration         Later
  Existing Kubernetes   Organisations with an existing cluster    Later

The initial implementation should focus on a reliable single-node Podman
workflow. Design interfaces so additional runtimes can be integrated
without rewriting the product.

------------------------------------------------------------------------

# 5. Product roadmap

## Phase 0 --- Coding fluency recovery

**Goal:** Regain the ability to build small Go programs independently
before starting the platform.

### Build

-   [ ] Go module and package exercises.
-   [ ] JSON configuration parser.
-   [ ] Configuration validation and defaults.
-   [ ] Server information collector.
-   [ ] HTTP server management API.
-   [ ] SQLite persistence.
-   [ ] Background monitoring worker.
-   [ ] Structured logging and graceful shutdown.
-   [ ] Unit tests and basic benchmarks.

### Learn and research

-   Go modules, packages, structs, methods and interfaces.
-   Pointers, slices, maps and error handling.
-   Project layout and package boundaries.
-   `net/http`, JSON, HTTP status codes and request validation.
-   `context`, goroutines, channels and mutexes.
-   `database/sql`, SQLite and migrations.
-   Unit testing, race detector and structured logging.
-   Git branches, commits and debugging.

### Small problem statements

1.  **Configuration parser:** Read a JSON file into typed structs,
    validate fields and apply defaults.
2.  **Server information collector:** Return hostname, OS, architecture,
    CPU count, memory, disk and uptime.
3.  **Server API:** Implement create, list, retrieve and delete
    operations.
4.  **Persistent storage:** Store server records in SQLite and survive
    application restarts.
5.  **Background monitor:** Collect metrics periodically without
    overlapping jobs or leaking goroutines.
6.  **Graceful shutdown:** Stop HTTP handlers and background workers
    cleanly when the process receives a shutdown signal.

### Edge cases to test

-   Missing or malformed configuration.
-   Missing required fields and invalid values.
-   Permission errors and unavailable system files.
-   Concurrent requests and data races.
-   Database locks and failed transactions.
-   Shutdown during an active collection.
-   Collector taking longer than its interval.

**Exit criteria:** Build and run a small Go service with configuration,
API, SQLite, background work, tests and graceful shutdown without
following a step-by-step tutorial.

------------------------------------------------------------------------

## Phase 1 --- Platform foundation and server management

**Goal:** A user can start the platform, open the dashboard, register a
Linux server and view its status and resource information.

### Build

-   [ ] Initial repository structure.
-   [ ] Backend configuration system.
-   [ ] SQLite schema and migrations.
-   [ ] Server data model.
-   [ ] Server registration API.
-   [ ] Initial Go node agent.
-   [ ] Host information and resource collectors.
-   [ ] Heartbeat mechanism.
-   [ ] React dashboard shell.
-   [ ] Server list and server detail pages.
-   [ ] Basic API integration and error states.

### Small problem statements

1.  **Repository design:** Separate API handlers, business logic,
    persistence and system collectors.
2.  **Configuration loading:** Support config files, defaults,
    environment overrides and validation.
3.  **Server model:** Define server identity, connection details, agent
    version, status and timestamps.
4.  **Registration endpoint:** Register a server and handle duplicate or
    invalid registrations.
5.  **Linux collector:** Read CPU, memory, disk, hostname, architecture
    and uptime.
6.  **Heartbeat:** Record agent liveness and mark a server offline after
    a timeout.
7.  **Dashboard:** Display server inventory, status and resource usage.

### Edge cases to test

-   Duplicate server registration.
-   Agent reinstall or identity rotation.
-   Server address changes.
-   Agent clock differences.
-   Delayed, duplicated or missing heartbeats.
-   Missing procfs files and permission errors.
-   CPU counter reset or zero sampling interval.
-   Stale metrics and API unavailability.
-   Empty server inventory and slow dashboard requests.

**Exit criteria:** A real Linux machine can be registered, monitored and
shown as offline and online as its agent stops and reconnects.

------------------------------------------------------------------------

## Phase 2 --- Agent communication and remote management

**Goal:** The control plane can communicate reliably and securely with
agents on remote Linux servers.

### Build

-   [ ] Agent identity and enrollment.
-   [ ] Authenticated agent communication.
-   [ ] Heartbeat and health reporting.
-   [ ] Agent version reporting.
-   [ ] Command/job delivery.
-   [ ] Command execution status.
-   [ ] Retry and timeout handling.
-   [ ] Reconnection behaviour.
-   [ ] Agent installation and service management.
-   [ ] Communication diagnostics.

### Small problem statements

1.  **Agent enrollment:** Create a process for a new agent to obtain a
    unique identity and credentials.
2.  **Heartbeat protocol:** Define the request and response fields and
    server-side expiry rules.
3.  **Remote job protocol:** Send a typed job to an agent and record its
    result.
4.  **Retry strategy:** Retry temporary failures without executing
    non-idempotent operations twice.
5.  **Agent lifecycle:** Install, start, stop, upgrade and inspect the
    agent as a system service.
6.  **Connection diagnostics:** Explain whether a failure is caused by
    DNS, TLS, authentication, timeout or the agent process.

### Edge cases to test

-   Control plane restarts during a job.
-   Agent restarts during a job.
-   Network partition and reconnection.
-   Duplicate job delivery.
-   Expired or revoked credentials.
-   Old agent version communicating with a newer control plane.
-   Clock skew and delayed messages.
-   A command timing out after it has actually completed.

**Exit criteria:** An authenticated agent can reconnect after network
interruptions and safely report the outcome of remote jobs.

------------------------------------------------------------------------

## Phase 3 --- Container and runtime management

**Goal:** Manage application containers on a server without requiring
users to operate Podman manually.

### Build

-   [ ] Podman runtime adapter.
-   [ ] Container list and inspect operations.
-   [ ] Start, stop, restart and remove.
-   [ ] Image list, pull and remove.
-   [ ] Volume management.
-   [ ] Network management.
-   [ ] Resource limits.
-   [ ] Quadlet file generation.
-   [ ] systemd service integration.
-   [ ] Runtime status reporting.

### Small problem statements

1.  **Runtime interface:** Define a runtime abstraction that does not
    expose Podman-specific details to every package.
2.  **Container lifecycle:** Implement create, start, stop, restart and
    inspect operations.
3.  **Image manager:** Pull, list and remove images while tracking image
    references.
4.  **Volume manager:** Create and inspect persistent volumes.
5.  **Network manager:** Create application networks and connect
    containers.
6.  **Quadlet generator:** Generate declarative service files from
    validated application configuration.
7.  **Runtime recovery:** Compare expected application state with actual
    runtime state after an agent restart.

### Edge cases to test

-   Container already exists.
-   Image pull interrupted.
-   Container exits immediately.
-   Port already occupied.
-   Volume in use.
-   Network missing.
-   Runtime socket unavailable.
-   Permission errors in rootless mode.
-   Host reboot.
-   Container deleted outside the platform.
-   Quadlet configuration invalid.

**Exit criteria:** A user can manage a container through the dashboard,
and the workload survives a host reboot.

------------------------------------------------------------------------

## Phase 4 --- Application deployment engine

**Goal:** Deploy applications from source repositories or existing OCI
images.

### Build

-   [ ] Project and application models.
-   [ ] Git repository integration.
-   [ ] Branch and commit selection.
-   [ ] Dockerfile detection.
-   [ ] Build job execution.
-   [ ] OCI image creation and tagging.
-   [ ] Registry authentication.
-   [ ] Deployment state machine.
-   [ ] Deployment history.
-   [ ] Build and deployment logs.
-   [ ] Restart and rollback basics.

### Small problem statements

1.  **Application model:** Define the desired configuration of an
    application.
2.  **Git integration:** Clone a repository and check out a requested
    branch and commit.
3.  **Build executor:** Run a Dockerfile build using Buildah or another
    selected builder.
4.  **Build logs:** Stream output while retaining a bounded log history.
5.  **Deployment state machine:** Model queued, building, deploying,
    running, failed and cancelled states.
6.  **Image tagging:** Associate each build with an immutable commit or
    deployment identifier.
7.  **Deployment history:** Record who deployed what, when and with
    which configuration.
8.  **Rollback:** Redeploy a previously successful image and
    configuration.

### Edge cases to test

-   Repository inaccessible.
-   Invalid credentials.
-   Branch deleted.
-   Commit changes during deployment.
-   Build process hangs or exceeds resource limits.
-   Disk fills during build.
-   Build cancellation.
-   Invalid Dockerfile.
-   Image push failure.
-   Two deployments requested simultaneously.
-   Previous version unavailable during rollback.

**Exit criteria:** A user can connect a repository, build an image and
deploy a working application.

------------------------------------------------------------------------

## Phase 5 --- Networking and domains

**Goal:** Make deployed applications accessible through domains and
private networks.

### Build

-   [ ] Application port configuration.
-   [ ] Domain management.
-   [ ] Caddy configuration integration.
-   [ ] Automatic HTTPS.
-   [ ] Reverse proxy routing.
-   [ ] Internal application networking.
-   [ ] Service-to-service communication.
-   [ ] Private and public exposure settings.
-   [ ] DNS instructions.
-   [ ] Optional tunnel integration.

### Small problem statements

1.  **Port allocation:** Detect conflicts before deploying an
    application.
2.  **Domain model:** Associate one or more domains with an application.
3.  **Proxy configuration:** Generate and validate Caddy routes.
4.  **TLS lifecycle:** Handle certificate issuance, renewal and failure.
5.  **Internal discovery:** Let applications communicate using stable
    internal service names.
6.  **Private exposure:** Keep an application internal without
    accidentally publishing its port.
7.  **Tunnel integration:** Support a user-configured tunnel for private
    networks or CGNAT environments.

### Edge cases to test

-   DNS points to the wrong IP.
-   Port conflict.
-   Invalid domain.
-   Certificate issuance failure.
-   Proxy reload failure.
-   Application becomes unhealthy.
-   Two applications request the same domain.
-   Private service accidentally exposed publicly.
-   Control plane unavailable while proxy continues routing.

**Exit criteria:** A user can deploy an application and access it
through a configured domain with HTTPS.

------------------------------------------------------------------------

## Phase 6 --- Application configuration and persistent services

**Goal:** Support the configuration and storage needs of common
applications.

### Build

-   [ ] Environment variables.
-   [ ] Encrypted secrets.
-   [ ] Persistent volumes.
-   [ ] Bind mounts.
-   [ ] Database templates.
-   [ ] Database connection information.
-   [ ] Backup and restore.
-   [ ] S3-compatible backup target.
-   [ ] Configuration versioning.

### Small problem statements

1.  **Environment management:** Validate and apply application
    environment variables.
2.  **Secret storage:** Encrypt secrets at rest and avoid exposing them
    in logs or API responses.
3.  **Volume attachment:** Attach persistent storage to an application.
4.  **Database templates:** Deploy common database containers with
    persistent storage.
5.  **Backup job:** Create and store database or volume backups.
6.  **Restore workflow:** Restore into a new location and verify the
    result.
7.  **Configuration history:** Track changes and support recovery of
    previous configuration.

### Edge cases to test

-   Missing required environment variable.
-   Secret key lost.
-   Secret accidentally included in logs.
-   Volume permission mismatch.
-   Disk full.
-   Backup interrupted.
-   Backup corrupted.
-   Restore into incompatible database version.
-   Application starts before its database is ready.

**Exit criteria:** A user can deploy an application with secrets and
persistent storage, back it up and restore it.

------------------------------------------------------------------------

## Phase 7 --- Reliability and observability

**Goal:** Make the platform diagnosable and resilient to common
failures.

### Build

-   [ ] Application health checks.
-   [ ] Restart policies.
-   [ ] Resource monitoring.
-   [ ] CPU and memory limits.
-   [ ] Log streaming and retention.
-   [ ] Deployment failure reporting.
-   [ ] Rollback improvements.
-   [ ] Notifications.
-   [ ] Disk and storage alerts.
-   [ ] Platform health page.

### Small problem statements

1.  **Health checker:** Support HTTP, TCP and command-based health
    checks.
2.  **Restart policy:** Restart failed applications according to
    configured policy.
3.  **Metrics collector:** Collect container and host metrics without
    excessive overhead.
4.  **Log service:** Stream logs and enforce retention limits.
5.  **Failure diagnosis:** Convert runtime and deployment errors into
    actionable messages.
6.  **Notification system:** Notify users about failed deployments,
    offline servers and backup failures.

### Edge cases to test

-   Health endpoint returns an unexpected status.
-   Health check times out.
-   Application repeatedly crashes.
-   Log output grows without bound.
-   Metrics source becomes unavailable.
-   Alert fires repeatedly.
-   Notification provider is down.
-   Rollback also fails.

**Exit criteria:** Users can identify why an application failed and
recover it without manually inspecting every host process.

------------------------------------------------------------------------

## Phase 8 --- Extensibility and infrastructure modes

**Goal:** Support different infrastructure needs without making the
basic product difficult to use.

### Build

-   [ ] Runtime/provider interfaces.
-   [ ] Optional K3s integration.
-   [ ] External Kubernetes integration.
-   [ ] Multi-server inventory.
-   [ ] Basic placement and scheduling.
-   [ ] Application templates.
-   [ ] Integration configuration.
-   [ ] Public API and API tokens.
-   [ ] Webhooks.
-   [ ] Custom deployment configuration.

### Small problem statements

1.  **Provider interface:** Define the contract between the platform and
    an infrastructure provider.
2.  **K3s provider:** Map common application operations to Kubernetes
    resources.
3.  **Server selection:** Select a suitable node based on available
    resources and configured constraints.
4.  **Template system:** Define reusable templates for common
    applications and databases.
5.  **Integration interface:** Add external providers without coupling
    them to core business logic.
6.  **API tokens:** Create scoped tokens with revocation and expiry.
7.  **Webhooks:** Trigger deployment workflows from repository events.

### Edge cases to test

-   Provider unavailable.
-   Node runs out of resources.
-   Node becomes disconnected.
-   Kubernetes API version changes.
-   Template version changes.
-   Integration credentials expire.
-   API token revoked during use.
-   Webhook delivered more than once.

**Exit criteria:** The platform can support at least one additional
infrastructure mode without rewriting its core application and project
management logic.

------------------------------------------------------------------------

## Phase 9 --- Security and production readiness

**Goal:** Make the software safe to install and operate in real private
environments.

### Build

-   [ ] Authentication.
-   [ ] User and team management.
-   [ ] Role-based access control.
-   [ ] Agent credential rotation.
-   [ ] Audit logs.
-   [ ] Secure secret handling.
-   [ ] Container hardening options.
-   [ ] Build isolation.
-   [ ] Backup verification.
-   [ ] Upgrade and migration process.
-   [ ] Installer and uninstall process.
-   [ ] Security documentation.

### Small problem statements

1.  **Authentication:** Implement secure login and session handling.
2.  **Authorization:** Enforce permissions on every sensitive API
    operation.
3.  **Agent trust:** Rotate, revoke and validate agent credentials.
4.  **Audit logging:** Record security-sensitive actions with actor and
    timestamp.
5.  **Build isolation:** Restrict untrusted build scripts, credentials,
    mounts, network access and resource usage.
6.  **Upgrade manager:** Apply migrations and upgrade binaries without
    losing user configuration.
7.  **Recovery:** Restore platform metadata and workloads from
    documented backups.

### Edge cases to test

-   Unauthorized API request.
-   Expired session.
-   Revoked agent credential.
-   Privilege escalation attempt.
-   Malicious build script.
-   Secrets exposed in build logs.
-   Upgrade interrupted.
-   Migration failure.
-   Backup restore failure.
-   Insecure default configuration.

**Exit criteria:** A new user can install, secure, upgrade and recover
the platform using documented procedures.

------------------------------------------------------------------------

## Phase 10 --- Release and maintenance

**Goal:** Make the project usable by people who did not build it.

### Build

-   [ ] Installation scripts.
-   [ ] Linux package or binary releases.
-   [ ] Configuration reference.
-   [ ] Architecture documentation.
-   [ ] Quick-start guide.
-   [ ] Example deployments.
-   [ ] Upgrade guide.
-   [ ] Troubleshooting guide.
-   [ ] Automated CI tests.
-   [ ] Release process.
-   [ ] Issue templates and contribution guide.
-   [ ] Optional Tauri desktop companion.

### Exit criteria

-   A clean Linux machine can be provisioned using the documented
    installation process.
-   A user can deploy a sample application without reading the source
    code.
-   Failures produce useful diagnostics.
-   Upgrades and backups are documented and tested.
-   Contributors can understand the architecture and run the test suite.

------------------------------------------------------------------------

# 6. Initial dashboard scope

The dashboard should expose common operations without overwhelming new
users.

## Main navigation

``` text
Overview
Servers
Projects
Applications
Databases
Domains
Storage
Monitoring
Deployments & Logs
Settings
```

## Application detail page

``` text
Application
├── Overview
├── Deployments
├── Logs
├── Environment
├── Domains
├── Storage
├── Health
└── Settings
```

Use progressive disclosure: show common settings first and advanced
runtime, networking and resource configuration when requested.

# 7. Initial data model

Start with these entities. Add more only when a real feature requires
them.

  Entity                Purpose
  --------------------- ------------------------------------
  User                  Platform user
  Team                  Shared ownership and access
  Server                Managed Linux host
  Agent                 Installed node agent and identity
  Project               Logical application grouping
  Environment           Development, staging or production
  Application           Desired application configuration
  Deployment            A particular build and rollout
  Image                 Built or pulled OCI image
  Domain                Application routing configuration
  EnvironmentVariable   Application configuration
  Secret                Encrypted sensitive configuration
  Volume                Persistent storage
  Database              Managed database service
  HealthCheck           Application health configuration
  Backup                Backup and restore records
  AuditLog              Security-sensitive activity

Keep **desired configuration** separate from **observed runtime state**.
A user may request that an application run with a particular image,
while the actual container may be stopped or still deploying.

# 8. Initial repository structure

Do not create every package immediately. Grow the structure as the
implementation requires it.

``` text
paas/
├── cmd/
│   ├── server/
│   ├── agent/
│   └── cli/
├── internal/
│   ├── api/
│   ├── auth/
│   ├── users/
│   ├── projects/
│   ├── applications/
│   ├── deployments/
│   ├── servers/
│   ├── workers/
│   ├── runtime/
│   │   └── podman/
│   ├── builds/
│   ├── networking/
│   │   └── caddy/
│   ├── storage/
│   ├── secrets/
│   ├── health/
│   ├── monitoring/
│   └── backups/
├── migrations/
├── web/
│   └── src/
├── templates/
├── scripts/
├── docs/
├── go.mod
└── README.md
```

# 9. Engineering rules

1.  Build a modular monolith before considering microservices.
2.  Keep the control plane separate from the node-level execution
    responsibilities.
3.  Never expose the Podman socket publicly.
4.  Do not assume that a successful API response means a deployment
    succeeded.
5.  Make long-running operations asynchronous and track their state.
6.  Use timeouts and cancellation for external operations.
7.  Make retries safe; design idempotency into operations that may be
    delivered more than once.
8.  Keep logs bounded and redact secrets.
9.  Test failure paths, not just successful workflows.
10. Keep infrastructure providers behind clear interfaces.
11. Do not introduce Kafka, Redis, Kubernetes or a complex distributed
    database without a demonstrated requirement.
12. Document operational assumptions and supported configurations.

# 10. Initial non-functional targets

These are engineering targets to measure, not guaranteed performance
claims.

-   Low idle resource usage for the management layer.
-   One-node installation with minimal dependencies.
-   Existing workloads continue running when the control plane is
    unavailable.
-   Clear recovery after agent or host restarts.
-   Bounded logs and metrics storage.
-   No public access to privileged runtime sockets.
-   Predictable upgrades and database migrations.
-   Useful diagnostics for failed operations.

Benchmark the actual platform on modest hardware. Measure idle RAM, CPU,
disk usage, deployment time, agent overhead and recovery behaviour.

# 11. Working method and completion gates

Work through one phase at a time.

For every problem:

1.  Research the concepts and official documentation.
2.  Write a short design before coding.
3.  Define inputs, outputs and failure behaviour.
4.  Implement the smallest working version.
5.  Add tests, including edge cases.
6.  Run the program and inspect its actual behaviour.
7.  Document design decisions and known limitations.
8.  Review the code before moving to the next problem.

Do not move to the next phase simply because the code compiles. Move
when the current phase's acceptance criteria are demonstrated.

## Current starting point

**Start with Phase 0, Problem 1: Go configuration parser.**

Before implementation, write down:

-   Which packages you will create.
-   Which structs you need.
-   Which functions you will implement.
-   How validation and defaults will work.
-   How missing fields will differ from explicitly supplied zero values.
-   Which invalid inputs you will test.

The first milestone is not a large feature. It is demonstrating that you
can independently design, implement, test and explain a small piece of
software.
