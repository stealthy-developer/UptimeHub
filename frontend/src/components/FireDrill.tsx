'use client';

import { useState } from 'react';
import { useMutation, useQuery } from '@tanstack/react-query';
import { CheckCircle, Flame, XCircle } from 'lucide-react';
import { apiErrorMessage, getAdminServices, runFireDrill } from '@/lib/api';
import { channelKinds } from '@/lib/channels';
import { formatMs } from '@/lib/chart';
import { secondsRange } from '@/lib/outages';
import { listText } from '@/lib/places';
import { hears } from '@/lib/scope';
import type { DrillResponse, NotificationChannel, Service } from '@/types';

// Plays an outage of one service: every enabled channel that hears about it gets
// a real alert, marked as a fire drill
export default function FireDrill({ channels }: { channels: NotificationChannel[] }) {
    const [serviceId, setServiceId] = useState('');
    const { data: services } = useQuery<Service[]>({
        queryKey: ['admin-services'],
        queryFn: () => getAdminServices().then((r) => r.data),
    });
    const drill = useMutation<DrillResponse, unknown, string>({
        mutationFn: (id) => runFireDrill(id).then((r) => r.data),
    });

    if (channels.length === 0 || !services || services.length === 0) return null;
    const picked = serviceId || services[0].id;
    const heardBy = channels.filter((c) => hears(c, services.find((s) => s.id === picked) ?? services[0]));
    const result = drill.data;

    return (
        <section className="glass-card p-5 sm:p-6">
            <h2 className="text-lg font-semibold text-white flex items-center gap-2">
                <Flame className="w-5 h-5 text-amber-400" /> Fire drill
            </h2>
            <p className="text-sm text-slate-400 mt-1">
                Plays an outage to see who hears about it, and how fast.{' '}
                {heardBy.length === 0
                    ? 'No enabled channel hears about this service, so nobody would get an alert.'
                    : `${listText(heardBy.map((c) => c.name))} ${heardBy.length > 1 ? 'get' : 'gets'} two alerts marked as a fire drill. The status page doesn’t change.`}
            </p>
            <div className="flex flex-col sm:flex-row gap-3 mt-4">
                <select
                    aria-label="Service for the fire drill"
                    value={picked}
                    onChange={(e) => setServiceId(e.target.value)}
                    className="input-field sm:max-w-xs"
                >
                    {services.map((s) => (
                        <option key={s.id} value={s.id}>{s.name}</option>
                    ))}
                </select>
                <button onClick={() => drill.mutate(picked)} disabled={drill.isPending || heardBy.length === 0} className="btn-primary whitespace-nowrap disabled:opacity-50">
                    {drill.isPending ? 'Sending alerts...' : 'Start fire drill'}
                </button>
            </div>

            {drill.isError && <p role="alert" className="text-sm text-red-400 mt-4">{apiErrorMessage(drill.error)}</p>}
            {result && !drill.isPending && (
                <div role="status" className="mt-4 space-y-3">
                    <ul className="divide-y divide-slate-700/40">
                        {result.channels.map((c) => (
                            <li key={c.channel} className="py-2.5 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
                                <span className="inline-flex items-center gap-2 text-sm text-white">
                                    {c.sent
                                        ? <CheckCircle className="w-4 h-4 text-emerald-400 self-center" aria-hidden />
                                        : <XCircle className="w-4 h-4 text-red-400 self-center" aria-hidden />}
                                    {c.channel}
                                    <span className="text-xs text-slate-400">{channelKinds[c.type]?.label ?? c.type}</span>
                                </span>
                                <span className={`text-sm ${c.sent ? 'text-slate-300' : 'text-red-400'}`}>
                                    {c.sent ? `accepted in ${formatMs(c.ms)}` : 'did not arrive'}
                                </span>
                                {c.error && <span className="basis-full text-xs text-slate-400 break-words">{c.error}</span>}
                            </li>
                        ))}
                    </ul>
                    <p className="text-sm text-slate-400">
                        A real outage of {result.service} is noticed after {secondsRange(result.noticed_from, result.noticed_to)}, then the alerts go out.
                        If it times out instead of failing, add the timeout to each try. Check that the messages really reached people: a channel can accept an alert nobody reads.
                    </p>
                </div>
            )}
        </section>
    );
}
