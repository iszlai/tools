// S9 orchestrator pane: a pinned claude session (tmux "coord-orchestrator") in the data dir.
// Started lazily on click; leaving the view only detaches the terminal, the session keeps running.
import {useCallback, useEffect, useRef, useState} from 'react';
import {OrchestratorStatus, RespawnOrchestrator, StartOrchestrator} from '../../wailsjs/go/main/App';
import {orchestrator} from '../../wailsjs/go/models';
import TerminalPane from './TerminalPane';
import '../actions.css';
import '../orchestrator.css';

function RespawnButton({onDone}: { onDone: () => void }) {
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState<'graceful' | 'hard' | null>(null);
    const [err, setErr] = useState('');
    const ref = useRef<HTMLSpanElement>(null);

    useEffect(() => {
        if (!open) return;
        const onDown = (e: MouseEvent) => {
            if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
        };
        document.addEventListener('mousedown', onDown);
        return () => document.removeEventListener('mousedown', onDown);
    }, [open]);

    const run = async (graceful: boolean) => {
        setBusy(graceful ? 'graceful' : 'hard');
        setErr('');
        try {
            await RespawnOrchestrator(graceful);
            setOpen(false);
            // Same tmux session name: tell TerminalPane to re-attach.
            window.dispatchEvent(new CustomEvent('coord:respawned', {detail: {id: 'orchestrator'}}));
            onDone();
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(null);
        }
    };

    return (
        <span className="action-wrap" ref={ref}>
            <button className="action-btn" disabled={busy !== null} onClick={() => setOpen(o => !o)}>
                {busy ? <><span className="action-spin"/> Respawning…</> : 'Respawn'}
            </button>
            {open && (
                <div className="action-pop" role="dialog">
                    <div className="action-pop-title">Restart the orchestrator with a fresh context?</div>
                    <button className="action-choice" disabled={busy !== null} onClick={() => run(true)}>
                        <b>{busy === 'graceful' ? 'Waiting for handoff…' : 'Graceful'}</b>
                        <span>Asks it to update its handoff first. Can take a minute.</span>
                    </button>
                    <button className="action-choice" disabled={busy !== null} onClick={() => run(false)}>
                        <b>{busy === 'hard' ? 'Restarting…' : 'Hard'}</b>
                        <span>Restart now from the last saved handoff and a fresh coord brief.</span>
                    </button>
                    {err && <div className="action-err">{err}</div>}
                </div>
            )}
        </span>
    );
}

export default function OrchestratorView() {
    const [st, setSt] = useState<orchestrator.Status | null>(null);
    const [starting, setStarting] = useState(false);
    const [err, setErr] = useState('');

    const refresh = useCallback(() => {
        OrchestratorStatus().then(setSt).catch(e => setErr(String(e)));
    }, []);

    useEffect(() => {
        refresh();
        const t = setInterval(refresh, 3000);
        return () => clearInterval(t);
    }, [refresh]);

    const start = async () => {
        setStarting(true);
        setErr('');
        try {
            setSt(await StartOrchestrator());
        } catch (e) {
            setErr(String(e));
        } finally {
            setStarting(false);
        }
    };

    const live = !!st?.live;
    return (
        <div className="task-view">
            <header className="task-header">
                <span className="task-header-title"><span className="title-text">Orchestrator</span></span>
                <span className="pill">{st ? (live ? 'running' : 'stopped') : '…'}</span>
                {st && <span className="meta mono" title={st.handoffPath}>{st.dataDir}</span>}
                <span className="spacer"/>
                {live && <span className="task-actions"><RespawnButton onDone={refresh}/></span>}
            </header>
            {live && st ? (
                <TerminalPane key={st.session} session={st.session}/>
            ) : (
                <div className="empty">
                    <div className="orch-start">
                        <div className="empty-title">Orchestrator is not running</div>
                        <div className="empty-sub">
                            The main thread you talk to: it turns requests into tasks and keeps track of the board.
                            It starts claude in the data dir only when you ask.
                        </div>
                        <button className="action-btn" disabled={starting || !st} onClick={start}>
                            {starting ? <><span className="action-spin"/> Starting…</> : 'Start orchestrator'}
                        </button>
                        {err && <div className="orch-err">{err}</div>}
                    </div>
                </div>
            )}
        </div>
    );
}
