// S4 Prompts view: browse the prompt catalog, edit overrides, reset to default, diff vs default.
import {KeyboardEvent, useCallback, useEffect, useRef, useState} from 'react';
import {GetPrompt, ListPrompts, PromptDiff, ResetPrompt, SavePrompt} from '../../wailsjs/go/main/App';
import {prompts} from '../../wailsjs/go/models';
import '../prompts.css';

const GROUPS = ['Session prompts', 'Subagents', 'Templates'];
const INDENT = '  ';

export default function PromptsView() {
    const [entries, setEntries] = useState<prompts.Entry[]>([]);
    const [selected, setSelected] = useState<string | null>(null);
    const [saved, setSaved] = useState<prompts.Prompt | null>(null);
    // Unsaved edits per prompt, so switching entries never loses work.
    const [drafts, setDrafts] = useState<Record<string, string>>({});
    const [error, setError] = useState('');
    const [busy, setBusy] = useState(false);
    const [showDiff, setShowDiff] = useState(false);
    const [diff, setDiff] = useState('');
    const [confirmReset, setConfirmReset] = useState(false);
    const [flash, setFlash] = useState('');

    const refreshList = useCallback(async () => {
        try {
            const list = (await ListPrompts()) ?? [];
            setEntries(list);
            setSelected(s => s ?? list[0]?.name ?? null);
        } catch (e) {
            setError(String(e));
        }
    }, []);

    useEffect(() => { refreshList(); }, [refreshList]);

    const load = useCallback(async (name: string) => {
        try {
            setSaved(await GetPrompt(name));
            setDiff((await PromptDiff(name)) ?? '');
        } catch (e) {
            setSaved(null);
            setError(String(e));
        }
    }, []);

    useEffect(() => {
        setError('');
        setConfirmReset(false);
        setFlash('');
        if (selected) load(selected);
    }, [selected, load]);

    const entry = entries.find(e => e.name === selected) ?? null;
    const current = saved && saved.name === selected ? saved : null;
    const draft = selected && current ? (drafts[selected] ?? current.content) : '';
    const dirty = !!selected && drafts[selected] !== undefined;

    const dropDraft = (name: string) => setDrafts(d => {
        const {[name]: _, ...rest} = d;
        return rest;
    });

    const setDraft = (v: string) => {
        if (!selected || !current) return;
        if (v === current.content) dropDraft(selected);
        else setDrafts(d => ({...d, [selected]: v}));
    };

    const afterWrite = async (name: string, msg: string) => {
        dropDraft(name);
        await Promise.all([load(name), refreshList()]);
        setFlash(msg);
    };

    const save = async () => {
        if (!selected || !dirty || busy) return;
        setBusy(true);
        setError('');
        try {
            await SavePrompt(selected, draft);
            await afterWrite(selected, 'Saved');
        } catch (e) {
            setError(String(e));
        } finally {
            setBusy(false);
        }
    };

    const reset = async () => {
        if (!selected) return;
        setBusy(true);
        setError('');
        try {
            await ResetPrompt(selected);
            setConfirmReset(false);
            await afterWrite(selected, 'Reset to default');
        } catch (e) {
            setError(String(e));
        } finally {
            setBusy(false);
        }
    };

    const revert = () => {
        if (selected) dropDraft(selected);
        setError('');
    };

    // Cmd+S anywhere in the view saves.
    const saveRef = useRef(save);
    saveRef.current = save;
    useEffect(() => {
        const onKey = (e: globalThis.KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
                e.preventDefault();
                saveRef.current();
            }
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, []);

    useEffect(() => {
        if (!flash) return;
        const t = setTimeout(() => setFlash(''), 1800);
        return () => clearTimeout(t);
    }, [flash]);

    const onEditorKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
        if (e.key !== 'Tab' || e.metaKey || e.ctrlKey || e.altKey) return;
        e.preventDefault();
        indent(e.currentTarget, e.shiftKey, setDraft);
    };

    return (
        <div className="prompts-view">
            <aside className="prompts-list">
                {GROUPS.map(g => {
                    const items = entries.filter(e => e.group === g);
                    if (items.length === 0) return null;
                    return (
                        <div key={g}>
                            <div className="section-label">{g}</div>
                            {items.map(e => (
                                <button key={e.name}
                                        className={'prompt-row' + (e.name === selected ? ' selected' : '')}
                                        title={e.description}
                                        onClick={() => setSelected(e.name)}>
                                    <span className="prompt-row-name">{e.name}</span>
                                    {drafts[e.name] !== undefined &&
                                        <span className="prompt-unsaved" title="Unsaved changes">unsaved</span>}
                                    {e.overridden && <span className="prompt-mod-dot" title="Modified from default"/>}
                                </button>
                            ))}
                        </div>
                    );
                })}
            </aside>

            {entry && current ? (
                <section className="prompt-pane">
                    <header className="prompt-header">
                        <div className="prompt-header-main">
                            <div className="prompt-title">
                                <span className="mono">{entry.name}</span>
                                <span className="pill">{entry.kind}</span>
                                {entry.overridden && <span className="pill prompt-pill-mod">modified</span>}
                            </div>
                            <div className="prompt-desc">{entry.description}</div>
                            <div className="prompt-usedby">Used by: {entry.usedBy}</div>
                        </div>
                        <div className="prompt-actions">
                            {flash && <span className="prompt-flash">{flash}</span>}
                            <label className="prompt-toggle">
                                <input type="checkbox" checked={showDiff} onChange={e => setShowDiff(e.target.checked)}/>
                                Diff vs default
                            </label>
                            <button className="btn" disabled={!dirty || busy} onClick={revert}>Revert</button>
                            {confirmReset ? (
                                <span className="prompt-confirm">
                                    Discard your override?
                                    <button className="btn prompt-danger" disabled={busy} onClick={reset}>Reset</button>
                                    <button className="btn" onClick={() => setConfirmReset(false)}>Cancel</button>
                                </span>
                            ) : (
                                <button className="btn" disabled={!entry.overridden || busy}
                                        onClick={() => setConfirmReset(true)}>Reset to default</button>
                            )}
                            <button className="btn btn-primary" disabled={!dirty || busy} onClick={save}
                                    title="Save (⌘S)">{busy ? 'Saving…' : 'Save'}</button>
                        </div>
                    </header>

                    {error && <div className="form-error prompt-error">{error}</div>}

                    {showDiff ? (
                        <div className="prompt-diff-wrap">
                            {dirty && <div className="prompt-diff-note">Showing the saved version. You have unsaved changes.</div>}
                            {diff ? <DiffView text={diff}/> : <div className="prompt-diff-empty">Same as default.</div>}
                        </div>
                    ) : (
                        <textarea className="prompt-editor" spellCheck={false} value={draft}
                                  onChange={e => setDraft(e.target.value)} onKeyDown={onEditorKey}/>
                    )}
                </section>
            ) : (
                <div className="empty">
                    <div className="empty-title">Prompts</div>
                    {error ? <div className="form-error">{error}</div> : <div className="empty-sub">Select a prompt</div>}
                </div>
            )}
        </div>
    );
}

function DiffView({text}: { text: string }) {
    return (
        <pre className="prompt-diff">
            {text.replace(/\n$/, '').split('\n').map((l, i) => {
                const cls = l.startsWith('+++') || l.startsWith('---') ? 'd-file'
                    : l.startsWith('@@') ? 'd-hunk'
                        : l.startsWith('+') ? 'd-add'
                            : l.startsWith('-') ? 'd-del' : '';
                return <div key={i} className={cls}>{l || ' '}</div>;
            })}
        </pre>
    );
}

// indent handles Tab / Shift+Tab: inserts INDENT at the caret, or (out)dents every selected line.
// Uses execCommand so the browser's undo stack keeps working; falls back to a plain value update.
function indent(ta: HTMLTextAreaElement, outdent: boolean, set: (v: string) => void) {
    const {value, selectionStart: s, selectionEnd: e} = ta;
    const multi = value.slice(s, e).includes('\n');
    if (!outdent && !multi) {
        replace(ta, s, e, INDENT, set);
        return;
    }
    const lineStart = value.lastIndexOf('\n', s - 1) + 1;
    const block = value.slice(lineStart, e);
    const changed = block.split('\n').map(l => outdent
        ? l.replace(new RegExp('^( {1,' + INDENT.length + '}|\\t)'), '')
        : INDENT + l).join('\n');
    if (changed === block) return;
    replace(ta, lineStart, e, changed, set);
    requestAnimationFrame(() => ta.setSelectionRange(lineStart, lineStart + changed.length));
}

function replace(ta: HTMLTextAreaElement, from: number, to: number, text: string, set: (v: string) => void) {
    ta.focus();
    ta.setSelectionRange(from, to);
    if (!document.execCommand('insertText', false, text)) {
        set(ta.value.slice(0, from) + text + ta.value.slice(to));
        requestAnimationFrame(() => ta.setSelectionRange(from + text.length, from + text.length));
    }
}
