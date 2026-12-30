'use strict';
const $ = id => document.getElementById(id);
function h(tag, at = {}, ...kids) { const e = document.createElement(tag);
  for (const [k, v] of Object.entries(at)) { if (k.startsWith('on')) e[k] = v; else if (v === true) e.setAttribute(k, ''); else if (v !== false && v != null) e.setAttribute(k, v); }
  for (const c of kids.flat(9)) if (c != null && c !== false) e.append(c); return e; }
let toastT; function toast(m) { $('toast').textContent = m; $('toast').classList.add('on'); clearTimeout(toastT); toastT = setTimeout(() => $('toast').classList.remove('on'), 6000); }
async function act(action, x = {}) { try { const r = await fetch('/api/do', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Capri': '1' }, body: JSON.stringify({ action, ...x }) });
  if (!r.ok) { toast((await r.json()).error || 'That did not work.'); return false; } return true; } catch { toast('Capri host is not running.'); return false; } }
const gb = mb => mb >= 1024 ? (mb / 1024).toFixed(mb % 1024 ? 1 : 0) + ' GB' : mb + ' MB';
const plural = (n, w) => n + ' ' + w + (n === 1 ? '' : 's');

// ---- standing rules: a window of its own, so live updates never touch what the owner is typing ----
const clock = m => String(m / 60 | 0).padStart(2, '0') + ':' + String(m % 60).padStart(2, '0'), minutes = t => +t.slice(0, 2) * 60 + +t.slice(3, 5);
const nice = m => new Date(2000, 0, 1, m / 60 | 0, m % 60).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' });
function rulesText(r) { return `${r.python ? "Renders and trains" : "Renders"} without asking ${r.all_day ? 'at any time' : `from ${nice(r.from)} to ${nice(r.to)}`}${r.idle ? `, once nobody has used this computer for ${plural(r.idle, 'minute')}` : ''}. Up to ${plural(r.cpus, 'CPU core')} and ${gb(r.memory_mb)} memory${r.gpu ? ', and the GPU' : ''}. Ends ${new Date(r.until).toLocaleDateString()}.`; }
function awayPart(S, fp, d) {
  const mine = S.away && S.away.device === fp, t = S.tail || {}, here = S.sessions.some(s => s.fp === fp && s.paired);
  if (mine) return h('div', { class: 'away' }, h('b', {}, 'Reachable from other Wi-Fi'), h('p', { class: 'dim' },
      t.state === 'on' ? (here ? `On. ${d.name} can reach this computer wherever it is.` : `On. Waiting for ${d.name}.`)
      : t.state === 'login' ? (here ? `Now ${d.name}’s owner has to approve this computer on their own screen.` : `${d.name}’s owner has to approve this computer again. Send them this link. Only they should open it:`)
      : t.state === 'approve' ? `${d.name}’s owner has to approve this computer in Tailscale.` : t.state === 'problem' ? 'It could not start: ' + t.error : 'Starting…'),
    t.state === 'login' && !here ? h('p', {}, h('code', {}, t.url)) : null, h('button', { onclick: () => act('away', { id: fp, yes: false }) }, 'Switch this off'));
  if ((S.offers || {})[fp] && !S.away) return h('div', { class: 'away' }, h('b', {}, 'Keep working from another Wi-Fi?'),
    h('p', {}, `${d.name} could reach this computer over the internet when it isn’t nearby. Only Capri host uses the connection, nothing is installed, and your permissions and rules stay the same.`),
    h('div', { class: 'row' }, h('button', { class: 'go', onclick: () => act('away', { id: fp, yes: true }) }, 'Allow from other Wi-Fi'), h('button', { onclick: () => act('away', { id: fp, yes: false }) }, 'Not now')));
  return null; }
const ruling = d => d.rules && d.rules.on && new Date(d.rules.until) > new Date();
function rulesForm(fp, d, I) {
  const r = d.rules || {}, field = (label, el) => h('label', { class: 'f' }, label, el), tick = (on, ...t) => { const i = h('input', { type: 'checkbox', checked: !!on }); return [h('label', { class: 'check' }, i, h('span', {}, ...t)), i]; };
  const from = h('input', { type: 'time', value: clock(r.from ?? 22 * 60) }), to = h('input', { type: 'time', value: clock(r.to ?? 8 * 60) });
  const [ar, all] = tick(r.all_day, 'Any time of day');
  const days = h('select', {}, [[1, '1 day'], [7, '1 week'], [30, '30 days'], [90, '90 days']].map(([v, t]) => h('option', { value: v, selected: v === 30 }, t)));
  const cpu = h('input', { type: 'number', min: 1, max: I.cpus, step: 1, value: r.cpus || Math.max(1, I.cpus / 2 | 0) }), mem = h('input', { type: 'number', min: 1, max: Math.floor(I.memory_mb / 1024), step: 1, value: r.memory_mb ? Math.round(r.memory_mb / 1024) : Math.max(1, I.memory_mb / 2048 | 0) }), disk = h('input', { type: 'number', min: 1, max: 480, step: 1, value: r.disk_mb ? Math.round(r.disk_mb / 1024) : 20 });
  const card = I.gpus.find(g => g.train), kitSize = h('span'), onCard = () => card && gpu.checked, sizes = () => { kitSize.textContent = onCard() ? 'about 2.3 GB, for the ' + card.name : 'about 170 MB'; };
  const [gr, gpu] = tick(r.gpu ?? true, 'Use the GPU ', I.gpus.map(g => g.name).join(', ')), [ir, idle] = tick(r.idle ?? 10, 'Only when nobody has used this computer for 10 minutes. It stops when someone comes back.'), [dr, down] = tick(r.download, 'Download Blender once if it’s missing (about 400 MB)'), [pr, python] = tick(r.python, h('b', {}, 'Also train models and run Python programs'), '. If the training kit is missing it is downloaded once (', kitSize, ').');
  sizes(); gpu.onchange = sizes;
  const err = h('p', { class: 'warn', role: 'alert', hidden: true }), times = h('div', { class: 'grid' }, field('From', from), field('To', to));
  all.onchange = () => { times.hidden = all.checked; }; times.hidden = all.checked;
  const save = async () => { const until = new Date(); until.setDate(until.getDate() + +days.value);
    if (await act('rules', { id: fp, rules: { on: true, all_day: all.checked, from: minutes(from.value || '00:00'), to: minutes(to.value || '00:00'), until: until.toISOString(), cpus: +cpu.value, memory_mb: Math.round(mem.value * 1024), disk_mb: Math.round(disk.value * 1024), gpu: gpu.checked && I.gpus.length > 0, idle: idle.checked ? r.idle || 10 : 0, download: down.checked, python: python.checked, kit_mb: python.checked ? onCard() ? 2500 : 170 : 0 } })) box.close(); else { err.textContent = $('toast').textContent; err.hidden = false; } };
  const box = h('dialog', { class: 'rules', 'aria-label': 'Rules for ' + d.name }, h('h2', {}, `Let ${d.name} work without asking`),
    h('p', {}, 'Set this once. Inside these rules, Blender renders start by themselves in Capri’s safety box: they can’t open your files or use the internet. Training does too, if you tick it below. Everything else still asks you each time.'),
    ar, times, h('div', { class: 'grid' }, field('For how long', days), field(`CPU cores (of ${I.cpus})`, cpu), field(`Memory in GB (of ${Math.floor(I.memory_mb / 1024)})`, mem), field('Disk in GB', disk)), ir, I.gpus.length ? gr : null, dr, pr,
    h('p', { class: 'dim' }, 'It uses your electricity, and this computer has to stay awake. Stopping a job or pressing Stop everything switches these rules off.'), err,
    h('div', { class: 'row' }, h('button', { class: 'go', onclick: save }, 'Turn these rules on'), h('button', { onclick: () => box.close() }, 'Cancel')));
  box.onclose = () => box.remove(); document.body.append(box); box.showModal();
}

// ---- consent form: built once per request so live updates never overwrite what the owner is typing ----
let form = null;
function consent(S) { const p = S.pending, q = p.req.limits, I = S.info, haveBox = I.runtimes.some(r => r.tier === 'container' && r.ready);
  if (!form || form.id !== p.id) { const num = (l, v, min, max, step) => { const i = h('input', { type: 'number', value: v, min, max, step }); return [h('label', { class: 'f' }, l, i), i]; };
    const [cl, cpu] = num(`CPU cores (of ${I.cpus})`, Math.min(q.cpus, I.cpus), .25, I.cpus, .25), [ml, mem] = num(`Memory in GB (of ${Math.floor(I.memory_mb / 1024)})`, Math.min(q.memory_mb, I.memory_mb * .75) / 1024 | 0 || 1, .25, Math.floor(I.memory_mb / 1024), .25),
      [dl, disk] = num('Disk in GB', Math.max(.1, q.disk_mb / 1024).toFixed(1), .1, 488, .1), [tl, mins] = num('Minutes until it expires', q.minutes, 1, 1440, 1);
    const check = (on, ...t) => { const i = h('input', { type: 'checkbox', checked: on }); return [h('label', { class: 'check' }, i, h('span', {}, ...t)), i]; };
    const [gr, gpu] = check(true, h('b', {}, 'Use the GPU'), ' ' + I.gpus.map(g => g.name).join(', ')), [mr, model] = check(true, h('b', {}, 'Use your local AI model'), ' (Ollama). Capri can send it text and read its replies.');
    const nets = (q.network || []).map(n => { const [r, i] = check(false, h('b', {}, 'Reach ' + n), ' on the internet. Everything else stays blocked.'); return { r, i, n }; });
    const [wr, wsOn] = check(true, h('b', {}, 'Copy one project folder'), '. Capri works on the copy and shows you its changes. Your files are only changed if you say yes afterwards.');
    const [rr, rec] = check(false, 'If Capri is unplugged and comes back before the time runs out, let it carry on without asking again.');
    const [dr, down] = check(false, h('b', {}, 'Allow a one-time download'), ' of ' + (p.missing || []).join(' and ') + ' to this computer. ' + ((p.missing || []).includes('capri/blender:1') ? 'It is Blender for rendering: roughly 1.5 GB on disk.' : (p.missing || []).includes('capri/ml:1') ? (I.gpus.length ? 'It includes PyTorch with GPU support: about 3.5 GB to download and 10 GB on disk.' : 'It includes PyTorch for the CPU: roughly 1 GB on disk.') : 'About 150 MB.'));
    const [xr, weak] = check(false, h('b', {}, 'Run without a container (weak isolation)'));
    const folder = h('input', { type: 'text', placeholder: 'Project folder', 'aria-label': 'Project folder', spellcheck: 'false' }), picker = h('div', { class: 'pick', hidden: true });
    const browse = async path => { const r = await (await fetch('/api/folders?path=' + encodeURIComponent(path || ''))).json(); picker.hidden = false; picker.replaceChildren(h('b', {}, r.path),
      h('ul', {}, h('li', {}, h('button', { onclick: () => browse(r.parent) }, '↑ Up')), r.names.map(n => h('li', {}, h('button', { onclick: () => browse(r.path.replace(/[\\/]$/, '') + r.sep + n) }, n)))),
      r.refused ? h('p', { class: 'dim' }, 'Keep going: ' + r.refused + '.') : h('button', { onclick: () => { folder.value = r.path; picker.hidden = true; } }, 'Use this folder')); };
    const useBox = p.box && !haveBox;
    const kitText = h('span'), needsKit = () => p.kit === 'python' && gpu.checked && p.card ? p.pack_card : p.pack, sizes = () => { const card = p.card && gpu.checked; kitText.textContent = p.kit === 'python' ? card ? ` for this: Python, PyTorch and NVIDIA’s libraries (about ${(p.kit_mb[1] / 1000).toFixed(1)} GB, about 3.5 GB unpacked). Without the graphics card it is only ${p.kit_mb[0]} MB. Capri tries the card first and uses the processor if it doesn’t work.` : ` for this: Python, PyTorch and NumPy (about ${p.kit_mb[0]} MB, about 650 MB unpacked).` : ''; kr.hidden = !needsKit(); };
    const [kr, pack] = check(false, h('b', {}, p.kit === 'python' ? 'Download the training kit' : 'Download Blender'), p.kit === 'python' ? kitText : ' for this (about 400 MB, about 1.5 GB unpacked).', ' It goes in Capri host\u2019s own folder, nothing is installed, and you can delete it here.');
    const box = h('div', {}, h('div', { class: 'row' }, folder, h('button', { onclick: () => browse(folder.value) }, 'Browse…')), picker);
    const weakBox = h('div', { class: 'warn' }, xr, h('div', {}, 'The job would run as your own user. It could read your files and use your network, and Capri host could not stop it from doing so. The network and folder choices above would not be enforced', I.os === 'windows' ? '' : ', and neither would the CPU and memory limits', '. Only accept this if you trust the job completely.'));
    const status = h('div', {}), yes = h('button', { class: 'go' }, 'Allow this'), no = h('button', { onclick: () => act('decide', { decision: { id: p.id, approve: false } }) }, 'Say no');
    yes.onclick = () => act('decide', { decision: { id: p.id, approve: true, reconnect: rec.checked, download: down.checked || pack.checked, folder: q.workspace && wsOn.checked ? folder.value.trim() : '',
      limits: { cpus: +cpu.value, memory_mb: Math.round(mem.value * 1024), disk_mb: Math.round(disk.value * 1024), minutes: Math.round(+mins.value), gpu: q.gpu && gpu.checked && I.gpus.length > 0, model: q.model && model.checked, workspace: q.workspace && wsOn.checked, network: nets.filter(n => n.i.checked).map(n => n.n), images: q.images, tier: weak.checked ? 'process' : useBox ? 'sandbox' : 'container' } } });
    sizes(); gpu.onchange = sizes;
    form = { id: p.id, status, yes, dr, el: h('section', { class: 'ask', 'aria-labelledby': 'askh' }, h('h1', { id: 'askh' }, p.name + ' wants to use this computer'), h('p', {}, p.req.purpose),
      p.req.tasks && p.req.tasks.length ? h('ul', {}, p.req.tasks.map(t => h('li', {}, t))) : null, h('div', { class: 'grid' }, cl, ml, dl, tl),
      q.gpu && useBox && p.kit === 'python' && !p.card ? h('p', { class: 'dim' }, I.card_note || 'It trains on the processor. The graphics card isn’t used.') : q.gpu ? (I.gpus.length ? gr : h('p', { class: 'dim' }, 'It asked for a GPU, but none was found that it can use here. It would run on the CPU.')) : null, q.model ? mr : null, q.workspace ? [wr, box] : null, nets.length ? nets.map(n => n.r) : h('p', { style: 'margin-top:14px' }, h('b', {}, 'Internet: off.'), ' The job cannot reach any network.'),
      (p.missing || []).length && !useBox ? dr : null, useBox && (p.pack || p.pack_card) ? kr : null, rr, h('p', { class: 'dim' }, useBox ? 'This runs in Capri\u2019s safety box, part of Windows. The job can\u2019t open your files and has no internet.' : 'Jobs run in a container that can’t see your home folder, passwords, browser, clipboard, screen, microphone or camera. You can see whatever Capri computes here.'),
      haveBox || useBox ? h('details', {}, h('summary', {}, 'Other isolation options'), weakBox) : [h('div', { class: 'err' }, 'Docker or Podman is not running, so jobs cannot be isolated. Start it and press “Check again”.'), h('p', {}, h('button', { onclick: () => { form = null; act('refresh'); } }, 'Check again')), weakBox],
      status, h('div', { class: 'row' }, yes, no)) }; }
  form.status.replaceChildren(...(p.error ? [h('div', { class: 'err' }, p.error)] : []), ...(p.working ? [h('p', {}, h('b', {}, p.working))] : [])); form.yes.disabled = !!p.working; return form.el; }

function diffView(d) { return h('pre', { tabindex: 0 }, d.split('\n').map(l => h('span', { class: /^(\+\+\+|---|@@|diff)/.test(l) ? 'h' : l[0] === '+' ? 'a' : l[0] === '-' ? 'd' : null }, l + '\n'))); }
let addr; const openLogs = new Set();
function jobRow(j) { const on = ['starting', 'running', 'paused'].includes(j.state), d = h('details', { open: openLogs.has(j.id) }, h('summary', {}, 'Output'), h('pre', { tabindex: 0 }, (j.log || []).join('\n') || 'Nothing yet.'));
  d.ontoggle = () => d.open ? openLogs.add(j.id) : openLogs.delete(j.id);
  return h('div', { class: 'item' }, h('b', {}, j.title), ' ', h('span', { class: 'dim' }, { starting: 'starting', running: 'running', paused: 'paused', ok: 'finished', failed: 'failed', stopped: 'stopped' }[j.state] + (j.reason ? ': ' + j.reason : '') + (j.tier === 'process' ? ' (weak isolation)' : '')),
    j.progress != null && on ? h('div', { class: 'bar', role: 'progressbar', 'aria-valuenow': Math.round(j.progress * 100), 'aria-valuemin': 0, 'aria-valuemax': 100 }, h('i', { style: `width:${j.progress * 100}%` })) : null,
    h('p', { class: 'dim' }, [j.progress != null && on ? Math.round(j.progress * 100) + '%' : null, j.message, ...Object.entries(j.metrics || {}).map(([k, v]) => `${k} ${+v.toFixed(4)}`), j.saves ? plural(j.saves, 'save') + ' sent to Capri' : null].filter(Boolean).join(' · ')),
    on ? h('div', { class: 'row' }, h('button', { onclick: () => act('job.pause', { id: j.id, yes: j.state !== 'paused' }) }, j.state === 'paused' ? 'Resume' : 'Pause'), h('button', { onclick: () => act('job.stop', { id: j.id }) }, 'Stop this job')) : null, d); }

function render(S) {
  CapriWorld.update({ state: S.capri.state, progress: S.capri.progress, machines: [{ id: 'me', name: 'This computer', live: S.sessions.some(s => s.paired), busy: S.jobs.some(j => j.state === 'running') }] }); if ($('say').textContent !== S.capri.text) $('say').textContent = S.capri.text;
  const b = $('stop'); b.textContent = S.stopped ? 'Turn Capri back on' : 'Stop everything'; b.className = S.stopped ? 'go' : 'stop'; b.onclick = () => act(S.stopped ? 'start' : 'stop');
  const out = [], focus = document.activeElement && document.activeElement.id;
  if (S.pending) out.push(consent(S)); else form = null;
  for (const s of S.sessions.filter(s => !s.paired)) { const p = s.pairing, who = s.computer ? 'Capri on ' + s.computer : 'A Capri';
    if (!p) out.push(h('section', { class: 'ask' }, h('h1', {}, 'A Capri is nearby'), h('p', {}, `${who} is at ${s.addr}. Connecting lets it ask you for permission. It does not let it do anything on its own.`), h('button', { class: 'go', onclick: () => act('pair', { id: s.fp }) }, 'Pair with it')));
    else if (!p.code) out.push(h('section', { class: 'ask' }, h('h1', {}, 'Connecting…')));
    else out.push(h('section', { class: 'ask' }, h('h1', {}, 'Do you want to connect?'), h('p', {}, `${who} (${s.addr}) wants to connect to this computer. Its own screen shows this number:`), h('div', { class: 'code', 'aria-label': p.code.split('').join(' ') }, p.code),
      h('p', {}, 'Allowing it only lets it ask for permission. Each job still needs a yes from you.'), h('p', { class: 'dim' }, 'Say no if the number is different, or if you don’t know this Capri.'),
      p.mine ? h('p', {}, h('b', {}, 'Allowed. Now press Connect on Capri’s own page.')) : h('div', { class: 'row' }, h('button', { class: 'go', onclick: () => act('pair.yes', { id: s.fp }) }, 'Allow'), h('button', { onclick: () => act('pair.no', { id: s.fp }) }, 'No')))); }
  for (const p of S.patches.filter(p => p.state === 'waiting' || p.state === 'working')) out.push(h('section', { class: 'ask' }, h('h1', {}, 'Capri has changes for you to review'), h('p', {}, `${plural(p.changes.length, 'file')} in ${p.folder}. Nothing has been changed yet.`), diffView(p.diff),
    h('div', { class: 'row' }, h('button', { class: 'go', onclick: () => act('patch', { id: p.id, yes: true }) }, 'Put these changes in my folder'), h('button', { onclick: () => act('patch', { id: p.id, yes: false }) }, 'Throw them away'), h('a', { href: '/api/patch/' + p.id }, 'Save as a patch file'))));
  if (!out.length && !S.jobs.length) out.push(h('section', {}, h('h1', {}, 'Nothing is running'), h('p', {}, Object.values(S.trusted).some(ruling) ? 'Your rules let Capri work here without asking. You can change or switch them off under Connect.' : 'Capri can only work here after you say yes to a request, and only within the limits you set.')));
  if (S.grants.length) out.push(h('section', {}, h('h2', {}, 'What you’ve allowed'), S.grants.map(g => h('div', { class: 'item' }, h('b', {}, g.purpose), g.by_rules ? h('p', {}, 'Started by your rules.') : null, h('p', { class: 'dim' }, [plural(g.limits.cpus, 'CPU core'), gb(g.limits.memory_mb) + ' memory', g.limits.gpu ? 'GPU' : null, g.limits.model ? 'local AI model' : null, g.folder ? 'a copy of ' + g.folder + (g.skipped ? ` (${plural(g.skipped, 'file')} left out)` : '') : null, (g.limits.network || []).length ? 'internet: ' + g.limits.network.join(', ') : g.limits.tier === 'process' ? 'WEAK ISOLATION' : 'internet off', 'until ' + new Date(g.expires_at).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })].filter(Boolean).join(' · ')), h('button', { onclick: () => act('revoke', { id: g.id }) }, 'End this permission')))));
  if (S.jobs.length) out.push(h('section', {}, h('h2', {}, 'Jobs'), S.jobs.slice(0, 8).map(jobRow)));
  out.push(h('section', {}, h('h2', {}, 'What happened'), h('ul', { class: 'log' }, S.audit.slice().reverse().slice(0, 30).map(e => h('li', {}, h('span', { class: 'dim' }, new Date(e.time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })), h('span', {}, e.text)))), h('p', {}, h('a', { href: '/api/audit', style: 'color:var(--green)' }, 'Save the full log'))));
  if (!addr) { addr = h('input', { type: 'text', id: 'addr', placeholder: 'Capri’s address, e.g. 192.168.1.20', 'aria-label': 'Capri’s address', size: 32 }); addr.onkeydown = e => { if (e.key === 'Enter') add(); }; }
  const add = async () => { if (await act('address', { address: addr.value, yes: true })) addr.value = ''; };
  out.push(h('section', {}, h('h2', {}, 'Connect'), h('p', { class: 'dim' }, 'Capri is found by itself on the same Wi-Fi or network cable. If that doesn’t work, type the address Capri’s own page shows under Computers.'), h('div', { class: 'row' }, addr, h('button', { onclick: add }, 'Connect')),
    (S.addresses || []).map(x => h('p', {}, x + ' ', h('button', { onclick: () => act('address', { address: x, yes: false }) }, 'Remove'))), Object.entries(S.trusted).map(([fp, d]) => h('div', { class: 'item' }, h('b', {}, d.name), h('p', { class: 'dim' }, `Paired ${new Date(d.paired_at).toLocaleDateString()} · key ${fp.slice(0, 16)}`), ruling(d) ? h('p', {}, rulesText(d.rules)) : null, awayPart(S, fp, d), h('div', { class: 'row' }, S.can_rule ? h('button', { onclick: () => rulesForm(fp, d, S.info) }, ruling(d) ? 'Change the rules' : 'Let it work without asking') : null, ruling(d) ? h('button', { onclick: () => act('rules', { id: fp, rules: { ...d.rules, on: false } }) }, 'Switch the rules off') : null, h('button', { onclick: () => act('forget', { id: fp }) }, 'Forget this Capri'))))));
  out.push(h('section', {}, h('h2', {}, 'This computer'), h('p', { class: 'dim' }, `${S.info.cpus} CPU cores · ${gb(S.info.memory_mb)} memory · ${S.info.gpus.map(g => g.name).join(', ') || 'no usable GPU found'} · ${S.info.model ? 'Ollama found' : 'Ollama not found'}`), S.info.card_note ? h('p', {}, S.info.card_note) : null, S.info.runtimes.map(r => h('p', { class: 'dim' }, `${r.name}: ${r.ready ? 'ready' : 'not ready'}${r.note ? ', ' + r.note : ''}`)), h('div', { class: 'row' }, h('button', { onclick: () => act('refresh') }, 'Check again'), S.info.tools_mb ? h('button', { onclick: () => act('tools.remove') }, 'Delete downloaded tools (' + gb(S.info.tools_mb) + ')') : null, h('button', { onclick: () => act('quit') }, 'Quit Capri host'))));
  const m = $('main'), keep = m.contains(document.activeElement) && form && form.el.contains(document.activeElement);
  if (keep && m.contains(form.el)) { let after = false; for (const n of [...m.children]) if (n !== form.el) n.remove(); for (const n of out) { if (n === form.el) { after = true; continue; } after ? m.append(n) : form.el.before(n); } }
  else { const y = m.scrollTop; m.replaceChildren(...out); m.scrollTop = y; if (focus === 'addr') addr.focus(); }
}
const es = new EventSource('/api/events'); es.onmessage = e => render(JSON.parse(e.data));
es.onerror = () => { $('say').textContent = 'Capri host is not running.'; CapriWorld.update({ state: 'sleeping', progress: null, machines: [] }); };
