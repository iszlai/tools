// S2 "Waiting on me" view: open inbox items grouped by task, newest first.
import {model} from '../../wailsjs/go/models';
import PostActions from './PostActions';
import LifecycleActions from './LifecycleActions';
import MessageActions from './MessageActions';
import {ResolveInbox} from '../../wailsjs/go/main/App';
import '../inbox.css';

export interface InboxProps {
    items: model.InboxItem[];
    tasks: model.Task[];
    onRefresh: () => void;
    onOpenTask: (id: string) => void;
}

function age(iso: string): string {
    const s = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
    if (isNaN(s)) return '';
    if (s < 60) return 'now';
    if (s < 3600) return `${Math.floor(s / 60)}m`;
    if (s < 86400) return `${Math.floor(s / 3600)}h`;
    return `${Math.floor(s / 86400)}d`;
}

export default function InboxView({items, tasks, onRefresh, onOpenTask}: InboxProps) {
    if (items.length === 0) {
        return (
            <div className="empty">
                <div className="empty-title">Nothing waiting on you</div>
                <div className="empty-sub">Workers will show up here when they need an answer.</div>
            </div>
        );
    }

    const dismiss = async (id: number) => {
        try {
            await ResolveInbox(id);
        } finally {
            onRefresh();
        }
    };

    // Kind-specific buttons (Copy draft, Merge, Verify…) are added here by later slices.
    const renderActions = (item: model.InboxItem) => {
        switch (item.kind) {
            case 'needs-post':
                return <PostActions item={item} onDone={onRefresh}/>;
            case 'needs-approval':
            case 'needs-deploy':
            case 'needs-verify':
                return <LifecycleActions item={item} onDone={onRefresh}/>;
            case 'message':
                return <MessageActions item={item} onDone={onRefresh}/>;
            default:
                return null;
        }
    };

    // Group by task, groups ordered by their newest item; items arrive newest first.
    const groups = new Map<string, model.InboxItem[]>();
    for (const it of items) {
        const g = groups.get(it.taskId);
        if (g) g.push(it); else groups.set(it.taskId, [it]);
    }

    return (
        <div className="inbox">
            {[...groups.entries()].map(([taskId, list]) => {
                const title = list[0].taskTitle || tasks.find(t => t.id === taskId)?.title || '';
                return (
                    <section className="inbox-group" key={taskId}>
                        <div className="inbox-group-head">
                            <span className="task-id">{taskId}</span>
                            <span>{title}</span>
                        </div>
                        {list.map(it => (
                            <div className="inbox-row" key={it.id} onClick={() => onOpenTask(it.taskId)}>
                                <span className={`inbox-kind ${it.kind}`}>{it.kind.replace(/^needs-/, '')}</span>
                                <span className="inbox-detail" title={it.detail}>{it.detail}</span>
                                <span className="inbox-age">{age(it.createdAt)}</span>
                                <span className="inbox-actions" onClick={e => e.stopPropagation()}>
                                    {renderActions(it)}
                                    <button className="btn btn-primary" onClick={() => onOpenTask(it.taskId)}>Open</button>
                                    <button className="btn" onClick={() => dismiss(it.id)}>Dismiss</button>
                                </span>
                            </div>
                        ))}
                    </section>
                );
            })}
        </div>
    );
}
