// Clicks through the UI and writes the verdict into document.title.
(async () => {
  const sleep = ms => new Promise(r => setTimeout(r, ms));
  const fails = [];
  const ok = (cond, what) => { if (!cond) fails.push(what); };
  const q = s => document.querySelector(s);
  const visible = s => q(s) && !q(s).classList.contains('hidden') && !q(s).closest('.hidden');
  const nav = p => q(`nav button[data-page=${p}]`).click();
  const called = n => window.__calls.includes(n);
  try {
    await sleep(1500);
    ok(q('#kDetail').textContent.includes('日本'), 'KoyunVPN status not rendered');
    ok(document.querySelectorAll('.prog').length === 5, 'program cards not rendered');
    ok(q('.prog.on') && q('.prog.on').dataset.id === 'codex', 'saved selection not restored');
    q('.prog[data-id=claude-code]').click(); await sleep(100);
    ok(called('kSelect'), 'selecting a program does not save');
    ok(q('#project').value === 'C:\\proj', 'last project not filled');
    q('#pickFolder').click(); await sleep(100);
    ok(q('#project').value === 'C:\\picked', 'folder picker result not used');
    q('#launchBtn').click(); q('#checkBtn').click(); await sleep(100);
    ok(called('kLaunch') && called('kCheck'), 'launch/check buttons do nothing');

    for (const p of ['programs', 'browser', 'logs', 'feedback', 'settings', 'home']) {
      nav(p); await sleep(300);
      ok(visible('#page-' + p), 'page not shown: ' + p);
    }
    nav('programs'); await sleep(300);
    ok(q('#progCards').children.length === 5, 'program page empty');
    ok(q('#progCards').textContent.includes('Claude 桌面版'), 'desktop app card missing');
    const prot = q('#progCards [data-act=protect]');
    ok(prot, 'no protect button'); prot && prot.click(); await sleep(100);
    ok(called('kProtect'), 'protect does nothing');
    q('#cName').value = 'X'; q('#cExe').value = 'C:\\x.exe'; q('#cKind').value = 'app'; q('#cKind').onchange(); q('#cSave').click(); await sleep(100);
    ok(q('#cProjRow').classList.contains('hidden'), 'project option shown for desktop app');
    ok(called('kSaveProfile'), 'add custom program does nothing');
    nav('browser'); await sleep(200); q('#openBrowser').click(); await sleep(200);
    ok(called('kOpenBrowser'), 'open browser does nothing');
    nav('settings'); await sleep(300);
    q('#sSave').click(); q('#upCheck').click(); await sleep(100);
    ok(called('kSaveSettings') && called('kCheckUpdate'), 'settings buttons do nothing');
    nav('feedback'); await sleep(200);
    q('#fbContent').value = 'test'; q('#fbSend').click(); await sleep(100);
    ok(called('kFeedback'), 'feedback does nothing');

    nav('home');
    Object.assign(window.__state, { phase: 'idle', profileID: 'claude-desktop', profileName: 'Claude 桌面版',
      report: { items: [{ id: 'running', name: '程序状态', status: 'fail', detail: '已经在运行' }] } });
    await sleep(1000);
    const close = q('#checks [data-close-app]');
    ok(close, 'close-and-retry button missing'); close && close.click(); await sleep(100);
    ok(called('kCloseApp'), 'close-and-retry does nothing');
    Object.assign(window.__state, {
      phase: 'running', profileID: 'claude-code', profileName: 'Claude Code', project: 'C:\\proj', startedAt: Date.now() - 5000,
      report: { items: [{ id: 'exit', name: '出口 IP', status: 'ok', detail: '1.2.3.4' }, { id: 'risk', name: 'IP 质量', status: 'warn', detail: 'x' }],
        exitIP: '1.2.3.4', country: 'JP', timezone: 'Asia/Tokyo' },
      hosts: [{ host: 'api.anthropic.com:443', count: 3, failed: 0 }],
    });
    window.__update.status = 'available'; window.__update.latest = { version: '0.1.1', notes: '修复', page: '' };
    await sleep(1600);
    ok(visible('#runCard') && !visible('#launchCard'), 'running session not shown');
    ok(q('#hosts').textContent.includes('api.anthropic.com'), 'hosts not shown');
    ok(q('#checks').children.length === 2, 'check results not shown');
    const up = q('#updateBanner [data-up=dl]');
    ok(up, 'update banner missing'); up && up.click(); await sleep(100);
    ok(called('kDownloadUpdate'), 'update button does nothing');
    window.__update.status = 'ready'; await sleep(1000);
    const rs = q('#updateBanner [data-up=restart]'); ok(rs, 'restart button missing'); rs && rs.click(); await sleep(100);
    ok(called('kRestart'), 'restart does nothing');
    q('#loginUrl').value = 'https://claude.ai/x'; q('#openLogin').click(); q('#stopBtn').click(); await sleep(100);
    ok(called('kStop'), 'stop does nothing');

    window.__state.phase = 'idle'; window.__state.endReason = 'KoyunVPN 已断开'; await sleep(1000);
    ok(q('#sessionBanner').textContent.includes('KoyunVPN'), 'end reason not shown');
  } catch (e) {
    fails.push('exception: ' + e);
  }
  if (window.__errors.length) fails.push('js errors: ' + window.__errors.join(' | '));
  ok(q('#jsError') && !visible('#jsError'), 'error bar missing or visible: ' + (q('#jsError') ? q('#jsError').textContent : ''));
  document.title = fails.length ? 'SMOKE-FAIL: ' + fails.join('; ') : 'SMOKE-OK';
})();
