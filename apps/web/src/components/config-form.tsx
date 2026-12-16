"use client"

// Building blocks for the config editor's forms: shadcn fields wired to
// react-hook-form, inside the form's FormProvider.

import { ChevronDownIcon } from "lucide-react"
import { createContext, useContext, useId } from "react"
import { Controller, useFormContext, type FieldPath, type FieldValues } from "react-hook-form"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"

export type Option = { value: string; label: string; description: string }

// Disables every section's fields, for config file rows (shown, not edited)
// and while saving. Each section disables its own fields, so sections can
// still expand and collapse.
export const ReadOnly = createContext(false)

export function Section({ title, defaultOpen = true, children }: { title: string; defaultOpen?: boolean; children: React.ReactNode }) {
  const readOnly = useContext(ReadOnly)
  return (
    <Collapsible defaultOpen={defaultOpen} asChild>
      <Card className="seer-config-section gap-0 py-0">
        <CardHeader className="p-0">
          <CollapsibleTrigger className="group flex w-full items-center justify-between px-4 py-3 text-left">
            <CardTitle className="text-base font-semibold">{title}</CardTitle>
            <ChevronDownIcon className="size-4 text-muted-foreground transition-transform group-data-[state=open]:rotate-180" />
          </CollapsibleTrigger>
        </CardHeader>
        <CollapsibleContent>
          <CardContent className="border-t px-4 py-4">
            <fieldset disabled={readOnly} className="grid gap-4 sm:grid-cols-2">
              {children}
            </fieldset>
          </CardContent>
        </CollapsibleContent>
      </Card>
    </Collapsible>
  )
}

type TextFieldProps<T extends FieldValues> = {
  name: FieldPath<T>
  label: string
  hint?: string
  optional?: boolean
  wide?: boolean
  multiline?: boolean
  mono?: boolean
  placeholder?: string
  readOnly?: boolean
  autoComplete?: string
  inputMode?: "numeric"
  onValueChange?: (v: string) => void
}

type SelectFieldProps<T extends FieldValues> = { name: FieldPath<T>; label: string; options: Option[] }

type CheckFieldProps<T extends FieldValues> = { name: FieldPath<T>; label: string; hint?: string }

// The field components, typed to one form's fields so names are checked.
export function formFields<T extends FieldValues>() {
  return { TextField, SelectField, CheckField } as {
    TextField: (p: TextFieldProps<T>) => React.ReactNode
    SelectField: (p: SelectFieldProps<T>) => React.ReactNode
    CheckField: (p: CheckFieldProps<T>) => React.ReactNode
  }
}

function TextField({ name, label, hint, optional, wide, multiline, mono, onValueChange, ...input }: TextFieldProps<FieldValues>) {
  const { control } = useFormContext()
  const id = useId()
  return (
    <Controller
      control={control}
      name={name}
      render={({ field, fieldState }) => {
        const props = {
          ...input,
          ...field,
          id,
          value: field.value ?? "",
          onChange: (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => {
            field.onChange(e.target.value)
            onValueChange?.(e.target.value)
          },
          "aria-invalid": fieldState.invalid,
        }
        return (
          <Field data-invalid={fieldState.invalid} className={wide ? "sm:col-span-2" : undefined}>
            <FieldLabel htmlFor={id}>
              {label}
              {optional && <span className="font-normal text-muted-foreground">(optional)</span>}
            </FieldLabel>
            {multiline ? <Textarea rows={3} className={mono ? "font-mono" : undefined} {...props} /> : <Input {...props} />}
            {hint && <FieldDescription>{hint}</FieldDescription>}
            <FieldError errors={[fieldState.error]} />
          </Field>
        )
      }}
    />
  )
}

function SelectField({ name, label, options }: SelectFieldProps<FieldValues>) {
  const { control } = useFormContext()
  const id = useId()
  return (
    <Controller
      control={control}
      name={name}
      render={({ field, fieldState }) => (
        <Field data-invalid={fieldState.invalid}>
          <FieldLabel htmlFor={id}>{label}</FieldLabel>
          <Select value={field.value} onValueChange={field.onChange}>
            <SelectTrigger id={id} className="w-full" aria-invalid={fieldState.invalid}>
              {/* Only the label in the trigger, not the description. */}
              <SelectValue>{options.find((o) => o.value === field.value)?.label ?? field.value}</SelectValue>
            </SelectTrigger>
            <SelectContent>
              {options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  <div className="grid">
                    <span>{o.label}</span>
                    {o.description && <span className="text-xs text-muted-foreground">{o.description}</span>}
                  </div>
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <FieldError errors={[fieldState.error]} />
        </Field>
      )}
    />
  )
}

function CheckField({ name, label, hint }: CheckFieldProps<FieldValues>) {
  const { control } = useFormContext()
  return (
    <Controller
      control={control}
      name={name}
      render={({ field }) => (
        <CheckRow
          name={field.name}
          label={label}
          hint={hint}
          checked={field.value === true}
          onCheckedChange={(v) => field.onChange(v === true)}
        />
      )}
    />
  )
}

// A checkbox with its label and hint. Uncontrolled without checked, for
// plain forms posted to an action.
export function CheckRow({
  name,
  label,
  hint,
  checked,
  onCheckedChange,
}: {
  name: string
  label: string
  hint?: string
  checked?: boolean
  onCheckedChange?: (v: boolean | "indeterminate") => void
}) {
  const id = useId()
  return (
    <Field orientation="horizontal">
      <Checkbox id={id} name={name} checked={checked} onCheckedChange={onCheckedChange} />
      <FieldContent>
        <FieldLabel htmlFor={id} className="cursor-pointer">
          {label}
        </FieldLabel>
        {hint && <FieldDescription>{hint}</FieldDescription>}
      </FieldContent>
    </Field>
  )
}
