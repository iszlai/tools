// S5 PR status chips in the task header (CI, review, unresolved threads).
import {useEffect, useState} from 'react';
import {AddressComments, OpenURL, RefreshPR} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../pr.css';

const reviewLabel: Record<string, string> = {
    APPROVED: 'approved',
    CHANGES_REQUESTED: 'changes requested',
    REVIEW_REQUIRED: 'review required',
};

export default function PRStatus({task}: { task: model.Task }) {
    const [fresh, setFresh] = useState<model.Task | null>(null);
    const [busy, setBusy] = useState(false);
    const [sent, setSent] = useState(false);
    const [err, setErr] = useState('');

    // A newer poll result from the parent replaces our locally refreshed copy.
    useEffect(() => setFresh(null), [task]);

    const t = fresh && fresh.id === task.id ? fresh : task;
    if (!t.prNumber) return null;

    const refresh = async () => {
        setBusy(true);
        setErr('');
        try {
            setFresh(await RefreshPR(t.id));
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };
    const address = async () => {
        setErr('');
        try {
            await AddressComments(t.id);
            setSent(true);
            setTimeout(() => setSent(false), 2500);
        } catch (e) {
            setErr(String(e));
        }
    };

    const state = (t.prState || 'OPEN').toLowerCase();
    const ci = t.ciState;
    const needsAttention = t.unresolved > 0 || ci === 'FAILURE';
    return (
        <span className="pr-status">
            <button className={`pr-chip pr-${state}`} title={t.prUrl} onClick={() => OpenURL(t.prUrl)}>
                PR #{t.prNumber}{state !== 'open' ? ` · ${state}` : ''}
            </button>
            {ci === 'SUCCESS' && <span className="pr-chip pr-ok" title="CI passing">CI ✓</span>}
            {ci === 'FAILURE' && <span className="pr-chip pr-bad" title="CI failing">CI ✗</span>}
            {ci === 'PENDING' && <span className="pr-chip pr-wait" title="CI running">CI ●</span>}
            {reviewLabel[t.reviewState] && (
                <span className={`pr-chip ${t.reviewState === 'APPROVED' ? 'pr-ok' : t.reviewState === 'CHANGES_REQUESTED' ? 'pr-bad' : 'pr-wait'}`}>
                    {reviewLabel[t.reviewState]}
                </span>
            )}
            {t.unresolved > 0 && <span className="pr-chip pr-bad" title="Unresolved review threads">💬 {t.unresolved}</span>}
            {t.mergeState === 'DIRTY' && t.prState === 'OPEN' &&
                <span className="pr-chip pr-bad" title="Merge conflicts: coord asks the worker to resolve them when it is idle">⚠ conflict</span>}
            {needsAttention && !sent && (
                <button className="pr-btn" title="Ask the worker to address comments / CI" onClick={address}>Address</button>
            )}
            {sent && <span className="pr-sent">sent</span>}
            <button className={`pr-icon${busy ? ' spin' : ''}`} title={err || 'Refresh PR status'} disabled={busy} onClick={refresh}>↻</button>
            {err && <span className="pr-bad" title={err}>!</span>}
        </span>
    );
}
