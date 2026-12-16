import {KeyboardEvent, ReactNode, useCallback, useEffect, useId, useRef, useState} from 'react'
import {Icon} from './Icon'
import {useDismiss} from './useDismiss'

export type SelectOption<T extends string> = {value: T, label: string, icon?: ReactNode}

const MAX_HEIGHT = 280
const OPTION_HEIGHT = 38

// Picks one of the options. It works like the system select, also with the
// keyboard: arrows, Home, End, Enter, Escape and typing the start of a label.
// A value without an option shows as is.
export default function Select<T extends string>({label, value, options, placeholder, disabled, describedBy, onChange}: {
    // Name for screen readers; the visible label stays outside
    label: string
    value: T
    options: SelectOption<T>[]
    placeholder?: string
    disabled?: boolean
    // ID of the element with a help text
    describedBy?: string
    onChange: (value: T) => void
}) {
    const id = useId()
    const ref = useRef<HTMLDivElement>(null)
    const listRef = useRef<HTMLDivElement>(null)
    const typed = useRef({text: '', at: 0})
    const [open, setOpen] = useState(false)
    const [upwards, setUpwards] = useState(false)
    // Option highlighted by the keyboard or the mouse
    const [active, setActive] = useState(0)

    const close = useCallback(() => setOpen(false), [])
    useDismiss(ref, open, close)

    useEffect(() => {
        if (open) listRef.current?.children[active]?.scrollIntoView({block: 'nearest'})
    }, [open, active])

    const selected = options.findIndex(o => o.value === value)
    const current = options[selected]

    const show = (index = Math.max(0, selected)) => {
        const button = ref.current?.getBoundingClientRect()
        const area = ref.current?.closest('.content')?.getBoundingClientRect()
        if (button) {
            const below = (area?.bottom ?? window.innerHeight) - button.bottom
            const above = button.top - (area?.top ?? 0)
            const needed = Math.min(MAX_HEIGHT, options.length * OPTION_HEIGHT + 14) + 6
            setUpwards(below < needed && above > below)
        }
        setActive(index)
        setOpen(true)
    }

    const choose = (index: number) => {
        setOpen(false)
        const option = options[index]
        if (option && option.value !== value) onChange(option.value)
    }

    // Index of the next option that starts with what was typed in the last moments
    const search = (key: string) => {
        const now = Date.now()
        const text = (now - typed.current.at < 700 ? typed.current.text : '') + key.toLowerCase()
        typed.current = {text, at: now}
        // The first letter moves on from the current option; the others refine it
        const start = open ? active : Math.max(0, selected)
        const from = text.length === 1 ? start + 1 : start
        for (let i = 0; i < options.length; i++) {
            const index = (from + i) % options.length
            if (options[index].label.toLowerCase().startsWith(text)) return index
        }
        return -1
    }

    const onKeyDown = (e: KeyboardEvent) => {
        if (e.ctrlKey || e.metaKey) return
        const last = options.length - 1
        const moves: Record<string, number> = {
            ArrowDown: Math.min(last, active + 1),
            ArrowUp: Math.max(0, active - 1),
            Home: 0,
            End: last,
        }
        if (e.key in moves) {
            e.preventDefault()
            if (open) setActive(moves[e.key])
            else show()
        } else if (e.key === 'Enter' || (e.key === ' ' && Date.now() - typed.current.at >= 700)) {
            e.preventDefault()
            if (open) choose(active)
            else show()
        } else if (e.key === 'Escape' && open) {
            // Only closes the list, not a dialog around it
            e.stopPropagation()
            setOpen(false)
        } else if (e.key === 'Tab') {
            setOpen(false)
        } else if (e.key.length === 1) {
            e.preventDefault()
            const index = search(e.key)
            if (index >= 0) {
                if (open) setActive(index)
                else show(index)
            }
        }
    }

    return (
        <div className="select" ref={ref}>
            <button type="button" role="combobox" className={`select-button ${open ? 'open' : ''}`}
                    disabled={disabled || options.length === 0}
                    aria-label={label} aria-describedby={describedBy} aria-haspopup="listbox" aria-expanded={open}
                    aria-controls={open ? `${id}-list` : undefined}
                    aria-activedescendant={open ? `${id}-${active}` : undefined}
                    onClick={() => (open ? setOpen(false) : show())} onKeyDown={onKeyDown}>
                {current?.icon}
                <span className={`truncate ${value ? '' : 'muted'}`}>{current?.label ?? (value || placeholder)}</span>
                <Icon name="chevron"/>
            </button>
            {open && (
                // preventDefault: inside a <label>, the click would also reach the button and open the list again
                <div className={`select-options ${upwards ? 'upwards' : ''}`} role="listbox" id={`${id}-list`} aria-label={label}
                     ref={listRef} style={{maxHeight: MAX_HEIGHT}} onMouseDown={e => e.preventDefault()} onClick={e => e.preventDefault()}>
                    {options.map((o, i) => (
                        <div key={o.value} id={`${id}-${i}`} role="option" aria-selected={i === selected}
                             className={`switcher-option ${i === selected ? 'active' : ''} ${i === active ? 'focused' : ''}`}
                             onMouseMove={() => setActive(i)} onClick={() => choose(i)}>
                            {o.icon}
                            <span className="switcher-name"><span className="truncate">{o.label}</span></span>
                            <span className="switcher-check">{i === selected && <Icon name="check" size={14}/>}</span>
                        </div>
                    ))}
                </div>
            )}
        </div>
    )
}
