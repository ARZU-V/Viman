import { Repolist } from "../components/repoList";
import { ProjectsTable } from "../components/dashboard";
import { useApps, useDeployments } from "../hooks/usePlatform";

export function Projects() {
  const { data: apps, refetch } = useApps();
  const { data: deployments } = useDeployments();

  return (
    <main className="mx-auto max-w-[1400px] space-y-8 px-6 py-7">
      <div className="rise">
        <p className="eyebrow">// PROJECTS</p>
        <h1 className="mt-2 font-display text-[28px] font-semibold text-ink">Launch something new.</h1>
        <p className="mt-2 text-[13px] text-muted">
          Pick a repository, hit Deploy, and it goes live on its own subdomain.
        </p>
      </div>

      <ProjectsTable apps={apps} deployments={deployments} refetch={refetch} />

      <section>
        <div className="mb-4 flex items-center justify-between">
          <h2 className="font-display text-[16px] font-semibold text-ink">Import from GitHub</h2>
          <span className="text-[11px] text-muted">Repos the Viman GitHub App can access</span>
        </div>
        <Repolist onDeployed={refetch} />
      </section>
    </main>
  );
}
