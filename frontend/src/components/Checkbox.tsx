import {ReactNode, useId} from 'react'
import {Icon} from './Icon'

// Checkbox in a bordered box that is clickable as a whole. The optional hint
// shows below the label, always or only while it is checked.
export default function Checkbox({label, hint, hintVisible = 'always', checked, disabled, onChange}: {
    label: ReactNode
    hint?: ReactNode
    hintVisible?: 'always' | 'checked'
    checked: boolean
    disabled?: boolean
    onChange: (checked: boolean) => void
}) {
    const id = useId()
    const showHint = !!hint && (hintVisible === 'always' || checked)
    return (
        <label className="checkbox">
            <input type="checkbox" checked={checked} disabled={disabled} onChange={e => onChange(e.target.checked)}
                   aria-labelledby={`${id}-label`} aria-describedby={showHint ? `${id}-hint` : undefined}/>
            <span className="checkbox-mark"><Icon name="check" size={13}/></span>
            <span className="checkbox-text">
                <span id={`${id}-label`}>{label}</span>
                {showHint && <span id={`${id}-hint`} className="checkbox-hint">{hint}</span>}
            </span>
        </label>
    )
}
