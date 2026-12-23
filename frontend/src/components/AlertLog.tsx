'use client';

import { useQuery } from '@tanstack/react-query';
import { CheckCircle, XCircle } from 'lucide-react';
import { apiErrorMessage, getAlertLog } from '@/lib/api';
import { channelKinds } from '@/lib/channels';
import type { AlertLogEntry } from '@/types';

// The last alerts, and whether they arrived: the first place to look when
// somebody says that they heard nothing
export default function AlertLog() {
    const { data: log, error } = useQuery<AlertLogEntry[]>({
        queryKey: ['alert-log'],
        queryFn: () => getAlertLog().then((r) => r.data),
    });
    if (!log && !error) return null;

    return (
        <section className="glass-card p-5 sm:p-6">
            <h2 className="text-lg font-semibold text-white">Sent alerts</h2>
            {!log && <p role="alert" className="text-sm text-red-400 mt-2">{apiErrorMessage(error, 'The last alerts could not be loaded')}</p>}
            {log?.length === 0 && <p className="text-sm text-slate-400 mt-2">No alert has gone out yet. Tests and fire drills aren’t listed here.</p>}
            {log && log.length > 0 && (
                <ul className="divide-y divide-slate-700/40 mt-2 max-h-96 overflow-y-auto" tabIndex={0} aria-label="Sent alerts, newest first">
                    {log.map((entry) => (
                        <li key={entry.id} className="py-2.5 flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
                            <span className="inline-flex items-center gap-2 text-sm text-white min-w-0 break-words">
                                {entry.sent
                                    ? <CheckCircle className="w-4 h-4 text-emerald-400 shrink-0 self-center" aria-label="Sent" />
                                    : <XCircle className="w-4 h-4 text-red-400 shrink-0 self-center" aria-label="Not sent" />}
                                {entry.title || 'Alert'}
                            </span>
                            <span className="text-xs text-slate-400">
                                {entry.channel || 'Deleted channel'} ({channelKinds[entry.type]?.label ?? entry.type}), {new Date(entry.created_at).toLocaleString()}
                            </span>
                            {entry.error && <span className="basis-full text-xs text-red-400 break-words">{entry.error}</span>}
                        </li>
                    ))}
                </ul>
            )}
        </section>
    );
}
