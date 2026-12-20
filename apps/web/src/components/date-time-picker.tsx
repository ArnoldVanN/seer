"use client"

import { format } from "date-fns"
import { CalendarIcon, ClockIcon, XIcon } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import { Button } from "@/components/ui/button"
import { Calendar } from "@/components/ui/calendar"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { cn } from "@/lib/utils"

// The pickers edit the values of the native datetime-local and time inputs
// they replace: "YYYY-MM-DDTHH:mm" and "HH:mm", in whatever timezone the form
// uses. They never convert to an instant, so the form's own timezone
// handling stays in charge.

type PickerProps = {
  id?: string
  value: string
  onChange: (value: string) => void
  onBlur?: () => void
  disabled?: boolean
  invalid?: boolean
  // Shows a button that empties an optional field.
  clearable?: boolean
}

const LOCAL = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}:\d{2})/

// The calendar shows the value's date as a date in the browser, which is
// only a day on the grid here, not an instant.
function dayOf(value: string): Date | undefined {
  const m = value.match(LOCAL)
  return m ? new Date(+m[1], +m[2] - 1, +m[3]) : undefined
}

export function DateTimePicker({ id, value, onChange, onBlur, disabled, invalid, clearable }: PickerProps) {
  const day = dayOf(value)
  const time = value.match(LOCAL)?.[4] ?? ""
  const [open, setOpen] = useState(false)
  const set = (d: Date | undefined, t: string) => onChange(d ? `${format(d, "yyyy-MM-dd")}T${t || "00:00"}` : "")
  return (
    <div className="flex gap-2">
      <Popover
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) onBlur?.()
        }}
      >
        <PopoverTrigger asChild>
          <Button
            id={id}
            type="button"
            variant="outline"
            disabled={disabled}
            aria-invalid={invalid}
            data-empty={!day}
            className="flex-1 justify-start text-left font-normal data-[empty=true]:text-muted-foreground"
          >
            <CalendarIcon />
            {day ? format(day, "PPP") : <span>Pick a date</span>}
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-auto p-0" align="start">
          <Calendar
            mode="single"
            selected={day}
            defaultMonth={day}
            onSelect={(d) => {
              if (!d) return
              set(d, time)
              setOpen(false)
            }}
            autoFocus
          />
        </PopoverContent>
      </Popover>
      <TimePicker
        value={time}
        onChange={(t) => set(day ?? new Date(), t)}
        onBlur={onBlur}
        disabled={disabled}
        invalid={invalid}
        className="w-28 shrink-0"
      />
      {clearable && value && (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          disabled={disabled}
          onClick={() => onChange("")}
          aria-label="Clear"
        >
          <XIcon />
        </Button>
      )}
    </div>
  )
}

const pad = (n: number) => String(n).padStart(2, "0")
const HOURS = Array.from({ length: 24 }, (_, i) => pad(i))

export function TimePicker({
  id,
  value,
  onChange,
  onBlur,
  disabled,
  invalid,
  className,
  minuteStep = 5,
}: Omit<PickerProps, "clearable"> & { className?: string; minuteStep?: number }) {
  const [hour, minute] = value ? value.split(":") : [undefined, undefined]
  const minutes = Array.from({ length: Math.ceil(60 / minuteStep) }, (_, i) => pad(i * minuteStep))
  // A minute off the step, such as from the API, is still listed so it
  // shows as picked.
  if (minute && !minutes.includes(minute)) minutes.push(minute)
  minutes.sort()
  return (
    <Popover onOpenChange={(open) => !open && onBlur?.()}>
      <PopoverTrigger asChild>
        <Button
          id={id}
          type="button"
          variant="outline"
          disabled={disabled}
          aria-invalid={invalid}
          data-empty={!value}
          className={cn(
            "justify-start text-left font-normal tabular-nums data-[empty=true]:text-muted-foreground",
            className,
          )}
        >
          <ClockIcon />
          {value || <span>--:--</span>}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-auto flex-row gap-1 p-1" align="start">
        <TimeColumn label="Hour" values={HOURS} selected={hour} onSelect={(h) => onChange(`${h}:${minute ?? "00"}`)} />
        <TimeColumn
          label="Minute"
          values={minutes}
          selected={minute}
          onSelect={(m) => onChange(`${hour ?? "00"}:${m}`)}
        />
      </PopoverContent>
    </Popover>
  )
}

function TimeColumn({
  label,
  values,
  selected,
  onSelect,
}: {
  label: string
  values: string[]
  selected?: string
  onSelect: (value: string) => void
}) {
  const listRef = useRef<HTMLDivElement>(null)
  const activeRef = useRef<HTMLButtonElement>(null)
  // Radix mounts the content on every open, so this centres the picked
  // value each time.
  useEffect(() => {
    const list = listRef.current
    const active = activeRef.current
    if (list && active) list.scrollTop = active.offsetTop - list.clientHeight / 2 + active.clientHeight / 2
  }, [])
  return (
    <div ref={listRef} role="listbox" aria-label={label} className="h-56 w-16 overflow-y-auto pr-[3px]">
      {values.map((v) => (
        <Button
          key={v}
          ref={v === selected ? activeRef : undefined}
          variant={v === selected ? "default" : "ghost"}
          role="option"
          aria-selected={v === selected}
          onClick={() => onSelect(v)}
          className="w-full tabular-nums"
        >
          {v}
        </Button>
      ))}
    </div>
  )
}
