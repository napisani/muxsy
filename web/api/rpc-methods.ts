export const LOCAL_HOST = "local";

// The API's method and event names this page uses.
export const Method = {
  subscribe: "events.subscribe",
  event: "events.event",
  uiConfig: "ui.config",
  uiGet: "ui.get",
  uiSet: "ui.set",
  uiFeedback: "ui.feedback",
  read: "agent.read",
  history: "agent.history",
  send: "agent.send",
  queue: "agent.queue",
  unsend: "agent.unsend",
  input: "agent.input",
  recover: "session.recover",
  preview: "session.preview",
  changes: "session.changes",
  plugins: "web.plugins",
  widgetList: "widget.list",
  widgetTemplates: "widget.templates",
  widgetUse: "widget.use",
  widgetState: "widget.state",
  widgetReport: "widget.report",
  widgetSave: "widget.save",
  widgetRemove: "widget.remove",
  widgetLibraryRemove: "widget.library.remove",
  files: "session.files",
  file: "session.file",
  search: "session.search",
  cancelSearch: "session.cancel_search",
  mark: "agent.mark",
  remove: "session.remove",
  set: "session.set",
  refreshMetadata: "session.refresh_metadata",
  enrichSession: "session.enrich",
  restore: "restore.run",
  repos: "repo.list",
  kinds: "agent.kinds",
  models: "agent.models",
  skills: "agent.skills",
  create: "session.create",
  spawn: "agent.spawn",
  worktree: "worktree.create",
  openRepo: "repo.open",
  fork: "agent.fork",
  stopped: "agent.stopped",
  resume: "agent.resume",
  automations: "automation.list",
  automationSet: "automation.set",
  automationRun: "automation.run",
  automationRemove: "automation.remove",
  automationRuns: "automation.runs",
} as const;

// WORKTREE_TIMEOUT_MS bounds a call that checks out a worktree and starts an
// agent in it (api.WorktreeTimeout).
export const WORKTREE_TIMEOUT_MS = 30 * 60 * 1000;

// LIFECYCLE_TIMEOUT_MS bounds a call that runs hooks or starts agents, as the
// daemon bounds it (api.LifecycleTimeout).
export const LIFECYCLE_TIMEOUT_MS = 15 * 60 * 1000;
