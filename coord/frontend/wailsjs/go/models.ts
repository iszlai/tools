export namespace auth {
	
	export class Check {
	    id: string;
	    ok: boolean;
	    message: string;
	    fix: string;
	
	    static createFrom(source: any = {}) {
	        return new Check(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.ok = source["ok"];
	        this.message = source["message"];
	        this.fix = source["fix"];
	    }
	}
	export class Status {
	    ok: boolean;
	    checks: Check[];
	    // Go type: time
	    checkedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.checks = this.convertValues(source["checks"], Check);
	        this.checkedAt = this.convertValues(source["checkedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace main {
	
	export class Handoff {
	    path: string;
	    content: string;
	    modified: string;
	
	    static createFrom(source: any = {}) {
	        return new Handoff(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.content = source["content"];
	        this.modified = source["modified"];
	    }
	}

}

export namespace model {
	
	export class InboxItem {
	    id: number;
	    taskId: string;
	    taskTitle: string;
	    kind: string;
	    detail: string;
	    createdAt: string;
	    resolvedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new InboxItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.taskId = source["taskId"];
	        this.taskTitle = source["taskTitle"];
	        this.kind = source["kind"];
	        this.detail = source["detail"];
	        this.createdAt = source["createdAt"];
	        this.resolvedAt = source["resolvedAt"];
	    }
	}
	export class NewTaskInput {
	    title: string;
	    prompt: string;
	    repoPath: string;
	    baseBranch: string;
	    parentId: string;
	
	    static createFrom(source: any = {}) {
	        return new NewTaskInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.prompt = source["prompt"];
	        this.repoPath = source["repoPath"];
	        this.baseBranch = source["baseBranch"];
	        this.parentId = source["parentId"];
	    }
	}
	export class Task {
	    id: string;
	    title: string;
	    status: string;
	    stage: string;
	    repoPath: string;
	    repo: string;
	    branch: string;
	    worktree: string;
	    tmuxSession: string;
	    sessionLive: boolean;
	    prUrl: string;
	    linearId: string;
	    linearUrl: string;
	    createdAt: string;
	    state: string;
	    stateAt: string;
	    claudeSessionId: string;
	    respawning: boolean;
	    parentId: string;
	    prNumber: number;
	    prState: string;
	    ciState: string;
	    reviewState: string;
	    unresolved: number;
	    deployPrUrl: string;
	    mergeState: string;
	
	    static createFrom(source: any = {}) {
	        return new Task(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.status = source["status"];
	        this.stage = source["stage"];
	        this.repoPath = source["repoPath"];
	        this.repo = source["repo"];
	        this.branch = source["branch"];
	        this.worktree = source["worktree"];
	        this.tmuxSession = source["tmuxSession"];
	        this.sessionLive = source["sessionLive"];
	        this.prUrl = source["prUrl"];
	        this.linearId = source["linearId"];
	        this.linearUrl = source["linearUrl"];
	        this.createdAt = source["createdAt"];
	        this.state = source["state"];
	        this.stateAt = source["stateAt"];
	        this.claudeSessionId = source["claudeSessionId"];
	        this.respawning = source["respawning"];
	        this.parentId = source["parentId"];
	        this.prNumber = source["prNumber"];
	        this.prState = source["prState"];
	        this.ciState = source["ciState"];
	        this.reviewState = source["reviewState"];
	        this.unresolved = source["unresolved"];
	        this.deployPrUrl = source["deployPrUrl"];
	        this.mergeState = source["mergeState"];
	    }
	}

}

export namespace orchestrator {
	
	export class Status {
	    session: string;
	    live: boolean;
	    dataDir: string;
	    handoffPath: string;
	    claudeSessionId: string;
	    startedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.session = source["session"];
	        this.live = source["live"];
	        this.dataDir = source["dataDir"];
	        this.handoffPath = source["handoffPath"];
	        this.claudeSessionId = source["claudeSessionId"];
	        this.startedAt = source["startedAt"];
	    }
	}

}

export namespace posts {
	
	export class Draft {
	    itemId: number;
	    taskId: string;
	    channel: string;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new Draft(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.itemId = source["itemId"];
	        this.taskId = source["taskId"];
	        this.channel = source["channel"];
	        this.body = source["body"];
	    }
	}

}

export namespace prompts {
	
	export class Entry {
	    name: string;
	    group: string;
	    description: string;
	    usedBy: string;
	    kind: string;
	    overridden: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Entry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.group = source["group"];
	        this.description = source["description"];
	        this.usedBy = source["usedBy"];
	        this.kind = source["kind"];
	        this.overridden = source["overridden"];
	    }
	}
	export class Prompt {
	    name: string;
	    content: string;
	    default: string;
	    overridden: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Prompt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.content = source["content"];
	        this.default = source["default"];
	        this.overridden = source["overridden"];
	    }
	}

}

