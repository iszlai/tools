// S6 Linear link in the task header: the ticket, or an amber warning when a PR has none.
import {OpenURL} from '../../wailsjs/go/main/App';
import {model} from '../../wailsjs/go/models';
import '../posts.css';

export default function LinearChip({task}: { task: model.Task }) {
    if (task.linearId) {
        return task.linearUrl ? (
            <button className="linear-chip" title={task.linearUrl} onClick={() => OpenURL(task.linearUrl)}>
                {task.linearId} ↗
            </button>
        ) : (
            <span className="linear-chip">{task.linearId}</span>
        );
    }
    if (task.prUrl || task.prNumber) {
        return (
            <span className="linear-chip linear-missing"
                  title="Every PR needs a Linear ticket. The worker should create one via the Linear MCP and run coord set.">
                no Linear
            </span>
        );
    }
    return null;
}
