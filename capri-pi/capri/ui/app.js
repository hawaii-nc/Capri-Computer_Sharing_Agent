'use strict';
const $ = id => document.getElementById(id);
function h(tag, at = {}, ...kids) { const e = document.createElement(tag); for (const [k, v] of Object.entries(at)) { if (k.startsWith('on')) e[k] = v; else if (v != null && v !== false) e.setAttribute(k, v); } for (const c of kids.flat(9)) if (c != null && c !== false) e.append(c); return e; }
let tt; function toast(m) { $('toast').textContent = m; $('toast').classList.add('on'); clearTimeout(tt); tt = setTimeout(() => $('toast').classList.remove('on'), 6000); }
async function act(action, x = {}) { try { const r = await fetch('/api/do', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Capri': '1' }, body: JSON.stringify({ action, ...x }) }); if (!r.ok) { toast((await r.json()).error || 'That did not work.'); return false; } return true; } catch { toast('Capri is not reachable.'); return false; } }
const words = { queued: 'in line', waiting: 'waiting for a computer', asking: 'waiting for a yes', running: 'running', done: 'finished', failed: 'failed', denied: 'not allowed', cancelled: 'cancelled' };
let lastSnap = null, pickedIp = '';
// Lists are only redrawn when what they show has changed, so the keyboard doesn't lose its place.
const drawn = {}; function draw(id, data, make) { const k = JSON.stringify(data); if (drawn[id] === k) return; drawn[id] = k; const box = $(id), at = [...box.querySelectorAll('button,a,input,summary')].indexOf(document.activeElement), open = [...box.querySelectorAll('details')].map(d => d.open); box.replaceChildren(...[make()].flat(9).filter(Boolean)); box.querySelectorAll('details').forEach((d, i) => { d.open = !!open[i]; }); if (at >= 0) (box.querySelectorAll('button,a,input,summary')[at] || document.body).focus(); }

// ---- who is doing what ----
const units = { frame: ['frame', 'frames'], run: ['run', 'runs'], version: ['version', 'versions'] };
const amount = m => m.unit === 'percent' ? `${m.done}% of the picture` : units[m.unit] ? `${m.done} ${units[m.unit][m.done === 1 ? 0 : 1]}` : '';
function doing(m, over) { const n = m.done ? amount(m) : ''; // in the chat and under Computers
  return over ? n || 'did all of it' : { asking: `Waiting for a yes. Press “Allow this” on ${m.name}.`, sending: n ? n + ', getting more files' : 'Getting the files', starting: n ? n + ', starting its next part' : 'Getting started', working: n || (m.unit === 'frame' ? 'Working on its first frame' : 'Working on it'), ready: 'Ready to step in', done: n ? n + ', finished' : 'Finished', left: n ? `Left after ${n}` : 'Left', no: 'Not helping: ' + (m.why || 'its owner said no'), later: /^from/.test(m.why || '') ? 'Can help ' + m.why : m.why || 'Not right now', lent: n ? n + ', now helping another job' : 'Helping another job' }[m.state] || ''; }
const under = m => ({ asking: 'asking', sending: 'getting files', starting: 'starting', working: m.done && units[m.unit] ? amount(m) : m.done && m.unit === 'percent' ? `${m.done}%` : 'working', ready: 'ready', done: m.done && units[m.unit] ? `done, ${m.done}` : 'done', left: 'left', no: 'not helping', later: /^from/.test(m.why || '') ? m.why : 'not now', lent: 'other job' }[m.state]);
function crew(t) { const over = t.state === 'done', all = t.split || [], some = all.filter(m => m.done || !over); if (!some.length || over && some.length < 2) return null;
  const many = some.length > 1, colour = i => 'c' + Math.min(i, 3), sum = some.reduce((n, m) => n + m.done, 0), whole = over ? sum : some.some(m => m.unit === 'percent') ? 100 : t.progress ? Math.max(sum, sum / t.progress) : 0;
  return [many && whole ? h('div', { class: 'split', role: 'img', 'aria-label': some.map(m => `${m.name}: ${doing(m, over)}`).join('. ') }, some.map((m, i) => m.done ? h('i', { class: colour(i), style: `flex:0 1 ${m.done / whole * 100}%` }) : null)) : null,
    h('ul', { class: 'crew' }, some.map((m, i) => h('li', { class: many ? colour(i) : 'c0' }, h('div', {}, h('b', {}, m.name), ' ', h('span', {}, doing(m, over))))))]; }

function task(t) { const live = ['queued', 'waiting', 'asking', 'running'].includes(t.state), R = t.result || {};
  return h('div', { class: 'item' }, h('b', {}, t.title), ' ', h('span', { class: 'dim' }, words[t.state] || t.state), crew(t), t.progress != null && t.state === 'running' && (t.split || []).length < 2 ? h('div', { class: 'bar', role: 'progressbar', 'aria-valuenow': Math.round(t.progress * 100), 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('i', { style: `width:${t.progress * 100}%` })) : null,
    h('p', { class: 'dim' }, [t.note, R.model ? `model ${R.model}` : null, ...Object.entries(R.metrics ? { accuracy: R.metrics.accuracy, 'training seconds': R.metrics.train_seconds } : t.metrics || {}).filter(x => typeof x[1] === 'number').map(([k, v]) => `${k} ${+v.toFixed(3)}`)].filter(Boolean).join(' · ')),
    R.saved_to ? h('p', {}, 'Saved in ', h('code', {}, R.saved_to)) : null,
    R.answer ? h('pre', { class: 'answer' }, R.answer) : null,
    h('div', { class: 'row' }, (R.files || []).slice(0, 8).map(f => h('a', { href: `/api/result/${t.id}/${f}` }, f)), (R.files || []).length > 8 ? h('span', { class: 'dim' }, `and ${R.files.length - 8} more`) : null, live ? h('button', { onclick: () => act('cancel', { id: t.id }) }, 'Cancel') : [['failed', 'denied', 'cancelled'].includes(t.state) ? h('button', { onclick: () => act('retry', { id: t.id }) }, 'Try again') : null, h('button', { onclick: () => act('delete', { id: t.id }) }, 'Delete')])); }

function renderConnect(S) {
  const box = $('connectPanel');
  if (box.hidden) return;
  const ips = S.addresses || [], allIps = ips.length ? ips : ['127.0.0.1'];
  if (!pickedIp || !allIps.includes(pickedIp)) {
    pickedIp = allIps.find(ip => ip.startsWith('169.254.')) || allIps.find(ip => !ip.startsWith('127.')) || allIps[0];
  }
  const port = S.share_port || 47801;
  const shareUrl = S.share_port ? `http://${pickedIp}:${port}/get` : '';
  const localUrl = S.share_port ? `http://127.0.0.1:${port}/get` : '';
  box.replaceChildren(h('section', { class: 'ask' },
    h('div', { class: 'row', style: 'justify-content:space-between' }, h('h1', { style: 'margin:0' }, 'Connect another computer'), h('button', { type: 'button', onclick: () => { box.hidden = true; } }, 'Close')),
    shareUrl ? [
      h('p', {}, 'Open this link on the other computer (or scan the QR code) to download and run ', h('b', {}, 'Capri host'), ':'),
      allIps.length > 1 ? h('div', { class: 'row', style: 'margin-bottom:10px' }, h('span', { class: 'dim' }, 'Network address:'), allIps.map(ip => h('button', { type: 'button', class: ip === pickedIp ? 'go' : '', onclick: () => { pickedIp = ip; renderConnect(S); } }, ip.startsWith('169.254.') ? `${ip} (cable)` : ip))) : null,
      h('p', {}, h('code', {}, shareUrl)),
      h('img', { class: 'qr', src: `/api/qr?u=${encodeURIComponent(shareUrl)}`, alt: 'QR code to download Capri host' }),
      h('div', { class: 'row', style: 'margin-top:12px' },
        h('a', { class: 'btn go', href: localUrl, target: '_blank', rel: 'noopener' }, 'Open download page'),
        h('button', { type: 'button', onclick: () => { navigator.clipboard?.writeText(shareUrl); toast('Copied ' + shareUrl); } }, 'Copy link')),
      h('p', { class: 'dim', style: 'margin-top:10px' }, `If it doesn’t find Capri by itself, type this on it: ${pickedIp}:${S.port}`)
    ] : h('p', { class: 'warn' }, 'The download server is not active. Restart Capri from the Desktop/Start Menu shortcut, and check that dist/capri-host-windows-amd64.exe exists.')
  ));
}

function awayPanel(S) { const A = S.away || {}, on = A.state === 'on', link = (url, text) => h('a', { class: 'btn go', href: url, target: '_blank', rel: 'noopener' }, text);
  const asks = S.sessions.filter(s => s.paired && s.away && (s.away.state === 'login' || s.away.state === 'approve'));
  const soon = on && A.expires && A.expires * 1000 - Date.now() < 14 * 864e5;
  return h('div', { class: 'item' }, h('b', {}, 'Computers on other Wi-Fi'),
    asks.map(s => h('div', { class: 'warn' }, h('p', {}, h('b', {}, `Approve ${s.name}`), s.away.url ? '. Its owner said yes. Sign in with your own Tailscale account to let it join.' : ' in your Tailscale admin page.'), s.away.url ? link(s.away.url, `Approve ${s.name}`) : null)),
    h('p', { class: 'dim' }, A.state === 'login' ? 'Sign in to Tailscale to finish. It’s free for personal use, and you can make an account there.' : on ? 'On. Connect a computer once on the same Wi-Fi, then its owner can press “Allow from other Wi-Fi”.' : A.state === 'approve' ? 'Approve this computer in your Tailscale admin page.' : A.state === 'problem' ? 'It could not start: ' + A.error : A.state === 'starting' ? 'Starting…' : 'Off. Turn this on to keep using a computer after it leaves your Wi-Fi. It uses a private Tailscale network.'),
    soon ? h('p', { class: 'warn' }, `Your Tailscale sign-in ends on ${new Date(A.expires * 1000).toLocaleDateString()}. Turn off key expiry for this machine in Tailscale to keep it going.`) : null,
    h('div', { class: 'row' }, A.state === 'login' && A.url ? link(A.url, 'Sign in to Tailscale') : null, h('button', { onclick: () => act('away', { on: !A.state || A.state === 'off' }) }, !A.state || A.state === 'off' ? 'Turn on' : 'Turn off'))); }

// ---- the conversation: every job is something you asked for, and Capri's answer is how it is going ----
const hm = t => new Date(t * 1000).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }), seen = new Set(); let firstPaint = true;
function msg(id, you, time, ...kids) { const fresh = !firstPaint && !seen.has(id); seen.add(id); return h('div', { class: 'msg' + (you ? ' you' : '') + (fresh ? ' new' : '') }, h('div', { class: 'who' }, h('span', {}, you ? 'You' : 'Capri'), time ? h('span', { class: 'dim' }, hm(time)) : null), kids); }
function answer(t) { const R = t.result || {}, pct = t.progress != null ? ` ${Math.round(t.progress * 100)}%.` : '';
  const text = { queued: 'Got it. This one is in line.', waiting: t.note || 'I’m waiting for a computer that can do this.', asking: 'I’m asking for permission.' + ((t.split || []).length ? '' : ' Someone on that computer has to press “Allow this”.'), running: `On it.${(t.split || []).length > 1 ? '' : pct} ${t.note || ''}`, done: 'Done. ' + (R.answer ? '' : t.note && t.note !== 'Finished' ? t.note : ''), failed: 'That didn’t work. ' + (t.note || ''), denied: 'I can’t do that one: ' + (t.note || 'the owner said no.'), cancelled: 'Cancelled.' }[t.state] || t.state;
  return [h('p', {}, text), crew(t), t.state === 'running' && t.progress != null && (t.split || []).length < 2 ? h('div', { class: 'bar' }, h('i', { style: `width:${t.progress * 100}%` })) : null, R.saved_to ? h('p', {}, 'It’s in ', h('code', {}, R.saved_to)) : null, R.answer ? h('p', { style: 'white-space:pre-wrap' }, R.answer.slice(0, 1200)) : null,
    ['failed', 'denied', 'cancelled'].includes(t.state) ? h('div', { class: 'replies' }, h('button', { onclick: () => act('retry', { id: t.id }) }, 'Try again')) : ['running', 'asking', 'waiting', 'queued'].includes(t.state) ? h('div', { class: 'replies' }, h('button', { onclick: () => act('cancel', { id: t.id }) }, 'Never mind, cancel it')) : null]; }
let threadKey = '';
function thread(S) { const m = document.querySelector('main'), low = m.scrollHeight - m.scrollTop - m.clientHeight < 90, ts = S.tasks.slice(0, 8).reverse(), away = S.sessions.filter(s => s.paired && s.away && s.away.url), key = JSON.stringify([ts, away.map(s => s.fp + s.away.url)]); if (key === threadKey) return; threadKey = key;
  const start = (text, fill) => h('button', { type: 'button', onclick: () => { $('ask').value = fill; $('ask').focus(); $('ask').setSelectionRange(fill.length, fill.length); } }, text);
  const box = $('thread'), at = [...box.querySelectorAll('button,a')].indexOf(document.activeElement);
  box.replaceChildren(...(ts.length ? ts.flatMap(t => [msg(t.id + 'q', true, t.created, h('p', {}, t.title)), msg(t.id + t.state, false, t.updated || t.created, answer(t))]) : [msg('hi', false, 0, h('p', {}, 'Hey. Tell me what you need done and I’ll work out how to run it.'), h('div', { class: 'replies' }, start('I have a Blender scene to render', 'Render frames 1 to 10 of my scene '), start('I want to train on my pictures', 'Teach a model to tell my pictures apart'), start('I have a Python program to run', 'Run my program ')))]),
    ...away.map(s => msg('away' + s.fp, false, 0, h('p', {}, `${s.name} wants to join from other Wi-Fi. Its owner said yes, so approve it with your Tailscale account.`), h('div', { class: 'replies' }, h('a', { class: 'btn go', href: s.away.url, target: '_blank', rel: 'noopener' }, `Approve ${s.name}`)))));
  if (at >= 0) (box.querySelectorAll('button,a')[at] || document.body).focus();
  if (low || firstPaint) m.scrollTop = 1e9; firstPaint = false; }
const bottom = () => { const m = document.querySelector('main'); requestAnimationFrame(() => { m.scrollTop = 1e9; }); };
let page = 'chat'; function show(p) { page = p; for (const x of document.querySelectorAll('[data-page]')) x.hidden = x.dataset.page !== p; for (const x of document.querySelectorAll('[data-tab]')) { x.setAttribute('aria-selected', x.dataset.tab === p); x.tabIndex = x.dataset.tab === p ? 0 : -1; } document.querySelector('.foot').hidden = p !== 'chat'; if (p === 'chat') bottom(); else document.querySelector('main').scrollTop = 0; look(); }
for (const x of document.querySelectorAll('[data-tab]')) { x.onclick = () => show(x.dataset.tab); x.tabIndex = x.dataset.tab === 'chat' ? 0 : -1; x.onkeydown = e => { const d = { ArrowRight: 1, ArrowLeft: -1 }[e.key]; if (!d) return; const all = [...document.querySelectorAll('[data-tab]')], to = all[(all.indexOf(x) + d + all.length) % all.length]; show(to.dataset.tab); to.focus(); }; }
function count(tab, n) { const b = document.querySelector(`[data-tab=${tab}]`); let i = b.querySelector('i'); if (!n) return i && i.remove(); if (!i) b.append(i = h('i')); i.textContent = n; }
let typing = 0, planned = false; const look = () => CapriWorld.look(page !== 'chat' ? null : planned ? 'showing' : typing ? 'listening' : null);

let pairKey = '';
function render(S) { lastSnap = S; if ($('say').textContent !== S.capri.text) $('say').textContent = S.capri.text;
  const here = new Map(S.sessions.filter(s => s.paired).map(s => [s.fp, s])), on = new Map(); for (const t of S.tasks) if (['running', 'asking', 'waiting'].includes(t.state)) for (const m of t.split || []) if (!on.has(m.fp) || ['sending', 'starting', 'working'].includes(m.state)) on.set(m.fp, m);
  CapriWorld.update({ state: S.capri.state, progress: S.capri.progress, machines: S.hosts.map(x => { const m = on.get(x.fp), s = here.get(x.fp), left = m && m.state === 'left'; return { id: x.fp, name: x.name, live: !!s, job: !!m, busy: !!m && !!s && ['sending', 'starting', 'working'].includes(m.state), what: s ? s.hardware : '', note: m && (s || left) ? under(m) : '' }; }) });
  thread(S); count('jobs', S.tasks.filter(t => ['queued', 'waiting', 'asking', 'running'].includes(t.state)).length); const asks = S.sessions.filter(s => s.pairing && s.pairing.code); const pk = JSON.stringify(asks.map(s => [s.fp, s.pairing])); if (pk !== pairKey) { pairKey = pk; if (asks.length) { show('chat'); } }
  renderConnect(S);
  draw('pair', asks.map(s => [s.fp, s.name, s.pairing]), () => S.sessions.filter(s => s.pairing && s.pairing.code).map(s => h('section', { class: 'ask' }, h('h1', {}, 'Possible connection found'), h('p', {}, `${s.name} wants to connect. It should show this same number:`), h('div', { class: 'code', 'aria-label': s.pairing.code.split('').join(' ') }, s.pairing.code), s.pairing.mine ? h('p', {}, h('b', {}, 'Now press Allow on that computer.')) : h('div', { class: 'row' }, h('button', { class: 'go', onclick: () => act('pair', { id: s.fp, yes: true }) }, 'Connect'), h('button', { onclick: () => act('pair', { id: s.fp, yes: false }) }, 'Ignore')))));
  $('clearTasks').hidden = !S.tasks.some(t => !['queued', 'waiting', 'asking', 'running'].includes(t.state));
  draw('tasks', S.tasks, () => S.tasks.length ? S.tasks.map(task) : [h('p', { class: 'dim' }, 'Nothing yet. Tell Capri what you need under Messages.')]);
  draw('mem', S.memory, () => S.memory.map(m => h('div', { class: 'item' }, m.text, h('p', { class: 'dim' }, m.shareable ? 'May be sent to a model that isn’t yours' : 'Stays with Capri'), h('button', { onclick: () => act('forget', { id: m.id }) }, 'Forget'))));
  const ips = S.addresses || [], lan = ips.filter(ip => !ip.startsWith('169.254.')), pick = lan.length ? lan : ips, addr = pick.map(ip => `${ip}:${S.port}`).join(' or ');
  const shareUrl = S.share_port && pick[0] ? `http://${pick[0]}:${S.share_port}/get` : '';
  const pcs = S.hosts.map(x => [x, here.get(x.fp), on.get(x.fp)]);
  draw('hosts', [pcs.map(([x, s, m]) => [x.fp, x.name, s ? [s.hardware, s.info] : x.last_seen, m]), S.away, S.sessions.map(s => [s.fp, s.away]), S.local_only, addr, shareUrl], () => [
    ...pcs.map(([x, s, m]) => h('div', { class: 'item' }, h('b', {}, x.name), h('p', {}, s ? m ? doing(m) : 'Ready' : h('span', { class: 'dim' }, `Not connected. Last seen ${new Date(x.last_seen * 1000).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' })}.`)),
      s ? h('p', { class: 'dim' }, [(s.info.gpus || []).map(g => g.name).join(' and ') || 'No graphics card', s.info.cpus ? `${s.info.cpus} processor threads` : null, s.info.memory_mb ? `${Math.round(s.info.memory_mb / 1024)} GB memory` : null].filter(Boolean).join(', ')) : null,
      h('details', {}, h('summary', { class: 'dim' }, 'Details'), h('p', { class: 'dim' }, `Its key starts with ${x.fp.slice(0, 16)}.`), h('button', { onclick: () => act('forget_host', { id: x.fp }) }, 'Forget this computer')))),
    awayPanel(S),
    S.local_only
      ? h('p', { class: 'warn' }, 'Right now only this computer can reach Capri. Quit this copy of Capri, then start it from the Capri app.')
      : h('div', {}, h('h3', {}, 'Add a computer'),
        h('ol', {},
          h('li', {}, shareUrl ? ['On the other computer, open ', h('b', {}, shareUrl), ' in a browser (or click ', h('b', {}, 'Connect another computer'), ' above).'] : ['Copy Capri host to the other computer.', S.host_apps ? [' It is in ', h('code', {}, S.host_apps), '. For Windows, take capri-host-windows-amd64.exe.'] : null]),
          h('li', {}, 'Open it there. On the same Wi-Fi or network cable it finds Capri by itself.', addr ? [' If it doesn’t, type ', h('b', {}, addr), ' under Connect.'] : null),
          h('li', {}, 'When “Do you want to connect?” appears there, click Allow (on Wi-Fi, also click Connect here).')),
        h('p', { class: 'dim' }, 'Nothing runs on that computer until someone there presses “Allow this”. On Windows, Blender and training run in Capri’s safety box, and nothing has to be installed. On a Mac or Linux it needs Docker.'))]);
  $('log').replaceChildren(...S.events.map(e => h('li', {}, h('span', { class: 'dim' }, new Date(e.created * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })), h('span', {}, e.text)))); }

async function pickInto(id, action = 'pick_folder') { try { const r = await fetch('/api/do', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Capri': '1' }, body: JSON.stringify({ action }) }); const j = await r.json(); if (!r.ok) toast(j.error); else if (j.folder) $(id).value = j.folder; } catch { toast('Capri is not reachable.'); } }
$('pickImg').onclick = () => pickInto('imgFolder');
$('pickSave').onclick = () => pickInto('imgSave');
$('pickBlend').onclick = () => pickInto('blend', 'pick_file');
$('pickRender').onclick = () => pickInto('renderSave');
$('bf').onsubmit = async e => { e.preventDefault(); if (!$('blend').value.trim()) return toast('Choose the Blender file first.'); const b = e.submitter; b.disabled = true; b.textContent = 'Copying scene…'; if (await act('render', { blend: $('blend').value, start: +$('first').value, end: +$('last').value, save_to: $('renderSave').value, with_folder: $('withFolder').checked })) toast('Added to the list. Watch it under Jobs.'); b.disabled = false; b.textContent = 'Render'; };
$('tf').onsubmit = async e => { e.preventDefault(); if (!$('imgFolder').value.trim()) return toast('Choose the folder of pictures first.'); const b = e.submitter; b.disabled = true; b.textContent = 'Packing pictures…'; if (await act('train_images', { folder: $('imgFolder').value, save_to: $('imgSave').value, epochs: +$('imgEpochs').value, versions: +$('imgVersions').value })) toast('Added to the list. Watch it under Jobs.'); b.disabled = false; b.textContent = 'Train on my pictures'; };

$('showConnect').onclick = () => {
  const box = $('connectPanel');
  box.hidden = !box.hidden;
  if (!box.hidden && lastSnap) { renderConnect(lastSnap); box.scrollIntoView({ behavior: 'smooth', block: 'start' }); }
};
async function call(action, x = {}) { const r = await fetch('/api/do', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Capri': '1' }, body: JSON.stringify({ action, ...x }) }); const j = await r.json(); if (!r.ok) throw Error(j.error || 'That did not work.'); return j; }
function showPlan(p) {
  planned = !!p; look(); if (!p) return $('plan').replaceChildren();
  const kids = [h('p', { class: 'said' }, p.say)], pickers = { blend: 'pick_file', folder: 'pick_folder', program: 'pick_program' }, fields = {};
  const num = (name, label, value) => { fields[name] = h('input', { type: 'number', min: '0', value, style: 'width:6em' }); return h('label', {}, label + ' ', fields[name]); };
  if (p.ready) {
    const kind = { render_blender: 'blend', train_pictures: 'folder', run_program: 'program' }[p.job];
    if (kind) { fields.path = h('input', { type: 'text', id: 'planPath', size: '34', 'aria-label': p.ask || 'File or folder', value: p.path }); kids.push(p.ask ? h('p', {}, h('b', {}, p.ask)) : null, h('div', { class: 'row' }, fields.path, h('button', { type: 'button', onclick: () => pickInto('planPath', pickers[kind]) }, 'Choose'))); }
    if (p.job === 'render_blender') { kids.push(p.frames_said ? null : h('p', {}, h('b', {}, 'Which frames?')), h('div', { class: 'row', style: 'margin-top:10px' }, num('first', 'First frame', p.first), num('last', 'Last frame', p.last))); fields.with_folder = h('input', { type: 'checkbox' }); kids.push(h('label', { class: 'check' }, fields.with_folder, h('span', {}, 'Also send everything else in its folder (textures that aren’t packed into the file)'))); }
    if (p.job === 'train_pictures') kids.push(h('div', { class: 'row', style: 'margin-top:10px' }, num('rounds', 'Rounds', p.rounds), num('versions', 'Versions to try', '')), h('p', { class: 'dim', style: 'margin-top:8px' }, 'Leave versions empty and I’ll try as many as cost no extra time. I keep the best one.'));
    if (p.job === 'run_program') { const how = h('select', { 'aria-label': 'How often to run it' }, [['once', 'Run it once'], ['times', 'Run it several times'], ['each', 'Run it once for each file in a folder']].map(([v, t]) => h('option', { value: v, selected: v === (p.times > 1 ? 'times' : 'once') }, t))), n = h('div', {}, num('times', 'How many times', p.times || 1)), dir = h('div', { class: 'row' }); fields.each = h('input', { type: 'text', id: 'planEach', size: '30', 'aria-label': 'Folder of files', placeholder: 'Folder of files' }); dir.append(fields.each, h('button', { type: 'button', onclick: () => pickInto('planEach') }, 'Choose')); const tip = h('p', { class: 'dim', style: 'margin-top:8px' });
      const set = () => { n.hidden = how.value !== 'times'; dir.hidden = how.value !== 'each'; tip.hidden = how.value === 'once'; if (how.value !== 'times') fields.times.value = 1; if (how.value !== 'each') fields.each.value = ''; tip.textContent = 'The runs are shared between your computers. It doesn’t make one run faster. ' + (how.value === 'each' ? 'Your program finds its file’s name in CAPRI_JOB_FILE.' : 'Your program finds its number in CAPRI_JOB_NUMBER.'); }; how.onchange = set; set(); kids.push(h('div', { style: 'display:grid;gap:10px;margin-top:10px;justify-items:start' }, how, n, dir), tip); }
    kids.push(h('div', { class: 'row', style: 'margin-top:10px' }, h('button', { type: 'button', class: 'go', onclick: async e => {
      const b = e.target, x = { job: p.job, text: p.text }; for (const [k, f] of Object.entries(fields)) x[k] = f.type === 'checkbox' ? f.checked : f.type === 'number' ? +f.value : f.value.trim();
      if (kind && !x.path) return toast(p.ask || 'Choose the file or folder first.');
      b.disabled = true; b.textContent = 'Getting it ready…';
      try { await call('go', x); showPlan(); $('ask').value = ''; toast('Added. Watch it under Jobs.'); } catch (err) { toast(err.message); b.disabled = false; b.textContent = 'Yes, do it'; }
    } }, 'Yes, do it')));
  }
  const others = h('div', { class: 'row', hidden: true, style: 'margin-top:10px' }, Object.entries(lastSnap ? lastSnap.jobs : {}).filter(([k]) => k !== p.job).map(([k, label]) => h('button', { type: 'button', onclick: async () => { try { showPlan((await call('think', { text: p.text, job: k })).plan); } catch (err) { toast(err.message); } } }, label)));
  const wrong = h('button', { type: 'button', onclick: () => { others.hidden = false; wrong.hidden = true; } }, 'Not what I meant');
  kids.push(h('div', { class: 'row', style: 'margin-top:10px' }, wrong), others);
  $('plan').replaceChildren(msg('you' + p.text, true, 0, h('p', {}, p.text)), msg('plan' + p.text + p.job, false, 0, h('div', {}, kids))); $('plan').lastChild.classList.add('wide'); bottom();
}
$('f').onsubmit = async e => { e.preventDefault(); const b = e.submitter || $('f').querySelector('.go'), text = $('ask').value.trim(); if (!text) return toast('Write what you need done.'); clearTimeout(typing); typing = 0; showPlan(); b.disabled = true; b.textContent = 'Reading…';
  try { const r = await call('think', { text }); if (r.plan) { showPlan(r.plan); $('ask').value = ''; } else { $('ask').value = ''; toast('Added. Watch it under Jobs.'); } } catch (err) { toast(err.message || 'Capri is not reachable.'); }
  b.disabled = false; b.textContent = 'Send'; };
$('ask').onkeydown = e => { if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); if (!$('f').querySelector('.go').disabled) $('f').requestSubmit(); } };
$('ask').oninput = () => { clearTimeout(typing); typing = setTimeout(() => { typing = 0; look(); }, 6000); look(); };
$('cf').onsubmit = async e => { e.preventDefault(); if (await act('chat', { prompt: $('chatPrompt').value, model: $('chatModel').value.trim() })) $('chatPrompt').value = ''; };
$('runFiles').onchange = () => {
  const f = $('runFiles').files[0];
  if (f && !$('runCmd').value.trim()) $('runCmd').value = f.name.endsWith('.sh') ? `sh in/${f.name}` : `python3 in/${f.name}`;
};
const toB64 = buf => { const b = new Uint8Array(buf); let s = ''; for (let i = 0; i < b.length; i += 8192) s += String.fromCharCode(...b.subarray(i, i + 8192)); return btoa(s); };
$('rf').onsubmit = async e => {
  e.preventDefault();
  const files = await Promise.all([...$('runFiles').files].map(async f => ({ name: f.name, data: toB64(await f.arrayBuffer()), encoding: 'base64' })));
  if (await act('run_files', { files, folder: $('runFolder').value.trim(), command: $('runCmd').value.trim(), gpu: $('runGpu').checked })) {
    $('runFiles').value = '';
  }
};
$('mf').onsubmit = async e => { e.preventDefault(); if ($('mt').value.trim() && await act('remember', { text: $('mt').value, shareable: $('ms').checked })) $('mt').value = ''; };
$('clearTasks').onclick = () => act('clear_tasks');
const es = new EventSource('/api/events'); es.onmessage = e => render(JSON.parse(e.data)); es.onerror = () => { $('say').textContent = 'Capri is not reachable.'; CapriWorld.update({ state: 'sleeping', progress: null, machines: [] }); };
