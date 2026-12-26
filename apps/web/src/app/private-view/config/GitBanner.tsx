import { GitPullRequestIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import type { GitMode } from "@/lib/editor"

// Shown on the editor's list pages while the GitOps repository has something
// to act on: an open pull request, or a file that isn't applied.
export function GitBanner({ git }: { git: GitMode | null }) {
  if (!git) return null
  const pr = git.pullRequest
  return (
    <>
      {pr && (
        <Alert className="argus-git-banner">
          <GitPullRequestIcon />
          <AlertTitle>Changes waiting for review</AlertTitle>
          <AlertDescription>
            <p>
              <a href={pr.url} target="_blank" rel="noreferrer" className="font-medium underline underline-offset-4">
                Pull request #{pr.number}
              </a>{" "}
              into {git.repo} has changes from the editor that aren&apos;t merged yet. Argus applies them once it&apos;s
              merged.
            </p>
          </AlertDescription>
        </Alert>
      )}
      {git.error && (
        <Alert variant="destructive">
          <TriangleAlertIcon />
          <AlertTitle>The file on {git.branch} isn&apos;t applied</AlertTitle>
          <AlertDescription className="whitespace-pre-line">
            {git.error}
            {"\n"}Argus keeps using the last valid version until the file is fixed.
          </AlertDescription>
        </Alert>
      )}
    </>
  )
}
