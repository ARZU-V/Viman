-- Zero-downtime deploys, rollbacks, webhooks and previews.

-- Each deployment runs in its own container (viman-<app>-<suffix>) built
-- from its own image (<app>:<deployment id>); the app remembers which one
-- is serving traffic.
ALTER TABLE apps ADD COLUMN container          TEXT    NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN image              TEXT    NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN live_deployment_id TEXT    NOT NULL DEFAULT '';
-- Path the readiness check requests before traffic is switched ('' = /).
ALTER TABLE apps ADD COLUMN health_path        TEXT    NOT NULL DEFAULT '';
-- GitHub webhooks: redeploy on push to the app's branch; preview each PR.
ALTER TABLE apps ADD COLUMN auto_deploy        INTEGER NOT NULL DEFAULT 1;
ALTER TABLE apps ADD COLUMN previews           INTEGER NOT NULL DEFAULT 0;
-- Preview apps point at the app they preview and the PR they come from.
ALTER TABLE apps ADD COLUMN parent             TEXT    NOT NULL DEFAULT '';
ALTER TABLE apps ADD COLUMN pr_number          INTEGER NOT NULL DEFAULT 0;

ALTER TABLE deployments ADD COLUMN image       TEXT NOT NULL DEFAULT '';  -- '' once pruned
ALTER TABLE deployments ADD COLUMN full_commit TEXT NOT NULL DEFAULT '';
-- What started it: manual | commit | push | preview | rollback
ALTER TABLE deployments ADD COLUMN trigger     TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE deployments ADD COLUMN rollback_of TEXT NOT NULL DEFAULT '';

-- Build-time variables are also passed to the image build as --build-arg.
ALTER TABLE app_env ADD COLUMN build INTEGER NOT NULL DEFAULT 0;
