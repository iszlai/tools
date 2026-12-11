// Bottom terminal drawer: a plain shell (tmux session coord-shell) for commands the user runs
// themselves, e.g. `gcloud auth login`. Closing it only detaches; the shell keeps running.
import {useEffect, useState} from 'react';
import {EnsureShell} from '../../wailsjs/go/main/App';
import TerminalPane from './TerminalPane';
import '../shell.css';

export default function ShellDrawer({onClose}: { onClose: () => void }) {
    const [session, setSession] = useState<string | null>(null);
    const [err, setErr] = useState('');

    useEffect(() => {
        EnsureShell().then(setSession).catch(e => setErr(String(e)));
    }, []);

    return (
        <div className="shell-drawer">
            <div className="shell-head">
                <span>Terminal</span>
                <span className="shell-hint">Ctrl+` to toggle</span>
                <button className="shell-close" onClick={onClose} title="Hide (the shell keeps running)">×</button>
            </div>
            {err ? <div className="shell-err">{err}</div> : session && <TerminalPane session={session}/>}
        </div>
    );
}
