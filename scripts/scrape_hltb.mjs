#!/usr/bin/env node
// Targeted HowLongToBeat scraper for the Nisaba library.
//
// HLTB is behind a Fastly JavaScript challenge, so direct HTTP scraping gets a
// challenge page (and headless Chrome gets a CAPTCHA). This script drives a
// normal Chrome window over the DevTools protocol, lets the challenge pass, and
// calls HLTB's own search endpoint from the page. Only library titles are
// queried; times are stored as current snapshots with poll counts.
//
// Personal use only. Use --existing to skip titles already in a previous
// snapshot; use --refresh to re-query them.

import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const HEADER = [
  'id', 'name', 'platform', 'developer', 'release_year',
  'main_story_polled', 'main_story',
  'main_plus_sides_polled', 'main_plus_sides',
  'completionist_polled', 'completionist',
  'source_url', 'crawled_at',
];

const SLEEP = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function usage() {
  console.log(`Usage: node scripts/scrape_hltb.mjs --library nisaba-library.json [options]

Input is Nisaba's library JSON export (/library/export?format=json).
Output is a CSV accepted by the Basket page's HLTB import.

Options:
  --library PATH        Nisaba library JSON export (required unless --server)
  --existing PATH       previous HLTB CSV snapshot; titles already present are skipped
  --output PATH         CSV to write (default: hltb_scraped.csv)
  --report PATH         skipped/unmatched report JSON (default: <output>.skipped.json)
  --refresh             re-query titles already present in --existing
  --delay SECONDS       pause between HLTB searches (default: 1.0)
  --limit N             only query the first N titles (for a quick test)
  --chrome PATH         Chrome/Chromium executable
  --help                show this help

Round-trip mode:
  --server URL          Nisaba base URL (e.g. https://nisaba.damnaliens.us).
                        Downloads the library and current matched HLTB CSV, then
                        uploads the scraped CSV back to /basket/import-hltb.
  --username NAME       Nisaba login username (default: bobby)
  --password PASS       Nisaba password (or env NISABA_PASSWORD)
  --session COOKIE      existing nisaba_session cookie value (or env NISABA_SESSION);
                        skips login when set

A visible Chrome window is opened because HLTB blocks headless browsers. If HLTB
shows a CAPTCHA, solve it in that window; the script continues automatically.`);
}

function parseArgs(argv) {
  const opts = {
    library: '',
    existing: '',
    output: 'hltb_scraped.csv',
    report: '',
    refresh: false,
    delay: 1.0,
    limit: 0,
    chrome: '',
    userLibrary: false,
    userExisting: false,
    server: '',
    username: 'bobby',
    password: '',
    session: '',
  };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    const next = () => {
      if (i + 1 >= argv.length) throw new Error(`missing value for ${arg}`);
      return argv[++i];
    };
    switch (arg) {
      case '--library': opts.library = next(); break;
      case '--existing': opts.existing = next(); break;
      case '--output': opts.output = next(); break;
      case '--report': opts.report = next(); break;
      case '--refresh': opts.refresh = true; break;
      case '--delay': opts.delay = Number(next()); break;
      case '--limit': opts.limit = parseInt(next(), 10) || 0; break;
      case '--chrome': opts.chrome = next(); break;
      case '--server': opts.server = next(); break;
      case '--username': opts.username = next(); break;
      case '--password': opts.password = next(); break;
      case '--session': opts.session = next(); break;
      case '--help':
      case '-h': usage(); process.exit(0); break;
      default: throw new Error(`unknown argument: ${arg}`);
    }
  }
  if (opts.server) {
    opts.server = opts.server.trim().replace(/\/+$/, '');
    if (!/^https?:\/\/[^/]+/i.test(opts.server)) throw new Error('--server must be an http(s) URL');
    opts.userLibrary = !!opts.library;
    opts.userExisting = !!opts.existing;
    if (!opts.library) opts.library = 'nisaba-library.json';
    if (!opts.existing) opts.existing = 'nisaba-hltb.csv';
  } else if (!opts.library) {
    throw new Error('--library is required unless --server is set');
  }
  if (!Number.isFinite(opts.delay) || opts.delay < 0) throw new Error('--delay must be >= 0');
  if (!opts.report) opts.report = opts.output + '.skipped.json';
  return opts;
}

class NisabaClient {
  constructor(server, cookie = '') {
    this.server = server;
    this.cookie = cookie;
  }

  async login(username, password) {
    const res = await fetch(this.server + '/auth/login', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/x-www-form-urlencoded',
        'HX-Request': 'true',
      },
      body: new URLSearchParams({ username, password }),
      redirect: 'manual',
    });
    if (res.status !== 200) {
      throw new Error(`Nisaba login failed (HTTP ${res.status})`);
    }
    const cookies = typeof res.headers.getSetCookie === 'function'
      ? res.headers.getSetCookie()
      : [res.headers.get('set-cookie') || ''];
    for (const c of cookies) {
      const first = String(c).split(';')[0];
      if (first.startsWith('nisaba_session=')) {
        this.cookie = first.slice('nisaba_session='.length);
        return;
      }
    }
    throw new Error('Nisaba login did not return a session cookie');
  }

  headers() {
    if (!this.cookie) throw new Error('not logged in to Nisaba');
    return { Cookie: `nisaba_session=${this.cookie}` };
  }

  async download(pathname, dest) {
    const res = await fetch(this.server + pathname, {
      headers: this.headers(),
      redirect: 'manual',
    });
    if (res.status !== 200) {
      throw new Error(`Nisaba GET ${pathname} failed (HTTP ${res.status}); check login/session`);
    }
    const buf = Buffer.from(await res.arrayBuffer());
    const tmp = dest + '.tmp';
    fs.writeFileSync(tmp, buf);
    fs.renameSync(tmp, dest);
    return buf;
  }

  async uploadCSV(file) {
    const form = new FormData();
    form.append('file', new Blob([fs.readFileSync(file)], { type: 'text/csv' }), path.basename(file));
    const res = await fetch(this.server + '/basket/import-hltb', {
      method: 'POST',
      headers: this.headers(),
      body: form,
      redirect: 'manual',
    });
    if (res.status !== 303 && res.status !== 200 && res.status !== 302) {
      throw new Error(`Nisaba upload failed (HTTP ${res.status})`);
    }
    const loc = res.headers.get('location');
    if (!loc) return '';
    const u = new URL(loc, this.server);
    return u.searchParams.get('notice') || u.searchParams.get('error') || '';
  }
}

function normalizeTitle(value) {
  let s = String(value || '').toLowerCase().trim();
  s = s.replace(/&/g, ' and ');
  s = s.normalize('NFKD').replace(/[\u0300-\u036f]/g, '');
  s = s.replace(/[^a-z0-9]+/g, ' ').trim();
  return s;
}

function stripArticle(k) {
  return k.replace(/^(the|a|an) /, '');
}

function parseCSV(text) {
  const rows = [];
  let row = [];
  let field = '';
  let inQuotes = false;
  if (text.charCodeAt(0) === 0xfeff) text = text.slice(1);
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inQuotes) {
      if (ch === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        field += ch;
      }
      continue;
    }
    if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      row.push(field);
      field = '';
    } else if (ch === '\n') {
      row.push(field);
      rows.push(row);
      row = [];
      field = '';
    } else if (ch !== '\r') {
      field += ch;
    }
  }
  if (field.length > 0 || row.length > 0) {
    row.push(field);
    rows.push(row);
  }
  return rows;
}

function csvEscape(value) {
  const s = value === undefined || value === null ? '' : String(value);
  if (/[",\r\n]/.test(s)) return '"' + s.replace(/"/g, '""') + '"';
  return s;
}

function writeCSV(file, rowObjects) {
  const lines = [HEADER.join(',')];
  for (const row of rowObjects) {
    lines.push(HEADER.map((h) => csvEscape(row[h])).join(','));
  }
  const tmp = file + '.tmp';
  fs.writeFileSync(tmp, lines.join('\n') + '\n', 'utf8');
  fs.renameSync(tmp, file);
}

function loadExisting(file) {
  if (!file || !fs.existsSync(file)) return [];
  const parsed = parseCSV(fs.readFileSync(file, 'utf8'));
  if (parsed.length === 0) return [];
  const headers = parsed[0].map((h) => h.trim().toLowerCase());
  const out = [];
  for (let i = 1; i < parsed.length; i++) {
    if (parsed[i].length === 1 && parsed[i][0] === '') continue;
    const obj = {};
    for (let c = 0; c < HEADER.length; c++) {
      const idx = headers.indexOf(HEADER[c]);
      obj[HEADER[c]] = idx >= 0 ? (parsed[i][idx] ?? '') : '';
    }
    if (obj.id && obj.name) out.push(obj);
  }
  return out;
}

function rowKey(row) {
  const yr = String(row.release_year || '').trim();
  return normalizeTitle(row.name) + '|' + yr;
}

function existingTitleYears(rows) {
  const map = new Map();
  for (const row of rows) {
    const t = normalizeTitle(row.name);
    if (!t) continue;
    const yr = String(row.release_year || '').trim();
    if (!map.has(t)) map.set(t, new Set());
    map.get(t).add(yr);
  }
  return map;
}

function hasExisting(rowsByTitle, game) {
  const t = normalizeTitle(game.title);
  const years = rowsByTitle.get(t);
  if (!years) return false;
  const yr = String(game.year || '').trim();
  if (!yr || years.has('') || years.has(yr)) return true;
  return false;
}

function numberOrBlank(value) {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

function hoursFromSeconds(value) {
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return '';
  const h = n / 3600;
  return h.toFixed(2).replace(/\.?0+$/, '');
}

function pollFromNumber(value) {
  const n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return '';
  return String(Math.round(n));
}

function libraryPlatforms(game) {
  if (Array.isArray(game.platforms)) return game.platforms.map((p) => String(p).toLowerCase());
  if (typeof game.platforms === 'string') return [game.platforms.toLowerCase()];
  return [];
}

function platformCompatible(game, profilePlatform) {
  const pp = String(profilePlatform || '').trim();
  if (!pp) return true;
  const lib = libraryPlatforms(game);
  if (lib.length === 0) return true;
  const wantsDesktop = lib.some((p) => p.includes('windows') || p.includes('linux') || p.includes('mac') || p.includes('steam'));
  if (!wantsDesktop) return true;
  return /\b(pc|windows|linux|mac|macos)\b/i.test(pp);
}

function scoreCandidate(game, item) {
  const norm = normalizeTitle(game.title);
  const itemNorm = normalizeTitle(item.game_name);
  const itemAlias = normalizeTitle(item.game_alias);
  let titleTier = null;
  if (itemNorm === norm) {
    titleTier = 0;
  } else if (itemAlias && itemAlias === norm) {
    titleTier = 1;
  } else if (stripArticle(itemNorm) === stripArticle(norm)) {
    titleTier = 2;
  } else {
    return null;
  }

  const gameYear = parseInt(String(game.year || ''), 10) || 0;
  const itemYear = parseInt(String(item.release_world || ''), 10) || 0;
  let yearTier = 1; // unknown
  if (gameYear && itemYear) {
    if (gameYear === itemYear) yearTier = 0;
    else if (Math.abs(gameYear - itemYear) <= 1) yearTier = 2;
    else return null;
  }
  if (!platformCompatible(game, item.profile_platform)) return null;
  const polls = numberOrBlank(item.comp_all_count);
  return { item, score: titleTier * 10 + yearTier * 3, titleTier, yearTier, polls };
}

function pickMatch(game, results) {
  if (!Array.isArray(results) || results.length === 0) {
    return { reason: 'no_results' };
  }
  const scored = [];
  for (const item of results) {
    if (!item || item.game_id === undefined || !item.game_name) continue;
    const s = scoreCandidate(game, item);
    if (s) scored.push(s);
  }
  if (scored.length === 0) return { reason: 'no_title_year_platform_match', results };
  scored.sort((a, b) => {
    if (a.score !== b.score) return a.score - b.score;
    return b.polls - a.polls;
  });
  const best = scored[0];
  const tied = scored.filter((s) => s.score === best.score && s.item.game_id !== best.item.game_id);
  if (tied.length > 0) {
    return { reason: 'ambiguous_match', candidates: scored.slice(0, 5), results };
  }
  return { match: best.item };
}

function matchToRow(game, item, scrapedAt) {
  return {
    id: String(item.game_id),
    name: String(item.game_name || ''),
    platform: String(item.profile_platform || ''),
    developer: String(item.developer || ''),
    release_year: item.release_world ? String(item.release_world) : '',
    main_story_polled: pollFromNumber(item.comp_main_count),
    main_story: hoursFromSeconds(item.comp_main),
    main_plus_sides_polled: pollFromNumber(item.comp_plus_count),
    main_plus_sides: hoursFromSeconds(item.comp_plus),
    completionist_polled: pollFromNumber(item.comp_100_count),
    completionist: hoursFromSeconds(item.comp_100),
    source_url: `https://howlongtobeat.com/game/${item.game_id}`,
    crawled_at: scrapedAt,
  };
}

async function findChrome(explicit) {
  const candidates = [];
  if (explicit) candidates.push(explicit);
  if (process.env.CHROME) candidates.push(process.env.CHROME);
  candidates.push(
    'google-chrome',
    'google-chrome-stable',
    'chromium',
    'chromium-browser',
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
  );
  for (const c of candidates) {
    if (c.includes('/') && !fs.existsSync(c)) continue;
    return c;
  }
  throw new Error('Chrome/Chromium not found; pass --chrome or set CHROME');
}

class CDP {
  constructor(ws) {
    this.ws = ws;
    this.nextId = 0;
    this.pending = new Map();
    ws.onmessage = (event) => {
      let msg;
      try { msg = JSON.parse(event.data); } catch { return; }
      if (msg.id && this.pending.has(msg.id)) {
        const { resolve } = this.pending.get(msg.id);
        this.pending.delete(msg.id);
        resolve(msg);
      }
    };
  }

  send(method, params = {}) {
    return new Promise((resolve, reject) => {
      const id = ++this.nextId;
      this.pending.set(id, { resolve, reject });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  async evaluate(expression, awaitPromise = true) {
    const res = await this.send('Runtime.evaluate', {
      expression,
      awaitPromise,
      returnByValue: true,
    });
    if (res.error) throw new Error(`CDP error: ${JSON.stringify(res.error)}`);
    const result = res.result?.result;
    if (res.result?.exceptionDetails) {
      throw new Error(`page exception: ${res.result.exceptionDetails.text || JSON.stringify(res.result.exceptionDetails)}`);
    }
    if (result?.subtype === 'error') throw new Error(result.description || 'page evaluation failed');
    return result?.value;
  }

  close() {
    try { this.ws.close(); } catch { /* ignore */ }
  }
}

class HltbBrowser {
  constructor(opts) {
    this.opts = opts;
    this.chrome = null;
    this.tmpDir = '';
    this.cdp = null;
    this.searchPath = '';
    this.auth = null;
    this.authFetchedAt = 0;
  }

  async start() {
    const chromePath = await findChrome(this.opts.chrome);
    if (process.platform === 'linux' && !process.env.DISPLAY && !process.env.WAYLAND_DISPLAY) {
      throw new Error('No graphical display found. HLTB blocks headless browsers; run this from a desktop session or set DISPLAY.');
    }
    this.tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'nisaba-hltb-chrome-'));
    const port = 9400 + Math.floor(Math.random() * 400);
    this.chrome = spawn(chromePath, [
      '--no-sandbox',
      '--disable-gpu',
      '--disable-dev-shm-usage',
      '--no-first-run',
      '--no-default-browser-check',
      '--window-size=1200,800',
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${this.tmpDir}`,
      'about:blank',
    ], { stdio: 'ignore' });
    this.chrome.on('error', (err) => { this.chromeError = err; });

    let tabs = null;
    const deadline = Date.now() + 20000;
    while (Date.now() < deadline) {
      if (this.chromeError) throw new Error(`could not start Chrome: ${this.chromeError.message}`);
      try {
        const res = await fetch(`http://127.0.0.1:${port}/json/list`);
        if (res.ok) {
          const list = await res.json();
          tabs = list.filter((t) => t.type === 'page');
          if (tabs.length > 0) break;
        }
      } catch { /* wait */ }
      await SLEEP(250);
    }
    if (!tabs || tabs.length === 0) throw new Error('Chrome DevTools endpoint did not come up');
    const ws = new WebSocket(tabs[0].webSocketDebuggerUrl);
    await new Promise((resolve, reject) => {
      ws.onopen = resolve;
      ws.onerror = () => reject(new Error('failed to connect to Chrome DevTools'));
    });
    this.cdp = new CDP(ws);
    await this.cdp.send('Page.enable');
    await this.cdp.send('Runtime.enable');
  }

  async passChallengeAndDiscover() {
    console.error('Opening HLTB in Chrome (personal, library-only lookup)…');
    await this.cdp.send('Page.navigate', { url: 'https://howlongtobeat.com/' });
    let captchaNotice = false;
    const deadline = Date.now() + 180000;
    let passed = false;
    while (Date.now() < deadline) {
      await SLEEP(1000);
      let state;
      try {
        state = await this.cdp.evaluate(`JSON.stringify({title: document.title, body: (document.body && document.body.innerText || '').slice(0, 400)})`);
      } catch { continue; }
      if (!state) continue;
      let parsed;
      try { parsed = JSON.parse(state); } catch { continue; }
      if (parsed.title && !/client challenge/i.test(parsed.title) && /howlongtobeat/i.test(parsed.title)) {
        passed = true;
        break;
      }
      if (/enter the characters/i.test(parsed.body) && !captchaNotice) {
        captchaNotice = true;
        console.error('HLTB is showing a CAPTCHA in the Chrome window. Solve it there; the script will continue automatically.');
      }
    }
    if (!passed) throw new Error('timed out waiting for the HLTB challenge to pass');

    const discovery = await this.cdp.evaluate(`(async () => {
      try {
        const html = await (await fetch('/', {cache: 'no-store'})).text();
        const scripts = [...html.matchAll(/["'](\\/_next\\/static\\/[^"']+\\.js)["']/g)].map(m => m[1]);
        const uniq = [...new Set(scripts)];
        const paths = {};
        for (const s of uniq) {
          try {
            const t = await (await fetch(s)).text();
            for (const m of t.matchAll(/["'\`](\\/api\\/[a-zA-Z0-9_\\/%-]+)/g)) paths[m[1]] = true;
          } catch (e) {}
        }
        const list = Object.keys(paths).sort();
        const pairs = list.filter(p => list.includes(p + '/init'));
        return JSON.stringify({pairs, list: list.slice(0, 100)});
      } catch (e) {
        return JSON.stringify({error: String(e)});
      }
    })()`);
    const info = JSON.parse(discovery || '{}');
    if (info.error || !info.pairs || info.pairs.length === 0) {
      throw new Error('could not discover the current HLTB search endpoint' + (info.error ? ': ' + info.error : ''));
    }
    this.searchPath = info.pairs[0];
    console.error(`Discovered HLTB search endpoint: ${this.searchPath}`);
  }

  async refreshAuth(force = false) {
    if (!force && this.auth && Date.now() - this.authFetchedAt < 240000) return this.auth;
    const initPath = this.searchPath.replace(/\/+$/, '') + '/init';
    const raw = await this.cdp.evaluate(`(async () => {
      try {
        const res = await fetch(${JSON.stringify(initPath)} + '?t=' + Date.now(), {
          headers: {referer: 'https://howlongtobeat.com/'},
          cache: 'no-store',
        });
        const text = await res.text();
        return JSON.stringify({status: res.status, text});
      } catch (e) {
        return JSON.stringify({error: String(e)});
      }
    })()`);
    const out = JSON.parse(raw || '{}');
    if (out.error) throw new Error(`HLTB auth request failed: ${out.error}`);
    if (out.status !== 200) throw new Error(`HLTB auth returned HTTP ${out.status}`);
    let data;
    try { data = JSON.parse(out.text); } catch { throw new Error('HLTB auth returned invalid JSON (challenge page?)'); }
    if (!data.token) throw new Error('HLTB auth response missing token');
    this.auth = {
      token: data.token,
      hpKey: data.hpKey || '',
      hpVal: data.hpVal || '',
    };
    this.authFetchedAt = Date.now();
    return this.auth;
  }

  async searchRaw(title) {
    const auth = await this.refreshAuth();
    const payload = {
      searchType: 'games',
      searchTerms: String(title).trim().split(/\s+/).filter(Boolean),
      searchPage: 1,
      size: 20,
      searchOptions: {
        games: {
          userId: 0,
          platform: '',
          sortCategory: 'popular',
          rangeCategory: 'main',
          rangeTime: { min: 0, max: 0 },
          gameplay: { perspective: '', flow: '', genre: '', difficulty: '' },
          rangeYear: { max: '', min: '' },
          modifier: '',
        },
        users: { sortCategory: 'postcount' },
        lists: { sortCategory: 'follows' },
        filter: '',
        sort: 0,
        randomizer: 0,
      },
      useCache: true,
    };
    if (auth.hpKey && auth.hpVal) payload[auth.hpKey] = auth.hpVal;
    const headers = {
      'Content-Type': 'application/json',
      'Origin': 'https://howlongtobeat.com',
      'Referer': 'https://howlongtobeat.com/',
      'x-auth-token': auth.token,
    };
    if (auth.hpKey) headers['x-hp-key'] = String(auth.hpKey);
    if (auth.hpVal) headers['x-hp-val'] = String(auth.hpVal);

    const raw = await this.cdp.evaluate(`(async () => {
      try {
        const res = await fetch(${JSON.stringify(this.searchPath)}, {
          method: 'POST',
          headers: ${JSON.stringify(headers)},
          body: ${JSON.stringify(JSON.stringify(payload))},
          cache: 'no-store',
        });
        const text = await res.text();
        const ct = res.headers.get('content-type') || '';
        return JSON.stringify({status: res.status, ct, text});
      } catch (e) {
        return JSON.stringify({error: String(e)});
      }
    })()`);
    const out = JSON.parse(raw || '{}');
    if (out.error) return { error: out.error };
    if (out.status === 403 || out.status === 401) return { authExpired: true, status: out.status };
    if (out.status !== 200) return { error: `HTTP ${out.status}`, status: out.status };
    if (/text\/html/i.test(out.ct) || /^\s*<!doctype html/i.test(out.text)) {
      return { challenged: true };
    }
    try {
      const data = JSON.parse(out.text);
      return { data: Array.isArray(data.data) ? data.data : [] };
    } catch {
      return { error: 'invalid JSON response' };
    }
  }

  async search(title, maxRetries = 3) {
    for (let attempt = 0; attempt <= maxRetries; attempt++) {
      if (attempt > 0) await SLEEP(1500 * attempt);
      let res;
      try {
        res = await this.searchRaw(title);
      } catch (err) {
        if (attempt === maxRetries) throw err;
        continue;
      }
      if (res.authExpired) {
        this.auth = null;
        try { await this.refreshAuth(true); } catch { /* retry loop */ }
        continue;
      }
      if (res.challenged) {
        // The challenge appeared again mid-run; reload and re-discover.
        try {
          this.auth = null;
          this.searchPath = '';
          await this.passChallengeAndDiscover();
        } catch (err) {
          if (attempt === maxRetries) throw err;
        }
        continue;
      }
      if (res.error) {
        if (attempt === maxRetries) throw new Error(res.error);
        continue;
      }
      return res.data;
    }
    return [];
  }

  async stop() {
    if (this.cdp) this.cdp.close();
    if (this.chrome) {
      try { this.chrome.kill('SIGKILL'); } catch { /* ignore */ }
    }
    if (this.tmpDir) {
      try { fs.rmSync(this.tmpDir, { recursive: true, force: true }); } catch { /* ignore */ }
    }
  }
}

function readLibrary(file) {
  const raw = JSON.parse(fs.readFileSync(file, 'utf8'));
  const games = Array.isArray(raw) ? raw : raw.games;
  if (!Array.isArray(games)) throw new Error('library JSON has no games array');
  return games
    .filter((g) => g && typeof g.title === 'string' && g.title.trim() !== '')
    .map((g) => ({
      title: g.title.trim(),
      developer: typeof g.developer === 'string' ? g.developer : '',
      year: g.year !== undefined && g.year !== null ? String(g.year).trim() : '',
      platforms: g.platforms || [],
    }));
}

function dedupeTargets(games) {
  const seen = new Set();
  const out = [];
  for (const g of games) {
    const key = normalizeTitle(g.title) + '|' + String(g.year || '');
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(g);
  }
  return out;
}

async function main() {
  const opts = parseArgs(process.argv.slice(2));

  let client = null;
  if (opts.server) {
    client = new NisabaClient(opts.server, opts.session || process.env.NISABA_SESSION || '');
    const password = opts.password || process.env.NISABA_PASSWORD || '';
    if (!client.cookie) {
      if (!password) throw new Error('--password or NISABA_PASSWORD is required (or pass --session / NISABA_SESSION)');
      await client.login(opts.username, password);
      console.log(`Logged in to Nisaba at ${opts.server}`);
    }
    if (!opts.userLibrary) {
      await client.download('/library/export?format=json', opts.library);
      console.log(`Downloaded library export to ${opts.library}`);
    }
    if (!opts.userExisting) {
      const existingBuf = await client.download('/basket/hltb-export', opts.existing);
      const existingRows = loadExisting(opts.existing);
      console.log(`Downloaded current matched HLTB CSV to ${opts.existing} (${existingRows.length} rows, ${existingBuf.length} bytes)`);
    }
  }

  const library = readLibrary(opts.library);
  const targets = dedupeTargets(library);

  let existingRows = loadExisting(opts.existing);
  // If the output path already has a partial snapshot, keep its rows so a
  // resumed run does not lose progress or overwrite them.
  if (opts.output !== opts.existing && fs.existsSync(opts.output)) {
    const outputRows = loadExisting(opts.output);
    if (outputRows.length > existingRows.length) existingRows = outputRows;
  }
  const rowsByKey = new Map();
  const rowsById = new Map();
  for (const row of existingRows) {
    rowsByKey.set(rowKey(row), row);
    if (row.id) rowsById.set(String(row.id), row);
  }

  const existingByTitle = existingTitleYears(existingRows);
  const toQuery = [];
  let skippedExisting = 0;
  for (const game of targets) {
    if (!opts.refresh && hasExisting(existingByTitle, game)) {
      skippedExisting++;
      continue;
    }
    toQuery.push(game);
    if (opts.limit > 0 && toQuery.length >= opts.limit) break;
  }

  console.log(`Library games: ${library.length} (${targets.length} unique titles)`);
  console.log(`Existing matched HLTB rows: ${existingRows.length}; skipping ${skippedExisting} already covered; querying ${toQuery.length}${opts.refresh ? ' (refresh)' : ''}.`);
  if (toQuery.length === 0) {
    writeCSV(opts.output, [...rowsByKey.values()]);
    console.log(`Nothing to query. Wrote ${opts.output}`);
    return;
  }

  const report = { generated_at: new Date().toISOString(), library: opts.library, skipped: [], counts: {} };
  let processed = 0;
  let matched = 0;
  let unmatched = 0;
  let ambiguous = 0;
  let errors = 0;
  let stopping = false;
  const onSignal = () => {
    if (stopping) process.exit(130);
    stopping = true;
    console.error('\nStopping after the current title and saving progress…');
  };
  process.on('SIGINT', onSignal);
  process.on('SIGTERM', onSignal);

  const saveProgress = () => {
    try { writeCSV(opts.output, [...rowsByKey.values()]); } catch (err) { console.error(`warning: could not write ${opts.output}: ${err.message}`); }
    try { fs.writeFileSync(opts.report, JSON.stringify(report, null, 2) + '\n', 'utf8'); } catch (err) { console.error(`warning: could not write ${opts.report}: ${err.message}`); }
  };

  const browser = new HltbBrowser(opts);
  try {
    await browser.start();
    await browser.passChallengeAndDiscover();

    for (const game of toQuery) {
      if (stopping) break;
      processed++;
      try {
        const results = await browser.search(game.title);
        const picked = pickMatch(game, results);
        if (picked.match) {
          const row = matchToRow(game, picked.match, new Date().toISOString());
          const oldKey = rowKey(row);
          const previous = rowsById.get(row.id);
          if (previous) {
            const previousKey = rowKey(previous);
            if (previousKey !== oldKey) rowsByKey.delete(previousKey);
          }
          rowsByKey.set(oldKey, row);
          rowsById.set(row.id, row);
          matched++;
        } else {
          if (picked.reason === 'ambiguous_match') ambiguous++;
          else unmatched++;
          report.skipped.push({
            title: game.title,
            year: game.year,
            reason: picked.reason,
            candidates: (picked.candidates || []).map((c) => ({
              id: c.item.game_id,
              name: c.item.game_name,
              year: c.item.release_world || null,
              platform: c.item.profile_platform || '',
            })),
          });
        }
      } catch (err) {
        errors++;
        report.skipped.push({ title: game.title, year: game.year, reason: 'error', error: String(err.message || err) });
        console.error(`error for "${game.title}": ${err.message || err}`);
      }

      if (processed % 25 === 0 || processed === toQuery.length) {
        saveProgress();
        console.log(`[${processed}/${toQuery.length}] matched=${matched} unmatched=${unmatched} ambiguous=${ambiguous} errors=${errors}`);
      }
      if (opts.delay > 0 && processed < toQuery.length && !stopping) {
        await SLEEP(opts.delay * 1000);
      }
    }
  } finally {
    report.counts = {
      library_titles: targets.length,
      queried: processed,
      matched,
      unmatched,
      ambiguous,
      errors,
      skipped_existing: skippedExisting,
      total_rows_saved: rowsByKey.size,
    };
    saveProgress();
    await browser.stop();
  }

  console.log(`Done: ${matched} matched, ${unmatched} unmatched, ${ambiguous} ambiguous, ${errors} errors.`);
  console.log(`Wrote ${opts.output} (${rowsByKey.size} total rows) and ${opts.report}.`);
  if (client) {
    if (rowsByKey.size === 0) {
      console.log('No rows to upload to Nisaba.');
    } else {
      try {
        const notice = await client.uploadCSV(opts.output);
        console.log(`Uploaded ${opts.output} to Nisaba${notice ? ': ' + notice : ''}.`);
      } catch (err) {
        throw new Error(`${err.message || err} (CSV saved at ${opts.output})`);
      }
    }
  } else {
    console.log('Upload the CSV on the Nisaba Basket page (HLTB playtime import).');
  }
}

main().catch((err) => {
  console.error(`scrape_hltb: ${err.message || err}`);
  process.exit(1);
});
