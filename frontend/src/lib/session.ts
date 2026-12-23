// Where somebody goes before and after signing in

// loginUrl is the sign-in page that leads back to the page at this address
export function loginUrl(path: string, search = ''): string {
    return path === '/admin' && !search ? '/admin/login' : `/admin/login?next=${encodeURIComponent(path + search)}`;
}

// nextPage reads the page to open after signing in from the address of the
// sign-in page. Only UptimeHub's own admin pages count: a link that somebody
// sends around must not lead from here to another site.
export function nextPage(search: string): string {
    const wanted = new URLSearchParams(search).get('next') ?? '';
    return /^\/admin(\/(?!login\b)[\w/-]*)?(\?[\w=&%.~+-]*)?$/.test(wanted) ? wanted : '/admin';
}

// isOlder reports whether an agent has an older version than the server. False
// when one of them is not a release.
export function isOlder(agent: unknown, server: string): boolean {
    const parts = (v: unknown) => /^v?(\d+)\.(\d+)\.(\d+)$/.exec(String(v ?? ''))?.slice(1).map(Number);
    const [a, b] = [parts(agent), parts(server)];
    if (!a || !b) return false;
    const differs = a.findIndex((n, i) => n !== b[i]);
    return differs >= 0 && a[differs] < b[differs];
}

// clockText says how far an agent's clock is off, from its last heartbeat
export function clockText(seconds: unknown): string | null {
    if (typeof seconds !== 'number' || seconds === 0) return null;
    const minutes = Math.max(1, Math.round(Math.abs(seconds) / 60));
    const by = minutes < 120 ? `${minutes} minute${minutes === 1 ? '' : 's'}` : `${Math.round(minutes / 60)} hours`;
    return `Its clock is ${by} ${seconds > 0 ? 'ahead' : 'behind'}. Turn on time synchronization (NTP) there, or its checks show up at the wrong time.`;
}
