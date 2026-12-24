import type { Change, Incident } from '@/types';

// Helpers for incidents, kept free of React so they can be tested on their
// own (see tests/outages.test.mjs).

export interface Outage {
    id: string;
    incidents: Incident[];
}

/** Puts incidents of one outage together, where the first of them was. */
export function byOutage(incidents: Incident[]): Outage[] {
    const outages = new Map<string, Outage>();
    for (const incident of incidents) {
        const id = incident.outage_id ?? incident.id;
        const outage = outages.get(id);
        if (outage) outage.incidents.push(incident);
        else outages.set(id, { id, incidents: [incident] });
    }
    return [...outages.values()];
}

/** The change in words: "Restarted (3 times), 4 min before". */
export function changeBefore(change: Change, startedAt: string): string {
    const minutes = Math.round((new Date(startedAt).getTime() - new Date(change.happened_at).getTime()) / 60_000);
    return `${changeText(change)}, ${minutes < 1 ? 'at the same time' : `${minutes} min before`}`;
}

export function changeText(change: Change): string {
    return change.times > 1 ? `${change.summary} (${change.times} times)` : change.summary;
}

const day = 86_400_000;

/** What to say about a certificate, and whether that is worth a warning. */
export function certificateText(expiresAt: string, now = Date.now()): { text: string; soon: boolean } {
    const left = new Date(expiresAt).getTime() - now;
    const days = Math.floor(left / day);
    if (left <= 0) return { text: 'Certificate has run out', soon: true };
    if (days === 0) return { text: 'Certificate runs out in less than a day', soon: true };
    return { text: `Certificate runs out in ${days} ${days === 1 ? 'day' : 'days'}`, soon: days < 14 };
}

/** The same for a domain name. */
export function domainText(name: string, expiresAt: string, now = Date.now()): { text: string; soon: boolean } {
    const left = new Date(expiresAt).getTime() - now;
    const days = Math.floor(left / day);
    if (left <= 0) return { text: `Domain ${name} has run out`, soon: true };
    if (days === 0) return { text: `Domain ${name} runs out in less than a day`, soon: true };
    return { text: `Domain ${name} runs out in ${days} ${days === 1 ? 'day' : 'days'}`, soon: days < 30 };
}

/** "20 to 50 s", "2 to 3 min": how long until an outage is noticed. */
export function secondsRange(from: number, to: number): string {
    if (to < 120) return `${from} to ${to} s`;
    const minutes = (s: number) => Math.round(s / 6) / 10;
    return `${minutes(from)} to ${minutes(to)} min`;
}
