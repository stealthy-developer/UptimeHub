'use client';

import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { createService, apiErrorMessage } from '@/lib/api';
import type { UnwatchedContainer } from '@/types';
import { Container, Plus } from 'lucide-react';

const SHOWN = 5; // the rest is one click away

interface Props {
    containers: UnwatchedContainer[];
    agentId: string; // the built-in agent, which can ask Docker
    onWatched: () => void;
}

// Lists the running Docker containers that no service checks, and starts
// watching them with one click.
export default function UnwatchedContainers({ containers, agentId, onWatched }: Props) {
    const [showAll, setShowAll] = useState(false);
    const [error, setError] = useState('');

    const watch = useMutation({
        // One after the other, so a problem stops at the container that has it
        mutationFn: async (list: UnwatchedContainer[]) => {
            for (const c of list) {
                await createService({
                    name: c.title,
                    type: 'container',
                    url: c.name,
                    group_name: c.group,
                    agent_id: agentId,
                    is_public: false,
                });
            }
        },
        onError: (err) => setError(apiErrorMessage(err)),
        onSuccess: () => setError(''),
        onSettled: onWatched,
    });

    const shown = showAll ? containers : containers.slice(0, SHOWN);
    const one = containers.length === 1;

    return (
        <section className="glass-card p-4 sm:p-6" aria-labelledby="unwatched-title">
            <div className="flex flex-wrap items-center justify-between gap-3 mb-4">
                <div>
                    <h2 id="unwatched-title" className="text-lg font-semibold text-white flex items-center gap-2">
                        <Container className="w-5 h-5 text-brand-400" />
                        {one ? 'Nobody is watching 1 container' : `Nobody is watching ${containers.length} containers`}
                    </h2>
                    <p className="text-sm text-slate-400 mt-1">
                        {one ? 'It runs' : 'They run'} on this server, and you would not hear about it if {one ? 'it' : 'one'} stopped.
                    </p>
                </div>
                {!one && (
                    <button onClick={() => watch.mutate(containers)} disabled={watch.isPending} className="btn-secondary text-sm">
                        {watch.isPending ? 'Adding...' : 'Watch all'}
                    </button>
                )}
            </div>

            {error && (
                <div className="bg-red-500/10 border border-red-500/30 text-red-400 text-sm rounded-xl px-4 py-3 mb-4">{error}</div>
            )}

            <ul className="divide-y divide-slate-700/40">
                {shown.map((c) => (
                    <li key={c.name} className="py-3 flex items-center justify-between gap-3">
                        <div className="min-w-0">
                            <p className="font-medium text-white truncate">
                                {c.title}
                                {c.group && <span className="text-sm font-normal text-slate-400"> in {c.group}</span>}
                            </p>
                            <p className="text-xs text-slate-400 truncate">{c.image} · {c.status}</p>
                        </div>
                        <button
                            onClick={() => watch.mutate([c])}
                            disabled={watch.isPending}
                            className="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 text-sm font-medium text-brand-300 hover:text-white hover:bg-brand-600/30 border border-brand-500/30 rounded-lg transition-colors disabled:opacity-50"
                            aria-label={`Watch ${c.title}`}
                        >
                            <Plus className="w-4 h-4" />
                            Watch
                        </button>
                    </li>
                ))}
            </ul>
            {containers.length > SHOWN && (
                <button onClick={() => setShowAll(!showAll)} className="mt-3 text-sm text-slate-400 hover:text-white">
                    {showAll ? 'Show fewer' : `Show all ${containers.length}`}
                </button>
            )}
        </section>
    );
}
