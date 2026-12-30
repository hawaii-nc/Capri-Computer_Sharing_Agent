/* Where Capri lives: a night city, the computers she can use, and the director that moves her around it.
 *
 *   <div class="stage"><capri-character id="capri"></capri-character></div>
 *   CapriWorld.update({ state, progress, machines: [{ id, name, live, busy, what, note, job }] })   what is really going on
 *   CapriWorld.look('listening' | 'showing' | null)                                 the person is typing, or she has something to show
 *
 * She never moves for no reason while there is work: every state has a place to be and something to do there.
 */
(function () {
  'use strict';
  const stage = document.querySelector('.stage'), who = stage && stage.querySelector('capri-character'); if (!who) return;
  const calm = matchMedia('(prefers-reduced-motion: reduce)'), S = CapriRig.STATES, wait = ms => new Promise(r => setTimeout(r, ms));
  const sky = document.createElement('canvas'), row = document.createElement('div'); sky.className = 'sky'; row.className = 'machines'; sky.setAttribute('aria-hidden', 'true'); stage.prepend(sky, row); const tags = document.createElement('div'); tags.className = 'labels'; const others = document.createElement('div'); others.className = 'others'; tags.append(others); stage.append(tags); // names stay in front of her
  const say = stage.querySelector('#say');
  let W = 0, H = 0, u = 1, floor = 0, x = null, now = { state: 'idle', progress: null, machines: [] }, looking = null, turn = 0, boxes = new Map(), known = null, dock = null, beat = 0;

  // ---------------------------------------------------------------- the city, out of focus behind her
  const hash = n => { const s = Math.sin(n * 91.7 + 47.3) * 43758.5453; return s - Math.floor(s); };
  function paint() {
    const k = Math.min(devicePixelRatio || 1, 1.5), c = sky.getContext('2d'); sky.width = W * k; sky.height = H * k; c.scale(k, k); const y0 = H - floor;
    const g = c.createLinearGradient(0, 0, 0, H); g.addColorStop(0, '#05090c'); g.addColorStop(.55, '#0c2126'); g.addColorStop(y0 / H, '#16343a'); g.addColorStop(Math.min(1, y0 / H + .002), '#071013'); g.addColorStop(1, '#030607'); c.fillStyle = g; c.fillRect(0, 0, W, H);
    const lights = [];
    for (let layer = 0; layer < 3; layer++) { // towers, nearer ones darker and sharper
      c.filter = `blur(${[7, 4, 2][layer]}px)`; c.fillStyle = ['#12292f', '#0b1b20', '#060f13'][layer];
      for (let X = -60, i = layer * 50; X < W + 60; i++) { const w = (60 + 120 * hash(i)) * (.7 + layer * .3), h = y0 * ([.86, .66, .4][layer] * (.45 + .55 * hash(i + 9))); c.fillRect(X, y0 - h, w, h + 2); if (hash(i + 4) > .6) c.fillRect(X + w * .4, y0 - h - 46, 4, 46);
        const cols = Math.floor(w / 15), rows = Math.floor(h / 21), on = .72 + .22 * hash(i + 6), warm = hash(i + 8); for (let a = 1; a < cols; a++) for (let b = 1; b < rows; b++) if (hash(i * 31 + a * 7 + b * 3.7) > on) lights.push([X + a * w / cols, y0 - b * h / rows, layer, hash(i * 3 + b) > .9 ? .9 : warm > .55 ? .4 : warm > .3 ? .1 : .6]); X += w * (.8 + .5 * hash(i + 2)); } }
    const colour = v => v > .74 ? '255,72,62' : v > .5 ? '94,246,255' : v > .2 ? '255,196,110' : '190,225,225';
    c.globalCompositeOperation = 'lighter';
    for (let l = 0; l < 3; l++) { c.filter = `blur(${[4, 2.5, 1.5][l]}px)`; for (const [X, Y, at, v] of lights) if (at === l) { c.fillStyle = `rgba(${colour(v)},${.2 + .35 * hash(X + Y)})`; c.fillRect(X - 3, Y - 4, 6, 8); } } // lit windows
    c.filter = 'blur(2px)'; for (let i = 0; i < W / 46; i++) { const X = W * hash(i + 60), r = 5 + 13 * hash(i + 70); c.fillStyle = `rgba(${colour(hash(i + 80))},${.08 + .16 * hash(i + 90)})`; c.beginPath(); c.arc(X, y0 - 14 - 60 * hash(i + 95) ** 2, r, 0, 7); c.fill(); } // traffic down the street
    c.filter = 'blur(14px)'; for (const [i, X, Y, w, h, col] of [[0, .16, .2, 54, 210, '255,72,62'], [1, .83, .14, 70, 150, '94,246,255'], [2, .58, .36, 130, 34, '255,196,60']]) { c.fillStyle = `rgba(${col},.32)`; c.fillRect(W * X, H * Y, w, h); c.fillStyle = `rgba(${col},.16)`; c.fillRect(W * X - 6, y0 + 8, w + 12, floor); } // signs, and their light on the wet ground
    c.filter = 'blur(5px)'; for (const [X, , , v] of lights) if (hash(X * 3) > .86) { c.fillStyle = `rgba(${colour(v)},.13)`; c.fillRect(X - 2, y0 + 4, 5, floor * (.3 + .7 * hash(X))); }
    c.globalCompositeOperation = 'source-over'; c.filter = 'none'; const v = c.createLinearGradient(0, 0, 0, H); v.addColorStop(0, 'rgba(3,6,8,.75)'); v.addColorStop(.4, 'rgba(3,6,8,0)'); c.fillStyle = v; c.fillRect(0, 0, W, H);
  }

  // ---------------------------------------------------------------- places
  const margin = s => ({ working: 335, training: 350, thinking: 330, success: 260, showing: 190, asking: 275, listening: 372, connected: 400 }[s] || 165) * u;
  const inside = (X, s) => { const m = Math.min(margin(s), W / 2); return Math.max(m, Math.min(W - Math.min(165 * u, W / 2), X)); };
  const spot = i => { const n = Math.max(1, Math.min(4, now.machines.length)); return W * (n < 3 ? [.2, .47][i] : .13 + i * (.45 / (n - 1))); }; // the middle of machine i
  const beside = i => spot(i) + 306 * u; // where she stands to lean on it
  function place() { who.style.transform = `translate(${x - 410 * u}px,0)`; if (say) { const w = say.offsetWidth / 2 + 12; say.style.transform = `translate(${Math.max(w, Math.min(W - w, x)) - say.offsetWidth / 2}px,0)`; } }
  function size() {
    const r = stage.getBoundingClientRect(); if (!r.width || (r.width === W && r.height === H)) return; const was = W && x != null ? x / W : null; W = r.width; H = r.height; floor = Math.max(64, H * .13); u = Math.min((H - floor) * .86 / 836, W / 760);
    if (say) u = Math.min(u, (H - floor - say.offsetHeight - 26) / 700);
    stage.style.setProperty('--u', u + 'px'); stage.style.setProperty('--floor', floor + 'px'); who.style.width = 820 * u + 'px'; who.style.height = 870 * u + 'px'; who.style.bottom = floor - 34 * u + 'px';
    x = was != null ? was * W : calm.matches ? W * .6 : W + 260 * u; place(); paint(); arrange(); direct(); // the first time, she comes in from the street
  }
  let extra = 0; const room = () => W && W < 520 ? 3 : 4;
  function shown(l) { // whoever is on the job, then whoever is here, then the rest while there is room; everyone keeps their place
    const job = l.filter(m => m.job).sort((a, b) => !!b.busy - !!a.busy), here = l.filter(m => m.live && !m.job), away = l.filter(m => !m.live && !m.job), most = room(), all = [...job, ...here], pick = new Set([...all, ...away.slice(0, Math.max(0, 2 - all.length))].slice(0, most));
    const out = l.filter(m => pick.has(m)), more = all.length - most; extra = Math.max(0, more); return out; }
  function arrange() {
    const seen = new Set(); now.machines.slice(0, 4).forEach((m, i) => { seen.add(m.id); let b = boxes.get(m.id);
      if (!b) { b = document.createElement('div'); b.className = 'machine'; b.innerHTML = '<svg viewBox="-6 330 172 360" aria-hidden="true"></svg>'; b.tag = document.createElement('p'); b.tag.innerHTML = '<b></b><i></i><span></span>'; tags.append(b.tag); row.append(b); boxes.set(m.id, b); }
      b.style.left = spot(i) + 'px'; b.classList.toggle('live', !!m.live); b.classList.toggle('busy', !!m.busy); const n = now.machines.length, gap = n > 1 ? spot(1) - spot(0) : W * .4, g = b.tag; g.style.left = spot(i) + 'px'; g.style.maxWidth = Math.max(84, gap - 8) + 'px'; g.className = (m.live ? 'live' : '') + (m.busy ? ' busy' : ''); g.children[0].textContent = m.name; g.children[1].textContent = m.what || ''; g.children[2].textContent = (m.note || (m.busy ? 'working' : m.live ? 'ready' : 'not here')); if (!b.drawn || b.on !== !!m.live) { b.on = !!m.live; b.drawn = true; b.firstChild.innerHTML = CapriRig.machine(0, b.on); } });
    others.textContent = extra ? `+${extra} more` : ''; others.style.left = spot(Math.min(4, now.machines.length) - 1) + (now.machines.length > 1 ? spot(1) - spot(0) : 0) / 2 + 6 + 'px'; for (const [id, b] of boxes) if (!seen.has(id)) { b.remove(); b.tag.remove(); boxes.delete(id); }
  }
  setInterval(() => { if (document.hidden || calm.matches) return; beat += 6; now.machines.slice(0, 4).forEach((m, i) => { const b = boxes.get(m.id); if (b && m.live && i !== dock) b.firstChild.innerHTML = CapriRig.machine(beat * (m.busy ? 1 : 0) + (m.busy ? 0 : Math.floor(beat / 24) * 6), true); }); }, 260);

  // ---------------------------------------------------------------- moving
  const pose = s => { if (who.getAttribute('state') !== s) who.setAttribute('state', s); };
  function docked(i) { dock = i; now.machines.slice(0, 4).forEach((m, k) => { const b = boxes.get(m.id); if (b) b.classList.toggle('hers', k === i); }); } // her own drawing includes the machine she is using
  class Stop extends Error {}
  const guard = t => { if (t !== turn) throw new Stop(); };
  async function hold(t, s) { const end = performance.now() + s * 1000; while (performance.now() < end) { await wait(Math.min(120, end - performance.now() + 1)); guard(t); } }
  async function go(t, to, fast) {
    const d = to - x; docked(null); if (Math.abs(d) < 45 * u) return; if (calm.matches) { x = to; place(); return; }
    const run = fast || Math.abs(d) > 420 * u, right = d > 0 ? 'Right' : '', gait = run ? 'run' : 'walk', v = S[gait].pace * u * (fast ? 1.25 : 1) * Math.sign(d); pose(gait + right); let last = performance.now();
    while ((to - x) * Math.sign(d) > 0) { await new Promise(requestAnimationFrame); guard(t); const n = performance.now(), dt = Math.min(.12, (n - last) / 1000); last = n; x += v * dt; if ((to - x) * Math.sign(d) < 0) x = to; place(); }
    if (run) { pose('skid' + right); await hold(t, .22); }
  }
  async function act(t, s, secs, at) { if (at != null) await go(t, inside(at, s)); pose(s); await hold(t, secs); }
  async function use(t, i, secs) { await go(t, beside(i)); docked(i); pose('connected'); await hold(t, secs); docked(null); }

  // ---------------------------------------------------------------- what she does in each state
  let said = false, step = 0;
  const live = () => now.machines.slice(0, 4).map((m, i) => m.live ? i : -1).filter(i => i >= 0), busy = () => now.machines.slice(0, 4).map((m, i) => m.busy ? i : -1).filter(i => i >= 0);
  const PLAY = {
    async idle(t) { // free time: she wanders, stretches, dances, sits on a computer
      if (!said) { await go(t, inside(W * .6, 'idle'), true); said = true; pose('hello'); await hold(t, 3.4); }
      const fun = [() => act(t, 'idle', 12, W * .66), () => live().length && W > 520 ? sit(t, 15) : act(t, 'dancing', 7.5, W * .4), () => act(t, 'idle', 13, W * .36), () => act(t, 'dancing', 7.5, W * .7), () => act(t, 'idle', 11, W * .82), () => live().length ? use(t, live()[step % live().length], 9) : act(t, 'hello', 3.4, W * .3)];
      for (;;) await fun[step++ % fun.length](); },
    async connected(t) { const a = live(); if (fresh != null) { const i = now.machines.findIndex(m => m.id === fresh); fresh = null; if (i >= 0 && i < 4) await use(t, i, 8); } else if (!a.length) { await act(t, 'connected', 8, W * .6); } await PLAY.idle(t); },
    async listening(t) { await go(t, inside(0, 'listening'), true); pose('listening'); await hold(t, 1e6); },
    async showing(t) { await go(t, inside(0, 'showing'), true); pose('showing'); await hold(t, 1e6); },
    async asking(t) { await go(t, inside(0, 'asking'), true); pose('asking'); await hold(t, 1e6); },
    async thinking(t) { for (const at of [.5, .62, .44, .56]) await act(t, 'thinking', 8.2, W * at); await PLAY.thinking(t); },
    async working(t) { if (calm.matches) return act(t, 'working', 1e6, W * .66); for (;;) { await act(t, 'working', 11, W * .66); const b = busy(); for (const i of b) await use(t, i, 5.2); if (!b.length) await act(t, 'working', 6, W * .5); } }, // back and forth between her panels and the computers doing the job
    async training(t) { if (calm.matches) return act(t, 'training', 1e6, W * .55); for (;;) { await act(t, 'training', 15, W * .55); const b = busy(); if (b.length) await use(t, b[step++ % b.length], 5.2); } },
    async success(t) { await go(t, inside(W * .5, 'success'), true); pose('success'); await hold(t, 7); await act(t, 'dancing', 7.5); await PLAY.idle(t); },
    async error(t) { await go(t, inside(W * .3, 'error'), true); pose('error'); await hold(t, 1e6); },
    async sleeping(t) { await go(t, inside(W * .72, 'idle')); pose('sleeping'); await hold(t, 1e6); },
  };
  async function sit(t, secs) { const i = live()[step % live().length]; await go(t, spot(i)); docked(i); pose('sitting'); await hold(t, secs); docked(null); }
  let fresh = null, arrivals = 0, playing = '', begun = false;
  function direct() {
    const s = looking && !['asking', 'working', 'training'].includes(now.state) ? looking : now.state, key = [s, arrivals, Math.round(W)].join(); if (!W || !begun || key === playing) return; playing = key; const t = ++turn; docked(null);
    document.documentElement.dataset.state = s; (PLAY[s] || PLAY.idle)(t).catch(e => { if (!(e instanceof Stop)) throw e; });
  }
  window.CapriWorld = {
    update(n) { const on = new Set(n.machines.filter(m => m.live).map(m => m.id)); if (known) for (const id of on) if (!known.has(id)) { fresh = id; arrivals++; } known = on; begun = true; n = { ...n, machines: shown(n.machines) }; const moved = n.machines.length !== now.machines.length; now = n;
      n.progress != null ? who.setAttribute('progress', n.progress) : who.removeAttribute('progress'); if (moved) playing = ''; arrange(); direct(); requestAnimationFrame(place); },
    look(s) { if (s !== looking) { looking = s; direct(); } },
    get where() { return { x, W, state: who.getAttribute('state') }; },
  };
  new ResizeObserver(size).observe(stage); size();
})();
