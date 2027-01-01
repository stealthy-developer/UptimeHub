// The languages of the pages that visitors see: the status page and the one for
// news by email. English is here, and the others are in translations.ts, which
// only those who need it load. The server knows the same list, see Languages in
// master/internal/services/settings.go.

export const languages = {
    en: 'English',
    de: 'Deutsch',
    es: 'Español',
    fr: 'Français',
    pt: 'Português',
    ar: 'العربية',
    ur: 'اردو',
    ja: '日本語',
    zh: '简体中文',
} as const;

export type Language = keyof typeof languages;

export const isLanguage = (code: unknown): code is Language => typeof code === 'string' && Object.keys(languages).includes(code);

export const direction = (language: Language) => (language === 'ar' || language === 'ur' ? 'rtl' : 'ltr');

// languageOf returns ours for a code such as de-AT. People who read
// traditional Chinese are not sent to the simplified one.
function languageOf(code: string): Language | undefined {
    const lower = code.toLowerCase();
    if (/^zh-(hant|tw|hk|mo)\b/.test(lower)) return undefined;
    const short = lower.split('-')[0];
    return isLanguage(short) ? short : undefined;
}

// pickLanguage returns the first of a browser's languages that we have
export function pickLanguage(wanted: readonly string[]): Language {
    for (const code of wanted) {
        const language = languageOf(code);
        if (language) return language;
    }
    return 'en';
}

// localeFor says how to write dates: as the visitor's own region does it, such
// as de-AT. English is also what people get whose language we don't have, so
// there the browser decides, as it always did.
export function localeFor(language: Language, wanted: readonly string[]): string | undefined {
    return wanted.find((code) => languageOf(code) === language) ?? (language === 'en' ? undefined : language);
}

export const english = {
    status: 'Status',
    getNews: 'Get news by email',
    admin: 'Admin',
    loading: 'Loading status...',

    // The top of the page, see overall in site.ts
    operational: 'All Systems Operational',
    outage: 'Service Outage Detected',
    degraded: 'Partial Service Degradation',
    incident: 'There Is an Open Incident',
    unknown: 'Status Unknown',
    empty: 'No services here yet',
    updated: 'Last updated: {time}',
    unreachable: '(can’t reach the server right now)',

    activeIncidents: 'Active Incidents',
    pastIncidents: 'Past Incidents',
    ongoing: 'Ongoing',
    resolved: 'Resolved',
    severityMinor: 'minor',
    severityMajor: 'major',
    severityCritical: 'critical',
    maintenance: 'Scheduled Maintenance',
    daily: 'every day',
    weekly: 'every week',
    monthly: 'every month',

    // One service. The first five have little room.
    serviceUp: 'up',
    serviceDegraded: 'degraded',
    serviceDown: 'down',
    serviceUnknown: 'unknown',
    uptime: '{percent} uptime',
    noData: 'No data yet',
    services: 'Services',
    uptimeDays: 'Uptime of the last {days} days: {good} of them at 99% or more',
    responseTime: 'Average response time of the last 24 hours',
    responseTimes: 'Response times of the last 24 hours: {from} to {to}',

    feed: 'Follow incidents by feed',
    copy: 'If this page doesn’t open one day, {link} still does.',
    copyLink: 'this copy of it',
    poweredBy: 'Powered by {name}',
    language: 'Language',

    // What UptimeHub writes about an incident by itself, in the words of
    // master/internal/services/monitor.go: autoText recognizes them
    autoDown: '{name} is experiencing issues',
    autoLate: '{name} did not run as planned',
    autoDownText: 'Automated incident: {name} is not responding',
    autoErrorText: 'Automated incident: {name} is responding with an error',
    autoContentText: 'Automated incident: {name} is responding, but does not show the expected content',
    autoOddText: 'Automated incident: {name} is responding, but not as expected',
    autoCertText: 'Automated incident: {name} has a problem with its security certificate',
    autoDNSText: 'Automated incident: {name} has a DNS problem',
    autoRunText: 'Automated incident: {name} is not running as it should',
    autoCheckText: 'Automated incident: the check of {name} failed',
    autoLateText: 'Automated incident: {name} is late or has failed',
    autoDownUpdate: 'Service {name} was detected as down. Investigating the issue.',
    autoLateUpdate: '{name} is late or has failed. Investigating the issue.',
    autoBackUpdate: 'Service {name} has recovered and is operational.',
    autoRanUpdate: '{name} has run again.',

    // News by email
    news: 'News by email',
    newsAbout: 'News about {name}',
    newsText: 'We send you an email when there is an incident or planned maintenance, and use your address for nothing else.',
    address: 'Email address',
    wait: 'Please wait...',
    sendLink: 'Send me the link to confirm',
    checkInbox: 'Please check your inbox',
    checkInboxText: 'Open the link that we sent you, and you will get news about {name}. If nothing arrives, look in the spam folder.',
    confirm: 'Get news about {name}?',
    confirmButton: 'Yes, send me news by email',
    confirmed: 'You will get news by email',
    confirmedText: 'We write when there is an incident or planned maintenance. Every email has a link to stop them.',
    leave: 'Stop the emails about {name}?',
    leaveButton: 'Yes, stop them',
    left: 'You won’t get any more emails',
    leftText: 'Your address is deleted.',
    noEmails: 'This status page doesn’t send emails.',
    failed: 'That didn’t work. Please try again later.',
    back: 'Back to the status page',
};

export type Texts = typeof english;

// fill puts values into a text such as "News about {name}"
export function fill(text: string, values: Record<string, string | number>): string {
    return text.replace(/\{(\w+)\}/g, (all, key) => (key in values ? String(values[key]) : all));
}

// around returns what is before and after {key}, for a link or a name in bold
export function around(text: string, key: string): [string, string] {
    const [before, after = ''] = text.split(`{${key}}`);
    return [before, after];
}

const autoKeys = [
    'autoDown', 'autoLate',
    'autoDownText', 'autoErrorText', 'autoContentText', 'autoOddText', 'autoCertText', 'autoDNSText', 'autoRunText', 'autoCheckText', 'autoLateText',
    'autoDownUpdate', 'autoLateUpdate', 'autoBackUpdate', 'autoRanUpdate',
] as const;

// autoText translates what UptimeHub wrote about an incident. What people wrote
// stays as it is.
export function autoText(text: string, texts: Texts): string {
    for (const key of autoKeys) {
        const [before, after] = around(english[key], 'name');
        if (text.length > before.length + after.length && text.startsWith(before) && text.endsWith(after)) {
            return fill(texts[key], { name: text.slice(before.length, text.length - after.length) });
        }
    }
    return text;
}
