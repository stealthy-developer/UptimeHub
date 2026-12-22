'use client';

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { formatDistanceToNow } from 'date-fns';
import { CheckCircle2, ExternalLink, XCircle } from 'lucide-react';
import { apiErrorMessage, copyStatusNow, getStatusCopy } from '@/lib/api';
import type { StatusCopyState } from '@/types';

const guide = 'https://github.com/stealthy-developer/UptimeHub/blob/main/docs/status-page-copy.md';
const ago = (time: string) => formatDistanceToNow(new Date(time), { addSuffix: true });

// The copy of the status page that stays up when this server is down
export default function StatusCopy() {
    const queryClient = useQueryClient();
    const { data: copy } = useQuery<StatusCopyState>({ queryKey: ['status-copy'], queryFn: () => getStatusCopy().then((r) => r.data) });
    const now = useMutation({
        mutationFn: copyStatusNow,
        onSuccess: (res) => queryClient.setQueryData(['status-copy'], res.data),
    });
    if (!copy) return null;

    return (
        <section className="glass-card p-6 space-y-4">
            <h2 className="text-lg font-semibold text-white">A copy for when this server is down</h2>
            {!copy.enabled ? (
                <p className="text-sm text-slate-400">
                    When this server is down, so is your status page. UptimeHub can keep a copy of it in cloud storage or in a folder, renewed
                    every minute. It is off until you <a href={guide} target="_blank" rel="noreferrer" className="text-brand-400 hover:text-brand-300">set it up</a>.
                </p>
            ) : (
                <>
                    <div className="space-y-2 text-sm" role="status">
                        {copy.problem ? (
                            <p className="text-red-400 flex gap-2">
                                <XCircle className="w-4 h-4 mt-0.5 shrink-0" aria-hidden />
                                <span className="min-w-0 break-words">Copying has failed since {new Date(copy.problem_since!).toLocaleString()}: {copy.problem}</span>
                            </p>
                        ) : copy.copied_at && (
                            <p className="text-emerald-400 flex gap-2">
                                <CheckCircle2 className="w-4 h-4 mt-0.5 shrink-0" aria-hidden />
                                Copied {ago(copy.copied_at)}
                            </p>
                        )}
                        {copy.address_problem && (
                            <p className="text-amber-400 break-words">People can’t read the copy: {copy.address_problem}</p>
                        )}
                        <p className="text-slate-400 break-words">
                            Goes to <span className="text-slate-200">{copy.target}</span> every {copy.interval_seconds} seconds.
                            {copy.problem && copy.copied_at && ` The last good copy was made ${ago(copy.copied_at)}.`}
                        </p>
                        {!copy.url && <p className="text-slate-400">Set STATUS_COPY_URL to its public address, and the status page links to it.</p>}
                    </div>
                    <div className="flex flex-wrap items-center gap-4">
                        <button type="button" onClick={() => now.mutate()} disabled={now.isPending} className="btn-primary text-sm">
                            {now.isPending ? 'Copying...' : 'Copy now'}
                        </button>
                        {copy.url && (
                            <a href={copy.url} target="_blank" rel="noreferrer" className="text-sm text-brand-400 hover:text-brand-300 flex items-center gap-1.5">
                                Open the copy <ExternalLink className="w-4 h-4" />
                            </a>
                        )}
                    </div>
                    {now.isError && <p role="alert" className="text-sm text-red-400">{apiErrorMessage(now.error)}</p>}
                </>
            )}
        </section>
    );
}
