// S10 auth preflight banner, shown above every view. Renders nothing when auth is fine.
// gcloud: coord only shows the login command to copy; it never runs gcloud auth itself.
// MCP: "Reauth MCP" runs COORD_MCP_REAUTH (opens the browser), then the user confirms with "Done".
import {useEffect, useState} from 'react';
import {AuthStatus, ConfirmMCPAuth, CopyText, ReauthMCP, RecheckAuth} from '../../wailsjs/go/main/App';
import {EventsOn} from '../../wailsjs/runtime/runtime';
import {auth} from '../../wailsjs/go/models';
import '../auth.css';

const labels: Record<string, string> = {
    gcloud: 'gcloud credentials expired',
    adc: 'gcloud application-default credentials expired',
    mcp: 'MCP auth not confirmed today',
};

export default function AuthBanner() {
    const [status, setStatus] = useState<auth.Status | null>(null);
    const [busy, setBusy] = useState('');
    const [waiting, setWaiting] = useState(false); // reauth ran; user finishes in the browser
    const [copied, setCopied] = useState('');
    const [err, setErr] = useState('');

    useEffect(() => {
        AuthStatus().then(setStatus).catch(() => {});
        return EventsOn('auth:status', (s: auth.Status) => setStatus(s));
    }, []);

    const run = async (name: string, fn: () => Promise<void>) => {
        setBusy(name);
        setErr('');
        try {
            await fn();
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy('');
        }
    };

    const recheck = () => run('recheck', async () => setStatus(await RecheckAuth()));
    const reauth = () => run('reauth', async () => {
        await ReauthMCP();
        setWaiting(true);
    });
    const confirm = () => run('confirm', async () => {
        setStatus(await ConfirmMCPAuth());
        setWaiting(false);
    });
    const copy = async (cmd: string) => {
        setErr('');
        try {
            await CopyText(cmd);
            setCopied(cmd);
            setTimeout(() => setCopied(''), 2000);
        } catch (e) {
            setErr(String(e));
        }
    };

    const failing = (status?.checks ?? []).filter(c => !c.ok);
    if (!status || failing.length === 0) return null;

    return (
        <div className="auth-banner">
            <span className="auth-title">Auth</span>
            <div className="auth-items">
                {failing.map(c => (
                    <div className="auth-item" key={c.id}>
                        <span className="auth-label">{labels[c.id] ?? c.message}</span>
                        {c.fix ? (
                            <>
                                <code className="auth-cmd">{c.fix}</code>
                                <button className="btn auth-btn" onClick={() => copy(c.fix)}>
                                    {copied === c.fix ? 'Copied' : 'Copy'}
                                </button>
                            </>
                        ) : waiting ? (
                            <>
                                <span className="auth-hint">Finish in the browser, then click Done</span>
                                <button className="btn btn-primary auth-btn" disabled={!!busy} onClick={confirm}>
                                    {busy === 'confirm' ? 'Checking…' : 'Done'}
                                </button>
                            </>
                        ) : (
                            <>
                                <button className="btn auth-btn" disabled={!!busy} onClick={reauth}>
                                    {busy === 'reauth' ? 'Requesting link…' : 'Reauth MCP'}
                                </button>
                                <button className="link auth-link" disabled={!!busy} onClick={confirm}>
                                    I've reauthed
                                </button>
                            </>
                        )}
                    </div>
                ))}
                {err && <div className="auth-err">{err}</div>}
            </div>
            <button className="btn auth-btn" disabled={!!busy} onClick={recheck}>
                {busy === 'recheck' ? 'Checking…' : 'Recheck'}
            </button>
        </div>
    );
}
