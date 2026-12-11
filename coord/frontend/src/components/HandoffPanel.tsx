// Read-only view of a task's handoff.md, as a side panel over the terminal. Refreshes while open.
import {useEffect, useMemo, useState} from 'react';
import {Marked} from 'marked';
import {GetHandoff, OpenHandoffInEditor} from '../../wailsjs/go/main/App';
import {main} from '../../wailsjs/go/models';
import '../handoff.css';

const escapeHtml = (s: string) =>
    s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');

// Raw HTML in the markdown is shown as text, never rendered: the file is written by an agent.
const md = new Marked({renderer: {html: ({text}) => escapeHtml(text)}});

function ago(iso: string) {
    if (!iso) return '';
    const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
    if (s < 60) return 'just now';
    if (s < 3600) return `${Math.floor(s / 60)} min ago`;
    if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
    return `${Math.floor(s / 86400)} d ago`;
}

export default function HandoffPanel({taskId, onClose}: { taskId: string; onClose: () => void }) {
    const [h, setH] = useState<main.Handoff | null>(null);
    const [err, setErr] = useState('');

    useEffect(() => {
        let live = true;
        const load = () => GetHandoff(taskId).then(r => live && (setH(r), setErr(''))).catch(e => live && setErr(String(e)));
        load();
        const t = setInterval(load, 3000);
        const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
        window.addEventListener('keydown', onKey);
        return () => { live = false; clearInterval(t); window.removeEventListener('keydown', onKey); };
    }, [taskId, onClose]);

    const html = useMemo(() => (h?.content ? (md.parse(h.content) as string) : ''), [h?.content]);

    return (
        <aside className="handoff-panel">
            <header className="handoff-head">
                <span className="handoff-title">Handoff · {taskId}</span>
                {h?.modified && <span className="handoff-age">updated {ago(h.modified)}</span>}
                <span className="spacer"/>
                <button className="btn" onClick={() => OpenHandoffInEditor(taskId)}>Open in editor</button>
                <button className="btn" onClick={onClose} title="Close (Esc)">✕</button>
            </header>
            {err && <div className="handoff-err">{err}</div>}
            {h && !h.content && <div className="handoff-empty">No handoff yet <span className="mono">{h.path}</span></div>}
            <div className="handoff-body" dangerouslySetInnerHTML={{__html: html}}/>
        </aside>
    );
}
