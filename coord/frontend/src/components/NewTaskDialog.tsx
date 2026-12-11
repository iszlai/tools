import {FormEvent, KeyboardEvent, useEffect, useRef, useState} from 'react';
import {CreateTask, PickRepo, RecentRepos} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';

const BROWSE = '__browse__';

interface Props {
    onClose: () => void;
    onCreated: (t: model.Task) => void;
}

export default function NewTaskDialog({onClose, onCreated}: Props) {
    const [title, setTitle] = useState('');
    const [prompt, setPrompt] = useState('');
    const [repos, setRepos] = useState<string[]>([]);
    const [repoPath, setRepoPath] = useState('');
    const [baseBranch, setBaseBranch] = useState('');
    const [error, setError] = useState<string | null>(null);
    const [busy, setBusy] = useState(false);
    const titleRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        titleRef.current?.focus();
        RecentRepos().then(rs => {
            setRepos(rs ?? []);
            setRepoPath(cur => cur || (rs?.[0] ?? ''));
        }).catch(() => {});
    }, []);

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
        if (!repoPath) return setError('Choose a repository');
        setBusy(true);
        setError(null);
        try {
            const t = await CreateTask(model.NewTaskInput.createFrom({
                title: title.trim(), prompt, repoPath, baseBranch: baseBranch.trim(),
            }));
            onCreated(t);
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
                <div className="modal-header">New task</div>
                <label className="field">
                    <span>Title</span>
                    <input ref={titleRef} value={title} onChange={e => setTitle(e.target.value)}
                           placeholder="Short description"/>
                </label>
                <label className="field">
                    <span>Prompt</span>
                    <textarea value={prompt} onChange={e => setPrompt(e.target.value)} rows={14}
                              placeholder="What should Claude work on?"/>
                </label>
                <div className="field-row">
                    <label className="field grow">
                        <span>Repo</span>
                        <select value={repoPath}
                                onChange={e => e.target.value === BROWSE ? browse() : setRepoPath(e.target.value)}>
                            {repos.length === 0 && <option value="">No recent repos</option>}
                            {repos.map(r => <option key={r} value={r}>{r}</option>)}
                            <option value={BROWSE}>Browse…</option>
                        </select>
                    </label>
                    <label className="field">
                        <span>Base branch</span>
                        <input value={baseBranch} onChange={e => setBaseBranch(e.target.value)} placeholder="default"/>
                    </label>
                </div>
                {error && <div className="form-error">{error}</div>}
                <div className="modal-footer">
                    <span className="hint">⌘↵ to create · Esc to cancel</span>
                    <button type="button" className="btn" onClick={onClose}>Cancel</button>
                    <button type="submit" className="btn btn-primary" disabled={busy}>
                        {busy ? 'Creating…' : 'Create task'}
                    </button>
                </div>
            </form>
        </div>
    );
}
