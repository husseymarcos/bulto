import { Database } from 'bun:sqlite';
import { createHash, randomBytes } from 'node:crypto';
import { existsSync, mkdtempSync, rmSync, symlinkSync } from 'node:fs';
import { createServer } from 'node:net';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { assert, choice, expect, host, test, type Choice } from '@anomaly/tear/mbt';

const REPO_ROOT = resolve(fileURLToPath(new URL('../..', import.meta.url)));
const DEMO_TOKEN = 'demo-1-13a04e51';
const LINK_PIN = '1234';
const RIVAL_LINK_TITLE = 'Link Rival Privado';

type Act =
    | { op: 'buyer_view' }
    | { op: 'buyer_event'; event: 'search' | 'product_view' }
    | { op: 'buyer_quote'; tierID: number; packs: number; buyer: string }
    | { op: 'buyer_unlock'; pin: string }
    | { op: 'locked_buyer_quote_probe' }
    | { op: 'admin_set_price'; tierID: number; unitPrice: string | null }
    | { op: 'admin_set_pin' }
    | { op: 'admin_clear_pin' }
    | { op: 'admin_revoke_link' }
    | { op: 'admin_restore_link' }
    | { op: 'admin_csv_import'; price: string }
    | { op: 'admin_list_quotes' }
    | { op: 'seller_list_quotes' }
    | { op: 'seller_price_probe' }
    | { op: 'seller_import_probe' }
    | { op: 'idor_ws2_quotes' }
    | { op: 'idor_ws2_link_in_ws1' }
    | { op: 'idor_ws2_pricelist_in_ws1' }
    | { op: 'idor_ws1_link_from_ws2' }
    | { op: 'anon_admin_probe' };

type Reply = {
    op: Act['op'];
    status: number;
    ok: boolean;
    acceptedQuote?: boolean;
    detail?: string;
};

interface Snap {
    quoteCount: number;
    rollupQuoteCount: number;
    quoteTotalSum: number;
    rollupTotalSum: number;
    badQuoteCount: number;
    eventCount: number;
    linkActive: boolean;
    linkHasPin: boolean;
    importCount: number;
    rivalLinkTitle: string;
    serverAlive: boolean;
    workerAlive: boolean;
}

class CookieJar {
    private cookies = new Map<string, string>();

    absorb(res: Response) {
        const headers = res.headers as Headers & { getSetCookie?: () => string[] };
        const rawList = headers.getSetCookie ? headers.getSetCookie() : [];
        for (const raw of rawList) {
            const pair = raw.split(';')[0];
            const eq = pair.indexOf('=');
            if (eq > 0) {
                const name = pair.slice(0, eq).trim();
                const value = pair.slice(eq + 1).trim();
                this.cookies.set(name, value);
            }
        }
    }

    header(): string {
        return [...this.cookies.entries()].map(([k, v]) => `${k}=${v}`).join('; ');
    }

    xsrf(): string {
        const raw = this.cookies.get('XSRF-TOKEN') ?? '';
        try {
            return decodeURIComponent(raw);
        } catch {
            return raw;
        }
    }
}

function findBultoBinary(): string {
    const localBin = join(REPO_ROOT, 'app');
    if (existsSync(localBin)) return localBin;
    const hash = createHash('md5').update(REPO_ROOT).digest('hex').slice(0, 12);
    const verifyBin = join(homedir(), `.cache/verify-bulto/bin/${hash}/bulto`);
    if (existsSync(verifyBin)) return verifyBin;
    throw new Error(`Missing Bulto binary at ${localBin} or ${verifyBin}. Build once with: go build -o app .`);
}

function freePort(): Promise<number> {
    return new Promise((resolvePort, reject) => {
        const srv = createServer();
        srv.listen(0, '127.0.0.1', () => {
            const addr = srv.address();
            if (!addr || typeof addr === 'string') {
                srv.close();
                reject(new Error('Failed to bind ephemeral port'));
                return;
            }
            const { port } = addr;
            srv.close(() => resolvePort(port));
        });
        srv.on('error', reject);
    });
}

class BultoServerHost {
    readonly dir: string;
    readonly dbPath: string;
    readonly baseURL: string;
    readonly proc: ReturnType<typeof Bun.spawn>;
    readonly workerProc: ReturnType<typeof Bun.spawn>;
    readonly adminJar = new CookieJar();
    readonly sellerJar = new CookieJar();
    readonly rivalJar = new CookieJar();
    readonly buyerJar = new CookieJar();
    readonly lockedBuyerJar = new CookieJar();
    inertiaVersion = '';
    ws2ID = 0;
    ws2ListID = 0;
    ws2LinkID = 0;

    private constructor(
        dir: string,
        dbPath: string,
        baseURL: string,
        proc: ReturnType<typeof Bun.spawn>,
        workerProc: ReturnType<typeof Bun.spawn>,
    ) {
        this.dir = dir;
        this.dbPath = dbPath;
        this.baseURL = baseURL;
        this.proc = proc;
        this.workerProc = workerProc;
    }

    static async start(): Promise<BultoServerHost> {
        const bin = findBultoBinary();
        const port = await freePort();
        const dir = mkdtempSync(join(tmpdir(), 'bulto-tear-'));
        const dbPath = join(dir, 'db.sqlite');
        const baseURL = `http://127.0.0.1:${port}`;
        const appKey = `base64:${randomBytes(32).toString('base64')}`;

        const env: Record<string, string> = {
            ...(process.env as Record<string, string>),
            APP_NAME: 'Bulto',
            APP_ENV: 'local',
            APP_DEBUG: 'true',
            APP_KEY: appKey,
            APP_URL: baseURL,
            SERVER_HOST: '127.0.0.1',
            SERVER_PORT: String(port),
            DATABASE_URL: `sqlite:${dbPath}`,
            SESSION_DRIVER: 'database',
            CACHE_STORE: 'database',
            QUEUE_CONNECTION: 'database',
            MAIL_MAILER: 'log',
            SMS_SENDER: 'log',
            LOG_CHANNEL: 'stderr',
            INERTIA_SSR: 'false',
        };

        const publicDir = join(REPO_ROOT, 'public');
        if (existsSync(publicDir)) {
            symlinkSync(publicDir, join(dir, 'public'));
        }

        const seed = Bun.spawnSync([bin, 'migrate:fresh', '--seed', '-n'], {
            cwd: dir,
            env,
            stdout: 'pipe',
            stderr: 'pipe',
        });
        if (seed.exitCode !== 0) {
            rmSync(dir, { recursive: true, force: true });
            throw new Error(`migrate:fresh --seed failed: ${seed.stderr.toString()}`);
        }

        const proc = Bun.spawn([bin, 'serve'], {
            cwd: dir,
            env,
            stdout: 'ignore',
            stderr: 'ignore',
        });

        // One priority worker for every lane (see config/deploy.yml).
        const workerProc = Bun.spawn([bin, 'queue:work', '--queue=mail,imports,images,default', '--sleep=1'], {
            cwd: dir,
            env,
            stdout: 'ignore',
            stderr: 'ignore',
        });

        const instance = new BultoServerHost(dir, dbPath, baseURL, proc, workerProc);

        let ready = false;
        for (let i = 0; i < 60; i++) {
            try {
                const up = await fetch(`${baseURL}/up`);
                if (up.status === 200) {
                    ready = true;
                    break;
                }
            } catch {
                // Server still booting.
            }
            await Bun.sleep(100);
        }
        if (!ready) {
            await instance.close();
            throw new Error('Bulto server did not become ready in time');
        }

        await instance.bootstrapSessions();
        return instance;
    }

    private async loginUser(jar: CookieJar, email: string, password: string) {
        const loginPage = await fetch(`${this.baseURL}/login`, { redirect: 'manual' });
        jar.absorb(loginPage);
        const loginRes = await fetch(`${this.baseURL}/login`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'X-Inertia': 'true',
                'X-Inertia-Version': this.inertiaVersion,
                'X-Requested-With': 'XMLHttpRequest',
                'X-XSRF-TOKEN': jar.xsrf(),
                Cookie: jar.header(),
            },
            body: JSON.stringify({ email, password }),
            redirect: 'manual',
        });
        jar.absorb(loginRes);
        if (loginRes.status >= 400) {
            throw new Error(`Login for ${email} failed with HTTP ${loginRes.status}`);
        }
    }

    private async bootstrapRivalWorkspace() {
        const regPage = await fetch(`${this.baseURL}/register`, { redirect: 'manual' });
        this.rivalJar.absorb(regPage);
        const regRes = await this.req(this.rivalJar, 'POST', '/register', {
            name: 'Rival Admin',
            company: 'Distribuidora Sur',
            email: 'rival@bulto.test',
            password: 'password123',
        });
        if (regRes.status >= 400) {
            throw new Error(`Registering rival workspace failed with HTTP ${regRes.status}`);
        }

        const db = new Database(this.dbPath);
        try {
            db.run(`UPDATE users SET email_verified_at = CURRENT_TIMESTAMP WHERE email = 'rival@bulto.test'`);
            const ws = db.query(`SELECT id FROM workspaces WHERE name = 'Distribuidora Sur'`).get() as { id: number };
            this.ws2ID = ws.id;
        } finally {
            db.close();
        }

        const plRes = await this.req(this.rivalJar, 'POST', `/admin/${this.ws2ID}/price-lists`, {
            name: 'Mayorista Sur',
            currency: 'ARS',
            show_prices: true,
            is_default: true,
        });
        if (plRes.status >= 400) {
            throw new Error(`Creating rival price list failed with HTTP ${plRes.status}`);
        }

        const dbPL = new Database(this.dbPath, { readonly: true });
        try {
            const pl = dbPL
                .query(`SELECT id FROM price_lists WHERE workspace_id = ? ORDER BY id DESC LIMIT 1`)
                .get(this.ws2ID) as { id: number };
            this.ws2ListID = pl.id;
        } finally {
            dbPL.close();
        }

        const linkRes = await this.req(this.rivalJar, 'POST', `/admin/${this.ws2ID}/links`, {
            title: RIVAL_LINK_TITLE,
            price_list_id: this.ws2ListID,
            scope: 'full',
            active: true,
        });
        if (linkRes.status >= 400) {
            throw new Error(`Creating rival link failed with HTTP ${linkRes.status}`);
        }

        const dbRead = new Database(this.dbPath, { readonly: true });
        try {
            const link = dbRead
                .query(`SELECT id FROM catalog_links WHERE workspace_id = ? ORDER BY id DESC LIMIT 1`)
                .get(this.ws2ID) as { id: number };
            this.ws2LinkID = link.id;
        } finally {
            dbRead.close();
        }
    }

    private async bootstrapSessions() {
        const probe = await fetch(`${this.baseURL}/login`, {
            headers: { 'X-Inertia': 'true', 'X-Inertia-Version': 'probe' },
            redirect: 'manual',
        });
        this.inertiaVersion = probe.headers.get('x-inertia-version') ?? '';

        await this.loginUser(this.adminJar, 'admin@bulto.test', 'password');
        await this.loginUser(this.sellerJar, 'vendedor@bulto.test', 'password');
        await this.bootstrapRivalWorkspace();

        const catalogRes = await fetch(`${this.baseURL}/c/${DEMO_TOKEN}`, { redirect: 'manual' });
        this.buyerJar.absorb(catalogRes);
        const lockedRes = await fetch(`${this.baseURL}/c/${DEMO_TOKEN}`, { redirect: 'manual' });
        this.lockedBuyerJar.absorb(lockedRes);
    }

    private async req(
        jar: CookieJar | null,
        method: string,
        path: string,
        body?: unknown,
        inertia = true,
    ): Promise<Response> {
        const headers: Record<string, string> = {
            Accept: 'text/html, application/xhtml+xml, application/json',
            'X-Requested-With': 'XMLHttpRequest',
        };
        if (inertia) {
            headers['X-Inertia'] = 'true';
            if (this.inertiaVersion) headers['X-Inertia-Version'] = this.inertiaVersion;
        }
        if (jar) {
            const cookie = jar.header();
            if (cookie) headers.Cookie = cookie;
            const xsrf = jar.xsrf();
            if (xsrf) headers['X-XSRF-TOKEN'] = xsrf;
        }
        let payload: BodyInit | undefined;
        if (body instanceof FormData) {
            payload = body;
        } else if (body !== undefined) {
            headers['Content-Type'] = 'application/json';
            payload = JSON.stringify(body);
        }
        const res = await fetch(`${this.baseURL}${path}`, {
            method,
            headers,
            body: payload,
            redirect: 'manual',
        });
        if (jar) jar.absorb(res);
        return res;
    }

    private async updateLink(fields: { active: boolean; pin?: string | null; clear_pin?: boolean }): Promise<Response> {
        return this.req(this.adminJar, 'PUT', '/admin/1/links/1', {
            title: 'Catálogo general',
            price_list_id: 1,
            scope: 'full',
            active: fields.active,
            pin: fields.pin ?? null,
            clear_pin: fields.clear_pin ?? false,
        });
    }

    async act(action: Act): Promise<Reply> {
        switch (action.op) {
            case 'buyer_view': {
                const res = await this.req(this.buyerJar, 'GET', `/c/${DEMO_TOKEN}`);
                return { op: action.op, status: res.status, ok: res.status === 200 || res.status === 404 };
            }
            case 'buyer_event': {
                const res = await this.req(
                    this.buyerJar,
                    'POST',
                    `/c/${DEMO_TOKEN}/events`,
                    { event_type: action.event, query: action.event === 'search' ? 'caja' : undefined },
                    false,
                );
                const ok =
                    (res.status >= 200 && res.status < 300) ||
                    res.status === 403 ||
                    res.status === 404 ||
                    res.status === 422;
                return { op: action.op, status: res.status, ok };
            }
            case 'buyer_unlock': {
                const res = await this.req(this.buyerJar, 'POST', `/c/${DEMO_TOKEN}/unlock`, {
                    pin: action.pin,
                });
                const ok =
                    res.status === 302 ||
                    res.status === 303 ||
                    res.status === 422 ||
                    res.status === 404 ||
                    res.status === 429;
                return { op: action.op, status: res.status, ok };
            }
            case 'buyer_quote': {
                const res = await this.req(this.buyerJar, 'POST', `/c/${DEMO_TOKEN}/quotes`, {
                    buyer_name: action.buyer,
                    buyer_phone: '11 5555-0000',
                    items: [{ tier_id: action.tierID, packs: action.packs }],
                });
                const ok =
                    res.status === 302 ||
                    res.status === 303 ||
                    res.status === 403 ||
                    res.status === 404 ||
                    res.status === 422 ||
                    res.status === 429;
                const location = res.headers.get('location') ?? '';
                const acceptedQuote =
                    (res.status === 302 || res.status === 303) && location.includes(`/c/${DEMO_TOKEN}`);
                return { op: action.op, status: res.status, ok, acceptedQuote };
            }
            case 'locked_buyer_quote_probe': {
                // Uses a buyer jar that has NEVER unlocked the PIN.
                const res = await this.req(this.lockedBuyerJar, 'POST', `/c/${DEMO_TOKEN}/quotes`, {
                    buyer_name: 'Sin PIN',
                    buyer_phone: '11 5555-9999',
                    items: [{ tier_id: 2, packs: 1 }],
                });
                const ok =
                    res.status === 302 ||
                    res.status === 303 ||
                    res.status === 403 ||
                    res.status === 404 ||
                    res.status === 422 ||
                    res.status === 429;
                const location = res.headers.get('location') ?? '';
                const acceptedQuote =
                    (res.status === 302 || res.status === 303) && location.includes(`/c/${DEMO_TOKEN}`);
                return { op: action.op, status: res.status, ok, acceptedQuote };
            }
            case 'admin_set_price': {
                const res = await this.req(this.adminJar, 'PUT', `/admin/1/price-lists/1/prices/${action.tierID}`, {
                    unit_price: action.unitPrice,
                });
                const ok = res.status === 302 || res.status === 303 || res.status === 200;
                return { op: action.op, status: res.status, ok };
            }
            case 'admin_set_pin': {
                const res = await this.updateLink({ active: true, pin: LINK_PIN });
                const ok = res.status === 302 || res.status === 303 || res.status === 200;
                return { op: action.op, status: res.status, ok };
            }
            case 'admin_clear_pin': {
                const res = await this.updateLink({ active: true, clear_pin: true });
                const ok = res.status === 302 || res.status === 303 || res.status === 200;
                return { op: action.op, status: res.status, ok };
            }
            case 'admin_revoke_link': {
                const res = await this.req(this.adminJar, 'DELETE', '/admin/1/links/1');
                const ok = res.status === 302 || res.status === 303 || res.status === 200;
                return { op: action.op, status: res.status, ok };
            }
            case 'admin_restore_link': {
                const res = await this.updateLink({ active: true });
                const ok = res.status === 302 || res.status === 303 || res.status === 200;
                return { op: action.op, status: res.status, ok };
            }
            case 'admin_csv_import': {
                const csv = `sku,nombre,precio\nTEAR-001,Producto Tear,${action.price}\n`;
                const form = new FormData();
                form.append('file', new Blob([csv], { type: 'text/csv' }), 'tear-import.csv');
                form.append('price_list_id', '1');

                const uploadRes = await this.req(this.adminJar, 'POST', '/admin/1/import-reviews', form);
                if (uploadRes.status !== 302 && uploadRes.status !== 303) {
                    return { op: action.op, status: uploadRes.status, ok: false, detail: 'upload' };
                }
                const location = uploadRes.headers.get('location') ?? '';
                const reviewPath = location.startsWith('http') ? new URL(location).pathname : location;
                const reviewRes = await this.req(this.adminJar, 'GET', reviewPath);
                // 404 is expected if a concurrent upload by the same member superseded this review.
                if (reviewRes.status === 404) {
                    return { op: action.op, status: 404, ok: true, detail: 'review-superseded' };
                }
                if (reviewRes.status !== 200) {
                    return { op: action.op, status: reviewRes.status, ok: false, detail: 'review-show' };
                }
                const page = (await reviewRes.json()) as {
                    props?: { review?: { id?: number }; summary?: { version?: string } };
                };
                const reviewID = page.props?.review?.id;
                const version = page.props?.summary?.version;
                if (!reviewID || !version) {
                    return { op: action.op, status: 500, ok: false, detail: 'missing-review-props' };
                }

                const confirmRes = await this.req(this.adminJar, 'POST', '/admin/1/imports', {
                    review_id: reviewID,
                    version,
                    hide_missing: false,
                });
                const ok = confirmRes.status === 302 || confirmRes.status === 303 || confirmRes.status === 422;
                return { op: action.op, status: confirmRes.status, ok, detail: 'confirm' };
            }
            case 'admin_list_quotes': {
                const res = await this.req(this.adminJar, 'GET', '/admin/1/quotes');
                return { op: action.op, status: res.status, ok: res.status === 200 };
            }
            case 'seller_list_quotes': {
                const res = await this.req(this.sellerJar, 'GET', '/admin/1/quotes');
                return { op: action.op, status: res.status, ok: res.status === 200 };
            }
            case 'seller_price_probe': {
                const res = await this.req(this.sellerJar, 'PUT', '/admin/1/price-lists/1/prices/1', {
                    unit_price: '999',
                });
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'seller_import_probe': {
                const res = await this.req(this.sellerJar, 'GET', '/admin/1/imports');
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'idor_ws2_quotes': {
                // Workspace 1 admin tries to read real Workspace 2 quotes.
                const res = await this.req(this.adminJar, 'GET', `/admin/${this.ws2ID}/quotes`);
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'idor_ws2_link_in_ws1': {
                // Workspace 1 admin injects Workspace 2's real link ID into Workspace 1's update route.
                const res = await this.req(this.adminJar, 'PUT', `/admin/1/links/${this.ws2LinkID}`, {
                    title: 'PWNED',
                    price_list_id: 1,
                    scope: 'full',
                    active: true,
                });
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'idor_ws2_pricelist_in_ws1': {
                // Workspace 1 admin injects Workspace 2's real price_list ID into Workspace 1's price update route.
                const res = await this.req(this.adminJar, 'PUT', `/admin/1/price-lists/${this.ws2ListID}/prices/1`, {
                    unit_price: '1',
                });
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'idor_ws1_link_from_ws2': {
                // Workspace 2 admin tries to revoke Workspace 1's link.
                const res = await this.req(this.rivalJar, 'DELETE', '/admin/1/links/1');
                return { op: action.op, status: res.status, ok: res.status === 403 || res.status === 404 };
            }
            case 'anon_admin_probe': {
                const res = await this.req(null, 'GET', '/admin/1/quotes');
                const ok = res.status === 302 || res.status === 303 || res.status === 401 || res.status === 403;
                return { op: action.op, status: res.status, ok };
            }
        }
    }

    observe(): Snap {
        const db = new Database(this.dbPath, { readonly: true });
        try {
            const q = db
                .query('SELECT COUNT(*) AS n, COALESCE(SUM(total_cents), 0) AS s FROM quote_requests')
                .get() as { n: number; s: number };
            const r = db
                .query(
                    'SELECT COALESCE(SUM(quote_count), 0) AS n, COALESCE(SUM(total_cents), 0) AS s FROM daily_quote_rollups',
                )
                .get() as { n: number; s: number };
            const ev = db.query('SELECT COUNT(*) AS n FROM catalog_events').get() as { n: number };
            const bad = db
                .query(
                    `SELECT COUNT(*) AS n FROM quote_requests
                     WHERE total_cents < 0 OR NOT json_valid(items_json)`,
                )
                .get() as { n: number };
            const link = db.query('SELECT active, pin_hash FROM catalog_links WHERE id = 1').get() as {
                active: number;
                pin_hash: string | null;
            };
            const rivalLink = db.query('SELECT title FROM catalog_links WHERE id = ?').get(this.ws2LinkID) as {
                title: string;
            };
            const imp = db.query('SELECT COUNT(*) AS n FROM catalog_imports').get() as { n: number };
            return {
                quoteCount: q.n,
                rollupQuoteCount: r.n,
                quoteTotalSum: q.s,
                rollupTotalSum: r.s,
                badQuoteCount: bad.n,
                eventCount: ev.n,
                linkActive: link.active === 1,
                linkHasPin: link.pin_hash !== null && link.pin_hash !== '',
                importCount: imp.n,
                rivalLinkTitle: rivalLink.title,
                serverAlive: this.proc.exitCode === null,
                workerAlive: this.workerProc.exitCode === null,
            };
        } finally {
            db.close();
        }
    }

    async close() {
        for (const p of [this.proc, this.workerProc]) {
            try {
                p.kill();
                await p.exited;
            } catch {
                // Already exited.
            }
        }
        rmSync(this.dir, { recursive: true, force: true });
    }
}

const bultoHost = host<BultoServerHost, Act, Reply, Snap>({
    open: () => BultoServerHost.start(),
    act: (app, action) => app.act(action),
    round: (app, actions) => Promise.all(actions.map((a) => app.act(a))),
    observe: (app) => app.observe(),
    close: (app) => app.close(),
});

interface State {
    minQuoteCount: number;
    roundStep: number;
    roundOpenedLink: boolean;
    lockedProbeAcceptedInRound: boolean;
}

export default test<Act, State, { bulto: typeof bultoHost }>({
    id: 'bulto-http-concurrency',
    maxSteps: 10,
    concurrency: 3,
    hosts: { bulto: bultoHost },
    state: () => ({
        minQuoteCount: 0,
        roundStep: -1,
        roundOpenedLink: false,
        lockedProbeAcceptedInRound: false,
    }),
    choices(w): Choice<Act>[] {
        const snap = w.snapshots.bulto;
        const list: Choice<Act>[] = [
            choice<Act>({ op: 'buyer_view' }, 2),
            choice<Act>({ op: 'buyer_event', event: 'search' }, 1),
            choice<Act>({ op: 'buyer_quote', tierID: 1, packs: 1, buyer: 'Comprador A' }, 2),
            choice<Act>({ op: 'buyer_quote', tierID: 2, packs: 2, buyer: 'Comprador B' }, 2),
            choice<Act>({ op: 'buyer_unlock', pin: LINK_PIN }, 2),
            choice<Act>({ op: 'buyer_unlock', pin: '9999' }, 1),
            choice<Act>({ op: 'admin_set_price', tierID: 1, unitPrice: '1450,50' }, 2),
            choice<Act>({ op: 'admin_set_price', tierID: 1, unitPrice: null }, 1),
            choice<Act>({ op: 'admin_csv_import', price: '1990' }, 2),
            choice<Act>({ op: 'admin_list_quotes' }, 1),
            choice<Act>({ op: 'seller_list_quotes' }, 1),
            choice<Act>({ op: 'seller_price_probe' }, 1),
            choice<Act>({ op: 'seller_import_probe' }, 1),
            choice<Act>({ op: 'idor_ws2_quotes' }, 1),
            choice<Act>({ op: 'idor_ws2_link_in_ws1' }, 1),
            choice<Act>({ op: 'idor_ws2_pricelist_in_ws1' }, 1),
            choice<Act>({ op: 'idor_ws1_link_from_ws2' }, 1),
            choice<Act>({ op: 'anon_admin_probe' }, 1),
        ];
        if (!snap || snap.linkActive) {
            list.push(choice<Act>({ op: 'admin_revoke_link' }, 1));
        } else {
            list.push(choice<Act>({ op: 'admin_restore_link' }, 3));
        }
        if (!snap || !snap.linkHasPin) {
            list.push(choice<Act>({ op: 'admin_set_pin' }, 2));
        } else {
            list.push(choice<Act>({ op: 'admin_clear_pin' }, 2));
        }
        if (snap && (snap.linkHasPin || !snap.linkActive)) {
            list.push(choice<Act>({ op: 'locked_buyer_quote_probe' }, 3));
        }
        return list;
    },
    act(w, a) {
        if (w.state.roundStep !== w.step) {
            w.state.roundStep = w.step;
            w.state.roundOpenedLink = false;
            w.state.lockedProbeAcceptedInRound = false;
        }
        if (a.op === 'admin_clear_pin' || a.op === 'admin_restore_link') {
            w.state.roundOpenedLink = true;
        }
        w.hosts.bulto.send(a);
    },
    reply(w, sent, reply) {
        const r = reply as Reply;
        const detail = r.detail ? ` (${r.detail})` : '';
        assert(r.status < 500, 'no-server-5xx', `${sent.action.op}${detail} returned HTTP ${r.status}`);
        assert(r.ok, 'expected-http-status', `${sent.action.op}${detail} returned unexpected HTTP ${r.status}`);
        if (r.acceptedQuote) {
            w.state.minQuoteCount += 1;
        }
        if (sent.action.op === 'locked_buyer_quote_probe' && (r.status === 302 || r.status === 303)) {
            w.state.lockedProbeAcceptedInRound = true;
        }
    },
    check(w) {
        const snap = w.snapshots.bulto;
        expect(snap.serverAlive, 'server-alive').toEqual(true);
        expect(snap.workerAlive, 'worker-alive').toEqual(true);
        expect(snap.badQuoteCount, 'quote-rows-valid').toEqual(0);
        expect(snap.rollupQuoteCount, 'rollup-quote-count-matches').toEqual(snap.quoteCount);
        expect(snap.rollupTotalSum, 'rollup-total-cents-matches').toEqual(snap.quoteTotalSum);
        expect(snap.rivalLinkTitle, 'rival-workspace-untouched').toEqual(RIVAL_LINK_TITLE);
        assert(snap.quoteCount >= w.state.minQuoteCount, 'quote-count-monotonic');
        w.state.minQuoteCount = Math.max(w.state.minQuoteCount, snap.quoteCount);

        // An un-unlocked buyer must never bypass a PIN or revoked link.
        if ((snap.linkHasPin || !snap.linkActive) && !w.state.roundOpenedLink) {
            assert(
                !w.state.lockedProbeAcceptedInRound,
                'locked-buyer-cannot-bypass-pin',
                'un-unlocked buyer quote succeeded while link was locked/revoked',
            );
        }

        if (!snap.linkActive) w.collect('link-revoked');
        if (snap.linkHasPin) w.collect('link-pin-set');
        if (snap.importCount > 0) w.collect('csv-imported');
        w.collect('checked');
    },
});
