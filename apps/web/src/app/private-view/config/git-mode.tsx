"use client"

import { createContext, useContext } from "react"
import type { GitMode } from "@/lib/editor"

const Git = createContext<GitMode | null>(null)

export function GitModeProvider({ git, children }: { git: GitMode | null; children: React.ReactNode }) {
  return <Git.Provider value={git}>{children}</Git.Provider>
}

export const useGitMode = () => useContext(Git)

// New items are proposed to the GitOps repository in git mode.
export const useProposesNew = () => useContext(Git) !== null

// Shown next to the save button of a form that proposes its change.
export function ProposeHint() {
  const git = useGitMode()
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
      Seer applies it once the pull request is merged.
    </p>
  )
}
