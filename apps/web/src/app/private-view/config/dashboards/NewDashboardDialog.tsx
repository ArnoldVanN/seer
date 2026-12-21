"use client"

import { zodResolver } from "@hookform/resolvers/zod"
import { useState } from "react"
import { useForm } from "react-hook-form"
import { z } from "zod"
import { type CreateDialogProps, formFields } from "@/components/config-form"
import { CreateDialog, CreateForm } from "@/components/create-dialog"
import { emptyDashboard } from "@/lib/dashboard-form"
import { keyField, keyFromName } from "@/lib/form-fields"
import { saveDashboard } from "./actions"
import { useProposesNew } from "../git-mode"

const schema = z.object({ title: z.string(), key: keyField })

type Fields = z.infer<typeof schema>

const { TextField } = formFields<Fields>()

// Creates a dashboard without sections on the given site.
export function NewDashboardDialog({ site, ...props }: CreateDialogProps & { site: string }) {
  return (
    <CreateDialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title="New dashboard"
      description={`Creates an empty dashboard${site ? ` that belongs to site ${site}` : ""}. Add its endpoints on the dashboard's page.`}
    >
      <NewDashboardForm site={site} {...props} />
    </CreateDialog>
  )
}

function NewDashboardForm({ site, name, onCreated }: CreateDialogProps & { site: string }) {
  const propose = useProposesNew(site)
  const form = useForm<Fields>({
    resolver: zodResolver(schema),
    defaultValues: { title: name, key: keyFromName(name) },
    mode: "onTouched",
  })
  const [keyFollowsTitle, setKeyFollowsTitle] = useState(true)
  return (
    <CreateForm
      form={form}
      save={(f) =>
        saveDashboard({ ...emptyDashboard, ...f, site, sections: [] }, { create: true, inline: true, propose })
      }
      onSaved={(f) =>
        onCreated({
          key: f.key.trim(),
          label: f.title.trim() || f.key.trim(),
          detail: site ? `site ${site}` : undefined,
        })
      }
    >
      <TextField
        name="title"
        label="Title"
        optional
        hint="Empty uses the key."
        onValueChange={(t) => {
          if (keyFollowsTitle) form.setValue("key", keyFromName(t), { shouldValidate: form.formState.isSubmitted })
        }}
      />
      <TextField
        name="key"
        label="Key"
        hint="Generated from the title. Used in the dashboard's URL."
        onValueChange={(k) => setKeyFollowsTitle(k === "")}
      />
    </CreateForm>
  )
}
