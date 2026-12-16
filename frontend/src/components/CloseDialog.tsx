import {useState} from 'react'
import {Icon} from './Icon'
import {useI18n} from '../i18n'

// Asks what closing the window does. Escape and a click outside keep it open.
export default function CloseDialog({activeTunnels, onChoose, onCancel}: {
    activeTunnels: number
    onChoose: (action: 'tray' | 'quit', remember: boolean) => void
    onCancel: () => void
}) {
    const {t} = useI18n()
    const [remember, setRemember] = useState(false)
    return (
        <div className="dialog-backdrop" onMouseDown={e => e.target === e.currentTarget && onCancel()}
             onKeyDown={e => e.key === 'Escape' && onCancel()}>
            <div className="dialog card" role="alertdialog" aria-modal="true" aria-label={t('close.title')}>
                <header className="dialog-header">
                    <h2>{t('close.title')}</h2>
                    <button type="button" className="btn ghost icon-only" onClick={onCancel} title={t('common.cancel')}
                            aria-label={t('common.cancel')}><Icon name="x"/></button>
                </header>
                <div className="dialog-body">
                    <p>{t('close.tray')}</p>
                    <p>{activeTunnels === 0 ? t('close.quitNone')
                        : activeTunnels === 1 ? t('close.quitOne') : t('close.quitMany', {count: activeTunnels})}</p>
                    <label className="radio">
                        <input type="checkbox" checked={remember} onChange={e => setRemember(e.target.checked)}/>
                        {t('close.remember')}
                    </label>
                    {remember && <p className="muted small">{t('close.rememberHint')}</p>}
                </div>
                <footer className="dialog-footer">
                    <button type="button" className="btn danger" onClick={() => onChoose('quit', remember)}>
                        <Icon name="stop"/> {t('close.quitAction')}
                    </button>
                    <button type="button" className="btn primary" autoFocus onClick={() => onChoose('tray', remember)}>
                        {t('close.trayAction')}
                    </button>
                </footer>
            </div>
        </div>
    )
}
