// PaperSeal dashboard: a single Alpine.js component talking to the Go API.

const API = '/api';

const DEMO_USERS = [
  { id: 'board1', name: 'Examination Board', role: 'board', msp: 'Org1MSP' },
  { id: 'custodian1', name: 'Exam Board Vault', role: 'custodian', msp: 'Org1MSP' },
  { id: 'custodian2', name: 'Testing Agency', role: 'custodian', msp: 'Org2MSP' },
  { id: 'custodian3', name: 'Independent Observer', role: 'custodian', msp: 'Org2MSP' },
  { id: 'courier1', name: 'Secure Courier', role: 'courier', msp: 'Org1MSP' },
  { id: 'centre1', name: 'Centre 1, Mumbai', role: 'centre', msp: 'Org1MSP' },
  { id: 'centre2', name: 'Centre 2, Pune', role: 'centre', msp: 'Org1MSP' },
  { id: 'centre3', name: 'Centre 3, Nagpur', role: 'centre', msp: 'Org1MSP' },
  { id: 'investigator1', name: 'Cyber Cell Investigator', role: 'investigator', msp: 'Org2MSP' },
].map(u => ({ ...u, org: orgOf(u.msp) }));

const ROLE_GROUPS = [
  { role: 'board', label: 'Examination board' },
  { role: 'custodian', label: 'Key custodians' },
  { role: 'courier', label: 'Courier' },
  { role: 'centre', label: 'Exam centres' },
  { role: 'investigator', label: 'Investigation' },
];

const ROLE_LABEL = { board: 'Board', custodian: 'Custodian', courier: 'Courier', centre: 'Centre', investigator: 'Investigator' };
const STATUS_LABEL = { CREATED: 'Not sealed', SEALED: 'Sealed', OPEN: 'Open' };

const OUTCOME_LABEL = {
  ACCEPTED: 'Accepted',
  REJECTED_TIMELOCK: 'Too early',
  REJECTED_DUPLICATE: 'Already released',
  REJECTED_BAD_SHARE: 'Wrong share',
  REJECTED_UNAUTHORIZED: 'Not allowed',
  REJECTED_CLOCK_SKEW: 'Clock mismatch',
  REJECTED_STATE: 'Not sealed',
};

const OUTCOME_TEXT = {
  ACCEPTED: 'The smart contract accepted your share.',
  REJECTED_TIMELOCK: 'The exam has not started, so the smart contract refused the share. This attempt is now on the ledger for good.',
  REJECTED_DUPLICATE: 'You have already released your share for this exam.',
  REJECTED_BAD_SHARE: 'The share does not match the commitment recorded at sealing.',
  REJECTED_UNAUTHORIZED: 'Your identity is not the custodian of this share.',
  REJECTED_CLOCK_SKEW: 'The transaction time is too far from the peer clock. Check the system time and try again.',
  REJECTED_STATE: 'The paper has not been sealed yet.',
};

const AUDIT_LABEL = {
  EXAM_CREATED: 'Exam created',
  EXAM_SEALED: 'Paper sealed',
  EXAM_OPENED: 'Exam opened',
  RELEASE_ATTEMPT: 'Share release attempted',
  HANDOVER: 'Packet handed over',
  PAPER_ACCESS: 'Paper opened at centre',
  LEAK_TRACE: 'Leak traced',
};

const METHOD_LABEL = {
  EXACT: 'Exact match on the ledger',
  BEST_MATCH: 'Best match from a partial copy',
  INCONCLUSIVE: 'Inconclusive',
};

function pad(n) { return String(n).padStart(2, '0'); }
function orgOf(msp) { return msp ? msp.replace(/MSP$/, '') : ''; }

function app() {
  return {
    demoUsers: DEMO_USERS,
    roleGroups: ROLE_GROUPS,
    token: localStorage.getItem('ps_token') || '',
    me: null,
    health: null,
    clockSkewMs: 0, // ledgerTime - local time
    ledgerNow: new Date(),
    users: [],
    exams: [],
    selectedId: null,
    detail: null,
    view: 'empty',
    tab: 'overview',
    busy: '',
    toasts: [],
    form: { examId: '', title: '', start: '', k: 2, custodians: [], centres: [] },
    paperText: '',
    myShare: null,
    lastResult: null,
    paperView: null,
    custody: {},
    hand: {},
    attempts: [],
    audit: { events: [], history: [] },
    leakText: '',
    trace: null,
    releasePassword: '',

    async init() {
      await this.refreshHealth();
      setInterval(() => { this.ledgerNow = new Date(Date.now() + this.clockSkewMs); }, 1000);
      setInterval(() => this.refreshHealth(), 15000);
      if (this.token) {
        try { this.me = await this.api('GET', '/me'); await this.afterLogin(); }
        catch { this.logout(); }
      }
    },

    // ---------- HTTP ----------
    async api(method, path, body) {
      const res = await fetch(API + path, {
        method,
        headers: { 'Content-Type': 'application/json', ...(this.token ? { Authorization: 'Bearer ' + this.token } : {}) },
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await res.text();
      let data = null;
      try { data = text ? JSON.parse(text) : null; } catch { data = null; }
      if (!res.ok) {
        const err = new Error(data?.error?.message || data?.outcome || `${res.status} ${res.statusText}`);
        err.status = res.status; err.data = data;
        throw err;
      }
      return data;
    },

    toast(msg, kind = 'info') {
      const id = Math.random();
      this.toasts.push({ id, msg, kind });
      setTimeout(() => { this.toasts = this.toasts.filter(t => t.id !== id); }, 5000);
    },

    async run(key, fn) {
      this.busy = key;
      try { return await fn(); }
      catch (e) { this.toast(e.message, 'error'); }
      finally { this.busy = ''; }
    },

    async refreshHealth() {
      try {
        this.health = await this.api('GET', '/health');
        this.clockSkewMs = new Date(this.health.ledgerTime) - Date.now();
        this.ledgerNow = new Date(Date.now() + this.clockSkewMs);
      } catch { /* backend offline */ }
    },

    // ---------- Auth ----------
    async login(id) {
      await this.run('login-' + id, async () => {
        const r = await this.api('POST', '/auth/login', { username: id, password: 'paperseal' });
        this.token = r.token; localStorage.setItem('ps_token', r.token);
        this.me = r.user;
        await this.afterLogin();
      });
    },

    async afterLogin() {
      if (this.me.role === 'board') this.users = await this.api('GET', '/users');
      else this.users = DEMO_USERS.map(u => ({ id: u.id, displayName: u.name, role: u.role, msp: u.msp }));
      await this.loadExams();
      if (this.exams.length) await this.selectExam(this.exams[this.exams.length - 1].examId);
    },

    logout() {
      Object.assign(this, { view: 'empty', detail: null, exams: [], selectedId: null, trace: null, paperView: null, lastResult: null, custody: {}, attempts: [], audit: { events: [], history: [] },
        hand: {}, leakText: '', paperText: '', myShare: null, releasePassword: '', tab: 'overview', busy: '' });
      this.token = ''; this.me = null; localStorage.removeItem('ps_token');
    },

    usersByRole(role) { return this.users.filter(u => u.role === role); },

    // ---------- Exams ----------
    async loadExams() { this.exams = await this.api('GET', '/exams'); },

    async selectExam(id) {
      this.selectedId = id;
      this.view = 'exam';
      this.paperView = null; this.trace = null; this.lastResult = null;
      if (!this.tabsFor().some(t => t.id === this.tab)) this.tab = 'overview';
      await this.refreshExam();
    },

    async refreshExam() {
      if (!this.selectedId) return;
      const id = this.selectedId, me = this.me;
      // Drop responses that arrive after the user switched exam or account.
      const stale = () => id !== this.selectedId || me !== this.me || !this.me;
      await this.run('', async () => {
        const detail = await this.api('GET', '/exams/' + id);
        if (stale()) return;
        const role = me.role;
        let myShare = null, attempts = [], audit = { events: [], history: [] }, custody = {};
        if (role === 'custodian' && detail.exam.status !== 'CREATED') {
          myShare = await this.api('GET', `/exams/${id}/my-share`).catch(() => null);
        }
        if (role === 'board' || role === 'investigator') {
          attempts = await this.api('GET', `/exams/${id}/attempts`).catch(() => []);
          audit = await this.api('GET', `/exams/${id}/audit`).catch(() => ({ events: [], history: [] }));
        }
        if (detail.exam.status !== 'CREATED' && ['board', 'courier', 'centre', 'investigator'].includes(role)) {
          const centres = role === 'centre' ? [me.id] : detail.exam.centres;
          for (const c of centres) {
            custody[c] = await this.api('GET', `/exams/${id}/custody/${c}`).catch(() => null);
          }
        }
        if (stale()) return;
        for (const c of Object.keys(custody)) {
          if (!this.hand[c]) this.hand[c] = { to: '', location: '', sealNo: '', note: '' };
        }
        Object.assign(this, { detail, myShare, attempts, audit, custody });
        const i = this.exams.findIndex(e => e.examId === id);
        if (i >= 0) this.exams[i] = detail.exam;
      });
    },

    tabsFor() {
      const r = this.me?.role;
      const t = [{ id: 'overview', label: 'Overview' }];
      if (r === 'centre') t.push({ id: 'paper', label: 'Paper' });
      if (r !== 'custodian') t.push({ id: 'custody', label: 'Custody' });
      if (r === 'board' || r === 'investigator') t.push({ id: 'attempts', label: 'Release attempts' });
      if (r === 'investigator') t.push({ id: 'leak', label: 'Trace a leak' });
      if (r === 'board' || r === 'investigator') t.push({ id: 'audit', label: 'Audit trail' });
      return t;
    },

    setTab(id) { this.tab = id; },

    // Arrow keys move between tabs (ARIA tabs pattern, automatic activation).
    moveTab(step, absolute = false) {
      const tabs = this.tabsFor();
      const i = tabs.findIndex(t => t.id === this.tab);
      const next = absolute ? tabs[step < 0 ? tabs.length - 1 : 0] : tabs[(i + step + tabs.length) % tabs.length];
      this.tab = next.id;
      this.$nextTick(() => document.getElementById('tab-' + next.id)?.focus());
    },

    // One bubble per key share. Names are shown only where this role can see
    // who released (board/investigator via the attempt log, a custodian for
    // their own share); otherwise the bubbles show the count alone.
    shareSlots() {
      const e = this.detail?.exam;
      if (!e) return [];
      const role = this.me?.role;
      let known = null;
      if (role === 'board' || role === 'investigator') {
        known = new Set(this.attempts.filter(a => a.outcome === 'ACCEPTED').map(a => a.custodianId));
      }
      const slots = e.custodians.map((c, i) => {
        let filled = i < e.releasedCount;
        let label = `Share ${i + 1}`;
        if (known) { filled = known.has(c); label = this.userName(c); }
        else if (role === 'custodian' && c === this.me.id) { filled = !!this.myShare?.released; label = 'You'; }
        else if (role === 'custodian') {
          // Fill the other bubbles with the remaining released count, own share excluded.
          const others = Math.max(0, e.releasedCount - (this.myShare?.released ? 1 : 0));
          const idx = e.custodians.filter(x => x !== this.me.id).indexOf(c);
          filled = idx < others;
        }
        return { key: c, label, filled };
      });
      // Released shares first, so the gate sits after the k-th filled bubble.
      if (known) slots.sort((a, b) => b.filled - a.filled);
      // A dashed gate after the k-th bubble marks where the paper opens.
      if (e.k < e.n) slots.splice(e.k, 0, { key: 'gate', gate: true, label: 'opens here' });
      return slots;
    },

    openCreate() {
      const start = new Date(this.ledgerNow.getTime() + 60 * 60 * 1000);
      const local = `${start.getFullYear()}-${pad(start.getMonth() + 1)}-${pad(start.getDate())}T${pad(start.getHours())}:${pad(start.getMinutes())}`;
      this.form = {
        examId: 'EXAM-' + Date.now().toString(36).toUpperCase(),
        title: 'Physics Paper I',
        start: local, k: 2,
        custodians: this.usersByRole('custodian').map(u => u.id),
        centres: this.usersByRole('centre').map(u => u.id),
      };
      this.selectedId = null; this.view = 'create';
    },

    async createExam() {
      await this.run('create', async () => {
        const f = this.form;
        const e = await this.api('POST', '/exams', {
          examId: f.examId, title: f.title, startTime: new Date(f.start).toISOString().replace(/\.\d{3}Z$/, 'Z'),
          k: f.k, custodians: f.custodians, centres: f.centres,
        });
        this.toast(`Exam ${e.examId} created on the ledger`, 'success');
        this.tab = 'overview';
        await this.loadExams();
        await this.selectExam(e.examId);
      });
    },

    async loadSample() {
      await this.run('', async () => {
        const r = await fetch('/sample/paper.json');
        if (!r.ok) throw new Error('The sample paper could not be loaded');
        this.paperText = JSON.stringify(await r.json(), null, 2);
      });
    },

    loadFile(ev, field) {
      const f = ev.target.files[0];
      if (!f) return;
      f.text().then(t => { this[field] = t; });
      ev.target.value = '';
    },

    async uploadPaper() {
      await this.run('upload', async () => {
        let paper;
        try { paper = JSON.parse(this.paperText); } catch { throw new Error('The paper is not valid JSON'); }
        const r = await this.api('POST', `/exams/${this.selectedId}/paper`, paper);
        this.lastResult = { ok: true, title: 'Paper sealed', body: `Encrypted, key split ${r.exam.k}-of-${r.exam.n}, and ${r.variants.length} centre copies committed in transaction ${this.short(r.txId)}.` };
        this.paperText = '';
        await this.refreshExam();
      });
    },

    // ---------- Custodian ----------
    openRelease() {
      this.$refs.relpw.value = '';
      document.getElementById('release-dialog').showModal();
    },

    async onReleaseClose(ev) {
      const dlg = ev.target;
      const choice = dlg.returnValue;
      dlg.returnValue = '';
      const password = this.releasePassword;
      this.releasePassword = ''; this.$refs.relpw.value = '';
      if (choice !== 'release') return;
      this.busy = 'release';
      try {
        const r = await this.api('POST', `/exams/${this.selectedId}/release`, { password });
        this.lastResult = {
          ok: true,
          title: r.status === 'OPEN' && r.releasedCount === r.k ? 'Share released. The exam is now open' : 'Share released',
          body: `${OUTCOME_TEXT[r.outcome] || ''} ${r.releasedCount} of ${r.k} needed shares are in.`,
        };
      } catch (e) {
        const o = e.data?.outcome;
        this.lastResult = { ok: false, title: o ? `Refused: ${this.outcomeLabel(o).toLowerCase()}` : 'Release failed', body: (o && OUTCOME_TEXT[o]) || e.message };
      } finally { this.busy = ''; }
      await this.refreshExam();
    },

    // ---------- Centre ----------
    async openPaper() {
      await this.run('paper', async () => {
        try {
          this.paperView = await this.api('GET', `/exams/${this.selectedId}/variant`);
          this.tab = 'paper';
        } catch (e) {
          this.lastResult = { ok: false, title: e.status === 423 ? 'The paper is still locked' : 'The paper could not be opened', body: e.message };
        }
      });
    },

    // ---------- Custody ----------
    custodyCentres() {
      if (!this.detail) return [];
      return this.me?.role === 'centre' ? [this.me.id] : this.detail.exam.centres;
    },

    handoverTargets(centre) {
      const out = [];
      for (const u of DEMO_USERS) {
        if (u.id === this.me?.id) continue;
        if (u.role === 'courier' || u.role === 'board') out.push({ id: u.id, label: u.name });
      }
      out.push({ id: centre, label: `${this.userName(centre)} (destination)` });
      return out;
    },

    async handover(centre) {
      await this.run('hand-' + centre, async () => {
        const h = this.hand[centre];
        const ev = await this.api('POST', `/exams/${this.selectedId}/custody/${centre}/handover`, h);
        this.toast(`Handover to ${this.userName(ev.to)} signed on the ledger${ev.sealMismatch ? '. The seal number does not match' : ''}`, ev.sealMismatch ? 'error' : 'success');
        this.hand[centre] = { to: '', location: '', sealNo: '', note: '' };
        await this.refreshExam();
      });
    },

    // ---------- Investigator ----------
    trimLeak(n) {
      try {
        const p = JSON.parse(this.leakText);
        const qs = p.questions.slice().sort(() => Math.random() - 0.5).slice(0, n)
          .sort((a, b) => (a.number || 0) - (b.number || 0));
        p.questions = qs;
        this.leakText = JSON.stringify(p, null, 2);
      } catch { this.toast('The leaked copy is not valid JSON', 'error'); }
    },

    async traceLeak() {
      await this.run('trace', async () => {
        let leaked;
        try { leaked = JSON.parse(this.leakText); } catch { throw new Error('The leaked copy is not valid JSON'); }
        const body = Array.isArray(leaked) ? { observed: leaked } : { leakedVariant: leaked };
        this.trace = await this.api('POST', `/exams/${this.selectedId}/leak-trace`, body);
        await this.refreshExam();
      });
    },

    // ---------- Dev clock ----------
    async advanceClock(sec) {
      await this.run('', async () => {
        await this.api('POST', '/dev/clock', { advanceSeconds: sec });
        await this.refreshHealth();
        this.toast(`Ledger clock moved forward ${sec >= 3600 ? sec / 3600 + ' hour' : sec / 60 + ' minutes'}`, 'info');
        await this.refreshExam();
      });
    },

    // ---------- Labels ----------
    roleLabel(r) { return ROLE_LABEL[r] || r; },
    statusLabel(s) { return STATUS_LABEL[s] || s || ''; },
    outcomeLabel(o) { return OUTCOME_LABEL[o] || o; },
    auditLabel(t) { return AUDIT_LABEL[t] || t; },
    methodLabel(m) { return METHOD_LABEL[m] || m; },
    orgOf(msp) { return orgOf(msp); },
    userName(id) {
      if (!id) return '';
      const demo = DEMO_USERS.find(x => x.id === id);
      if (demo) return demo.name;
      return this.users.find(x => x.id === id)?.displayName || id;
    },

    // ---------- Time ----------
    fmtTime(t) {
      if (!t) return '';
      return new Date(t).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });
    },

    fmtClock(d) {
      return d.toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });
    },

    countdown(start) {
      const ms = new Date(start) - this.ledgerNow;
      if (ms <= 0) return { past: true, digits: '00:00:00' };
      const s = Math.floor(ms / 1000);
      const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
      return { past: false, digits: `${d ? d + 'd ' : ''}${pad(h)}:${pad(m)}:${pad(sec)}` };
    },

    short(h) { return h ? h.slice(0, 10) + '…' : ''; },
    safeParse(v) { try { return JSON.parse(v); } catch { return {}; } },

    downloadJSON(obj, name) {
      const a = document.createElement('a');
      a.href = URL.createObjectURL(new Blob([JSON.stringify(obj, null, 2)], { type: 'application/json' }));
      a.download = name; a.click();
      URL.revokeObjectURL(a.href);
    },
  };
}
