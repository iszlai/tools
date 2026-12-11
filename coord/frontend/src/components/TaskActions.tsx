// Task header action buttons: Respawn (S3). Later slices add Fork, Merge, Deploy, Verify, Done
// as further children of the .task-actions row.
import {useCallback, useEffect, useRef, useState} from 'react';
import {RespawnTask} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../actions.css';
import ForkButton from './ForkButton';
import HandoffPanel from './HandoffPanel';
import LifecycleButtons from './LifecycleButtons';
import DoneButton from './DoneButton';

function RespawnButton({task}: { task: model.Task }) {
    const [open, setOpen] = useState(false);
    const [busy, setBusy] = useState<'graceful' | 'hard' | null>(null);
    const [err, setErr] = useState('');
    const ref = useRef<HTMLSpanElement>(null);

    // Close the popover on an outside click.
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
            await RespawnTask(task.id, graceful);
            setOpen(false);
            // TerminalPane keeps the same tmux session name, so tell it to re-attach.
            window.dispatchEvent(new CustomEvent('coord:respawned', {detail: {id: task.id}}));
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
                    <div className="action-pop-title">Restart this session with a fresh context?</div>
                    <button className="action-choice" disabled={busy !== null} onClick={() => run(true)}>
                        <b>{busy === 'graceful' ? 'Waiting for handoff…' : 'Graceful'}</b>
                        <span>Asks the agent to update handoff.md first. Can take a minute.</span>
                    </button>
                    <button className="action-choice" disabled={busy !== null} onClick={() => run(false)}>
                        <b>{busy === 'hard' ? 'Restarting…' : 'Hard'}</b>
                        <span>Restart now from the last saved handoff.</span>
                    </button>
                    {err && <div className="action-err">{err}</div>}
                </div>
            )}
        </span>
    );
}

export default function TaskActions({task}: { task: model.Task }) {
    const [handoff, setHandoff] = useState(false);
    const closeHandoff = useCallback(() => setHandoff(false), []);
    useEffect(() => setHandoff(false), [task.id]);
    return (
        <span className="task-actions">
            <button className={`btn ${handoff ? 'active' : ''}`} onClick={() => setHandoff(v => !v)} title="Show handoff.md">
                Handoff
            </button>
            {handoff && <HandoffPanel taskId={task.id} onClose={closeHandoff}/>}
            <LifecycleButtons task={task}/>
            <ForkButton task={task}/>
            <RespawnButton task={task}/>
            <DoneButton task={task}/>
        </span>
    );
}
