'use client';

import type { Agent, Service } from '@/types';
import { placeName } from '@/lib/places';

/** Boxes to tick, one for each agent. The form reads them as also_from. */
export function PlaceBoxes({ agents, chosen = [] }: { agents: Agent[]; chosen?: string[] }) {
    return (
        <div className="flex flex-wrap gap-x-5 gap-y-2">
            {agents.map((agent) => (
                <label key={agent.id} className="inline-flex items-center gap-2 text-sm text-slate-300">
                    <input
                        type="checkbox"
                        name="also_from"
                        value={agent.id}
                        defaultChecked={chosen.includes(agent.id)}
                        className="w-4 h-4 [color-scheme:dark] rounded border-slate-600 text-brand-500 focus:ring-brand-500"
                    />
                    {placeName(agent)}
                    {agent.status === 'offline' && <span className="text-xs text-amber-400">offline</span>}
                </label>
            ))}
        </div>
    );
}

/** The part of the service form about checking from more than one place. */
export default function PlaceFields({ service, agents }: { service: Service | null; agents: Agent[] }) {
    // One that is chosen stays in the list, so that saving doesn't drop it
    const places = agents.filter((a) => a.status !== 'inactive' || service?.also_from.includes(a.id));
    return (
        <details className="md:col-span-2 rounded-xl border border-slate-700 px-4 py-3" open={Boolean(service?.also_from.length)}>
            <summary className="cursor-pointer text-sm font-medium text-slate-300">Check it from more places</summary>
            <div className="mt-4 space-y-3">
                {places.length > 1 ? (
                    <>
                        <PlaceBoxes agents={places} chosen={service?.also_from} />
                        <p className="text-xs text-slate-400">
                            It is down when more than half of the places can’t reach it, so trouble at one of them raises no alarm. If one can’t reach it for 5 minutes, you get a
                            warning that says which.
                        </p>
                    </>
                ) : (
                    <p className="text-sm text-slate-400">
                        Every agent is a place, and it only takes one container somewhere else to add one.{' '}
                        <a href="https://github.com/stealthy-developer/UptimeHub/blob/main/docs/places.md" target="_blank" rel="noreferrer" className="text-brand-400 hover:text-brand-300">
                            How it works
                        </a>
                    </p>
                )}
            </div>
        </details>
    );
}
