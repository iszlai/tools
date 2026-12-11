// Inbox row actions (S8): Merge / Deploy / Verify, each runs on the user's click.
import {useState} from 'react';
import {MergeTask, ResolveInbox, StartDeploy, VerifyTask} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../actions.css';
import '../lifecycle.css';

const ACTIONS: Record<string, { label: string; run: (id: string) => Promise<void> }> = {
    'needs-approval': {label: 'Merge', run: MergeTask},
    'needs-deploy': {label: 'Deploy', run: StartDeploy},
    'needs-verify': {label: 'Verify', run: VerifyTask},
};

export default function LifecycleActions({item, onDone}: { item: model.InboxItem; onDone: () => void }) {
    const [busy, setBusy] = useState(false);
    const [err, setErr] = useState('');
    const action = ACTIONS[item.kind];
    if (!action) return null;

    const go = async () => {
        setBusy(true);
        setErr('');
        try {
            await action.run(item.taskId);
            await ResolveInbox(item.id).catch(() => {}); // the action is the answer to this item
            onDone();
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };

    return (
        <span className="lc-row">
            <button className="action-btn" disabled={busy} onClick={go}>
                {busy ? <><span className="action-spin"/> {action.label}…</> : action.label}
            </button>
            {err && <span className="lc-inline-err">{err}</span>}
        </span>
    );
}
