// Fake Go bindings for the UI smoke test. Records every call in window.__calls.
(() => {
window.__calls = [];
window.__errors = [];
window.addEventListener('error', e => window.__errors.push(String(e.message)));
const rec = (name, ret) => (...a) => { window.__calls.push(name); return Promise.resolve(typeof ret === 'function' ? ret(...a) : ret); };
window.__state = {
  phase: 'idle', profileID: '', profileName: '', project: '',
  koyun: { connected: true, version: 'sing-box 1.14.4', node: '🇯🇵 日本 01', error: '' },
  report: null, reportFor: '', startedAt: 0, protected: false, endReason: '', endOK: false,
  hosts: [], logs: [{ t: Date.now(), level: 'info', msg: 'hello' }], recent: ['C:\\proj'], feedback: ''
};
window.__update = { current: '0.1.0', status: 'latest', latest: { version: '0.1.0', notes: '', page: '' }, progress: 0, error: '', checked: 0 };
const profiles = [
  { id: 'claude-code', name: 'Claude Code', kind: 'cli', builtin: true, needsProject: true, exe: 'C:\\claude.exe', exeBase: 'claude.exe', protectable: true, protected: false, checkURL: 'https://api.anthropic.com/v1/models', lastProject: 'C:\\proj', note: 'n' },
  { id: 'claude-desktop', name: 'Claude 桌面版', kind: 'app', builtin: true, needsProject: false, exe: 'C:\\Users\\a\\AppData\\Local\\Microsoft\\WindowsApps\\claude.exe', exeBase: 'claude.exe', protectable: true, protected: false, checkURL: 'https://api.anthropic.com/v1/models', lastProject: '' },
  { id: 'codex', name: 'Codex CLI', kind: 'cli', builtin: true, needsProject: true, exe: '', exeBase: '', protectable: false, protected: false, checkURL: 'https://api.openai.com/v1/models', lastProject: '' },
  { id: 'browser', name: 'AI 浏览器', kind: 'browser', builtin: true, needsProject: false, exe: 'C:\\chrome.exe', exeBase: 'chrome.exe', protectable: false, protected: false, checkURL: '', lastProject: '' },
  { id: 'custom-1', name: 'Gemini', kind: 'cli', builtin: false, needsProject: true, exe: 'C:\\g.exe', exeBase: 'g.exe', protectable: true, protected: true, checkURL: 'https://x', lastProject: '' },
];
Object.assign(window, {
  kInfo: rec('kInfo', { version: '0.1.0' }),
  kState: rec('kState', () => window.__state),
  kProfiles: rec('kProfiles', profiles),
  kCheck: rec('kCheck', null), kLaunch: rec('kLaunch', null), kStop: rec('kStop', null),
  kOpenBrowser: rec('kOpenBrowser', null), kProtect: rec('kProtect', null), kSetExe: rec('kSetExe', null),
  kSaveProfile: rec('kSaveProfile', null), kDeleteProfile: rec('kDeleteProfile', null),
  kSettings: rec('kSettings', { lang: 'en-US', followTZ: true, apiPath: '', apiDefault: 'C:\\api.json', selected: 'codex' }),
  kSaveSettings: rec('kSaveSettings', null), kPickFolder: rec('kPickFolder', 'C:\\picked'), kPickExe: rec('kPickExe', ''),
  kFeedback: rec('kFeedback', null), kSelect: rec('kSelect', null), kCloseApp: rec('kCloseApp', null), kJSError: rec('kJSError', null),
  kTelemetry: rec('kTelemetry', { available: true, on: true }), kSetTelemetry: rec('kSetTelemetry', null),
  kUpdateState: rec('kUpdateState', () => window.__update), kCheckUpdate: rec('kCheckUpdate', null),
  kDownloadUpdate: rec('kDownloadUpdate', null), kRestart: rec('kRestart', null),
});
})();
