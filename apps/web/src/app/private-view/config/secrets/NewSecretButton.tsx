"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { SecretDialog } from "./SecretDialog"

export function NewSecretButton({ sites, disabled }: { sites: string[]; disabled: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button className="argus-button" disabled={disabled} onClick={() => setOpen(true)}>
        New secret
      </Button>
      <SecretDialog open={open} onOpenChange={setOpen} sites={sites} />
    </>
  )
}
