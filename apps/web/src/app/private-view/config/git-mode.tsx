"use client"

import { createContext, useContext } from "react"
import type { GitMode, GitRepos } from "@/lib/editor"

const Git = createContext<GitRepos>({ deployment: null, sites: {} })

export function GitModeProvider({ repos, children }: { repos: GitRepos; children: React.ReactNode }) {
  return <Git.Provider value={repos}>{children}</Git.Provider>
}

// The repository an item of site is proposed to: the site's own, or else the
// deployment's. An existing item stays in the repository named repo, which
// for an item moved to a site with its own repository is still the
// deployment's.
export function repoFor(repos: GitRepos, site: string, repo?: string): GitMode | null {
  const candidates = [repos.sites[site], repos.deployment].filter((r): r is GitMode => r != null)
  if (repo) return candidates.find((r) => r.repo === repo) ?? null
  return candidates[0] ?? null
}

export const useRepoFor = (site: string, repo?: string) => repoFor(useContext(Git), site, repo)

// Whether a new item of site is proposed to a repository.
export const useProposesNew = (site = "") => useRepoFor(site) !== null

// Shown next to the save button of a form that proposes its change.
export function ProposeHint({ site = "", repo }: { site?: string; repo?: string }) {
  const git = useRepoFor(site, repo)
  if (!git) return null
  return (
    <p className="self-center text-sm text-muted-foreground">
      {git.pullRequest ? (
        <>
          Adds a commit to{" "}
          <a href={git.pullRequest.url} target="_blank" rel="noreferrer" className="underline underline-offset-4">
            pull request #{git.pullRequest.number}
          </a>{" "}
          in {git.repo}.
        </>
      ) : (
        `Opens a pull request in ${git.repo}.`
      )}{" "}
      Argus applies it once the pull request is merged.
    </p>
  )
}
