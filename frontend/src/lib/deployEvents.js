// Coordination between the deploy popup and the global deploy watcher.
// The popup "claims" the deployment it is showing, so the watcher doesn't
// also pop a toast / redirect dialog for it.

const claimed = new Set();

export const claim = (id) => claimed.add(id);
export const release = (id) => claimed.delete(id);
export const isClaimed = (id) => claimed.has(id);

// Fired right after POST /deploy succeeds, so the watcher shows the deploy
// immediately instead of waiting for its next poll.
export const DEPLOY_STARTED = "viman:deploy-started";
export function announceDeploy(deployment) {
  window.dispatchEvent(new CustomEvent(DEPLOY_STARTED, { detail: deployment }));
}
