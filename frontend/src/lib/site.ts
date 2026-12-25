// How the status page looks: the name, logo and color set in the admin UI

export interface Site {
    title: string; // empty: UptimeHub
    description: string;
    homepage: string;
    color: string; // such as #2563eb; empty: UptimeHub's own
    logo_url: string; // empty: UptimeHub's own
    copy_url: string; // of the copy that outlives the server; empty without one
    emails: boolean; // visitors can get news by email
    response_times: boolean; // visitors see how fast the services answer
    language: string; // for everybody, see languages.ts; empty: each visitor's own
    in_file: boolean; // set up in CONFIG_FILE
}

export const siteName = (site?: Pick<Site, 'title'>) => site?.title || 'UptimeHub';

// textOn returns the text color, black or white, that is easier to read on a
// background, by the contrast formula of WCAG
export function textOn(color: string): '#000000' | '#ffffff' {
    const channels = [1, 3, 5].map((i) => parseInt(color.slice(i, i + 2), 16) / 255)
        .map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4));
    const luminance = 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
    return 1.05 / (luminance + 0.05) >= (luminance + 0.05) / 0.05 ? '#ffffff' : '#000000';
}

// badgeMarkdown is what to paste into a README
export function badgeMarkdown(origin: string, id: string, kind: 'status' | 'uptime', name: string): string {
    const label = name.replace(/[[\]\\]/g, '');
    return `[![${label} ${kind}](${origin}/api/badges/${id}/${kind}.svg)](${origin}/)`;
}

// What the server's reasons for a failed single sign-on mean for the person
const ssoProblems: Record<string, string> = {
    no_account: 'You don’t have access to this UptimeHub. Ask an admin to add you.',
    unverified: 'Your company login doesn’t say that your email address is verified. Ask an admin for help.',
    refused: 'The sign-in was cancelled.',
    expired: 'That took too long, or was started in another browser. Please try again.',
};

export const ssoProblem = (code: string) =>
    ssoProblems[code] || 'Signing in didn’t work. The UptimeHub server’s log says why.';

// overall sums up the services and open incidents for the top of the status
// page. The copy of the page does the same, see summary in
// master/internal/statuscopy/page.go.
export function overall(statuses: string[], openIncidents = 0): 'operational' | 'outage' | 'degraded' | 'incident' | 'unknown' | 'empty' {
    if (statuses.includes('down')) return 'outage';
    if (statuses.includes('degraded')) return 'degraded';
    if (openIncidents > 0) return 'incident';
    if (statuses.length === 0) return 'empty';
    return statuses.includes('up') ? 'operational' : 'unknown';
}
