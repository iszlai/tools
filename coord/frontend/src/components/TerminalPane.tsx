import {useEffect, useRef, useState} from 'react';
import {Terminal} from '@xterm/xterm';
import {FitAddon} from '@xterm/addon-fit';
import {WebLinksAddon} from '@xterm/addon-web-links';
import {OpenTerminal, TermClose, TermResize, TermWrite} from '../../wailsjs/go/main/App';
import {BrowserOpenURL, ClipboardGetText, ClipboardSetText, EventsOff, EventsOn} from '../../wailsjs/runtime/runtime';

// Cmd+click opens a link in the default browser (a plain click belongs to tmux / selection).
function openLink(ev: MouseEvent, uri: string) {
    if (ev.metaKey && /^https?:\/\//i.test(uri)) BrowserOpenURL(uri);
}

const FONT = '"JetBrains Mono", "SF Mono", SFMono-Regular, Menlo, Monaco, Consolas, monospace';

const THEME = {
    background: '#0e0f11',
    foreground: '#d6d8dd',
    cursor: '#d6d8dd',
    cursorAccent: '#0e0f11',
    selectionBackground: '#3a4a6b',
    black: '#1b1d22', red: '#f07178', green: '#9ece6a', yellow: '#e0af68',
    blue: '#7aa2f7', magenta: '#bb9af7', cyan: '#7dcfff', white: '#c0caf5',
    brightBlack: '#565f89', brightRed: '#ff7a93', brightGreen: '#b9f27c', brightYellow: '#ff9e64',
    brightBlue: '#7da6ff', brightMagenta: '#c7a9ff', brightCyan: '#a4daff', brightWhite: '#ffffff',
};

function b64ToBytes(b64: string): Uint8Array {
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
}

function bytesToB64(bytes: Uint8Array): string {
    let bin = '';
    for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
    return btoa(bin);
}

const encoder = new TextEncoder();

/** Attaches xterm.js to a tmux session via the Go pty bridge. Unmount detaches; the session keeps running. */
export default function TerminalPane({session}: { session: string }) {
    const hostRef = useRef<HTMLDivElement>(null);
    const [status, setStatus] = useState<string | null>(null);
    // Bumped when the session was respawned under the same tmux name, forcing a re-attach.
    const [epoch, setEpoch] = useState(0);

    useEffect(() => {
        const onRespawn = () => setEpoch(e => e + 1);
        window.addEventListener('coord:respawned', onRespawn);
        return () => window.removeEventListener('coord:respawned', onRespawn);
    }, []);

    useEffect(() => {
        const host = hostRef.current!;
        const term = new Terminal({
            fontFamily: FONT,
            fontSize: 13,
            lineHeight: 1.15,
            cursorBlink: true,
            scrollback: 5000,
            macOptionIsMeta: true,
            // Option-drag selects in xterm itself even when tmux has the mouse (then Cmd+C).
            macOptionClickForcesSelection: true,
            theme: THEME,
            // OSC 8 hyperlinks (text whose target differs from what is shown).
            linkHandler: {activate: openLink},
        });
        const fit = new FitAddon();
        term.loadAddon(fit);
        term.loadAddon(new WebLinksAddon(openLink));
        // iTerm-style copy: a left-button drag always makes an xterm selection (then Cmd+C), even when
        // tmux has `mouse on`. The wheel and right button still go to tmux. xterm only exposes this
        // for Option-drag, so patch its selection service; if the internals change, Option-drag remains.
        const selection = (term as any)._core?._selectionService;
        if (selection && typeof selection.shouldForceSelection === 'function') {
            const orig = selection.shouldForceSelection.bind(selection);
            selection.shouldForceSelection = (ev: MouseEvent) => ev.button === 0 || orig(ev);
        }
        term.open(host);
        fit.fit();

        let termId: string | null = null;
        let disposed = false;
        setStatus(null);

        // Cmd+C copies the selection, Cmd+V pastes from the system clipboard. Both are handled
        // here with preventDefault so the Edit-menu accelerators don't fire a second time.
        term.attachCustomKeyEventHandler(ev => {
            if (ev.type !== 'keydown' || !ev.metaKey) return true;
            switch (ev.key.toLowerCase()) {
                case 'c':
                    if (term.hasSelection()) {
                        ClipboardSetText(term.getSelection());
                        ev.preventDefault();
                    }
                    return false;
                case 'v':
                    ev.preventDefault();
                    ClipboardGetText().then(text => { if (text) term.paste(text); });
                    return false;
                case 'a':
                    ev.preventDefault();
                    term.selectAll();
                    return false;
                default:
                    return false; // other Cmd shortcuts belong to the app, not the pty
            }
        });

        // tmux copy mode (mouse drag with `mouse on`) sends the copied text as OSC 52
        // ("52;<sel>;<base64>"); put it on the system clipboard. "?" is a read request: ignored.
        const oscSub = term.parser.registerOscHandler(52, data => {
            const b64 = data.slice(data.indexOf(';') + 1);
            if (b64 && b64 !== '?') {
                try {
                    const bin = atob(b64);
                    const bytes = Uint8Array.from(bin, c => c.charCodeAt(0));
                    ClipboardSetText(new TextDecoder().decode(bytes));
                } catch { /* not base64: ignore */ }
            }
            return true;
        });

        const send = (b64: string) => { if (termId) TermWrite(termId, b64).catch(() => {}); };
        const dataSub = term.onData(d => send(bytesToB64(encoder.encode(d))));
        const binSub = term.onBinary(d => {
            const bytes = new Uint8Array(d.length);
            for (let i = 0; i < d.length; i++) bytes[i] = d.charCodeAt(i) & 0xff;
            send(bytesToB64(bytes));
        });
        const resizeSub = term.onResize(({cols, rows}) => {
            if (termId) TermResize(termId, cols, rows).catch(() => {});
        });

        let raf = 0;
        const ro = new ResizeObserver(() => {
            cancelAnimationFrame(raf);
            raf = requestAnimationFrame(() => {
                if (!disposed && host.clientWidth > 0 && host.clientHeight > 0) fit.fit();
            });
        });
        ro.observe(host);

        OpenTerminal(session, term.cols, term.rows).then(id => {
            if (disposed) {
                TermClose(id).catch(() => {});
                return;
            }
            termId = id;
            EventsOn(`term:data:${id}`, (b64: string) => term.write(b64ToBytes(b64)));
            EventsOn(`term:exit:${id}`, () => {
                termId = null;
                setStatus('Detached: the tmux session ended or the client exited.');
            });
            // The first resize also tells the backend we're subscribed, which flushes buffered output.
            TermResize(id, term.cols, term.rows).catch(() => {});
            term.focus();
        }).catch(err => setStatus(`Could not attach to ${session}: ${err}`));

        term.focus();

        return () => {
            disposed = true;
            cancelAnimationFrame(raf);
            ro.disconnect();
            dataSub.dispose();
            oscSub.dispose();
            binSub.dispose();
            resizeSub.dispose();
            if (termId) {
                EventsOff(`term:data:${termId}`);
                EventsOff(`term:exit:${termId}`);
                TermClose(termId).catch(() => {});
            }
            term.dispose();
        };
    }, [session, epoch]);

    return (
        <div className="terminal-wrap">
            <div className="terminal-host" ref={hostRef}/>
            {status && <div className="terminal-status">{status}</div>}
        </div>
    );
}
