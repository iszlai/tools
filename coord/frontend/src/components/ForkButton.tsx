// "Fork" task header button (S7): opens a dialog that creates a child task of this one.
import {FormEvent, KeyboardEvent, useEffect, useRef, useState} from 'react';
import {ForkTask, PickRepo, RecentRepos} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../fork.css';

const BROWSE = '__browse__';

const RELATIONS: {value: string; label: string; hint: string}[] = [
    {value: 'none', label: 'Independent', hint: 'Just related work; nothing waits on anything.'},
    {value: 'parent-waits', label: 'This task waits for the new one', hint: 'e.g. a deploy PR this task needs before it can finish.'},
    {value: 'after-parent', label: 'The new task starts after this one', hint: 'The new task is blocked until this one is done.'},
];

function ForkDialog({task, onClose}: { task: model.Task; onClose: () => void }) {
    const [title, setTitle] = useState('');
    const [prompt, setPrompt] = useState('');
    const [repos, setRepos] = useState<string[]>([]);
    const [repoPath, setRepoPath] = useState(task.repoPath);
    const [relation, setRelation] = useState('none');
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const titleRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        titleRef.current?.focus();
        RecentRepos().then(rs => setRepos(rs ?? [])).catch(() => {});
    }, []);

    const repoOptions = repos.includes(task.repoPath) ? repos : [task.repoPath, ...repos];

    const browse = async () => {
        try {
            const dir = await PickRepo();
            if (dir) {
                setRepos(rs => rs.includes(dir) ? rs : [dir, ...rs]);
                setRepoPath(dir);
            }
        } catch (e) {
            setError(String(e));
        }
    };

    const submit = async (e?: FormEvent) => {
        e?.preventDefault();
        if (busy) return;
        if (!title.trim()) return setError('Title is required');
        setBusy(true);
        setError(null);
        try {
            const child = await ForkTask(task.id, title.trim(), prompt, repoPath, relation);
            window.dispatchEvent(new CustomEvent('coord:select-task', {detail: {id: child.id}}));
            onClose();
        } catch (err) {
            setError(String(err));
            setBusy(false);
        }
    };

    const onKeyDown = (e: KeyboardEvent) => {
        if (e.key === 'Escape') {
            e.preventDefault();
            onClose();
        } else if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) {
            e.preventDefault();
            submit();
        }
    };

    return (
        <div className="modal-backdrop" onMouseDown={e => e.target === e.currentTarget && onClose()}>
            <form className="modal" onSubmit={submit} onKeyDown={onKeyDown}>
                <div className="modal-header">Fork {task.id}: {task.title}</div>
                <label className="field">
                    <span>Title</span>
                    <input ref={titleRef} value={title} onChange={e => setTitle(e.target.value)}
                           placeholder="What the new task is about"/>
                </label>
                <label className="field">
                    <span>Prompt</span>
                    <textarea value={prompt} onChange={e => setPrompt(e.target.value)} rows={8}
                              placeholder={`What should the new task do? It is told to read ${task.id}'s handoff first.`}/>
                </label>
                <label className="field">
                    <span>Repo</span>
                    <select value={repoPath}
                            onChange={e => e.target.value === BROWSE ? browse() : setRepoPath(e.target.value)}>
                        {repoOptions.map(r => <option key={r} value={r}>{r}{r === task.repoPath ? ' (same as this task)' : ''}</option>)}
                        <option value={BROWSE}>Browse…</option>
                    </select>
                </label>
                <fieldset className="fork-relations">
                    <legend>How are the two tasks related?</legend>
                    {RELATIONS.map(r => (
                        <label key={r.value} className={`fork-relation ${relation === r.value ? 'on' : ''}`}>
                            <input type="radio" name="relation" value={r.value} checked={relation === r.value}
                                   onChange={() => setRelation(r.value)}/>
                            <span><b>{r.label}</b><small>{r.hint}</small></span>
                        </label>
                    ))}
                </fieldset>
                {error && <div className="form-error">{error}</div>}
                <div className="modal-footer">
                    <span className="hint">⌘↵ to fork · Esc to cancel</span>
                    <button type="button" className="btn" onClick={onClose}>Cancel</button>
                    <button type="submit" className="btn btn-primary" disabled={busy}>
                        {busy ? 'Forking…' : 'Fork task'}
                    </button>
                </div>
            </form>
        </div>
    );
}

export default function ForkButton({task}: { task: model.Task }) {
    const [open, setOpen] = useState(false);
    return (
        <>
            <button className="action-btn" onClick={() => setOpen(true)} title="Spin off a child task with its own worktree and session">
                Fork
            </button>
            {open && <ForkDialog task={task} onClose={() => setOpen(false)}/>}
        </>
    );
}
