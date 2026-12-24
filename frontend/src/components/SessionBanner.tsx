import {useState} from 'react'
import {api, Message, Profile, ProfileStatus, toMessage} from '../api'
import {Icon} from './Icon'
import {useI18n} from '../i18n'

type Session = {key: string, profiles: string[], endsIn: number}

// SSO sessions the user has to renew: the ones about to end, and the ones that
// ended while a tunnel that depends on them is open. Profiles with the same
// ssoUrl share the session.
function sessionsToRenew(profiles: Profile[], statuses: ProfileStatus[], inUse: string[]): Session[] {
    const sessions = new Map<string, Session & {used: boolean}>()
    for (const profile of profiles) {
        const status = statuses.find(s => s.name === profile.name)
        if (!status?.needsLogin || !status.expiresAt) continue
        const endsIn = Date.parse(status.expiresAt) - Date.now()
        // Ending and ended are dismissed separately
        const key = `${profile.ssoUrl} ${status.expiresAt} ${endsIn > 0}`
        const session = sessions.get(profile.ssoUrl) ?? {key, profiles: [], endsIn, used: false}
        session.profiles.push(profile.name)
        session.used ||= inUse.includes(profile.name)
        sessions.set(profile.ssoUrl, session)
    }
    return [...sessions.values()].filter(s => s.endsIn > 0 || s.used)
}

export default function SessionBanner({profiles, statuses, inUse, signingIn, onRenewed}: {
    profiles: Profile[]
    statuses: ProfileStatus[]
    // Profiles of the open tunnels
    inUse: string[]
    // Profiles with a login waiting in the browser, which has its own banner
    signingIn: string[]
    onRenewed: () => void
}) {
    const {t, tm} = useI18n()
    const [dismissed, setDismissed] = useState<string[]>([])
    const [pending, setPending] = useState<string | null>(null)
    const [error, setError] = useState<{key: string, message: Message} | null>(null)

    const sessions = sessionsToRenew(profiles, statuses, inUse)
        .filter(s => !dismissed.includes(s.key) && !s.profiles.some(p => signingIn.includes(p)))
    if (sessions.length === 0) return null

    const renew = async (session: Session) => {
        setPending(session.key)
        setError(null)
        try {
            await api.login(session.profiles.find(p => inUse.includes(p)) ?? session.profiles[0])
        } catch (err) {
            setError({key: session.key, message: toMessage(err)})
        } finally {
            setPending(null)
            onRenewed()
        }
    }

    return (
        <div className="sso-banners">
            {sessions.map(session => {
                const minutes = Math.floor(session.endsIn / 60_000)
                const names = {profiles: session.profiles.join(', ')}
                return (
                    <div key={session.key} className="alert warn session-banner" role="status">
                        <Icon name="key" size={18}/>
                        <div className="sso-text">
                            <strong>
                                {session.endsIn <= 0 ? t('sso.expiredTitle')
                                    : minutes < 1 ? t('sso.expiringNowTitle')
                                        : t('sso.expiringTitle', {minutes})}
                            </strong>
                            <span>{session.endsIn <= 0 ? t('sso.expiredText', names) : t('sso.expiringText', names)}</span>
                            {error?.key === session.key && <span className="text-error">{tm(error.message)}</span>}
                        </div>
                        <div className="spacer"/>
                        <button className="btn primary" disabled={pending !== null} onClick={() => renew(session)}>
                            <Icon name="refresh"/> {t('sso.renew')}
                        </button>
                        <button className="btn ghost" onClick={() => setDismissed(d => [...d, session.key])}>{t('sso.later')}</button>
                    </div>
                )
            })}
        </div>
    )
}
