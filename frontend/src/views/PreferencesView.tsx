import {useEffect, useMemo, useState} from 'react'
import {api, Appearance, CloseAction, localMessage, Message, Palette, Preferences, toMessage} from '../api'
import {Icon} from '../components/Icon'
import {flags} from '../components/Flags'
import Select from '../components/Select'
import {LANGUAGES, useI18n} from '../i18n'
import AppearanceEditor from './AppearanceEditor'

type Tab = 'general' | 'appearance'

// Options applied and saved right away
function GeneralTab({version}: {version: number}) {
    const {t, tm, lang, setLang} = useI18n()
    const [preferences, setPreferences] = useState<Preferences | null>(null)
    const [error, setError] = useState<Message | null>(null)

    useEffect(() => {
        api.getPreferences().then(setPreferences).catch(err => setError(toMessage(err)))
    }, [version])

    const options = [
        {key: 'keepTunnelsActive', save: api.setKeepTunnelsActive},
        {key: 'notifications', save: api.setNotifications},
    ] as const

    return (
        <section className="card behavior-card">
            <div className="row">
                <span className="spacer">{t('preferences.language')}</span>
                <Select label={t('preferences.language')} value={lang} onChange={setLang}
                        options={LANGUAGES.map(l => ({value: l.id, label: l.name, icon: flags[l.id]}))}/>
            </div>
            {error && <div className="alert error">{tm(error)}</div>}
            {preferences && (
                <div>
                    <div className="row">
                        <span className="spacer">{t('preferences.closeAction')}</span>
                        <Select<CloseAction>
                            label={t('preferences.closeAction')}
                            describedBy="closeAction-hint"
                            value={preferences.closeAction}
                            options={[
                                {value: 'ask', label: t('preferences.closeAsk')},
                                {value: 'tray', label: t('preferences.closeTray')},
                                {value: 'quit', label: t('preferences.closeQuit')},
                            ]}
                            onChange={closeAction => {
                                setPreferences({...preferences, closeAction})
                                api.setCloseAction(closeAction).catch(err => setError(toMessage(err)))
                            }}
                        />
                    </div>
                    <p id="closeAction-hint" className="muted small">{t('preferences.closeActionHint')}</p>
                </div>
            )}
            {preferences && options.map(({key, save}) => (
                <div key={key}>
                    <label className="switch">
                        <input type="checkbox" checked={preferences[key]} aria-describedby={`${key}-hint`} onChange={e => {
                            setPreferences({...preferences, [key]: e.target.checked})
                            save(e.target.checked).catch(err => setError(toMessage(err)))
                        }}/>
                        <span className="switch-track"/>
                        <span>{t(`preferences.${key}`)}</span>
                    </label>
                    <p id={`${key}-hint`} className="muted small">{t(`preferences.${key}Hint`)}</p>
                </div>
            ))}
        </section>
    )
}

// Preferences are global: they are stored in ssm-helper.json, not in the environments.
export default function PreferencesView({saved, builtins, version, onPreview, onSaved}: {
    saved: Appearance
    builtins: Palette[]
    // Changes when a preference was saved outside this screen
    version: number
    onPreview: (appearance: Appearance | null) => void
    onSaved: (appearance: Appearance) => void
}) {
    const {t, tm} = useI18n()
    const [tab, setTab] = useState<Tab>('general')
    const [draft, setDraft] = useState<Appearance>(saved)
    const [problems, setProblems] = useState<Message[]>([])
    const [saving, setSaving] = useState(false)
    const [error, setError] = useState<Message | null>(null)
    const [savedNotice, setSavedNotice] = useState(false)

    useEffect(() => setDraft(saved), [saved])

    // Palette edits are previewed live; leaving the screen shows the saved palette again
    useEffect(() => onPreview(draft), [draft, onPreview])
    useEffect(() => () => onPreview(null), [onPreview])

    const dirty = useMemo(() => JSON.stringify(draft) !== JSON.stringify(saved), [draft, saved])

    // Save is always on screen, but what went wrong shows at the top of the page
    const showProblems = () => document.querySelector('.content')?.scrollTo({top: 0, behavior: 'smooth'})

    const save = async () => {
        const names = draft.palettes.map(p => p.name.trim())
        const duplicated = names.find((n, i) => names.indexOf(n) !== i)
        if (duplicated !== undefined) {
            setProblems([duplicated
                ? localMessage('LOCAL_PALETTE_DUPLICATE', {name: duplicated})
                : localMessage('LOCAL_PALETTE_UNNAMED')])
            showProblems()
            return
        }
        setSaving(true)
        setError(null)
        try {
            const result = await api.saveAppearance(draft)
            setProblems(result)
            if (result.length === 0) {
                setSavedNotice(true)
                onSaved(draft)
            } else {
                showProblems()
            }
        } catch (err) {
            setError(toMessage(err))
            showProblems()
        } finally {
            setSaving(false)
        }
    }

    return (
        <div className="page">
            <header className="page-header">
                <div className="spacer">
                    <h1>{t('preferences.title')}</h1>
                    <p className="muted">{t('preferences.subtitle')}</p>
                </div>
                {/* Only the palettes wait for Save; with unsaved edits it stays at hand in both tabs */}
                {(tab === 'appearance' || dirty) && (
                    <>
                        <button className="btn" onClick={() => {
                            setDraft(saved)
                            setProblems([])
                            setError(null)
                        }} disabled={!dirty || saving}>{t('common.discard')}</button>
                        <button className="btn primary" onClick={save} disabled={!dirty || saving}>
                            <Icon name="save"/> {saving ? t('common.saving') : t('common.save')}
                        </button>
                    </>
                )}
            </header>

            {problems.length > 0 && (
                <div className="alert warn">
                    <Icon name="alert" size={18}/>
                    <div>
                        <strong>{t('common.fixBeforeSave')}</strong>
                        <ul>{problems.map((p, i) => <li key={i}><code>{tm(p)}</code></li>)}</ul>
                    </div>
                </div>
            )}
            {error && <div className="alert error">{tm(error)}</div>}
            {savedNotice && !dirty && <div className="alert success"><Icon name="check"/> {t('preferences.saved')}</div>}

            <div className="tabs">
                <button className={tab === 'general' ? 'active' : ''} onClick={() => setTab('general')}>{t('preferences.general')}</button>
                <button className={tab === 'appearance' ? 'active' : ''} onClick={() => setTab('appearance')}>{t('preferences.appearance')}</button>
            </div>

            {tab === 'general' ? <GeneralTab version={version}/> : (
                <AppearanceEditor appearance={draft} builtins={builtins} onChange={a => {
                    setSavedNotice(false)
                    setDraft(a)
                }}/>
            )}
        </div>
    )
}
