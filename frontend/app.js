// PaperSeal dashboard: a single Alpine.js component talking to the Go API.

const API = '/api';

const DEMO_USERS = [
  { id: 'board1', name: 'Examination Board', role: 'board', msp: 'Org1MSP' },
  { id: 'custodian1', name: 'Custodian: Exam Board Vault', role: 'custodian', msp: 'Org1MSP' },
  { id: 'custodian2', name: 'Custodian: Testing Agency', role: 'custodian', msp: 'Org2MSP' },
  { id: 'custodian3', name: 'Custodian: Independent Observer', role: 'custodian', msp: 'Org2MSP' },
  { id: 'courier1', name: 'Secure Courier', role: 'courier', msp: 'Org1MSP' },
  { id: 'centre1', name: 'Centre 1, Mumbai', role: 'centre', msp: 'Org1MSP' },
  { id: 'centre2', name: 'Centre 2, Pune', role: 'centre', msp: 'Org1MSP' },
  { id: 'centre3', name: 'Centre 3, Nagpur', role: 'centre', msp: 'Org1MSP' },
  { id: 'investigator1', name: 'Cyber Cell Investigator', role: 'investigator', msp: 'Org2MSP' },
];

const OUTCOME_TEXT = {
  ACCEPTED: 'Share accepted by the chaincode.',
  REJECTED_TIMELOCK: 'Rejected: the exam has not started yet. This attempt is now permanently on the ledger.',
  REJECTED_DUPLICATE: 'Rejected: you have already released your share.',
  REJECTED_BAD_SHARE: 'Rejected: the share does not match its on-chain commitment.',
  REJECTED_UNAUTHORIZED: 'Rejected: you are not this custodian.',
  REJECTED_CLOCK_SKEW: 'Rejected: transaction timestamp too far from the peer clock.',
  REJECTED_STATE: 'Rejected: the exam is not sealed.',
};

function pad(n) { return String(n).padStart(2, '0'); }

function app() {
  return {
    demoUsers: DEMO_USERS,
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
      const data = text ? JSON.parse(text) : null;
      if (!res.ok) {
        const err = new Error(data?.error?.message || data?.outcome || res.statusText);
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
      Object.assign(this, { view: 'empty', detail: null, exams: [], selectedId: null, trace: null, paperView: null, lastResult: null, custody: {} });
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
      await this.run('', async () => {
        this.detail = await this.api('GET', '/exams/' + this.selectedId);
        const role = this.me.role, id = this.selectedId;
        this.myShare = null;
        if (role === 'custodian' && this.detail.exam.status !== 'CREATED') {
          this.myShare = await this.api('GET', `/exams/${id}/my-share`).catch(() => null);
        }
        if (role === 'board' || role === 'investigator') {
          this.attempts = await this.api('GET', `/exams/${id}/attempts`);
          this.audit = await this.api('GET', `/exams/${id}/audit`);
        }
        if (this.detail.exam.status !== 'CREATED' && ['board', 'courier', 'centre', 'investigator'].includes(role)) {
          const custody = {};
          for (const c of this.custodyCentres()) {
            custody[c] = await this.api('GET', `/exams/${id}/custody/${c}`).catch(() => null);
            if (!this.hand[c]) this.hand[c] = { to: '', location: '', sealNo: '', note: '' };
          }
          this.custody = custody;
        }
        const i = this.exams.findIndex(e => e.examId === id);
        if (i >= 0) this.exams[i] = this.detail.exam;
      });
    },

    tabsFor() {
      const r = this.me?.role;
      const t = [{ id: 'overview', label: 'Overview' }];
      if (r === 'centre') t.push({ id: 'paper', label: 'Paper' });
      if (r !== 'custodian') t.push({ id: 'custody', label: 'Chain of custody' });
      if (r === 'board' || r === 'investigator') t.push({ id: 'attempts', label: 'Release attempts' });
      if (r === 'investigator') t.push({ id: 'leak', label: 'Leak trace' });
      if (r === 'board' || r === 'investigator') t.push({ id: 'audit', label: 'Audit trail' });
      return t;
    },

    setTab(id) { this.tab = id; },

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
        await this.loadExams();
        await this.selectExam(e.examId);
      });
    },

    async loadSample() {
      const r = await fetch('/sample/paper.json');
      this.paperText = JSON.stringify(await r.json(), null, 2);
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
        try { paper = JSON.parse(this.paperText); } catch { throw new Error('Paper is not valid JSON'); }
        const r = await this.api('POST', `/exams/${this.selectedId}/paper`, paper);
        this.lastResult = { ok: true, title: 'Paper sealed', body: `Encrypted, key split ${r.exam.k}-of-${r.exam.n}, ${r.variants.length} centre variants committed in tx ${this.short(r.txId)}.` };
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
      if (choice !== 'release') return;
      const password = this.releasePassword; this.releasePassword = '';
      this.busy = 'release';
      try {
        const r = await this.api('POST', `/exams/${this.selectedId}/release`, { password });
        this.lastResult = { ok: true, title: r.status === 'OPEN' ? 'Threshold reached: exam is OPEN' : 'Share released', body: `${OUTCOME_TEXT[r.outcome]} ${r.releasedCount}/${r.k} shares released.` };
      } catch (e) {
        const o = e.data?.outcome;
        this.lastResult = { ok: false, title: o || 'Release failed', body: o ? OUTCOME_TEXT[o] : e.message };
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
          this.lastResult = { ok: false, title: e.status === 423 ? 'Paper still sealed' : 'Cannot open paper', body: e.message };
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
        if (u.role === 'courier' || u.role === 'board') out.push({ id: u.id, label: `${u.name} (${u.id})` });
      }
      out.push({ id: centre, label: `Destination: ${centre}` });
      return out;
    },

    async handover(centre) {
      await this.run('hand-' + centre, async () => {
        const h = this.hand[centre];
        const ev = await this.api('POST', `/exams/${this.selectedId}/custody/${centre}/handover`, h);
        this.toast(`Handover #${ev.seq} ${ev.from} → ${ev.to} signed on ledger${ev.sealMismatch ? ' (SEAL MISMATCH flagged)' : ''}`, ev.sealMismatch ? 'error' : 'success');
        this.hand[centre] = { to: '', location: '', sealNo: '', note: '' };
        await this.refreshExam();
      });
    },

    // ---------- Investigator ----------
    trimLeak(n) {
      try {
        const p = JSON.parse(this.leakText);
        const qs = p.questions.slice(0, p.questions.length).sort(() => Math.random() - 0.5).slice(0, n)
          .sort((a, b) => (a.number || 0) - (b.number || 0));
        p.questions = qs;
        this.leakText = JSON.stringify(p, null, 2);
      } catch { this.toast('Leaked text is not valid JSON', 'error'); }
    },

    async traceLeak() {
      await this.run('trace', async () => {
        let leaked;
        try { leaked = JSON.parse(this.leakText); } catch { throw new Error('Leaked copy is not valid JSON'); }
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
        this.toast(`Ledger clock advanced by ${sec / 60} min`, 'info');
        await this.refreshExam();
      });
    },

    // ---------- Helpers ----------
    fmtTime(t) {
      if (!t) return '';
      const d = new Date(t);
      return d.toLocaleString(undefined, { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit' });
    },

    countdown(start) {
      const ms = new Date(start) - this.ledgerNow;
      if (ms <= 0) return { past: true, label: 'Unlocked: start time reached' };
      const s = Math.floor(ms / 1000);
      const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60;
      return { past: false, label: `Locked for ${h}h ${pad(m)}m ${pad(sec)}s` };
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
