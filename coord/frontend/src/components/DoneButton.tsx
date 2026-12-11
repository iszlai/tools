// S11 Done button in the task header: capture to the vault (optional), kill the session, remove the
// worktree (branch kept), th done, stage done. Owned by the S11 agent.
import {useEffect, useRef, useState} from 'react';
import {DoneTask} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../actions.css';
import '../done.css';

export default function DoneButton({task}: { task: model.Task }) {
    const [open, setOpen] = useState(false);
    const [capture, setCapture] = useState(true);
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState('');
    const ref = useRef<HTMLSpanElement>(null);

    useEffect(() => {
        setOpen(false);
        setErr('');
    }, [task.id]);

    // Close the popover on an outside click.
    useEffect(() => {
        if (!open) return;
        const onDown = (e: MouseEvent) => {
            if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false);
        };
        document.addEventListener('mousedown', onDown);
        return () => document.removeEventListener('mousedown', onDown);
    }, [open]);

    if (task.stage === 'done') return <span className="done-chip" title="Task is done">Done</span>;

    const willCapture = capture && task.sessionLive;
    const run = async () => {
        setBusy(true);
        setErr('');
        try {
            await DoneTask(task.id, capture);
            setOpen(false);
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };

    return (
        <span className="action-wrap" ref={ref}>
            <button className="action-btn" disabled={busy} onClick={() => setOpen(o => !o)}>
                {busy ? <><span className="action-spin"/> {willCapture ? 'Capturing…' : 'Closing…'}</> : 'Done'}
            </button>
            {open && (
                <div className="action-pop done-pop" role="dialog">
                    <div className="action-pop-title">Mark {task.id} done?</div>
                    <label className="done-check">
                        <input type="checkbox" checked={capture} disabled={busy} onChange={e => setCapture(e.target.checked)}/>
                        Capture to vault first
                    </label>
                    <ol className="done-steps">
                        {willCapture && <li>Ask the worker to file a vault note (capture-session), finish handoff.md and stop. Waits until it is idle.</li>}
                        {capture && !task.sessionLive && <li className="done-muted">No live session, so nothing to capture.</li>}
                        <li>Kill the tmux session.</li>
                        <li>Remove the worktree. Stops here if it has uncommitted changes. Branch <code>{task.branch}</code> is kept.</li>
                        <li>Mark the th issue done.</li>
                        <li>Set the stage to done and clear its inbox items.</li>
                    </ol>
                    <button className="action-choice" disabled={busy} onClick={run}>
                        <b>{busy ? (willCapture ? 'Waiting for the worker…' : 'Closing…') : 'Mark done'}</b>
                    </button>
                    {err && <div className="action-err">{err}</div>}
                </div>
            )}
        </span>
    );
}
