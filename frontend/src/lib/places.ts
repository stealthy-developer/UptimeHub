import type { Agent, PlaceDetail } from '@/types';

// Helpers for services that are checked from several places, kept free of
// React so they can be tested on their own (see tests/places.test.mjs).

export const placeName = (place: Pick<Agent, 'name' | 'built_in'>) => (place.built_in ? 'This server' : place.name);

/** "eu", "eu and us", "eu, us and asia" */
export function listText(names: string[]): string {
    return names.length < 2 ? names.join('') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;
}

/** What the places see together, or nothing when there is only one. */
export function placesText(places: PlaceDetail[]): { text: string; failing: boolean } | null {
    if (places.length < 2) return null;
    const reporting = places.filter((p) => p.check);
    const failing = reporting.filter((p) => !p.check!.is_up);
    if (reporting.length === 0) return { text: 'None of the places reports right now.', failing: false };
    if (failing.length === 0) return { text: reporting.length === places.length ? 'It can be reached from all of them.' : 'It can be reached from all that report.', failing: false };
    if (failing.length === reporting.length) return { text: 'It can’t be reached from any of them.', failing: true };
    return {
        text: `It can’t be reached from ${listText(failing.map((p) => (p.built_in ? 'this server' : p.name)))}. It is down when more than half of them can’t reach it.`,
        failing: true,
    };
}

/** The command that starts an agent in another place. */
export const agentCommand = (address: string, token: string) =>
    `docker run -d --name uptimehub-agent --restart unless-stopped -e MASTER_URL=${address} -e ENROLLMENT_TOKEN=${token} ` +
    '-e AGENT_NAME=frankfurt -e IN_CLUSTER=false ghcr.io/stealthy-developer/uptimehub-agent:latest';
