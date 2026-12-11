import {model} from '../../wailsjs/go/models';
import TerminalPane from './TerminalPane';
import TaskActions from './TaskActions';
import PRStatus from './PRStatus';
import LinearChip from './LinearChip';

export default function TaskView({task}: { task: model.Task }) {
    return (
        <div className="task-view">
            <header className="task-header">
                <span className="task-header-title">
                    <span className="task-id">{task.id}</span>
                    <span className="sep">·</span>
                    <span className="title-text" title={task.title}>{task.title}</span>
                </span>
                {task.stage && <span className="pill">{task.stage}</span>}
                <span className="meta">
                    {task.repo}
                    {task.branch && <> · <span className="mono">{task.branch}</span></>}
                </span>
                <PRStatus task={task}/>
                <LinearChip task={task}/>
                <span className="spacer"/>
                <TaskActions task={task}/>
            </header>
            {task.sessionLive && task.tmuxSession ? (
                <TerminalPane key={task.tmuxSession} session={task.tmuxSession}/>
            ) : (
                <div className="empty">
                    <div className="empty-title">Session not running</div>
                    <div className="empty-sub mono">{task.tmuxSession || 'no tmux session'}</div>
                </div>
            )}
        </div>
    );
}
