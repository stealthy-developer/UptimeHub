'use client';

import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Hand } from 'lucide-react';
import { apiErrorMessage, releaseIncident, takeIncident } from '@/lib/api';
import { useMe } from '@/lib/useMe';
import type { Incident } from '@/types';

/** Says who looks after an open incident, and lets people take it or give it back. */
export default function TakeIncident({ incident }: { incident: Incident }) {
    const queryClient = useQueryClient();
    const { data: me } = useMe();
    const [error, setError] = useState('');
    const settled = {
        onSuccess: () => {
            setError('');
            queryClient.invalidateQueries({ queryKey: ['admin-incidents'] });
            queryClient.invalidateQueries({ queryKey: ['admin-service'] });
        },
        onError: (err: unknown) => setError(apiErrorMessage(err)),
    };
    const take = useMutation({ mutationFn: () => takeIncident(incident.id), ...settled });
    const release = useMutation({ mutationFn: () => releaseIncident(incident.id), ...settled });

    const canChange = me?.role === 'admin';
    const mine = Boolean(me && incident.taken_by === (me.name.trim() || me.email));
    const busy = take.isPending || release.isPending;
    if (incident.status === 'resolved' || (!incident.taken_by && !canChange)) return null;
    return (
        <div className="flex flex-wrap items-center gap-3 text-sm">
            {incident.taken_by && (
                <span className="inline-flex items-center gap-1.5 text-emerald-300">
                    <Hand className="w-4 h-4" /> {mine ? 'You are on it' : `${incident.taken_by} is on it`}
                </span>
            )}
            {canChange && !mine && (
                <button type="button" onClick={() => take.mutate()} disabled={busy} title="Tells the team that you look after it" className="btn-secondary text-sm inline-flex items-center gap-1.5">
                    <Hand className="w-4 h-4" /> {incident.taken_by ? 'I’ll take over' : 'I’m on it'}
                </button>
            )}
            {canChange && mine && (
                <button type="button" onClick={() => release.mutate()} disabled={busy} className="text-slate-400 hover:text-white underline underline-offset-4">
                    Not any more
                </button>
            )}
            {error && <span role="alert" className="text-red-400">{error}</span>}
        </div>
    );
}
