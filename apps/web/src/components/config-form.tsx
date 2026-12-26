"use client"

// Building blocks for the config editor's forms: shadcn fields wired to
// react-hook-form, inside the form's FormProvider.

import { ArrowDownIcon, ArrowUpIcon, ChevronDownIcon, PlusIcon, XIcon } from "lucide-react"
import { createContext, useContext, useId, useState } from "react"
import { Controller, useFormContext, type FieldPath, type FieldValues } from "react-hook-form"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import {
  Combobox,
  ComboboxContent,
  ComboboxEmpty,
  ComboboxInput,
  ComboboxItem,
  ComboboxList,
} from "@/components/ui/combobox"
import { Field, FieldContent, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Textarea } from "@/components/ui/textarea"
import { DateTimePicker, TimePicker } from "./date-time-picker"

export type Option = { value: string; label: string; description: string }

// Disables every section's fields, for config file rows (shown, not edited)
// and while saving. Each section disables its own fields, so sections can
// still expand and collapse.
export const ReadOnly = createContext(false)

export function Section({
  title,
  defaultOpen = true,
  children,
}: {
  title: string
  defaultOpen?: boolean
  children: React.ReactNode
}) {
  const readOnly = useContext(ReadOnly)
  return (
    <Collapsible defaultOpen={defaultOpen} asChild>
      <Card className="argus-config-section gap-0 py-0">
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
  type?: "datetime-local" | "time"
  onValueChange?: (v: string) => void
}

type SelectFieldProps<T extends FieldValues> = {
  name: FieldPath<T>
  label: string
  options: Option[]
  onValueChange?: (v: string) => void
}

type CheckFieldProps<T extends FieldValues> = { name: FieldPath<T>; label: string; hint?: string }

type SiteFieldProps<T extends FieldValues> = {
  name: FieldPath<T>
  label: string
  hint?: string
  sites: string[]
  create?: (p: CreateDialogProps) => React.ReactNode
  disabled?: boolean
}

// A key the list field can add, such as a dashboard or an endpoint.
export type KeyOption = { key: string; label: string; detail?: string; badge?: string }

// The dialog a picker opens to create the item to pick.
export type CreateDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  // The picker's search text, to prefill the new item's name.
  name: string
  onCreated: (o: KeyOption) => void
}

// The value of the pickers' create item. Keys start with a letter or digit,
// so no option has it.
const CREATE = "_create"

type KeyListFieldProps<T extends FieldValues> = {
  name: FieldPath<T>
  label: string
  hint?: string
  options: KeyOption[]
  // Singular, for the empty and missing messages: "dashboard".
  noun: string
  placeholder?: string
  create?: (p: CreateDialogProps) => React.ReactNode
}

// The field components, typed to one form's fields so names are checked.
export function formFields<T extends FieldValues>() {
  return { TextField, SelectField, CheckField, KeyListField, SiteField } as {
    TextField: (p: TextFieldProps<T>) => React.ReactNode
    SelectField: (p: SelectFieldProps<T>) => React.ReactNode
    CheckField: (p: CheckFieldProps<T>) => React.ReactNode
    KeyListField: (p: KeyListFieldProps<T>) => React.ReactNode
    SiteField: (p: SiteFieldProps<T>) => React.ReactNode
  }
}

function TextField({
  name,
  label,
  hint,
  optional,
  wide,
  multiline,
  mono,
  onValueChange,
  ...input
}: TextFieldProps<FieldValues>) {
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
            {input.type === "datetime-local" ? (
              <DateTimePicker
                id={id}
                value={props.value}
                onChange={(v) => {
                  field.onChange(v)
                  onValueChange?.(v)
                }}
                onBlur={field.onBlur}
                disabled={input.readOnly}
                invalid={fieldState.invalid}
                clearable={optional}
              />
            ) : input.type === "time" ? (
              <TimePicker
                id={id}
                value={props.value}
                onChange={(v) => {
                  field.onChange(v)
                  onValueChange?.(v)
                }}
                onBlur={field.onBlur}
                disabled={input.readOnly}
                invalid={fieldState.invalid}
              />
            ) : multiline ? (
              <Textarea rows={3} className={mono ? "font-mono" : undefined} {...props} />
            ) : (
              <Input {...props} />
            )}
            {hint && <FieldDescription>{hint}</FieldDescription>}
            <FieldError errors={[fieldState.error]} />
          </Field>
        )
      }}
    />
  )
}

function SelectField({ name, label, options, onValueChange }: SelectFieldProps<FieldValues>) {
  const { control } = useFormContext()
  const id = useId()
  return (
    <Controller
      control={control}
      name={name}
      render={({ field, fieldState }) => (
        <Field data-invalid={fieldState.invalid}>
          <FieldLabel htmlFor={id}>{label}</FieldLabel>
          <Select
            value={field.value}
            onValueChange={(v) => {
              field.onChange(v)
              onValueChange?.(v)
            }}
          >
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

// An ordered list of keys picked from options. The combobox below the list
// offers the options not picked yet, filtered by key, name or detail. Picked
// keys without an option, such as a dashboard deleted since, are flagged as
// missing. With create, the combobox ends with an item that opens the create
// dialog, and the created item is added to the list.
function KeyListField({
  name,
  label,
  hint,
  options,
  noun,
  placeholder = "Search by key or name",
  create,
}: KeyListFieldProps<FieldValues>) {
  const { control, getValues, setValue } = useFormContext()
  const id = useId()
  const [query, setQuery] = useState("")
  const [creating, setCreating] = useState(false)
  const byKey = new Map(options.map((o) => [o.key, o]))
  return (
    <Controller
      control={control}
      name={name}
      render={({ field, fieldState }) => {
        const keys: string[] = field.value ?? []
        const set = (next: string[]) => field.onChange(next)
        const move = (i: number, by: number) => {
          const next = [...keys]
          next.splice(i + by, 0, ...next.splice(i, 1))
          set(next)
        }
        return (
          <Field data-invalid={fieldState.invalid} className="sm:col-span-2">
            <FieldLabel htmlFor={id}>{label}</FieldLabel>
            {keys.length > 0 && (
              <ol className="argus-key-list grid divide-y rounded-md border">
                {keys.map((k, i) => {
                  const o = byKey.get(k)
                  return (
                    <li key={k} className="flex items-center gap-2 px-3 py-1.5 text-sm">
                      <span className="w-5 text-xs text-muted-foreground tabular-nums">{i + 1}</span>
                      <span className="min-w-0 flex-1 truncate">
                        <OptionText option={o} fallback={k} />
                      </span>
                      {!o && <Badge variant="destructive">No such {noun}</Badge>}
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        aria-label={`Move ${k} up`}
                        disabled={i === 0}
                        onClick={() => move(i, -1)}
                      >
                        <ArrowUpIcon />
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        aria-label={`Move ${k} down`}
                        disabled={i === keys.length - 1}
                        onClick={() => move(i, 1)}
                      >
                        <ArrowDownIcon />
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-xs"
                        aria-label={`Remove ${k}`}
                        onClick={() => set(keys.filter((x) => x !== k))}
                      >
                        <XIcon />
                      </Button>
                    </li>
                  )
                })}
              </ol>
            )}
            <Combobox<KeyOption>
              items={[...options.filter((o) => !keys.includes(o.key)), ...(create ? [{ key: CREATE, label: "" }] : [])]}
              // Always empty: picking an option adds it to the list above.
              value={null}
              onValueChange={(o) => {
                if (!o) return
                if (o.key === CREATE) return setCreating(true)
                set([...keys, o.key])
                setQuery("")
              }}
              inputValue={query}
              onInputValueChange={setQuery}
              // The create item keeps the search text, which prefills its name.
              itemToStringLabel={(o) => (o.key === CREATE ? query : o.label || o.key)}
              filter={(o, q) =>
                o.key === CREATE ||
                [o.key, o.label, o.detail].some((t) => t?.toLowerCase().includes(q.trim().toLowerCase()))
              }
              autoHighlight
            >
              <ComboboxInput id={id} placeholder={placeholder} aria-invalid={fieldState.invalid} className="w-full" />
              <ComboboxContent>
                <ComboboxEmpty>No {noun} matches.</ComboboxEmpty>
                <ComboboxList>
                  {(o: KeyOption) =>
                    o.key === CREATE ? (
                      <ComboboxItem key={o.key} value={o} className="argus-create-item">
                        <PlusIcon />
                        <span className="min-w-0 truncate">
                          Create {noun}
                          {query.trim() && <span className="text-muted-foreground"> {query.trim()}</span>}
                        </span>
                      </ComboboxItem>
                    ) : (
                      <ComboboxItem key={o.key} value={o}>
                        <span className="min-w-0 truncate">
                          <OptionText option={o} fallback={o.key} />
                        </span>
                      </ComboboxItem>
                    )
                  }
                </ComboboxList>
              </ComboboxContent>
            </Combobox>
            {hint && <FieldDescription>{hint}</FieldDescription>}
            <FieldError errors={[fieldState.error]} />
            {create?.({
              open: creating,
              onOpenChange: setCreating,
              name: query.trim(),
              onCreated: (o) => {
                setValue(name, [...(getValues(name) ?? []), o.key], {
                  shouldDirty: true,
                  shouldValidate: fieldState.isTouched,
                })
                setQuery("")
                setCreating(false)
              },
            })}
          </Field>
        )
      }}
    />
  )
}

function OptionText({ option, fallback }: { option?: KeyOption; fallback: string }) {
  return (
    <>
      {option?.label || fallback}
      {option?.label && option.label !== option.key && (
        <span className="ml-2 font-mono text-xs text-muted-foreground">{option.key}</span>
      )}
      {option?.detail && <span className="ml-1 text-xs text-muted-foreground">· {option.detail}</span>}
      {option?.badge && (
        <Badge variant="outline" className="ml-2 text-muted-foreground">
          {option.badge}
        </Badge>
      )}
    </>
  )
}

// The select's value for the top level, whose site key is "". A select item
// can't have an empty value, and site keys can't start with _.
const TOP_LEVEL = "_top"

// A site key picked from the existing sites, or none for the top level. A
// key that no site has, such as a site deleted since, stays selected and is
// flagged. Without any sites or create there's nothing to pick, so the field
// is hidden and the value stays on the top level. With create, the select
// ends with an item that opens the create dialog, and the created site is
// selected.
function SiteField({ name, label, hint, sites: given, create, disabled }: SiteFieldProps<FieldValues>) {
  const { control } = useFormContext()
  const id = useId()
  const [creating, setCreating] = useState(false)
  // Sites created in the dialog, which the page's sites omit until it loads
  // again.
  const [created, setCreated] = useState<string[]>([])
  const sites = [...given, ...created.filter((k) => !given.includes(k))]
  return (
    <Controller
      control={control}
      name={name}
      render={({ field, fieldState }) => {
        const value: string = field.value ?? ""
        if (!value && sites.length === 0 && !create) return <></>
        const keys = value && !sites.includes(value) ? [...sites, value] : sites
        const labelFor = (k: string) => (sites.includes(k) ? k : `${k} (no such site)`)
        return (
          <Field data-invalid={fieldState.invalid}>
            <FieldLabel htmlFor={id}>
              {label}
              <span className="font-normal text-muted-foreground">(optional)</span>
            </FieldLabel>
            <Select
              disabled={disabled}
              value={value || TOP_LEVEL}
              onValueChange={(v) => (v === CREATE ? setCreating(true) : field.onChange(v === TOP_LEVEL ? "" : v))}
            >
              <SelectTrigger id={id} className="w-full" aria-invalid={fieldState.invalid}>
                <SelectValue>{value ? labelFor(value) : "None"}</SelectValue>
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={TOP_LEVEL}>
                  <div className="grid">
                    <span>None</span>
                    <span className="text-xs text-muted-foreground">On the top level, not on any site.</span>
                  </div>
                </SelectItem>
                {keys.map((k) => (
                  <SelectItem key={k} value={k}>
                    {labelFor(k)}
                  </SelectItem>
                ))}
                {create && (
                  <SelectItem value={CREATE} className="argus-create-item">
                    <PlusIcon />
                    Create site
                  </SelectItem>
                )}
              </SelectContent>
            </Select>
            {hint && <FieldDescription>{hint}</FieldDescription>}
            <FieldError errors={[fieldState.error]} />
            {create?.({
              open: creating,
              onOpenChange: setCreating,
              name: "",
              onCreated: (o) => {
                setCreated((c) => [...c, o.key])
                field.onChange(o.key)
                setCreating(false)
              },
            })}
          </Field>
        )
      }}
    />
  )
}
