// Small labelled inputs shared by the stop and rules panels.
import type { ReactNode } from 'react'

export function TextField(props: {
  label: string
  value: string
  onChange: (value: string) => void
  multiline?: boolean
  maxLength?: number
  placeholder?: string
}) {
  const { label, value, onChange, multiline, maxLength, placeholder } = props
  return (
    <label>
      {label}
      {multiline ? (
        <textarea
          rows={3}
          value={value}
          maxLength={maxLength ?? 4000}
          placeholder={placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      ) : (
        <input
          type="text"
          value={value}
          maxLength={maxLength ?? 4000}
          placeholder={placeholder}
          onChange={(e) => onChange(e.target.value)}
        />
      )}
    </label>
  )
}

/**
 * A number that may be unset. Unset shows `fallback` (what the apps will use) as the
 * placeholder; clearing the box unsets it again. Bounds are hints for the browser: the schema
 * check in "Ready to publish?" is what reports a value out of range.
 */
export function NumberField(props: {
  label: string
  value: number | undefined
  onChange: (value: number | undefined) => void
  fallback?: number
  min?: number
  max?: number
  step?: number
  hint?: ReactNode
}) {
  const { label, value, onChange, fallback, min, max, step, hint } = props
  return (
    <label>
      {label}{' '}
      <input
        type="number"
        value={value ?? ''}
        placeholder={fallback?.toString()}
        min={min}
        max={max}
        step={step ?? 1}
        onChange={(e) => {
          const v = e.target.valueAsNumber
          onChange(Number.isNaN(v) ? undefined : v)
        }}
      />
      {hint && <span className="muted"> {hint}</span>}
    </label>
  )
}

export function Check(props: {
  label: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <label>
      <input
        type="checkbox"
        checked={props.checked}
        onChange={(e) => props.onChange(e.target.checked)}
      />{' '}
      {props.label}
    </label>
  )
}

export function Select<T extends string>(props: {
  label: string
  value: T
  options: readonly (readonly [T, string])[]
  onChange: (value: T) => void
}) {
  return (
    <label>
      {props.label}{' '}
      <select value={props.value} onChange={(e) => props.onChange(e.target.value as T)}>
        {props.options.map(([value, text]) => (
          <option key={value} value={value}>
            {text}
          </option>
        ))}
      </select>
    </label>
  )
}
