import { KeyRoundIcon, TriangleAlertIcon } from "lucide-react"
import type { KeyRotation } from "@argus/protos/secrets"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"

const secrets = (n: number) => (n === 1 ? "1 secret" : `${n} secrets`)

export function KeyRotationBanner({ rotation }: { rotation?: KeyRotation }) {
  if (!rotation) return null
  const { previousKey, replicas, replicasOnKey, pending, unreadable } = rotation
  return (
    <>
      {unreadable > 0 && (
        <Alert variant="destructive">
          <TriangleAlertIcon />
          <AlertTitle>{secrets(unreadable)} can&apos;t be decrypted</AlertTitle>
          <AlertDescription>
            {previousKey
              ? "Neither ARGUS_SECRETS_KEY nor ARGUS_SECRETS_KEY_PREVIOUS is the key that encrypted them."
              : "ARGUS_SECRETS_KEY isn't the key that encrypted them. If the key was changed, set the old key as ARGUS_SECRETS_KEY_PREVIOUS and argus re-encrypts them with the new one."}{" "}
            Checks and alerts that reference them fail until then.
          </AlertDescription>
        </Alert>
      )}
      {replicasOnKey < replicas ? (
        <Alert>
          <KeyRoundIcon />
          <AlertTitle>{previousKey ? "Rotating ARGUS_SECRETS_KEY" : "Replicas have different keys"}</AlertTitle>
          <AlertDescription>
            {previousKey
              ? `${replicasOnKey} of ${replicas} replicas run with the new key. Argus re-encrypts the ${secrets(pending)} that ARGUS_SECRETS_KEY_PREVIOUS encrypted once every replica does.`
              : `${replicasOnKey} of ${replicas} replicas run with the same ARGUS_SECRETS_KEY as this one. A replica with another key can't decrypt the secrets the others store, so give every replica the same key.`}
          </AlertDescription>
        </Alert>
      ) : (
        previousKey && (
          <Alert>
            <KeyRoundIcon />
            {pending > 0 ? (
              <>
                <AlertTitle>Re-encrypting {secrets(pending)}</AlertTitle>
                <AlertDescription>
                  Every replica runs with the new ARGUS_SECRETS_KEY, so argus is re-encrypting the secrets that
                  ARGUS_SECRETS_KEY_PREVIOUS encrypted.
                </AlertDescription>
              </>
            ) : (
              <>
                <AlertTitle>Key rotation complete</AlertTitle>
                <AlertDescription>
                  Every secret is encrypted with the new ARGUS_SECRETS_KEY. Unset ARGUS_SECRETS_KEY_PREVIOUS and
                  redeploy. With the Helm chart, set secrets.previousSecretsKey to an empty value.
                </AlertDescription>
              </>
            )}
          </Alert>
        )
      )}
    </>
  )
}
