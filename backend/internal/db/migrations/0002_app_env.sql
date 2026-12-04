-- Environment variables injected into an app's container at start.
-- Secret values are stored as-is (this database lives on the host that runs
-- the containers anyway) but the API never returns them.
CREATE TABLE app_env (
    app    TEXT NOT NULL REFERENCES apps(name) ON DELETE CASCADE,
    key    TEXT NOT NULL,
    value  TEXT NOT NULL,
    secret INTEGER NOT NULL DEFAULT 0,       -- 1 = write-only from the API
    PRIMARY KEY (app, key)
);
