// Task header buttons (S8): Merge, Deploy, deploy PR links + window switch, Verify. Shown by stage.
import {useEffect, useRef, useState} from 'react';
import {MergeMethod, MergeTask, OpenURL, ShowWindow, StartDeploy, VerifyTask} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../actions.css';
import '../lifecycle.css';

function useOutsideClose(open: boolean, close: () => void) {
    const ref = useRef<HTMLSpanElement>(null);
    useEffect(() => {
        if (!open) return;
        const onDown = (e: MouseEvent) => {
            if (ref.current && !ref.current.contains(e.target as Node)) close();
        };
        document.addEventListener('mousedown', onDown);
        return () => document.removeEventListener('mousedown', onDown);
    }, [open, close]);
    return ref;
}

export default function LifecycleButtons({task}: { task: model.Task }) {
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState('');
    const [pop, setPop] = useState(false);
    const [method, setMethod] = useState('squash');
    const ref = useOutsideClose(pop, () => setPop(false));

    useEffect(() => {
        MergeMethod().then(setMethod).catch(() => {});
    }, []);
    useEffect(() => {
        setErr('');
        setPop(false);
    }, [task.id, task.stage]);

    const run = async (fn: () => Promise<void>) => {
        setBusy(true);
        setErr('');
        try {
            await fn();
            setPop(false);
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };
    const label = (text: string, doing: string) => busy ? <><span className="action-spin"/> {doing}</> : text;
    const urls = (task.deployPrUrl || '').split(',').filter(Boolean);

    let body = null;
    switch (task.stage) {
        case 'approved':
            body = (
                <span className="action-wrap" ref={ref}>
                    <button className="action-btn" disabled={busy} onClick={() => setPop(o => !o)}>
                        {label('Merge', 'Merging…')}
                    </button>
                    {pop && (
                        <div className="action-pop" role="dialog">
                            <div className="action-pop-title">
                                Merge PR #{task.prNumber} with <b>{method}</b>?
                            </div>
                            <button className="action-choice" disabled={busy}
                                    onClick={() => run(() => MergeTask(task.id))}>
                                <b>{busy ? 'Merging…' : `Merge (${method})`}</b>
                                <span>Runs gh pr merge. The branch is kept.</span>
                            </button>
                        </div>
                    )}
                </span>
            );
            break;
        case 'merged':
            body = (
                <button className="action-btn" disabled={busy} onClick={() => run(() => StartDeploy(task.id))}
                        title="Opens the deploy window and types the command. You press Enter.">
                    {label('Deploy', 'Opening…')}
                </button>
            );
            break;
        case 'deploy-pr':
            body = (
                <>
                    <span className="action-wrap" ref={ref}>
                        <button className="action-btn" onClick={() => setPop(o => !o)}>
                            Deploy PRs ({urls.length}) ▾
                        </button>
                        {pop && (
                            <div className="action-pop" role="dialog">
                                <div className="lc-links">
                                    {urls.map(u => (
                                        <button key={u} className="lc-link" onClick={() => OpenURL(u)}>{u}</button>
                                    ))}
                                </div>
                            </div>
                        )}
                    </span>
                    <button className="action-btn lc-small" onClick={() => run(() => ShowWindow(task.id, 'claude'))}>
                        claude
                    </button>
                    <button className="action-btn lc-small" onClick={() => run(() => ShowWindow(task.id, 'deploy'))}>
                        deploy
                    </button>
                </>
            );
            break;
        case 'deployed':
            body = (
                <button className="action-btn" disabled={busy} onClick={() => run(() => VerifyTask(task.id))}>
                    {label('Verify', 'Sending…')}
                </button>
            );
            break;
        default:
            return null;
    }
    return (
        <span className="lc-row">
            {body}
            {err && <span className="lc-inline-err">{err}</span>}
        </span>
    );
}
