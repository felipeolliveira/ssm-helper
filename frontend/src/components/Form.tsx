import {ClipboardEvent, KeyboardEvent, ReactNode, useEffect, useRef, useState} from 'react'
import {Icon} from './Icon'
import {useI18n} from '../i18n'
import {usePrivacy, useSecretInput} from '../privacy'

export function MasterDetail({items, selected, onSelect, addLabel, onAdd, onRemove, removeWarning, canRemove, itemAction, render}: {
    items: {name: string, sub: ReactNode}[]
    selected: number
    onSelect: (index: number) => void
    addLabel: string
    onAdd: () => void
    onRemove: (index: number) => void
    removeWarning?: (index: number) => string
    canRemove?: (index: number) => boolean
    // Extra control shown at the right of each item in the list
    itemAction?: (index: number) => ReactNode
    render: (index: number) => ReactNode
}) {
    const {t} = useI18n()
    const current = Math.min(selected, items.length - 1)
    const warning = current >= 0 ? removeWarning?.(current) : ''
    const removable = current >= 0 && (canRemove?.(current) ?? true)
    return (
        <div className="master-detail">
            <div className="card master">
                <ul>
                    {items.map((item, i) => (
                        <li key={i} className={i === current ? 'active' : ''}>
                            <button className="master-item" onClick={() => onSelect(i)}>
                                <span className={item.name ? '' : 'muted'}>{item.name || t('common.unnamed')}</span>
                                <span className="muted small">{item.sub}</span>
                            </button>
                            {itemAction?.(i)}
                        </li>
                    ))}
                </ul>
                <button className="btn ghost add" onClick={onAdd}><Icon name="plus"/> {addLabel}</button>
            </div>
            <div className="card detail">
                {current >= 0 ? (
                    <>
                        {render(current)}
                        {(removable || warning) && (
                            <footer className="detail-footer">
                                {warning && <span className="muted small">{warning}</span>}
                                <div className="spacer"/>
                                {removable && (
                                    <button className="btn danger ghost" onClick={() => onRemove(current)}>
                                        <Icon name="trash"/> {t('common.remove')}
                                    </button>
                                )}
                            </footer>
                        )}
                    </>
                ) : (
                    <div className="empty">{t('common.emptyList', {action: addLabel})}</div>
                )}
            </div>
        </div>
    )
}

export function Field({label, hint, error, warning, children, wide}: {
    label: string
    hint?: ReactNode
    error?: string
    // Shown instead of the hint; unlike an error, it does not stop the value from being used
    warning?: string
    children: ReactNode
    wide?: boolean
}) {
    return (
        <label className={`field ${wide ? 'wide' : ''}`}>
            <span className="field-label">{label}</span>
            {children}
            {error ? <span className="field-error">{error}</span>
                : warning ? <span className="field-warning">{warning}</span>
                    : hint && <span className="field-hint">{hint}</span>}
        </label>
    )
}

// Edits a list of values one per row, so nobody has to mind the separators.
// Typing or pasting a separator splits the text into rows; Enter adds a row
// below and Backspace on an empty row removes it. Empty rows are kept while
// editing but never reach onChange.
export function ListField({label, hint, value, onChange, addLabel, placeholder, separators = /\s+/, wide}: {
    label: string
    hint?: ReactNode
    value: string[]
    onChange: (value: string[]) => void
    addLabel: string
    placeholder?: string
    // Characters that can never be part of a value (no g flag)
    separators?: RegExp
    wide?: boolean
}) {
    const {t} = useI18n()
    const secret = useSecretInput()
    const [rows, setRows] = useState(() => (value.length > 0 ? value : ['']))
    const inputs = useRef<(HTMLInputElement | null)[]>([])
    const [focus, setFocus] = useState<number | null>(null)
    // Values cannot be edited while hidden, so neither can the list
    const locked = usePrivacy().hidden
    const clean = (list: string[]) => list.map(v => v.trim()).filter(Boolean)

    // Follows outside changes (discard, reload, another target)
    useEffect(() => {
        if (clean(rows).join('\n') !== value.join('\n')) setRows(value.length > 0 ? value : [''])
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [value])

    useEffect(() => {
        if (focus === null) return
        inputs.current[focus]?.focus()
        setFocus(null)
    }, [focus])

    const commit = (next: string[], focusAt?: number) => {
        setRows(next.length > 0 ? next : [''])
        if (focusAt !== undefined) setFocus(Math.min(focusAt, Math.max(next.length - 1, 0)))
        onChange(clean(next))
    }

    // Replaces row i with the pieces of text, focusing the last one
    const replace = (i: number, text: string) => {
        const pieces = text.split(separators)
        const next = [...rows.slice(0, i), ...pieces, ...rows.slice(i + 1)]
        commit(next, pieces.length > 1 ? i + pieces.length - 1 : undefined)
    }

    const remove = (i: number) => commit(rows.filter((_, j) => j !== i), Math.max(0, i - 1))

    const add = () => {
        // Reuses a trailing empty row instead of piling them up
        if (rows[rows.length - 1].trim() === '') setFocus(rows.length - 1)
        else commit([...rows, ''], rows.length)
    }

    const onKeyDown = (i: number) => (e: KeyboardEvent<HTMLInputElement>) => {
        if (e.key === 'Enter') {
            e.preventDefault()
            if (rows[i].trim() === '') return
            commit([...rows.slice(0, i + 1), '', ...rows.slice(i + 1)], i + 1)
        } else if (e.key === 'Backspace' && rows[i] === '' && rows.length > 1) {
            e.preventDefault()
            remove(i)
        }
    }

    const onPaste = (i: number) => (e: ClipboardEvent<HTMLInputElement>) => {
        const text = e.clipboardData.getData('text')
        if (!separators.test(text.trim())) return
        e.preventDefault()
        const input = e.currentTarget
        const start = input.selectionStart ?? rows[i].length
        const end = input.selectionEnd ?? rows[i].length
        replace(i, (rows[i].slice(0, start) + text + rows[i].slice(end)).trim())
    }

    const seen = new Set<string>()
    const duplicated = rows.map(v => {
        const key = v.trim().toLowerCase()
        if (!key) return false
        if (seen.has(key)) return true
        seen.add(key)
        return false
    })

    return (
        <div className={`field ${wide ? 'wide' : ''}`} role="group" aria-label={label}>
            <span className="field-label">{label}</span>
            <div className="list-field">
                {rows.map((row, i) => (
                    <div key={i} className="list-field-row">
                        <input value={row} {...secret(row)} placeholder={i === 0 ? placeholder : undefined}
                               aria-label={`${label} ${i + 1}`} aria-invalid={duplicated[i] || undefined}
                               ref={el => { inputs.current[i] = el }}
                               onChange={e => replace(i, e.target.value)}
                               onKeyDown={onKeyDown(i)} onPaste={onPaste(i)}/>
                        {!locked && (rows.length > 1 || row !== '') && (
                            <button type="button" className="btn ghost icon-only" onClick={() => remove(i)}
                                    title={t('common.removeValue')} aria-label={t('common.removeValue')}>
                                <Icon name="x" size={14}/>
                            </button>
                        )}
                        {duplicated[i] && <span className="field-error list-field-note">{t('common.duplicated')}</span>}
                    </div>
                ))}
                {!locked && (
                    <button type="button" className="btn ghost list-field-add" onClick={add}>
                        <Icon name="plus"/> {addLabel}
                    </button>
                )}
            </div>
            {hint && <span className="field-hint">{hint}</span>}
        </div>
    )
}
