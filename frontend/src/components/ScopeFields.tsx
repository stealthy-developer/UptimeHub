'use client';

import { useState } from 'react';
import { hearsEverything } from '@/lib/scope';
import type { NotificationChannel, Service } from '@/types';

const box = 'w-4 h-4 shrink-0 [color-scheme:dark] border-slate-600 text-brand-500 focus:ring-brand-500';

/** The part of the channel form about which services it hears about. */
export default function ScopeFields({ channel, services }: { channel: NotificationChannel | null; services: Service[] }) {
    const [some, setSome] = useState(channel !== null && !hearsEverything(channel));
    // A group that has no service right now stays in the list
    const groups = [...new Set([...services.map((s) => s.group_name).filter(Boolean), ...(channel?.only_groups ?? [])])].sort((a, b) => a.localeCompare(b));
    return (
        <fieldset className="rounded-xl border border-slate-700 px-4 py-3 space-y-3">
            <legend className="px-1 text-sm font-medium text-slate-300">What it hears about</legend>
            <div className="flex flex-wrap gap-x-6 gap-y-2">
                <label className="inline-flex items-center gap-2 text-sm text-slate-300">
                    <input type="radio" name="scope" value="all" checked={!some} onChange={() => setSome(false)} className={box} /> Everything
                </label>
                <label className="inline-flex items-center gap-2 text-sm text-slate-300">
                    <input type="radio" name="scope" value="some" checked={some} onChange={() => setSome(true)} className={box} /> Only some services
                </label>
            </div>
            {some && (
                <div className="space-y-4">
                    {groups.length > 0 && (
                        <div role="group" aria-label="Groups">
                            <p className="text-xs text-slate-400 mb-2">Groups, with every service that joins them later</p>
                            <div className="flex flex-wrap gap-x-5 gap-y-2">
                                {groups.map((group) => (
                                    <label key={group} className="inline-flex items-center gap-2 text-sm text-slate-300">
                                        <input type="checkbox" name="only_groups" value={group} defaultChecked={channel?.only_groups.includes(group)} className={`rounded ${box}`} />
                                        {group}
                                    </label>
                                ))}
                            </div>
                        </div>
                    )}
                    <div role="group" aria-label="Services">
                        <p className="text-xs text-slate-400 mb-2">Single services</p>
                        <div className="flex flex-wrap gap-x-5 gap-y-2 max-h-48 overflow-auto">
                            {services.map((service) => (
                                <label key={service.id} className="inline-flex items-center gap-2 text-sm text-slate-300">
                                    <input type="checkbox" name="only_services" value={service.id} defaultChecked={channel?.only_services.includes(service.id)} className={`rounded ${box}`} />
                                    {service.name}
                                </label>
                            ))}
                        </div>
                    </div>
                    <p className="text-xs text-slate-400">
                        In an outage of several services, it only reads about these. News about UptimeHub itself goes to the channels that hear about everything, or to all of
                        them when there are none.
                    </p>
                </div>
            )}
        </fieldset>
    );
}
