import {useCallback, useEffect, useMemo, useState} from 'react'
import {
    api,
    Appearance,
    AppearanceState,
    EnvList,
    EnvState,
    Message,
    events,
    LogEntry,
    ProfileStatus,
    SSOCode,
    toMessage,
    TunnelState,
    tunnelKey,
    UpdateInfo,
} from './api'
import {activePalette, applyPalette} from './theme'
import TargetsView from './views/TargetsView'
import ProfilesView from './views/ProfilesView'
import EnvView from './views/EnvView'
import PreferencesView from './views/PreferencesView'
import AboutView from './views/AboutView'
import LogPanel from './components/LogPanel'
import SSOBanner from './components/SSOBanner'
import SessionBanner from './components/SessionBanner'
import UpdateBanner from './components/UpdateBanner'
import EnvSwitcher from './components/EnvSwitcher'
import NewEnvDialog from './components/NewEnvDialog'
import CloseDialog from './components/CloseDialog'
import {Icon, IconName} from './components/Icon'
import {usePrivacy} from './privacy'
import {useI18n} from './i18n'

type View = 'targets' | 'profiles' | 'env' | 'preferences' | 'about'

const MAX_LOGS = 500

export default function App() {
    const [envState, setEnvState] = useState<EnvState | null>(null)
    const [envList, setEnvList] = useState<EnvList | null>(null)
    const [view, setView] = useState<View>('targets')
    // All tunnels, of every environment, keyed by tunnelKey(env, target)
    const [tunnels, setTunnels] = useState<Record<string, TunnelState>>({})
    const [profiles, setProfiles] = useState<ProfileStatus[]>([])
    const [logs, setLogs] = useState<LogEntry[]>([])
    const [ssoCodes, setSSOCodes] = useState<Record<string, SSOCode>>({})
    const [updateInfo, setUpdateInfo] = useState<UpdateInfo | null>(null)
    const [updateDismissed, setUpdateDismissed] = useState(false)
    const [logOpen, setLogOpen] = useState(false)
    const [autoChrome, setAutoChrome] = useState(true)
    const [chromeOpen, setChromeOpen] = useState<string[]>([])
    const [loadError, setLoadError] = useState<Message | null>(null)
    const {t, tm} = useI18n()
    const [appearanceState, setAppearanceState] = useState<AppearanceState | null>(null)
    // Unsaved palette edits from the appearance screen, shown live
    const [previewAppearance, setPreviewAppearance] = useState<Appearance | null>(null)
    const [newEnvOpen, setNewEnvOpen] = useState(false)
    const [closeAsked, setCloseAsked] = useState(false)
    // Changes when the close dialog saves a choice, so an open Preferences screen reads it
    const [preferencesVersion, setPreferencesVersion] = useState(0)
    const privacy = usePrivacy()

    const currentEnv = envState?.env ?? null
    const envUsable = !!currentEnv && !!envState && !envState.error && envState.problems.length === 0
    const appearance = previewAppearance ?? appearanceState?.appearance ?? null

    useEffect(() => {
        const palette = appearance && appearanceState && activePalette(appearance, appearanceState.builtins)
        if (palette) applyPalette(palette)
    }, [appearance, appearanceState])

    const addLogs = useCallback((entries: LogEntry[]) => {
        setLogs(prev => [...prev, ...entries].slice(-MAX_LOGS))
    }, [])

    const refreshProfiles = useCallback(async () => {
        try {
            setProfiles(await api.profileStatuses())
        } catch {
            setProfiles([])
        }
    }, [])

    const refreshEnvList = useCallback(async () => {
        try {
            setEnvList(await api.listEnvs())
        } catch (err) {
            setLoadError(toMessage(err))
        }
    }, [])

    const applyEnvState = useCallback((state: EnvState) => {
        setEnvState(state)
        if (state.error || state.problems.length > 0) setView('env')
        refreshProfiles()
        refreshEnvList()
    }, [refreshProfiles, refreshEnvList])

    const reloadEnv = useCallback(async () => {
        try {
            applyEnvState(await api.getEnv())
            setLoadError(null)
        } catch (err) {
            setLoadError(toMessage(err))
        }
    }, [applyEnvState])

    const selectEnv = async (name: string) => {
        try {
            const state = await api.selectEnv(name)
            applyEnvState(state)
            if (!state.error && state.problems.length === 0 && view === 'env') setView('targets')
            setLoadError(null)
        } catch (err) {
            setLoadError(toMessage(err))
        }
    }

    useEffect(() => {
        reloadEnv()
        api.getAppearance().then(setAppearanceState).catch(err => setLoadError(toMessage(err)))
        api.getPreferences().then(p => setAutoChrome(p.openChromeOnConnect)).catch(() => {})
        api.startupMessages().then(entries => {
            addLogs(entries)
            if (entries.length > 0) setLogOpen(true)
        })
        api.tunnelStates().then(states => {
            setTunnels(Object.fromEntries(states.map(s => [tunnelKey(s.env, s.target), s])))
        })
        const offState = events.onTunnelState(s => {
            setTunnels(prev => ({...prev, [tunnelKey(s.env, s.target)]: s}))
            if (s.status === 'connected' || s.status === 'error') refreshProfiles()
            if (s.status === 'connected' || s.status === 'idle' || s.status === 'error') refreshEnvList()
        })
        const offClose = events.onCloseAsk(() => {
            setCloseAsked(true)
            api.closeAskShown().catch(() => {})
        })
        const offLog = events.onLog(entry => addLogs([entry]))
        api.getUpdateInfo().then(setUpdateInfo).catch(() => {})
        const offUpdate = events.onUpdateAvailable(info => {
            setUpdateInfo(info)
            setUpdateDismissed(false)
        })
        api.openChromeProfiles().then(setChromeOpen).catch(() => {})
        const offChrome = events.onChromeOpen(setChromeOpen)
        const offCode = events.onSSOCode(code => {
            setSSOCodes(prev => {
                const next = {...prev}
                if (code.code?.userCode) next[code.profile] = code
                else delete next[code.profile]
                return next
            })
            if (!code.code?.userCode) refreshProfiles()
        })
        const offStatus = events.onSSOStatus(refreshProfiles)
        return () => {
            offState()
            offStatus()
            offClose()
            offLog()
            offCode()
            offUpdate()
            offChrome()
        }
    }, [reloadEnv, refreshProfiles, refreshEnvList, addLogs])

    const toggleAutoChrome = (value: boolean) => {
        setAutoChrome(value)
        api.setOpenChromeOnConnect(value).catch(err => setLoadError(toMessage(err)))
    }

    const activeName = envState?.name ?? ''
    const activeCount = useMemo(
        () => Object.values(tunnels).filter(t => t.env === activeName && t.status === 'connected').length,
        [tunnels, activeName],
    )

    const profilesInUse = (currentEnv?.targets ?? [])
        .filter(target => ['connected', 'connecting'].includes(tunnels[tunnelKey(activeName, target.name)]?.status))
        .map(target => target.profile)

    const nav: {id: View, label: string, icon: IconName, disabled?: boolean}[] = [
        {id: 'targets', label: t('nav.targets'), icon: 'plug', disabled: !envUsable},
        {id: 'profiles', label: t('nav.profiles'), icon: 'user', disabled: !envUsable},
        {id: 'env', label: t('nav.env'), icon: 'settings'},
        {id: 'preferences', label: t('nav.preferences'), icon: 'palette', disabled: !appearanceState},
        {id: 'about', label: t('nav.about'), icon: 'info'},
    ]

    return (
        <div className="shell">
            <aside className="sidebar">
                <div className="brand">
                    <span className="brand-mark"><Icon name="tunnel"/></span>
                    <div className="brand-text">
                        {/* The window title already says SSM Helper, so the sidebar shows the environment title */}
                        <div className="brand-title" title={currentEnv?.title}>{currentEnv?.title || 'SSM Helper'}</div>
                    </div>
                    <button className={`btn ghost icon-only privacy-toggle ${privacy.hidden ? 'on' : ''}`}
                            onClick={privacy.toggle} aria-pressed={privacy.hidden}
                            title={privacy.hidden ? t('sidebar.showSensitive') : t('sidebar.hideSensitive')}>
                        <Icon name={privacy.hidden ? 'eyeOff' : 'eye'} size={18}/>
                    </button>
                </div>
                <nav>
                    {nav.map(item => (
                        <button
                            key={item.id}
                            className={`nav-item ${view === item.id ? 'active' : ''}`}
                            disabled={item.disabled}
                            onClick={() => setView(item.id)}
                        >
                            <Icon name={item.icon}/>
                            <span>{item.label}</span>
                            {item.id === 'targets' && activeCount > 0 && (
                                <span className="nav-badge">{activeCount}</span>
                            )}
                            {item.id === 'env' && envState && (envState.error || envState.problems.length > 0) && (
                                <span className="nav-badge warn">!</span>
                            )}
                        </button>
                    ))}
                </nav>
                <div className="sidebar-footer">
                    <EnvSwitcher list={envList} onSelect={selectEnv} onNew={() => setNewEnvOpen(true)}/>
                    <button className={`nav-item ${logOpen ? 'active' : ''}`} onClick={() => setLogOpen(o => !o)}>
                        <Icon name="terminal"/>
                        <span>{t('nav.log')}</span>
                        {logs.length > 0 && <span className="nav-count">{logs.length}</span>}
                    </button>
                </div>
            </aside>

            <main className="main">
                {!updateDismissed && (
                    <UpdateBanner
                        info={updateInfo}
                        activeTunnels={Object.values(tunnels).filter(t => t.status === 'connected').length}
                        onDismiss={() => setUpdateDismissed(true)}
                    />
                )}
                <SSOBanner codes={Object.values(ssoCodes)} onCancel={profile => api.cancelLogin(profile)}/>
                {envUsable && (
                    <SessionBanner
                        key={activeName}
                        profiles={currentEnv!.profiles}
                        statuses={profiles}
                        inUse={profilesInUse}
                        signingIn={Object.keys(ssoCodes)}
                        onRenewed={refreshProfiles}
                    />
                )}
                {loadError && <div className="alert error">{tm(loadError)}</div>}
                <div className="content">
                    {view === 'about' ? (
                        <AboutView/>
                    ) : view === 'preferences' && appearanceState ? (
                        <PreferencesView
                            saved={appearanceState.appearance}
                            builtins={appearanceState.builtins}
                            version={preferencesVersion}
                            onPreview={setPreviewAppearance}
                            onSaved={a => setAppearanceState(s => (s ? {...s, appearance: a} : s))}
                        />
                    ) : !envState ? (
                        <div className="empty">{t('common.loading')}</div>
                    ) : view === 'targets' && envUsable ? (
                        <TargetsView
                            envName={activeName}
                            env={currentEnv!}
                            tunnels={tunnels}
                            profiles={profiles}
                            autoChrome={autoChrome}
                            chromeOpen={chromeOpen}
                            onAutoChromeChange={toggleAutoChrome}
                        />
                    ) : view === 'profiles' && envUsable ? (
                        <ProfilesView env={currentEnv!} statuses={profiles} onRefresh={refreshProfiles}/>
                    ) : (
                        <EnvView
                            key={activeName}
                            state={envState}
                            hasActiveTunnels={activeCount > 0}
                            onSaved={applyEnvState}
                            onReload={reloadEnv}
                        />
                    )}
                </div>
                <LogPanel
                    open={logOpen}
                    logs={logs}
                    onClose={() => setLogOpen(false)}
                    onClear={() => setLogs([])}
                    onOpenFolder={() => api.openLogFolder().catch(err => addLogs([{
                        time: new Date().toLocaleTimeString('en-GB'),
                        source: 'log',
                        message: toMessage(err),
                    }]))}
                    onError={message => addLogs([{
                        time: new Date().toLocaleTimeString('en-GB'),
                        source: 'troubleshooting',
                        message,
                    }])}
                />
            </main>

            {closeAsked && (
                <CloseDialog
                    activeTunnels={Object.values(tunnels).filter(t => t.status === 'connected').length}
                    onCancel={() => setCloseAsked(false)}
                    onChoose={(action, remember) => {
                        setCloseAsked(false)
                        api.closeWindow(action, remember)
                            .then(() => remember && setPreferencesVersion(v => v + 1))
                            .catch(err => setLoadError(toMessage(err)))
                    }}
                />
            )}

            {newEnvOpen && envList && (
                <NewEnvDialog
                    list={envList}
                    current={envState}
                    onClose={() => setNewEnvOpen(false)}
                    onCreated={state => {
                        setNewEnvOpen(false)
                        applyEnvState(state)
                        setView('env')
                    }}
                />
            )}
        </div>
    )
}
