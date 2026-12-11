import {useCallback, useEffect, useState} from 'react';
import {ListInbox, ListTasks} from '../wailsjs/go/main/App';
import {model} from '../wailsjs/go/models';
import Sidebar, {View} from './components/Sidebar';
import NewTaskDialog from './components/NewTaskDialog';
import TaskView from './components/TaskView';
import InboxView from './components/InboxView';
import PromptsView from './components/PromptsView';
import OrchestratorView from './components/OrchestratorView';
import AuthBanner from './components/AuthBanner';
import ShellDrawer from './components/ShellDrawer';

const POLL_MS = 3000;

export default function App() {
    const [tasks, setTasks] = useState<model.Task[]>([]);
    const [inbox, setInbox] = useState<model.InboxItem[]>([]);
    const [selectedId, setSelectedId] = useState<string | null>(null);
    const [view, setView] = useState<View>('tasks');
    const [showNew, setShowNew] = useState(false);
    const [showShell, setShowShell] = useState(false);
    const [listError, setListError] = useState<string | null>(null);

    const refresh = useCallback(async () => {
        try {
            setTasks((await ListTasks()) ?? []);
            setInbox((await ListInbox()) ?? []);
            setListError(null);
        } catch (e) {
            setListError(String(e));
        }
    }, []);

    useEffect(() => {
        refresh();
        const t = setInterval(refresh, POLL_MS);
        return () => clearInterval(t);
    }, [refresh]);

    useEffect(() => {
        const h = (e: Event) => { setSelectedId((e as CustomEvent).detail.id); setView('tasks'); };
        window.addEventListener('coord:select-task', h);
        return () => window.removeEventListener('coord:select-task', h);
    }, []);

    // Ctrl+` toggles the terminal drawer; capture phase so a focused xterm doesn't swallow it.
    useEffect(() => {
        const h = (e: KeyboardEvent) => {
            if (e.ctrlKey && e.code === 'Backquote') { e.preventDefault(); e.stopPropagation(); setShowShell(v => !v); }
        };
        window.addEventListener('keydown', h, true);
        return () => window.removeEventListener('keydown', h, true);
    }, []);

    const selected = tasks.find(t => t.id === selectedId) ?? null;

    const onCreated = (t: model.Task) => {
        setTasks(prev => [t, ...prev.filter(p => p.id !== t.id)]);
        setSelectedId(t.id);
        setView('tasks');
        setShowNew(false);
    };

    return (
        <div className="app">
            <Sidebar
                tasks={tasks}
                waitingCount={inbox.length}
                inboxCounts={inbox.reduce<Record<string, number>>((m, i) => { m[i.taskId] = (m[i.taskId] ?? 0) + 1; return m; }, {})}
                selectedId={selectedId}
                view={view}
                listError={listError}
                onView={setView}
                onSelect={id => { setSelectedId(id); setView('tasks'); }}
                onNew={() => setShowNew(true)}
                shellOpen={showShell}
                onToggleShell={() => setShowShell(v => !v)}
            />
            <main className="main">
                <AuthBanner/>
                <div className="main-body">
                {view === 'orchestrator' ? (
                    <OrchestratorView/>
                ) : view === 'waiting' ? (
                    <InboxView items={inbox} tasks={tasks} onRefresh={refresh}
                               onOpenTask={id => { setSelectedId(id); setView('tasks'); }}/>
                ) : view === 'prompts' ? (
                    <PromptsView/>
                ) : selected ? (
                    <TaskView task={selected}/>
                ) : (
                    <div className="empty">
                        <div className="empty-title">No task selected</div>
                        <div className="empty-sub">
                            Pick a task from the sidebar or{' '}
                            <button className="link" onClick={() => setShowNew(true)}>create a new one</button>.
                        </div>
                    </div>
                )}
                </div>
                {showShell && <ShellDrawer onClose={() => setShowShell(false)}/>}
            </main>
            {showNew && <NewTaskDialog onClose={() => setShowNew(false)} onCreated={onCreated}/>}
        </div>
    );
}
