// S6 needs-post row action: draft the Slack message, copy it, mark it posted.
// coord never sends to Slack; the user pastes and posts by hand.
import {useState} from 'react';
import {createPortal} from 'react-dom';
import {CopyText, DraftPost, MarkPosted} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../posts.css';

export default function PostActions({item, onDone}: { item: model.InboxItem; onDone: () => void }) {
    const [open, setOpen] = useState(false);
    const [channel, setChannel] = useState('');
    const [body, setBody] = useState('');
    const [busy, setBusy] = useState(false);
    const [copied, setCopied] = useState(false);
    const [err, setErr] = useState('');

    const draft = async () => {
        setBusy(true);
        setErr('');
        try {
            const d = await DraftPost(item.id);
            setChannel(d.channel);
            setBody(d.body);
            setOpen(true);
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };

    const copy = async () => {
        setErr('');
        try {
            await CopyText(body);
            setCopied(true);
            setTimeout(() => setCopied(false), 2000);
        } catch (e) {
            setErr(String(e));
        }
    };

    const posted = async () => {
        setBusy(true);
        setErr('');
        try {
            await MarkPosted(item.id, body);
            setOpen(false);
            onDone();
        } catch (e) {
            setErr(String(e));
        } finally {
            setBusy(false);
        }
    };

    return (
        <>
            <button className="btn" disabled={busy && !open} onClick={draft} title={!open ? err : undefined}>
                {busy && !open ? 'Drafting…' : err && !open ? 'Draft ⚠' : 'Draft'}
            </button>
            {open && createPortal(
                <div className="modal-backdrop" onClick={e => { e.stopPropagation(); setOpen(false); }}>
                    <div className="modal post-modal" onClick={e => e.stopPropagation()}>
                        <div className="modal-header">
                            Slack draft for <span className="post-channel">{channel}</span>
                            <span className="post-task">{item.taskId}</span>
                        </div>
                        <label className="field">
                            <span>Edit, copy, post it yourself in Slack, then mark it posted.</span>
                            <textarea value={body} onChange={e => setBody(e.target.value)} rows={8} autoFocus/>
                        </label>
                        {err && <div className="form-error">{err}</div>}
                        <div className="modal-footer">
                            <span className="hint">coord never posts to Slack.</span>
                            <button className="btn" onClick={() => setOpen(false)}>Close</button>
                            <button className="btn" onClick={copy} disabled={!body.trim()}>
                                {copied ? 'Copied ✓' : 'Copy'}
                            </button>
                            <button className="btn btn-primary" onClick={posted} disabled={busy || !body.trim()}>
                                Mark posted
                            </button>
                        </div>
                    </div>
                </div>,
                document.body,
            )}
        </>
    );
}
