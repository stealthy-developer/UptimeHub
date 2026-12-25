import type { NotificationChannel, Service } from '@/types';
import { listText } from './places.ts';

// What an alert channel hears about, kept free of React so it can be tested on
// its own (see tests/scope.test.mjs). The server decides the same way, see
// NotificationChannel.Hears in master/internal/models/models.go.

type Scope = Pick<NotificationChannel, 'only_groups' | 'only_services'>;
type Heard = Pick<Service, 'id' | 'name' | 'group_name'>;

export const hearsEverything = (channel: Scope) => channel.only_groups.length === 0 && channel.only_services.length === 0;

export const hears = (channel: Scope, service: Pick<Service, 'id' | 'group_name'>) =>
    hearsEverything(channel) || channel.only_services.includes(service.id) || (service.group_name !== '' && channel.only_groups.includes(service.group_name));

/** "a, b and 3 more" */
export function shortList(names: string[], most = 3): string {
    return names.length <= most + 1 ? listText(names) : `${names.slice(0, most).join(', ')} and ${names.length - most} more`;
}

/** What a channel is for, in a few words. */
export function scopeText(channel: Scope, services: Heard[]): { text: string; nothing: boolean } {
    if (hearsEverything(channel)) return { text: 'Hears about everything', nothing: false };
    const names = services.filter((s) => channel.only_services.includes(s.id)).map((s) => s.name);
    const nothing = !services.some((s) => hears(channel, s));
    const parts = [
        channel.only_groups.length > 0 && `${channel.only_groups.length > 1 ? 'the groups' : 'the group'} ${shortList(channel.only_groups)}`,
        names.length > 0 && shortList(names),
    ].filter(Boolean);
    if (parts.length === 0) return { text: 'Hears about nothing: its services are gone', nothing };
    return { text: `Only hears about ${parts.join(', and ')}${nothing ? ', where nothing is right now' : ''}`, nothing };
}

/** What is wrong when somebody would not hear about an outage. */
export function unheardText(services: Heard[], channels: (Scope & Pick<NotificationChannel, 'enabled'>)[]): string | null {
    if (services.length === 0) return null;
    if (channels.length === 0) return 'Nobody hears when a service goes down, because there is no alert channel yet.';
    const on = channels.filter((c) => c.enabled);
    if (on.length === 0) return 'Nobody hears when a service goes down, because every alert channel is turned off.';
    const unheard = services.filter((s) => !on.some((c) => hears(c, s)));
    if (unheard.length === 0) return null;
    return `No alert channel hears about ${shortList(unheard.map((s) => s.name))}. Nobody is told when ${unheard.length > 1 ? 'one of them' : 'it'} goes down.`;
}

/** Reads the choice from the form. Nothing picked is a mistake, because the server takes that for everything. */
export function scopeFrom(form: { get(name: string): unknown; getAll(name: string): unknown[] }): Scope | null {
    if (form.get('scope') !== 'some') return { only_groups: [], only_services: [] };
    const scope = { only_groups: form.getAll('only_groups').map(String), only_services: form.getAll('only_services').map(String) };
    return hearsEverything(scope) ? null : scope;
}
