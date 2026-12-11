import {useState} from 'react';
import {model} from '../../wailsjs/go/models';
import '../fork.css';
import '../done.css';

export type View = 'orchestrator' | 'waiting' | 'tasks' | 'prompts';

interface Props {
    tasks: model.Task[];
    waitingCount: number;
    inboxCounts?: Record<string, number>; // open inbox items per task id
    selectedId: string | null;
    view: View;
    listError: string | null;
    onView: (v: View) => void;
    onSelect: (id: string) => void;
    onNew: () => void;
    shellOpen?: boolean;
    onToggleShell?: () => void;
}

function dotState(t: model.Task): {cls: string; title: string} {
    if (t.respawning) return {cls: 'spin', title: 'respawning'};
    if (!t.sessionLive) return {cls: 'state-none', title: 'no live session'};
    switch (t.state) {
        case 'working': return {cls: 'spin', title: 'claude is working'};
        case 'waiting': return {cls: 'state-waiting', title: 'waiting on you'};
        case 'idle': return {cls: 'state-idle', title: 'idle'};
        default: return {cls: 'live', title: 'session live'};
    }
}

interface TreeRow {
    task: model.Task;
    depth: number;
    last: boolean;
}

// Depth-first order: children sit under their parent. A child whose parent isn't in the list is a root.
function buildTree(tasks: model.Task[]): TreeRow[] {
    const ids = new Set(tasks.map(t => t.id));
    const kids = new Map<string, model.Task[]>();
    const roots: model.Task[] = [];
    for (const t of tasks) {
        if (t.parentId && ids.has(t.parentId) && t.parentId !== t.id) {
            const l = kids.get(t.parentId);
            if (l) l.push(t); else kids.set(t.parentId, [t]);
        } else {
            roots.push(t);
        }
    }
    const out: TreeRow[] = [];
    const seen = new Set<string>();
    const walk = (t: model.Task, depth: number, last: boolean) => {
        if (seen.has(t.id)) return;
        seen.add(t.id);
        out.push({task: t, depth, last});
        const cs = kids.get(t.id) ?? [];
        cs.forEach((c, i) => walk(c, depth + 1, i === cs.length - 1));
    };
    roots.forEach(r => walk(r, 0, true));
    // Anything left over is part of a parent cycle; show it rather than hide it.
    tasks.forEach(t => walk(t, 0, true));
    return out;
}

export default function Sidebar({tasks, waitingCount, inboxCounts, selectedId, view, listError, onView, onSelect, onNew, shellOpen, onToggleShell}: Props) {
    // S11: done tasks are hidden behind a toggle at the bottom of the list.
    const [showDone, setShowDone] = useState(false);
    const isDone = (t: model.Task) => t.stage === 'done' || t.status === 'done';
    const doneCount = tasks.filter(isDone).length;
    const shown = showDone ? tasks : tasks.filter(t => !isDone(t));
    return (
        <aside className="sidebar">
            <div className="sidebar-top">
                <div className="brand">OrbitDeck</div>
                <button className="btn btn-primary btn-new" onClick={onNew}>+ New task</button>
            </div>
            <nav className="nav">
                <button className={`nav-item ${view === 'orchestrator' ? 'active' : ''}`} onClick={() => onView('orchestrator')}>
                    <span>Orchestrator</span>
                </button>
                <button className={`nav-item ${view === 'waiting' ? 'active' : ''}`} onClick={() => onView('waiting')}>
                    <span>Waiting on me</span>
                    <span className={`badge ${waitingCount ? '' : 'muted'}`}>{waitingCount}</span>
                </button>
                <button className={`nav-item ${view === 'tasks' ? 'active' : ''}`} onClick={() => onView('tasks')}>
                    <span>Tasks</span>
                    <span className="badge muted">{tasks.length}</span>
                </button>
                <button className={`nav-item ${view === 'prompts' ? 'active' : ''}`} onClick={() => onView('prompts')}>
                    <span>Prompts</span>
                </button>
            </nav>
            <div className="section-label">Tasks</div>
            <ul className="task-list">
                {buildTree(shown).map(({task: t, depth, last}) => {
                    const ds = dotState(t);
                    const n = inboxCounts?.[t.id] ?? 0;
                    return (
                    <li key={t.id}
                        className={depth > 0 ? `task-child${last ? ' last' : ''}` : undefined}
                        style={depth > 0 ? {['--depth' as string]: depth} : undefined}>
                        <button
                            className={`task-row ${view === 'tasks' && t.id === selectedId ? 'selected' : ''}${isDone(t) ? ' is-done' : ''}`}
                            onClick={() => onSelect(t.id)}
                            title={t.title}
                        >
                            <span className={`dot ${ds.cls}`} title={ds.title}/>
                            <span className="task-row-body">
                                <span className="task-row-line">
                                    <span className="task-id">{t.id}</span>
                                    <span className="task-title">{t.title}</span>
                                </span>
                                <span className="task-repo">{t.repo}</span>
                            </span>
                            {n > 0 && <span className="task-row-count" title="open inbox items">{n}</span>}
                        </button>
                    </li>
                    );
                })}
                {tasks.length === 0 && !listError && <li className="list-empty">No tasks yet</li>}
            </ul>
            {doneCount > 0 && (
                <button className="done-toggle" onClick={() => setShowDone(v => !v)}>
                    {showDone ? `Hide done (${doneCount})` : `Show done (${doneCount})`}
                </button>
            )}
            {listError && <div className="list-error" title={listError}>Failed to load tasks: {listError}</div>}
            {onToggleShell && (
                <button className={`btn shell-toggle ${shellOpen ? 'active' : ''}`} onClick={onToggleShell} title="Ctrl+`">
                    {shellOpen ? 'Hide terminal' : 'Terminal'}
                </button>
            )}
        </aside>
    );
}
