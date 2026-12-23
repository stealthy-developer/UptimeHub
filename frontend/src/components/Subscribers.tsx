'use client';

import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Trash2, XCircle } from 'lucide-react';
import { apiErrorMessage, deleteSubscriber, getSubscribers, sendTestMail } from '@/lib/api';
import type { SubscribersState } from '@/types';

const guide = 'https://github.com/stealthy-developer/UptimeHub/blob/main/docs/visitor-emails.md';

// Visitors of the status page who get news by email
export default function Subscribers() {
    const queryClient = useQueryClient();
    const [open, setOpen] = useState(false);
    const { data } = useQuery<SubscribersState>({ queryKey: ['subscribers'], queryFn: () => getSubscribers().then((r) => r.data) });
    const refresh = () => queryClient.invalidateQueries({ queryKey: ['subscribers'] });
    const test = useMutation({ mutationFn: sendTestMail, onSettled: refresh });
    const remove = useMutation({ mutationFn: deleteSubscriber, onSettled: refresh });
    if (!data) return null;

    return (
        <section className="glass-card p-6 space-y-4" aria-label="News by email">
            <h2 className="text-lg font-semibold text-white">News by email</h2>
            {!data.enabled ? (
                <p className="text-sm text-slate-400">
                    Visitors can get an email when there is an incident or planned maintenance. It is off until you{' '}
                    <a href={guide} target="_blank" rel="noreferrer" className="text-brand-400 hover:text-brand-300">set up a mail server</a>.
                </p>
            ) : (
                <>
                    <p className="text-sm text-slate-300">
                        {data.confirmed === 1 ? '1 person gets' : `${data.confirmed} people get`} news about your public services.
                        {data.waiting > 0 && ` ${data.waiting} ${data.waiting === 1 ? 'hasn’t' : 'haven’t'} opened the link to confirm yet.`}
                        {data.last_mail_at && ` The last email went out ${new Date(data.last_mail_at).toLocaleString()}.`}
                    </p>
                    {data.problem && (
                        <p role="alert" className="text-sm text-red-400 flex gap-2">
                            <XCircle className="w-4 h-4 mt-0.5 shrink-0" aria-hidden />
                            <span className="min-w-0 break-words">Sending has failed since {new Date(data.problem_since!).toLocaleString()}: {data.problem}</span>
                        </p>
                    )}
                    <div className="flex flex-wrap items-center gap-4">
                        <button type="button" onClick={() => test.mutate()} disabled={test.isPending} className="btn-primary text-sm">
                            {test.isPending ? 'Sending...' : 'Send me a test'}
                        </button>
                        {data.subscribers.length > 0 && (
                            <button type="button" onClick={() => setOpen(!open)} aria-expanded={open} className="text-sm text-brand-400 hover:text-brand-300">
                                {open ? 'Hide the addresses' : 'Show the addresses'}
                            </button>
                        )}
                    </div>
                    {test.isSuccess && <p role="status" className="text-sm text-emerald-400">{test.data.data.message}</p>}
                    {(test.isError || remove.isError) && <p role="alert" className="text-sm text-red-400 break-words">{apiErrorMessage(test.error ?? remove.error)}</p>}
                    {open && (
                        <ul className="divide-y divide-slate-700/40 max-h-80 overflow-auto">
                            {data.subscribers.map((s) => (
                                <li key={s.id} className="py-1.5 flex items-center justify-between gap-3 text-sm">
                                    <span className="text-slate-200 break-all">{s.email}</span>
                                    <button
                                        type="button"
                                        onClick={() => { if (confirm(`Remove ${s.email}? They get no more news.`)) remove.mutate(s.id); }}
                                        className="p-2 text-slate-400 hover:text-red-400 rounded-lg"
                                        aria-label={`Remove ${s.email}`}
                                    >
                                        <Trash2 className="w-4 h-4" />
                                    </button>
                                </li>
                            ))}
                        </ul>
                    )}
                </>
            )}
        </section>
    );
}
