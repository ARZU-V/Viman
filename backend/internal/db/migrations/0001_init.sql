-- Apps: one row per deployed repository and where it is reachable.
CREATE TABLE apps (
    name               TEXT PRIMARY KEY,           -- slug, e.g. "my-app"
    repo               TEXT NOT NULL DEFAULT '',   -- "owner/name"
    clone_url          TEXT NOT NULL,
    branch             TEXT NOT NULL,
    container_port     TEXT NOT NULL DEFAULT '',   -- '' = use Dockerfile EXPOSE
    subdomain          TEXT NOT NULL UNIQUE,
    domain             TEXT NOT NULL,              -- subdomain + base domain
    public_url         TEXT NOT NULL DEFAULT '',
    local_url          TEXT NOT NULL DEFAULT '',
    host_port          TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL,
    commit_sha         TEXT NOT NULL DEFAULT '',
    commit_message     TEXT NOT NULL DEFAULT '',
    last_deployment_id TEXT NOT NULL DEFAULT '',
    created_at         INTEGER NOT NULL,           -- unix milliseconds
    updated_at         INTEGER NOT NULL
);

-- Deployments: every attempt to put a commit of an app live.
CREATE TABLE deployments (
    id             TEXT PRIMARY KEY,
    app            TEXT NOT NULL REFERENCES apps(name) ON DELETE CASCADE,
    repo           TEXT NOT NULL DEFAULT '',
    branch         TEXT NOT NULL DEFAULT '',
    domain         TEXT NOT NULL DEFAULT '',
    commit_sha     TEXT NOT NULL DEFAULT '',
    commit_message TEXT NOT NULL DEFAULT '',
    dockerfile     TEXT NOT NULL DEFAULT '',       -- repository | docker init | built-in
    status         TEXT NOT NULL,
    error          TEXT NOT NULL DEFAULT '',
    started_at     INTEGER NOT NULL,
    finished_at    INTEGER                         -- NULL while running
);
CREATE INDEX deployments_started ON deployments (started_at DESC);
CREATE INDEX deployments_app ON deployments (app, started_at DESC);

-- Build/deploy log lines. The autoincrement id lets the dashboard fetch only
-- the lines it has not seen yet (?after=<id>).
CREATE TABLE deployment_logs (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    deployment_id TEXT NOT NULL REFERENCES deployments(id) ON DELETE CASCADE,
    time          INTEGER NOT NULL,
    step          TEXT NOT NULL,
    level         TEXT NOT NULL,                   -- info | success | error
    text          TEXT NOT NULL
);
CREATE INDEX deployment_logs_deployment ON deployment_logs (deployment_id, id);
