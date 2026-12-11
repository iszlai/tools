import {model} from '../../wailsjs/go/models';
import TerminalPane from './TerminalPane';
import TaskActions from './TaskActions';
import PRStatus from './PRStatus';
import LinearChip from './LinearChip';
import {useState} from 'react';
import {RecoverTask} from '../../wailsjs/go/main/App';

// Shown when the task's tmux session is gone (tmux server killed, reboot): resumes the same claude
// conversation, or starts fresh from the handoff if that conversation can't be found.
function RecoverButton({task}: { task: model.Task }) {
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState('');
    const recover = async () => {
        setBusy(true);
        setErr('');
        try {
            await RecoverTask(task.id);
            window.dispatchEvent(new CustomEvent('coord:respawned', {detail: {id: task.id}}));
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };
    return (
        <>
            <button className="btn btn-primary recover-btn" disabled={busy} onClick={recover}>
                {busy ? <><span className="action-spin"/> Recovering…</> : 'Recover session'}
            </button>
            <div className="empty-sub">Resumes the same claude conversation (or starts fresh from the handoff).</div>
            {err && <div className="action-err">{err}</div>}
        </>
    );
}

export default function TaskView({task}: { task: model.Task }) {
    return (
        <div className="task-view">
            <header className="task-header">
                <span className="task-header-title">
                    <span className="task-id">{task.id}</span>
                    <span className="sep">·</span>
                    <span className="title-text" title={task.title}>{task.title}</span>
                </span>
                {task.stage && <span className="pill">{task.stage}</span>}
                <span className="meta">
                    {task.repo}
                    {task.branch && <> · <span className="mono">{task.branch}</span></>}
                </span>
                <PRStatus task={task}/>
                <LinearChip task={task}/>
                <span className="spacer"/>
                <TaskActions task={task}/>
            </header>
            {task.sessionLive && task.tmuxSession ? (
                <TerminalPane key={task.tmuxSession} session={task.tmuxSession}/>
            ) : (
                <div className="empty">
                    <div className="empty-title">Session not running</div>
                    <div className="empty-sub mono">{task.tmuxSession || 'no tmux session'}</div>
                    {task.tmuxSession && task.stage !== 'done' && task.status !== 'done' && <RecoverButton task={task}/>}
                </div>
            )}
        </div>
    );
}
