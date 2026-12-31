(() => {
  const $$ = (s, r = document) => [...r.querySelectorAll(s)], bn = document.documentElement.lang === 'bn';
  // copy a prepared text
  document.addEventListener('click', async e => {
    const b = e.target.closest('[data-copy]');
    if (b) {
      const f = document.getElementById(b.dataset.copy), old = b.textContent;
      try { await navigator.clipboard.writeText(f.value ?? f.textContent); } catch { f.select?.(); document.execCommand('copy'); }
      b.textContent = b.dataset.done; setTimeout(() => b.textContent = old, 1800);
    }
    // the doctor's own entries go into the prescription
    const p = e.target.closest('[data-med]');
    if (p) {
      let row = $$('#rx .rxrow:not(.rxhead)').find(r => !r.querySelector('[name=medicine]').value);
      if (!row) row = addRow();
      for (const k of ['medicine', 'dose', 'timing', 'days']) row.querySelector(`[name=${k}]`).value = p.dataset[k === 'medicine' ? 'med' : k] || '';
      row.querySelector('[name=dose]').focus();
    }
    const l = e.target.closest('[data-line]');
    if (l) { const t = document.querySelector(`textarea[name=${l.dataset.into}]`); t.value = (t.value.trimEnd() + '\n' + l.dataset.line).trimStart(); }
    if (e.target.closest('[data-addrow]')) addRow().querySelector('input').focus();
    const x = e.target.closest('[data-droprow]');
    if (x) { const r = x.closest('.rxrow'); if ($$('#rx .rxrow:not(.rxhead)').length > 1) r.remove(); else $$('input', r).forEach(i => i.value = ''); }
    if (e.target.closest('[data-full]')) document.documentElement.requestFullscreen?.();
  });
  const addRow = () => { const rows = $$('#rx .rxrow:not(.rxhead)'), r = rows[0].cloneNode(true); $$('input', r).forEach(i => i.value = ''); rows.at(-1).after(r); return r; };
  $$('[data-days]:not([data-med])').forEach(b => b.onclick = () => { const d = new Date(Date.now() + 6 * 36e5 + b.dataset.days * 864e5); document.querySelector('[name=follow_day]').value = d.toISOString().slice(0, 10); });
  // a refused booking keeps what was typed
  $$('form[data-keep]').forEach(f => {
    const key = 'keep' + location.pathname, bad = document.querySelector('.flash.bad');
    try {
      const old = JSON.parse(sessionStorage.getItem(key) || 'null');
      if (bad && old) for (const [k, v] of old) { const i = f.elements[k]; if (i && i.type !== 'hidden' && !(i instanceof RadioNodeList) && i.type !== 'checkbox') i.value = v; }
      sessionStorage.removeItem(key);
      f.addEventListener('submit', () => sessionStorage.setItem(key, JSON.stringify([...new FormData(f)])));
    } catch { /* storage is off */ }
  });
  // text that would be lost by leaving the page
  let dirty = false;
  $$('form[data-guard]').forEach(f => { f.addEventListener('input', () => dirty = true); f.addEventListener('submit', () => dirty = false); });
  addEventListener('beforeunload', e => { if (dirty) e.preventDefault(); });
  // waiting room screen
  const tv = document.getElementById('tv');
  if (!tv) return;
  let audio, on = false; const calls = () => $$('[data-mark]', tv).map(x => [x.dataset.mark, x.dataset.serial]);
  let known = new Set(calls().map(x => x[0]));
  const digits = 'শূন্য এক দুই তিন চার পাঁচ ছয় সাত আট নয় দশ এগারো বারো তেরো চৌদ্দ পনেরো ষোলো সতেরো আঠারো ঊনিশ বিশ একুশ বাইশ তেইশ চব্বিশ পঁচিশ ছাব্বিশ সাতাশ আটাশ ঊনত্রিশ ত্রিশ'.split(' ');
  const chime = () => [[659, 0], [523, .35]].forEach(([f, t]) => { const o = audio.createOscillator(), g = audio.createGain(), s = audio.currentTime + t; o.frequency.value = f; o.connect(g).connect(audio.destination); g.gain.setValueAtTime(.0001, s); g.gain.exponentialRampToValueAtTime(.4, s + .02); g.gain.exponentialRampToValueAtTime(.0001, s + .9); o.start(s); o.stop(s + 1); });
  const call = n => {
    if (!on) return;
    chime();
    const want = bn ? 'bn' : 'en', v = speechSynthesis.getVoices().find(x => x.lang.toLowerCase().startsWith(want));
    if (!v) return; // the device has no voice for this language, the chime has to do
    const u = new SpeechSynthesisUtterance(bn ? `সিরিয়াল নম্বর ${digits[n] || n}। ভেতরে আসুন।` : `Serial number ${n}. Please come in.`);
    u.voice = v; u.lang = v.lang; u.rate = .85; setTimeout(() => { speechSynthesis.speak(u); }, 1300);
  };
  document.getElementById('sound').onclick = e => { audio ||= new AudioContext(); on = !on; audio.resume(); e.currentTarget.classList.toggle('on', on); e.currentTarget.setAttribute('aria-pressed', on); if (on) chime(); };
  new MutationObserver(() => { const now = calls(); now.filter(x => !known.has(x[0])).forEach((x, i) => setTimeout(call, i * 5000, x[1])); now.forEach(x => known.add(x[0])); }).observe(tv, { childList: true, subtree: true });
  const c = document.getElementById('clock'), tick = () => {
    const [h, m] = new Date().toLocaleTimeString('en-GB', { hour: '2-digit', minute: '2-digit', timeZone: 'Asia/Dhaka' }).split(':').map(Number);
    const t = `${h % 12 || 12}:${String(m).padStart(2, '0')}`, part = h < 4 || h >= 20 ? 'রাত' : h < 6 ? 'ভোর' : h < 12 ? 'সকাল' : h < 15 ? 'দুপুর' : h < 18 ? 'বিকাল' : 'সন্ধ্যা';
    c.textContent = bn ? `${part} ${t.replace(/\d/g, d => '০১২৩৪৫৬৭৮৯'[d])}` : `${t} ${h < 12 ? 'am' : 'pm'}`;
  };
  tick(); setInterval(tick, 5000);
})();
