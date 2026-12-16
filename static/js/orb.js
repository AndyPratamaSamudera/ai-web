// The "AI core": a dark sphere lit from inside by electric blue, a tilted ring
// of particles orbiting it and embers drifting upward. Pure canvas, no deps.
// Static layers (halo, sphere, rim) are drawn once per resize; each frame only
// adds the turning lattice, the particles and the eyes. Phones draw ~30 fps.
// Pauses when off-screen or the tab is hidden; one still frame for reduced motion.
(function () {
  function makeOrb(host, opts) {
    opts = opts || {};
    const canvas = document.createElement('canvas');
    host.appendChild(canvas);
    const ctx = canvas.getContext('2d');
    const small = matchMedia('(max-width: 760px)').matches;
    const still = matchMedia('(prefers-reduced-motion: reduce)').matches;
    const N = Math.round((opts.points || 260) * (small ? .45 : 1));
    const E = Math.round((opts.embers || 48) * (small ? .5 : 1));
    const LAT = small ? 4 : 7;
    let w = 0, h = 0, dpr = 1, raf = 0, visible = true, frameNo = 0;
    const t0 = performance.now();
    const base = document.createElement('canvas');
    const bctx = base.getContext('2d');

    let seed = 7;
    const rnd = () => ((seed = (seed * 16807) % 2147483647) / 2147483647);
    const pts = Array.from({ length: N }, () => ({ a: rnd() * Math.PI * 2, r: 1.18 + rnd() * .55, y: (rnd() - .5) * .18, s: .25 + rnd() * .9, z: .7 + rnd() * 1.3 }));
    const embers = Array.from({ length: E }, () => ({ x: rnd(), y: rnd(), v: .02 + rnd() * .05, s: .6 + rnd() * 1.8, p: rnd() * 6 }));

    const geo = () => ({ cx: w * (opts.cx || .5), cy: h * (opts.cy || .5), R: Math.min(w, h) * (opts.r || .26) });

    function size() {
      const r = host.getBoundingClientRect();
      dpr = Math.min(window.devicePixelRatio || 1, small ? 1 : 1.5);
      w = Math.max(1, r.width); h = Math.max(1, r.height);
      for (const c of [canvas, base]) { c.width = Math.round(w * dpr); c.height = Math.round(h * dpr); }
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      bctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      drawBase();
    }

    function drawBase() {
      const { cx, cy, R } = geo();
      bctx.clearRect(0, 0, w, h);
      let g = bctx.createRadialGradient(cx, cy, R * .4, cx, cy, Math.min(R * 2.6, Math.min(w, h) / 2));
      g.addColorStop(0, 'rgba(79,95,224,.12)'); g.addColorStop(.45, 'rgba(79,95,224,.03)'); g.addColorStop(1, 'rgba(61,90,254,0)');
      bctx.fillStyle = g; bctx.fillRect(0, 0, w, h);
      g = bctx.createRadialGradient(cx - R * .35, cy - R * .4, R * .1, cx, cy, R);
      g.addColorStop(0, '#1a1d33'); g.addColorStop(.6, '#0a0c18'); g.addColorStop(1, '#05060c');
      bctx.fillStyle = g; bctx.beginPath(); bctx.arc(cx, cy, R, 0, Math.PI * 2); bctx.fill();
      g = bctx.createRadialGradient(cx + R * .25, cy + R * .55, R * .2, cx, cy, R * 1.02);
      g.addColorStop(0, 'rgba(61,90,254,0)'); g.addColorStop(.82, 'rgba(61,90,254,0)'); g.addColorStop(.97, 'rgba(120,132,230,.42)'); g.addColorStop(1, 'rgba(91,116,255,0)');
      bctx.fillStyle = g; bctx.beginPath(); bctx.arc(cx, cy, R * 1.02, 0, Math.PI * 2); bctx.fill();
      // latitude lines do not move: keep them in the base layer
      bctx.save(); bctx.beginPath(); bctx.arc(cx, cy, R * .985, 0, Math.PI * 2); bctx.clip();
      bctx.strokeStyle = 'rgba(91,116,255,.16)'; bctx.lineWidth = 1;
      for (let i = 1; i < 5; i++) { const yy = cy - R + (2 * R * i) / 5; const rr = Math.sqrt(R * R - (yy - cy) ** 2); bctx.beginPath(); bctx.ellipse(cx, yy, rr, rr * .18, 0, 0, Math.PI * 2); bctx.stroke(); }
      bctx.restore();
    }

    function frame(now) {
      const t = (now - t0) / 1000;
      const { cx, cy, R } = geo();
      ctx.clearRect(0, 0, w, h);

      const tilt = -.32, ct = Math.cos(tilt), st = Math.sin(tilt);
      const back = [], front = [];
      for (const p of pts) {
        const ang = p.a + t * .25 * p.s;
        const x = Math.cos(ang) * p.r * R, z = Math.sin(ang) * p.r * R, y = p.y * R;
        const q = { x: cx + x, y: cy + y * ct - z * st * .38, z: y * st + z * ct, s: p.z };
        (q.z < 0 ? back : front).push(q);
      }
      const dots = (list) => {
        for (const q of list) {
          const near = (q.z / (R * 1.7) + 1) / 2, d = q.s * (.6 + near * .8) * 1.6;
          ctx.fillStyle = `rgba(${150 + near * 70 | 0},${160 + near * 60 | 0},240,${.18 + near * .5})`;
          ctx.fillRect(q.x - d / 2, q.y - d / 2, d, d);
        }
      };
      dots(back);
      ctx.drawImage(base, 0, 0, w, h);

      // turning meridians
      ctx.save(); ctx.beginPath(); ctx.arc(cx, cy, R * .985, 0, Math.PI * 2); ctx.clip();
      ctx.strokeStyle = 'rgba(91,116,255,.16)'; ctx.lineWidth = 1;
      for (let i = 0; i < LAT; i++) {
        const k = ((i / LAT + t * .03) % 1) * Math.PI;
        ctx.beginPath(); ctx.ellipse(cx, cy, Math.abs(Math.cos(k)) * R + .01, R, 0, 0, Math.PI * 2); ctx.stroke();
      }
      ctx.restore();

      // eyes: two bright slits with a soft glow (no shadowBlur: it is slow)
      const pulse = .75 + Math.sin(t * 2.2) * .25;
      const eye = (x) => {
        const ex = x + R * .11, ey = cy - R * .025;
        const g = ctx.createRadialGradient(ex, ey, 0, ex, ey, R * .22);
        g.addColorStop(0, `rgba(120,132,230,${.18 * pulse})`); g.addColorStop(1, 'rgba(91,116,255,0)');
        ctx.fillStyle = g; ctx.fillRect(ex - R * .22, ey - R * .22, R * .44, R * .44);
        ctx.fillStyle = `rgba(200,206,240,${.75 * pulse})`;
        ctx.beginPath();
        if (ctx.roundRect) ctx.roundRect(x, cy - R * .06, R * .22, R * .07, R * .035); else ctx.rect(x, cy - R * .06, R * .22, R * .07);
        ctx.fill();
      };
      eye(cx - R * .34); eye(cx + R * .12);

      dots(front);
      for (const e of embers) {
        const y = ((e.y - t * e.v) % 1 + 1) % 1, x = e.x + Math.sin(t * .6 + e.p) * .015;
        ctx.fillStyle = `rgba(150,160,230,${.28 * Math.sin(y * Math.PI)})`;
        ctx.fillRect(x * w, y * h, e.s * 1.6, e.s * 1.6);
      }
    }

    function loop(now) {
      if (!small || (frameNo++ & 1) === 0) frame(now);
      raf = visible && !document.hidden ? requestAnimationFrame(loop) : 0;
    }
    function start() { if (!raf && !still) raf = requestAnimationFrame(loop); }
    size(); frame(t0 + 4000);
    if (!still) {
      new IntersectionObserver(es => { visible = es[0].isIntersecting; if (visible) start(); }).observe(host);
      document.addEventListener('visibilitychange', () => { if (!document.hidden) start(); });
      start();
    }
    let rt; addEventListener('resize', () => { clearTimeout(rt); rt = setTimeout(() => { size(); frame(performance.now()); }, 120); });
  }
  window.addEventListener('DOMContentLoaded', () => document.querySelectorAll('[data-orb]').forEach(el => makeOrb(el, JSON.parse(el.dataset.orb || '{}'))));
})();
